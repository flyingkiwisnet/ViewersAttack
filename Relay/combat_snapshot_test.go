package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestCombatFromMod(t *testing.T) {
	room := newRoom("", "")
	for _, tt := range []struct {
		name  string
		seq   uint64
		delta bool
	}{
		{"cloud", 2, false}, {"cloudDelta", 3, true}, {"cloudSkip", 4, true}, {"cloudReset", 6, false},
		{"combat2", 7, false}, {"spread2", 8, false}, {"approach2", 9, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, raw, want := snapshotFixture(t, tt.name)
			detail, err := os.ReadFile(filepath.Join(os.Getenv("VA_WIRE_DIR"), tt.name+".detail"))
			require(t, err == nil && parseSnapshotDetail(string(detail), len(raw)) != nil, "invalid breakdown")
			f := frame{Sequence: tt.seq}
			if err := decodeForRoom(raw, &f, room); err != nil {
				t.Fatal(err)
			}
			c := f.snapshot.combat
			require(t, c != nil && c.delta == tt.delta && len(f.Pawns) == len(want.Pawns), "wrong grid baseline")
			if tt.name == "cloud" {
				require(t, len(c.grid.cells) == 1296 && c.projections == 38864 && c.points == 24 && c.points < f.snapshot.points, "no sharing")
				require(t, !bytes.Contains(f.Pawns[0].View, []byte("Hidden shooter")), "shooter leak")
			}
			if tt.name == "cloudDelta" {
				require(t, c.changes == 33 && len(c.grid.cells) == 1295, "expected changes and deletion")
			}
			for i, p := range f.Pawns {
				var got, orig any
				restored := p.withEffects().View
				if json.Unmarshal(restored, &got) != nil || json.Unmarshal(want.Pawns[i].View, &orig) != nil || !reflect.DeepEqual(got, orig) {
					a, b := got.(map[string]any), orig.(map[string]any)
					for k, v := range b {
						if !reflect.DeepEqual(v, a[k]) {
							t.Errorf("seat %d: field mismatch %s", i, k)
						}
					}
					t.Fatalf("bad projection %d", i)
				}
				var rights scan
				require(t, json.Unmarshal(restored, &rights) == nil && reflect.DeepEqual(&rights, p.sight), "permission mismatch")
			}
			room.installGrid(f)
		})
	}
}

func TestCombatRecovery(t *testing.T) {
	s, err := newServer(t.TempDir(), "47831", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	s.started = time.Now()
	key := token()
	r := s.game(key)
	post := func(name string, seq int, status int) {
		z, _, _ := snapshotFixture(t, name)
		c := httptest.NewRequest("POST", s.origin+"/game", bytes.NewReader(z))
		c.Header.Set("X-VA-Game", key)
		c.Header.Set("X-VA-Sequence", strconv.Itoa(seq))
		c.Header.Set("Content-Type", snapshotType)
		c.Header.Set("Content-Encoding", "gzip")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		if w.Code != status || w.Header().Get("X-VA-Combat") != "1" {
			t.Fatalf("%s %d: HTTP %d", name, seq, w.Code)
		}
	}
	post("cloudDelta", 3, 412)
	post("cloud", 2, 200)
	post("cloudSkip", 4, 200)
	post("cloudDelta", 3, 204)
	require(t, r.grids[0].seq == 4 && r.grids[1].seq == 2, "out-of-order publication")
	r.grids = gridWindow{}
	post("cloudSkip", 5, 412)
	post("cloudReset", 6, 200)
	d := r.interval.delivery().combat
	require(t, d.frames == 3 && d.deltas == 1 && d.resync == 2 && r.grids[0].seq == 6, "bad resync")
}

func TestCombatBoundaries(t *testing.T) {
	_, raw, _ := snapshotFixture(t, "cloud")
	f := frame{Sequence: 2}
	le := binary.LittleEndian
	pos := 8 + int(le.Uint32(raw[4:]))
	pos += 12 + 2*int(le.Uint16(raw[pos+8:]))*int(le.Uint16(raw[pos+10:]))
	trails := pos + 8 + int(le.Uint32(raw[pos:]))
	masks := pos + 8 + 12 + 10*int(le.Uint32(raw[pos+16:]))
	paths := trails + 4 + 16*int(le.Uint32(raw[trails:]))
	for _, idx := range []int{pos, pos + 4, pos + 8, pos + 16, masks, trails, paths, paths + 1} {
		broken := bytes.Clone(raw)
		le.PutUint32(broken[idx:], 0xffffffff)
		if decodeSnapshot(broken, &f) == nil {
			t.Fatalf("accepted invalid block at %d", idx)
		}
		if decodeSnapshot(raw[:idx], &f) == nil {
			t.Fatal("truncated frame accepted")
		}
	}
	bad := bytes.Clone(raw)
	// First observer has a hidden cell where all other views see gas.
	const cell = (100+30-118)*61 + 82 - 100 + 30
	bad[masks+1+cell/8] |= 1 << (cell % 8)
	require(t, decodeSnapshot(bad, &f) != nil, "hidden cell accepted")
}

func TestCombatSocket(t *testing.T) {
	cell := func(id byte) []byte { return []byte{id, 0, 2, 0, 0, 0, 0, 0} }
	a := &pawn{ID: 1, fx: append(append(cell(1), cell(3)...), cell(4)...)}
	var h effectHistory
	var v scanHistory
	emit := func() []byte {
		out := object{"raid": "test"}
		h.send(a, out, &v)
		return out["effectData"].([]byte)
	}
	require(t, emit()[0] == 0 && bytes.Equal(emit(), []byte{1}), "seed/reuse")
	a.fx = append(append(cell(2), cell(3)...), cell(4)...)
	require(t, bytes.Equal(emit(), append([]byte{1, 1, 0, 0, 0, 0, 0, 0, 0}, cell(2)...)), "missing removal")
	a.ID = 2
	require(t, emit()[0] == 0, "inherited stale baseline")
	a.fx = []byte{}
	require(t, bytes.Equal(emit(), []byte{0}), "clear")
}

// Measures reconstruction and permissions for the same uncompressed host
// capture. Excludes transport, gzip and WebSocket output for both paths.
func BenchmarkCombatDecode(b *testing.B) {
	dir := os.Getenv("VA_WIRE_DIR")
	if dir == "" {
		b.Skip("generate mod fixtures first")
	}
	full, err := os.ReadFile(filepath.Join(dir, "cloud.v1"))
	if err != nil {
		b.Fatal(err)
	}
	compressed, err := os.ReadFile(filepath.Join(dir, "cloud.vas"))
	if err != nil {
		b.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		b.Fatal(err)
	}
	defer z.Close()
	packed, err := io.ReadAll(z)
	if err != nil {
		b.Fatal(err)
	}
	for _, raw := range [][]byte{full, packed} {
		b.Run(string(raw[:4]), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				f := frame{Sequence: 2}
				if err := decodeSnapshot(raw, &f); err != nil || !f.prepareViews() {
					b.Fatal("invalid frame", err)
				}
			}
		})
	}
}

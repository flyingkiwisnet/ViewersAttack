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
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func snapshotFixture(t *testing.T, name string) ([]byte, []byte, frame) {
	t.Helper()
	dir := os.Getenv("VA_WIRE_DIR")
	if dir == "" {
		t.Skip("generate C# fixtures with VA_WIRE_DIR first")
	}
	read := func(ext string) []byte {
		b, e := os.ReadFile(filepath.Join(dir, name+ext))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var original frame
	if json.Unmarshal(read(".json"), &original) != nil {
		t.Fatal("bad reference frame")
	}
	compressed := read(".vas")
	z, e := gzip.NewReader(bytes.NewReader(compressed))
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	b, e := io.ReadAll(z)
	if e != nil {
		t.Fatal(e)
	}
	return compressed, b, original
}

func TestSnapshotFromMod(t *testing.T) {
	for _, scene := range []string{"mixed", "preview", "small", "spread", "combat", "approach"} {
		t.Run(scene, func(t *testing.T) {
			compressed, b, original := snapshotFixture(t, scene)
			var result frame
			result.Sequence = 3
			if err := decodeSnapshot(b, &result); err != nil {
				t.Fatal(err)
			}
			if result.Sequence != 3 || len(result.Pawns) != len(original.Pawns) || result.Game != original.Game || result.Raid != original.Raid || result.SampleMs != original.SampleMs {
				t.Fatal("frame scope")
			}
			for i, p := range result.Pawns {
				var parsed *scan
				if json.Unmarshal(p.View, &parsed) != nil || !reflect.DeepEqual(parsed, p.sight) {
					t.Fatalf("observer %d permission mismatch", i)
				}
				var got, want any
				if p.ID != original.Pawns[i].ID || json.Unmarshal(p.View, &got) != nil || json.Unmarshal(original.Pawns[i].View, &want) != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("observer %d has a different scan", i)
				}
			}
			r := newRoom("", "")
			send(t, r, result)
			if scene == "mixed" {
				require(t, result.snapshot.masked == 2 && result.snapshot.literal == 2, "conflicting door or airborne views")
				require(t, !bytes.Contains(result.Pawns[1].View, []byte("Hidden shooter")), "private shooter")
			}
			if scene == "combat" {
				require(t, result.snapshot.refs > result.snapshot.records && result.snapshot.visible > result.snapshot.unique, "no sharing")
			}
			t.Logf("%d pawns, %d bytes, %+v", len(result.Pawns), len(compressed), result.snapshot)
		})
	}
}

func TestSnapshotHTTP(t *testing.T) {
	compressed, raw, original := snapshotFixture(t, "combat")
	header, err := os.ReadFile(filepath.Join(os.Getenv("VA_WIRE_DIR"), "combat.detail"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServer(t.TempDir(), "47831", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	s.started = time.Now().Add(-time.Second)
	secret := token()
	r := s.game(secret)
	post := func(seq int, body []byte, kind string, want int) {
		c := httptest.NewRequest("POST", s.origin+"/game", bytes.NewReader(body))
		c.Header.Set("X-VA-Game", secret)
		c.Header.Set("X-VA-Sequence", strconv.Itoa(seq))
		c.Header.Set("Content-Type", kind)
		if kind == snapshotType {
			c.Header.Set("Content-Encoding", "gzip")
			c.Header.Set("X-VA-Captured", "900")
			c.Header.Set("X-VA-Encode-Us", "1234")
			c.Header.Set("X-VA-Skipped", "2")
			c.Header.Set("X-VA-Compare", "3,43000,23000")
			c.Header.Set("X-VA-Detail", string(header))
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		if w.Code != want || w.Header().Get("X-VA-Snapshot") != "1" {
			t.Fatalf("frame %d: %d want %d", seq, w.Code, want)
		}
		if want == 200 && w.Header().Get("X-VA-Now") == "" {
			t.Fatal("clock missing")
		}
	}
	legacy, _ := json.Marshal(frame{Game: original.Game, Raid: original.Raid, Phase: "staging", Pawns: original.Pawns})
	post(1, legacy, "application/json", 200)
	post(4, compressed, snapshotType, 200)
	post(2, compressed, snapshotType, 204)
	var broken bytes.Buffer
	z := gzip.NewWriter(&broken)
	z.Write(raw[:len(raw)-1])
	z.Close()
	post(5, broken.Bytes(), snapshotType, 400)
	require(t, r.game.Sequence == 4 && r.game.snapshot != nil, "invalid or stale snapshot replaced latest")
	post(6, legacy, "application/json", 200)
	require(t, r.game.Sequence == 6 && r.game.snapshot == nil, "legacy fallback")
	row := r.sample(time.Now(), 5, 100, "0")
	names := strings.Split(columns, ",")
	require(t, len(row) == len(names), "CSV width")
	got := map[string]string{}
	for i, k := range names {
		got[k] = row[i]
	}
	require(t, len(got) == len(names), "duplicate column")
	require(t, got["snapshot_detail_samples"] == "1" && got["snapshot_detail_invalid"] == "0" &&
		got["snapshot_sample_views"] == "25" && got["snapshot_sample_wire_bytes"] == strconv.Itoa(len(compressed)) &&
		got["snapshot_sample_raw_bytes"] == strconv.Itoa(len(raw)) && got["snapshot_raw_bytes"] == strconv.Itoa(len(raw)), "stale frame or sample mismatch")
	for _, name := range []string{"snap_plane_gzip_bytes", "snap_masks_raw_bytes", "snap_object_refs_raw_bytes", "snap_contacts_raw_bytes", "snap_shots_raw_bytes", "snapshot_contact_rows", "snapshot_shot_rows", "snapshot_trail_points"} {
		if got[name] == "" || got[name] == "0" {
			t.Errorf("missing detail %s", name)
		}
	}
	for _, key := range []string{"state_process_p95_ms", "state_inflate_avg_ms", "state_decode_avg_ms", "state_rebuild_avg_ms", "state_lock_wait_avg_ms", "state_room_avg_ms"} {
		if v, e := strconv.ParseFloat(got[key], 64); e != nil || v < 0 {
			t.Errorf("invalid timing %s=%q", key, got[key])
		}
	}
	for key, val := range map[string]string{"compare_samples_total": "3", "compare_legacy_bytes_total": "43000", "compare_snapshot_bytes_total": "23000", "snapshot_frames": "1", "state_age_samples": "1", "state_encode_avg_ms": "1.23", "state_skipped_total": "2", "snapshot_rejected": "1", "snapshot_mask_views": "25", "state_stale_bytes": strconv.Itoa(len(compressed))} {
		if got[key] != val {
			t.Errorf("%s=%s want %s", key, got[key], val)
		}
	}
}

func TestSnapshotBounds(t *testing.T) {
	_, b, _ := snapshotFixture(t, "mixed")
	start := 8 + int(binary.LittleEndian.Uint32(b[4:]))
	refs := start + 12 + 2*int(binary.LittleEndian.Uint16(b[start+8:]))*int(binary.LittleEndian.Uint16(b[start+10:]))
	reject := func(raw []byte) {
		t.Helper()
		f := frame{Sequence: 1}
		if decodeSnapshot(raw, &f) == nil || f.Raid != "" {
			t.Fatal("invalid input committed")
		}
	}
	for _, n := range []int{0, 7, 8, start, refs + 1, refs + 5, len(b) - 1} {
		reject(b[:n])
	}
	for _, offset := range []int{0, 4, start + 8, refs, refs + 4, refs + 7, refs + 9} {
		bad := bytes.Clone(b)
		bad[offset] = 255
		reject(bad)
	}
	reject(append(bytes.Clone(b), 0))
}

func TestSnapshotHistoryUpgrade(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	path := s.historyPath("A", time.Now())
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	old := strings.TrimSuffix(path, "-v19.csv") + "-v18.csv"
	if err := os.WriteFile(old, []byte("utc,seconds\nprior,5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.history(w, "A")
	require(t, strings.Contains(w.Body.String(), "prior,5,") && strings.Contains(w.Body.String(), "snapshot_detail_samples"), "history migration")
}

func TestRuntimeAndStageSamples(t *testing.T) {
	base := runtimeReading{alloc: 5000, objects: 100, cycles: 5, pause: 1e6, gcCPU: 0.5}
	next := runtimeReading{alloc: 15000, objects: 110, cycles: 8, pause: 2.5e6, gcCPU: 0.75, goal: 9000000}
	want := [6]any{"2000", "2", uint32(3), "1.500", "5.00", uint64(9000000)}
	if got := next.interval(base, 5); got != want {
		t.Fatalf("GC %v", got)
	}
	r := newRoom("", "")
	d := r.interval.delivery()
	d.decode = []int{20000, 10000}
	d.stages[3] = []int{100, 300}
	row := r.sampleRuntime(time.Now(), 5, 123, "50", want)
	keys := strings.Split(columns, ",")
	require(t, len(keys) == len(row), "column mismatch")
	for key, expected := range map[string]string{"state_process_p95_ms": "20.00", "state_lock_wait_avg_ms": "0.20", "state_lock_wait_p95_ms": "0.30", "state_room_avg_ms": "", "relay_alloc_bytes_s": "2000", "relay_gc_cycles": "3", "relay_gc_pause_ms": "1.500", "relay_gc_cpu_pct": "5.00", "relay_next_gc_bytes": "9000000"} {
		i := slices.Index(keys, key)
		if i < 0 || row[i] != expected {
			t.Errorf("wrong column %s", key)
		}
	}
}

func TestPreparedParentChanges(t *testing.T) {
	r := newRoom("", "")
	f := frameFor(1)
	f.Retain = []int{1, 2}
	send(t, r, f)
	parent := make([]byte, 408*408*4)
	r.pictures[1] = parent
	batch := frame{Game: f.Game, Raid: f.Raid, Uploads: []upload{{ID: 2, Width: 408, Parent: 1, Compressed: packedPixels(parent)}}}
	r.preparePixels(&batch)
	require(t, batch.Uploads[0].decoded != nil && batch.Uploads[0].decoded.data != nil, "not prepared")
	r.pictures[1] = bytes.Clone(parent)
	f.Uploads = batch.Uploads
	require(t, !r.updateMedia(f) && r.pictures[2] == nil, "committed delta against a replaced parent")
	r.pictures[1] = parent
	f.Retain = []int{1}
	r.updateMedia(f)
	require(t, r.pictures[2] == nil, "reintroduced retired tile")
}

func TestCompactSnapshotParity(t *testing.T) {
	_, raw, _ := snapshotFixture(t, "combat")
	f := frame{Sequence: 1}
	if err := decodeSnapshot(raw, &f); err != nil {
		t.Fatal(err)
	}
	var h viewHistory
	for i := range f.Pawns {
		p := &f.Pawns[i]
		msg := func() object { return object{"raid": f.Raid, "pawn": p} }
		require(t, !h.compact(msg()), "new pawn got a partial view")
		out := msg()
		require(t, h.compact(out), "unchanged fields not omitted")
		var full, patch map[string]json.RawMessage
		if json.Unmarshal(p.View, &full) != nil || json.Unmarshal(out["pawn"].(*pawn).View, &patch) != nil {
			t.Fatal("bad view JSON")
		}
		for _, k := range out["viewKeep"].([]string) {
			require(t, k != "shots" && patch[k] == nil && full[k] != nil, "bad keep list")
			patch[k] = full[k]
		}
		if !reflect.DeepEqual(full, patch) {
			t.Fatal("view lost fields")
		}
	}
	p := f.Pawns[len(f.Pawns)-1]
	require(t, !h.compact(object{"pawn": &p, "raid": "different"}), "cross-raid keep")
	p.parts = nil
	require(t, !h.compact(object{"pawn": &p, "raid": "different"}), "legacy transition")
	p.parts = f.Pawns[len(f.Pawns)-1].parts
	require(t, !h.compact(object{"pawn": &p, "raid": "different"}), "snapshot transition")
}

func TestSnapshotDetailValidation(t *testing.T) {
	header := "1,100,45" + strings.Repeat(",0", len(snapshotDetail{})-2)
	require(t, parseSnapshotDetail(header, 100) != nil, "valid detail")
	for _, h := range []string{"", "1,", "2" + header[1:], header + ",", header + ",0", header[:len(header)-1], strings.Repeat("0", 513),
		strings.Replace(header, "100", "101", 1), strings.Replace(header, "45", "99999", 1), strings.Replace(header, "45", "-3", 1),
		strings.Replace(header, "45", "0", 1), strings.Replace(header, "100", "NaN", 1)} {
		if parseSnapshotDetail(h, 100) != nil {
			t.Fatalf("accepted invalid detail %q", h)
		}
	}
	r := newRoom("", "")
	d := r.interval.delivery()
	d.frame(frame{snapshot: &snapshotInfo{rawBytes: 100, badDetail: true}}, 52, 0)
	d.frame(frame{snapshot: &snapshotInfo{rawBytes: 100}}, 52, 0)
	for range 2 {
		d.frame(frame{snapshot: &snapshotInfo{rawBytes: 100, masked: 5, sample: parseSnapshotDetail(header, 100)}}, 52, 0)
	}
	require(t, d.frames == 4 && d.rawBytes == 400 && d.detail.samples == 2 && d.detail.invalid == 1 &&
		d.detail.views == 10 && d.detail.wire == 104 && d.detail.fields[1] == 90, "bad detail altered counts")
	r.sample(time.Now(), 5, 100, "0")
	require(t, r.interval.delivery().detail == (detailTotals{}), "interval did not reset")
}

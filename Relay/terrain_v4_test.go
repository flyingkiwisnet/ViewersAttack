package main

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"io"
	"strings"
	"testing"
	"time"
)

func TestTerrainV4Receipts(t *testing.T) {
	var pipe terrainPipe
	var stats bulkStats
	tile := area{pos: spot{17, 34}, id: 7}
	_, slot := pipe.choose([]area{tile}, true, &stats)
	if slot < 0 {
		t.Fatal("missing initial slot")
	}
	s := &pipe.slots[slot]
	s.pending, s.latest = 7, 7
	pipe.pending[1] = pendingGraphic{1, 7, slot, time.Now()}
	for _, id := range []int{8, 8, 9} {
		tile.id = id
		_, idx := pipe.choose([]area{tile}, true, &stats)
		require(t, idx < 0 && !pipe.ready && s.installed == 0, "overlap while unconfirmed")
	}
	require(t, stats.coalesced == 2, "coalesced unique updates")
	require(t, !pipe.accept(installReceipt{2, true}, &stats), "accepted a forged future sequence")
	require(t, pipe.accept(installReceipt{1, true}, &stats) && s.installed == 7, "installed wrong base")
	require(t, !pipe.accept(installReceipt{1, true}, &stats), "accepted a duplicate receipt")
	item, idx := pipe.choose([]area{tile}, true, &stats)
	require(t, idx == slot && item.id == 9, "failed to pick newest revision")
	s.pending = 9
	pipe.pending[2] = pendingGraphic{2, 9, slot, time.Now()}
	require(t, pipe.accept(installReceipt{2, false}, &stats) && s.installed == 0 && s.pending == 0, "repair did not clear base")
}

func TestTerrainV4PatchBytes(t *testing.T) {
	old := make([]byte, 408*408*4)
	next := bytes.Clone(old)
	for _, offset := range []int{0, 95, 96, 408*24*4 - 1, len(old) - 1} {
		next[offset] = 93
	}
	section := new(forecastSection)
	parent, body := section.version(88, 87, next, old)
	require(t, parent == 87, "expected patch")
	reader := flate.NewReader(bytes.NewReader(body))
	raw, e := io.ReadAll(reader)
	reader.Close()
	require(t, e == nil && len(raw) == 289*2306, "bad deflate")
	for i := 0; i < 289; i++ {
		for j := 0; j < 24; j++ {
			p := ((i/17*24+j)*408 + i%17*24) * 4
			q := i*2306 + 2 + j*96
			if !bytes.Equal(next[p:p+96], raw[q:q+96]) {
				t.Fatal("wrong row")
			}
		}
	}
	_, again := section.version(88, 87, next, old)
	require(t, &again[0] == &body[0], "recompressed same pair")
	base, body := section.version(88, 0, next, nil)
	require(t, base == 0 && bytes.Equal(body, section.packet(88, next)[5:]), "initial checkpoint")
}

func TestTerrainV4PlanAndScope(t *testing.T) {
	r := newRoom("", "")
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	f.TerrainV4 = true
	send(t, r, f)
	key := join(r, "Mapper")
	confirm(r, key)
	f.Phase = "assault"
	f.Pawns[0].View = []byte(`{"x":42,"z":42,"cells":".........","pictures":[{"id":2,"x":34,"z":34}]}`)
	send(t, r, f)
	b := terrainPipe{terrainLink: terrainLink{key: key, raid: f.Raid, pawn: 1}}
	p := r.players[key]
	p.bulk = &b.terrainLink
	p.wantTerrain = true
	require(t, b.seat(r, account{}) != nil && b.seat(r, account{ID: "other"}) == nil, "seat identity")
	p.away = true
	require(t, b.seat(r, account{}) == nil, "away player retained access")
	p.away = false
	r.game.Raid = "changed"
	require(t, b.seat(r, account{}) == nil, "cross-raid access")
	r.game.Phase = "staging"
	data := make([]byte, 408*408*4)
	r.pictures[2] = data
	for i := 0; i < 25; i++ {
		r.pictures[i+10] = data
		r.game.Ahead = append(r.game.Ahead, picture{ID: i + 10, X: i % 5 * 17, Z: i / 5 * 17})
	}
	s := &scan{X: 42, Z: 42, Cells: strings.Repeat(".", 61*61), Pictures: []picture{{ID: 2, X: 34, Z: 34}}}
	plan := terrainPlan(r, s)
	require(t, len(plan) == 16 && plan[0].id == 2, "visible coverage and starter size")
	r.game.Phase = "assault"
	require(t, len(terrainPlan(r, s)) == 6, "unbounded background frontier")
}

func TestTerrainV4Deadline(t *testing.T) {
	r := newRoom("", "")
	r.tick(100)
	r.prefs.Share = 100
	r.prefs.AllowOne = true
	f := frameFor(1)
	f.Immediate = true
	f.Adaptive = true
	f.Paused = true
	f.TerrainV4 = true
	key := join(r, "Runner")
	send(t, r, f)
	confirm(r, key)
	send(t, r, f)
	p := r.players[key]
	f.Pawns[0].View = []byte(`{"x":8,"z":8,"cells":".........","pictures":[{"id":21},{"id":22,"pawn":1}]}`)
	f.Retain = []int{21, 22}
	r.pictures[21] = make([]byte, 408*408*4)
	r.pictures[22] = make([]byte, 128*128*4)
	p.wantTerrain = true
	for ms := int64(100); ms <= 13100; ms += 1000 {
		r.tick(ms)
		r.view(input{Key: key, Raid: f.Raid, LoadedPawn: 1, order: order{Action: "poll"}}, account{})
		send(t, r, f)
		if ms == 5100 {
			require(t, r.deployment.WaitMs == 8000, "no extra pause")
		}
	}
	require(t, r.deployment.WaitMs == 0 && r.extraWait == 8000, "v4 release deadline")
}

func TestTerrainV4ChooseShorterAndUseHost(t *testing.T) {
	old := make([]byte, 408*408*4)
	for i := 0; i < 65536; i++ {
		old[i] = byte(i * i >> 8)
	}
	// The changed region compresses under 192 KiB but exceeds a blank section.
	blank := make([]byte, len(old))
	var s forecastSection
	parent, body := s.version(2, 1, blank, old)
	require(t, parent == 0 && len(s.v4[0].data) > len(body), "larger patch won")
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	delta := bytes.Clone(blank)
	delta[0] = 1
	delta[407*408*4+4] = 2
	delta[len(delta)-1] = 3
	z.Write(delta)
	z.Close()
	p := preparedPixels{width: 408, base: old, forward: &forecastSection{fromHost: true}}
	p.decode(upload{ID: 2, Parent: 1, Compressed: packed.Bytes()})
	require(t, p.data != nil && p.data[0] == old[0]^1, "bad upload")
	parent, body = p.forward.version(2, 1, p.data, nil)
	require(t, parent == 1, "validated host difference lost on eviction")
	var generated forecastSection
	_, other := generated.version(2, 1, p.data, old)
	require(t, bytes.Equal(body, other), "host patch differs from reconstructed bytes")
	parent, _ = p.forward.version(2, 9, p.data, nil)
	require(t, parent == 0, "wrong parent used")
}

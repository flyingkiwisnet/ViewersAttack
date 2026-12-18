package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func TestTerrainJournalRecovery(t *testing.T) {
	var j editJournal
	next := make([]byte, 408*408*4)
	for i := range next {
		next[i] = byte(i * i >> 8)
	}
	var prior [41][]byte
	prior[0] = bytes.Clone(next)
	for generation := 1; generation <= 40; generation++ {
		diff := make([]byte, len(next))
		// Include repeated changes to the same pixel and both ends of the last row.
		for _, off := range []int{0, 1, 2, 3, 407 * 4, 24 * 408 * 4, 408 * 407 * 4, len(diff) - 1, generation * 163} {
			diff[off] ^= byte(generation * 3)
			next[off] ^= byte(generation * 3)
		}
		j.add(collectChanges(generation+1, generation, diff, new(deltaInfo)))
		if generation <= 7 {
			prior[generation] = bytes.Clone(next)
		}
	}
	var s forecastSection
	for i := 0; i <= 7; i++ {
		path := j.path(41, i+1)
		if len(path) != 40-i {
			t.Fatal("missing path")
		}
		base, raw, mode := s.bestVersion(41, i+1, next, nil, path)
		if base != i+1 || mode != historyPatch {
			t.Fatal("unnecessary full", i, base, mode)
		}
		rdr := flate.NewReader(bytes.NewReader(raw))
		buf, err := io.ReadAll(rdr)
		rdr.Close()
		if err != nil || len(buf) != 289*2306 {
			t.Fatal(err)
		}
		for p := 0; p < len(next); p += 4 {
			px := p / 4
			x, z := px%408, px/408
			offset := (z/24*17+x/24)*2306 + 2 + (z%24*24+x%24)*4
			if binary.LittleEndian.Uint32(buf[offset:])^binary.LittleEndian.Uint32(prior[i][p:]) != binary.LittleEndian.Uint32(next[p:]) {
				t.Fatal("mismatch", p)
			}
		}
		if i == 0 {
			t.Logf("40 missed edits, %d bytes versus %d full", len(raw), len(s.data)-5)
		}
	}
	if j.path(41, 99) != nil {
		t.Fatal("wrong lineage")
	}
	for n := 42; n < 1100; n++ {
		j.add(&editEdge{id: n, parent: n - 1})
	}
	if j.path(41, 1) != nil || j.path(1099, 1020) != nil || len(j.edges) != maxEdges {
		t.Fatal("unbounded history")
	}
	_, _, mode := s.bestVersion(41, 16, next, nil, nil)
	if mode != missingBase {
		t.Fatal("missing pixels accepted")
	}
}

func TestTerrainJournalLimits(t *testing.T) {
	var j editJournal
	for i := 1; i < 130; i++ {
		j.add(&editEdge{id: i + 1, parent: i, words: make([]changedWord, maxWords)})
	}
	if j.bytes > editBudget || j.edges[2] != nil {
		t.Fatal("unbounded retained edits")
	}
	mask := new(deltaInfo)
	if collectChanges(2, 1, bytes.Repeat([]byte{1}, 408*408*4), mask) != nil || mask.changed[288] != 1 {
		t.Fatal("dense edit lost mask")
	}
}
func TestTerrainProgressDeadline(t *testing.T) {
	var b terrainPipe
	now := time.Now()
	b.pack.sent = 2
	b.pending[1] = pendingGraphic{seq: 1, sent: now.Add(-7 * time.Second), slot: -1}
	b.pending[2] = pendingGraphic{seq: 2, sent: now.Add(-6 * time.Second), slot: -1}
	if b.expiredAt(now) || !b.accept(installReceipt{Seq: 1, OK: true}, new(bulkStats)) || b.expiredAt(now.Add(5*time.Second)) || !b.expiredAt(now.Add(10*time.Second)) {
		t.Fatal("progress deadline")
	}
}

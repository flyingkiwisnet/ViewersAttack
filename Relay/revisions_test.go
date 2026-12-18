package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestVisibleRevisions(t *testing.T) {
	var sent [289]int
	sent[144], sent[145], sent[146] = 5, 5, 5
	base := make([]byte, 408*408*4)
	offset := (8*24*408 + 8*24) * 4
	base[offset] = 0xaa
	// No record for 146: hidden cells never enter the delta encoder.
	src := make([]byte, 2306*2)
	src[0] = 144
	src[2] = 0x55
	src[2306] = 145
	data, reused, patched := revisionRecords(src, &sent, map[int][]byte{5: base})
	require(t, len(data) == 2316 && reused == 1 && patched == 1 && data[6] == 255 && binary.LittleEndian.Uint16(data) == 0xc090 && binary.LittleEndian.Uint32(data[2:]) == 5 && binary.LittleEndian.Uint16(data[2310:]) == 0x8091, "unexpected revision")
	data, _, _ = revisionRecords(src, &sent, nil)
	require(t, bytes.Equal(src, data), "missing base must send full")
	var pack = picturePack{revisions: true}
	s := &scan{X: 8, Z: 8, Cells: "????.????", Pictures: []picture{{ID: 5}}}
	pack.plan("first", 1, s)
	require(t, len(pack.queue) == 1, "initial sight")
	pack.queue[0].marked[144] = 5
	pack.plan("first", 1, s)
	require(t, len(pack.queue) == 0, "resent identical cells")
	s.Pictures[0].ID = 6
	pack.plan("first", 1, s)
	require(t, len(pack.queue) == 1 && len(pack.queue[0].cells) == 1 && pack.queue[0].cells[0] == 144, "leaked hidden cells")
	pack.plan("first", 2, s)
	require(t, pack.queue[0].marked[144] == 0, "reused previous assignment")
}

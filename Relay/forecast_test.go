package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestForecastSection(t *testing.T) {
	pixels := make([]byte, 408*408*4)
	for i := range pixels {
		pixels[i] = byte(i/24 + i/408)
	}
	s := new(forecastSection)
	body := s.packet(5, pixels)
	require(t, body[0] == 3 && binary.LittleEndian.Uint32(body[1:]) == 5, "section header")
	zr := flate.NewReader(bytes.NewReader(body[5:]))
	records, err := io.ReadAll(zr)
	zr.Close()
	require(t, err == nil && len(records) == 289*2306, "whole section")
	old := 0
	for i := 0; i < 289; i++ {
		rec := make([]byte, 2306)
		binary.LittleEndian.PutUint16(rec, uint16(i))
		for j := 0; j < 24; j++ {
			start := ((i/17*24+j)*408 + i%17*24) * 4
			copy(rec[2+j*96:], pixels[start:start+96])
		}
		encoded := planarCells(rec)
		old += len(fragment(encoded)) + 32
		require(t, bytes.Equal(records[i*2306:(i+1)*2306], encoded), "cell layout")
	}
	t.Logf("synthetic per-cell bytes %d whole section %d", old, len(body))
	require(t, len(body) < old, "whole section did not reduce fixture size")
	visible := visibleIndices(5, records[:2306])
	require(t, len(visible) == 7 && visible[0] == 4, "index packet")
	var cache forwardCache
	for i := 1; i <= 60; i++ {
		cache.remember(i, s)
	}
	require(t, len(cache.slots) == 48 && cache.slots[12] == nil && cache.slots[13] == s, "rolling cache")
}
func TestFrontierPriority(t *testing.T) {
	s := &scan{X: 8, Z: 8, Cells: strings.Repeat(".", 61*61), Pictures: []picture{{ID: 1}, {ID: 2, X: 17}}}
	b := picturePack{revisions: true}
	b.plan("r", 1, s)
	for _, part := range b.queue {
		if part.id == 1 {
			for _, i := range part.cells {
				part.marked[i] = 1
			}
		}
	}
	s.Pictures[0].ID = 3
	b.plan("r", 1, s)
	require(t, b.queue[0].id == 2 && b.queue[len(b.queue)-1].id == 3, "revision ahead of missing map")
}
func TestSectionRepair(t *testing.T) {
	b := picturePack{smart: true, local: true, revisions: true}
	s := &scan{X: 8, Z: 8, Cells: ".........", Pictures: []picture{{ID: 51}}}
	b.plan("r", 1, s)
	b.ahead.remember(51, new(forecastSection))
	msg := viewerMessage{FastCache: true, CachePawn: 1, Installed: []int{51}}
	msg.Raid = "old"
	b.receipt(msg)
	require(t, !b.ahead.installed[51], "cross raid receipt")
	msg.Raid = "r"
	b.receipt(msg)
	b.plan("r", 1, s)
	require(t, len(b.queue) == 0, "redundant reveal")
	msg.Repair = []int{51}
	b.receipt(msg)
	b.plan("r", 1, s)
	require(t, len(b.queue) > 0 && b.ahead.retry[51] && !b.ahead.installed[51], "full repair required")
}

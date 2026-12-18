package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"sync"
	"testing"
)

func unpackGraphics(t *testing.T, data []byte, terrain bool) []byte {
	t.Helper()
	z := flate.NewReader(bytes.NewReader(data))
	defer z.Close()
	raw, e := io.ReadAll(z)
	if e != nil {
		t.Fatal(e)
	}
	if !terrain {
		return raw
	}
	for off := 0; off < len(raw); {
		flag := raw[off+1]
		raw[off+1] &= 0xbf
		off += 2
		if flag&128 != 0 {
			continue
		}
		if flag&64 != 0 {
			planes := bytes.Clone(raw[off : off+2304])
			var g, r, b, a byte
			for j := 0; j < 576; j++ {
				g += planes[j]
				r += planes[j+576]
				b += planes[j+1152]
				a += planes[j+1728]
				i := off + 4*j
				raw[i], raw[i+1], raw[i+2], raw[i+3] = r+g, g, b+g, a
			}
		}
		off += 2304
	}
	return raw
}
func sampleCells(start, end int) []byte {
	rng := rand.New(rand.NewPCG(42, 8))
	var cells []byte
	for i := start; i < end; i++ {
		cells = binary.LittleEndian.AppendUint16(cells, uint16(i))
		for j := 0; j < 576; j++ {
			green := byte(90 + i%8 + j%24 + j/24 + rng.IntN(21))
			cells = append(cells, green+byte(rng.IntN(4))-17, green, green+byte(rng.IntN(7))-35, 255)
		}
	}
	return cells
}
func TestGraphicsReuse(t *testing.T) {
	r := newRoom("", "")
	r.game.Raid = "a"
	src := sampleCells(0, 48)
	var wg sync.WaitGroup
	results := make([][]byte, 10)
	for i := range results {
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = r.encodeGraphics("a", src, true) }()
	}
	wg.Wait()
	for _, b := range results {
		require(t, bytes.Equal(unpackGraphics(t, b, true), src), "pixel mismatch")
	}
	require(t, r.interval.CompressionMisses == 4 && r.interval.CompressionHits == 36, "duplicate compression")
	t.Logf("synthetic 48 cells: raw %d, prior gzip %d, prior filtered gzip %d, new %d; blocks encoded %d, reused %d", len(src), len(compressResponse(src)), len(compressResponse(filterCells(src))), len(results[0]), r.interval.CompressionMisses, r.interval.CompressionHits)
	require(t, len(results[0]) < len(compressResponse(filterCells(src))), "no compression gain on textured cells")
	// First and last groups get partial visibility. Middle groups still match.
	subset := src[4*2306 : 39*2306]
	require(t, bytes.Equal(unpackGraphics(t, r.encodeGraphics("a", subset, true), true), subset), "visible subset included hidden pixels")
	require(t, r.interval.CompressionHits == 38 && r.interval.CompressionMisses == 6, "partial overlap")
	changed := bytes.Clone(src)
	changed[1200] ^= 127
	require(t, bytes.Equal(unpackGraphics(t, r.encodeGraphics("a", changed, true), true), changed), "stale pixels")
	require(t, r.interval.CompressionHits == 41 && r.interval.CompressionMisses == 7, "changed block was not invalidated independently")
	r.end("done")
	require(t, r.media.packed == nil, "cache outlived raid")
}
func TestGraphicsMixed(t *testing.T) {
	r := newRoom("", "")
	r.game.Raid = "b"
	noise := make([]byte, 2304)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range noise {
		noise[i] = byte(rng.Uint32())
	}
	data := append([]byte{0, 128, 3, 0}, noise...)
	data = append(data, sampleCells(250, 267)...)
	data = append(data, 32, 129)
	old := bytes.Clone(data)
	require(t, bytes.Equal(unpackGraphics(t, r.encodeGraphics("b", data, true), true), old) && bytes.Equal(old, data), "reuse markers or alpha changed")
	sprite := bytes.Repeat(noise, 30)[:128*128*4]
	require(t, bytes.Equal(unpackGraphics(t, r.encodeGraphics("b", sprite, false), false), sprite), "sprite bytes changed")
}
func TestGraphicsEviction(t *testing.T) {
	c := new(graphicsCache)
	data := make([]byte, 64*1024)
	rng := rand.New(rand.NewPCG(2, 3))
	for i := range data {
		data[i] = byte(rng.Uint32())
	}
	for n := 0; n < 140; n++ {
		data[0] = byte(n)
		c.block(data, false)
	}
	require(t, c.used <= maxPackedBytes && len(c.entries) < 140, "unbounded cache")
	data[0] = 0
	_, hit := c.block(data, false)
	require(t, !hit, "oldest block still resident")
}

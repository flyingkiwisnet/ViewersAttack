package main

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"io"
	"math"
	"strings"
	"time"
)

// Each viewer tracks its own received revisions. Decode the payloads, but
// discard pixels after recording coverage: there is no renderer in this client.
type picture struct {
	ID, X, Z       int
	Pawn           *int
	Icon           bool
	ProjectileSpan float64
}

func (p picture) terrain() bool { return p.Pawn == nil && !p.Icon && p.ProjectileSpan == 0 }

type point struct{ x, z int }
type part struct {
	id     int
	data   []byte
	packed bool
	err    error
}
type cache struct {
	spriteOrder                   []int
	spriteHits                    int
	bulk                          bool
	repair                        map[int]bool
	instant                       int
	current                       *scan
	cacheDecoded, cacheMiss       int
	sections                      map[int][]byte
	order                         []int
	v3                            bool
	waits                         map[point]time.Time
	httpErrors, limited, baseMiss int
	pawn                          int
	manifest                      map[int]picture
	cells                         map[point]int
	sprites                       map[int]bool
	first, retry                  map[int]time.Time
	busy                          map[int]picture
	results                       chan part
}

func (a *cache) init() {
	*a = cache{repair: map[int]bool{}, sections: map[int][]byte{}, v3: a.v3, waits: map[point]time.Time{}, cells: map[point]int{}, sprites: map[int]bool{}, first: map[int]time.Time{}, retry: map[int]time.Time{}, busy: map[int]picture{}, results: make(chan part, 4)}
}

// Mirror the browser's assignment-scoped 256-entry sprite LRU. IDs identify
// immutable pixels. Losing sight, turning and changing a weapon do not evict them.
func (a *cache) rememberSprite(id int) {
	if a.sprites[id] {
		for i, k := range a.spriteOrder {
			if k == id {
				a.spriteOrder = append(a.spriteOrder[:i], a.spriteOrder[i+1:]...)
				break
			}
		}
	} else if len(a.spriteOrder) >= 256 {
		delete(a.sprites, a.spriteOrder[0])
		a.spriteOrder = a.spriteOrder[1:]
	}
	a.sprites[id] = true
	a.spriteOrder = append(a.spriteOrder, id)
}
func (a *cache) consume(id int, raw []byte, packed bool, s *stats) {
	a.push(id, raw, packed, s, false)
}
func (a *cache) push(id int, raw []byte, packed bool, s *stats, v3 bool) {
	if len(raw) == 0 {
		return
	}
	s.received.Add(int64(len(raw)))
	unlock := id == 0 && v3
	if unlock {
		if len(raw) < 5 {
			return
		}
		kind := raw[0]
		id = int(binary.LittleEndian.Uint32(raw[1:]))
		raw = raw[5:]
		if kind == 3 || kind == 5 {
			var base []byte
			if kind == 5 {
				if len(raw) < 4 {
					return
				}
				base = a.sections[int(binary.LittleEndian.Uint32(raw))]
				if base == nil {
					a.cacheMiss++
					a.repair[id] = true
					return
				}
				raw = raw[4:]
			}
			rdr := flate.NewReader(bytes.NewReader(raw))
			records, err := io.ReadAll(io.LimitReader(rdr, 289*2306+1))
			rdr.Close()
			if err != nil || len(records) != 289*2306 {
				a.cacheMiss++
				return
			}
			if base != nil {
				for i := range records {
					records[i] ^= base[i]
				}
			}
			if len(a.order) >= 48 {
				delete(a.sections, a.order[0])
				a.order = a.order[1:]
			}
			a.order = append(a.order, id)
			a.sections[id] = records
			a.promote(id)
			return
		}
		if kind != 4 || len(raw)%2 != 0 || len(raw) > 578 {
			return
		}
		section := a.sections[id]
		if section == nil {
			a.cacheMiss += len(raw) / 2
			return
		}
		cells := make([]byte, 0, len(raw)/2*2306)
		for len(raw) >= 2 {
			i := int(binary.LittleEndian.Uint16(raw))
			if i >= 289 {
				return
			}
			cells = append(cells, section[i*2306:(i+1)*2306]...)
			raw = raw[2:]
		}
		raw = cells
		packed = false
	}
	p, ok := a.manifest[id]
	if !ok {
		return
	}
	if packed {
		rdr := flate.NewReader(bytes.NewReader(raw))
		var err error
		raw, err = io.ReadAll(io.LimitReader(rdr, 1<<20))
		rdr.Close()
		if err != nil {
			return
		}
	}
	if unlock {
		a.cacheDecoded += len(raw) / 2306
	}
	s.images.Add(1)
	if !p.terrain() {
		a.rememberSprite(id)
		return
	}
	for len(raw) >= 2 {
		tag := binary.LittleEndian.Uint16(raw)
		i := int(tag & 0x3fff)
		raw = raw[2:]
		if i >= 289 {
			return
		}
		base := 0
		if tag&0x8000 != 0 && v3 {
			if len(raw) < 4 {
				return
			}
			base = int(binary.LittleEndian.Uint32(raw))
			raw = raw[4:]
		}
		if tag&0x8000 == 0 || v3 && tag&0x4000 != 0 {
			if len(raw) < 2304 {
				return
			}
			raw = raw[2304:]
		}
		pos := point{p.X + i%17, p.Z + 16 - i/17}
		if base > 0 && a.cells[pos] != base && a.cells[pos] < id {
			a.baseMiss++
			a.repair[id] = true
			continue
		}
		a.cells[pos] = max(id, a.cells[pos])
	}
}
func (a *cache) update(ctx context.Context, b *bot, raid string, p *pawn, now time.Time, carry [][12]int) {
	if a.pawn != p.ID {
		a.init()
		a.pawn = p.ID
	}
	for len(a.results) > 0 {
		result := <-a.results
		delete(a.busy, result.id)
		if result.err != nil {
			a.httpErrors++
			if strings.Contains(result.err.Error(), "returned 429") {
				a.limited++
			}
		}
		a.consume(result.id, result.data, result.packed, b.stats)
		a.retry[result.id] = now.Add(300 * time.Millisecond)
	}
	a.current = p.View
	if len(carry) > 0 {
		v := p.View
		n := int(math.Sqrt(float64(len(v.Cells))))
		for _, pic := range v.Pictures {
			if !pic.terrain() {
				continue
			}
			for _, mask := range carry {
				if mask[0] != pic.ID {
					continue
				}
				for i := 0; i < 289; i++ {
					if mask[2+i/30]&(1<<(i%30)) == 0 {
						continue
					}
					pos := point{pic.X + i%17, pic.Z + 16 - i/17}
					x, y := pos.x-v.X+n/2, v.Z-pos.z+n/2
					if x < 0 || x >= n || y < 0 || y >= n || v.Cells[y*n+x] == '?' || a.cells[pos] >= pic.ID {
						continue
					}
					if a.cells[pos] != mask[1] {
						a.repair[pic.ID] = true
						continue
					}
					a.cells[pos] = pic.ID
					a.instant++
				}
			}
		}
	}
	a.manifest = map[int]picture{}
	for id, pic := range a.busy {
		if pic.terrain() {
			a.manifest[id] = pic
		}
	}
	for _, pic := range p.View.Pictures {
		a.manifest[pic.ID] = pic
		a.promote(pic.ID)
	}
	for id := range a.first {
		if _, ok := a.manifest[id]; !ok {
			delete(a.first, id)
			delete(a.retry, id)
		}
	}
	n := int(math.Sqrt(float64(len(p.View.Cells))))
	if n*n != len(p.View.Cells) {
		return
	}
	for _, pic := range p.View.Pictures {
		id := pic.ID
		if a.first[id].IsZero() {
			a.first[id] = now
			if a.sprites[id] {
				a.rememberSprite(id)
				a.spriteHits++
			}
		}
		if _, busy := a.busy[id]; a.sprites[id] || busy || now.Before(a.retry[id]) || len(a.busy) >= 4 {
			continue
		}
		// Allow a bounded head start for pushes, including revised cells.
		fresh := now.Sub(a.first[id]) < 1100*time.Millisecond
		var cells, known []int
		if pic.terrain() {
			if a.bulk {
				continue
			}
			fetching := false
			for _, req := range a.busy {
				if req.terrain() && req.X == pic.X && req.Z == pic.Z {
					fetching = true
					break
				}
			}
			if fetching {
				continue
			}
			for i := 0; i < 289; i++ {
				pos := point{pic.X + i%17, pic.Z + 16 - i/17}
				x, y := pos.x-p.View.X+n/2, p.View.Z-pos.z+n/2
				if x < 0 || y < 0 || x >= n || y >= n || p.View.Cells[y*n+x] == '?' {
					continue
				}
				prior := a.cells[pos]
				if prior == id || prior == 0 && fresh {
					continue
				}
				cells = append(cells, i)
				known = append(known, prior)
			}
			section := point{pic.X, pic.Z}
			if len(cells) == 0 {
				delete(a.waits, section)
				continue
			}
			if a.v3 && known[0] != 0 {
				if a.waits[section].IsZero() {
					a.waits[section] = now
				}
				if now.Sub(a.waits[section]) < 550*time.Millisecond {
					continue
				}
			}
		} else if fresh {
			continue
		}
		a.busy[id] = pic
		results := a.results
		payload := map[string]any{"key": b.key, "raid": raid, "id": id, "cells": cells, "known": known}
		go func() {
			raw, packed, err := b.request(ctx, "/picture", payload)
			if err != nil {
				raw = nil
			}
			results <- part{id, raw, packed, err}
		}()
	}
}

func (a *cache) coverage(v *scan) map[string]int {
	n := int(math.Sqrt(float64(len(v.Cells))))
	advertised := map[point]bool{}
	for _, pic := range v.Pictures {
		if pic.terrain() {
			advertised[point{pic.X / 17, pic.Z / 17}] = true
		}
	}
	viewCells, viewBlank, stale := 0, 0, 0
	expected := map[point]int{}
	for _, pic := range v.Pictures {
		if pic.terrain() {
			expected[point{pic.X / 17, pic.Z / 17}] = pic.ID
		}
	}
	visible, blank, missing := 0, 0, 0
	for i, c := range v.Cells {
		if c == '?' {
			continue
		}
		visible++
		x, z := v.X+i%n-n/2, v.Z+n/2-i/n
		central := max(x-v.X, v.X-x, z-v.Z, v.Z-z) <= 9
		if central {
			viewCells++
		}
		prior := a.cells[point{x, z}]
		if want := expected[point{x / 17, z / 17}]; want > 0 && prior > 0 && prior != want {
			stale++
		}
		if prior == 0 {
			if central {
				viewBlank++
			}
			blank++
			if !advertised[point{x / 17, z / 17}] {
				missing++
			}
		}
	}
	defer func() {
		a.instant = 0
		a.spriteHits = 0
		a.httpErrors = 0
		a.limited = 0
		a.baseMiss = 0
		a.cacheDecoded = 0
		a.cacheMiss = 0
	}()
	return map[string]int{"spriteHits": a.spriteHits, "viewCells": viewCells, "viewBlank": viewBlank, "instant": a.instant, "staleCells": stale, "cacheDecoded": a.cacheDecoded, "cacheMiss": a.cacheMiss, "httpErrors": a.httpErrors, "limited": a.limited, "baseMiss": a.baseMiss, "visible": visible, "blank": blank, "unpublished": missing}
}
func (a *cache) promote(id int) {
	v := a.current
	if v == nil || a.sections[id] == nil {
		return
	}
	n := int(math.Sqrt(float64(len(v.Cells))))
	for _, pic := range v.Pictures {
		if pic.ID != id || !pic.terrain() {
			continue
		}
		for i := 0; i < 289; i++ {
			pos := point{pic.X + i%17, pic.Z + 16 - i/17}
			x, y := pos.x-v.X+n/2, v.Z-pos.z+n/2
			if x < 0 || x >= n || y < 0 || y >= n || v.Cells[y*n+x] == '?' || a.cells[pos] >= id {
				continue
			}
			a.cells[pos] = id
			a.instant++
			a.cacheDecoded++
		}
	}
}
func (a *cache) receipt(msg map[string]any, p *pawn, c map[string]int) {
	msg["cachePawn"] = p.ID
	msg["installed"] = a.order
	msg["sharp"] = c["visible"] > 0 && c["blank"]*50 <= c["visible"] && c["viewBlank"] == 0
	if a.bulk {
		return
	}
	var bad []int
	var good [][11]int
	index := map[int]int{}
	for id := range a.repair {
		if len(bad) < 64 {
			bad = append(bad, id)
			delete(a.repair, id)
		}
	}
	for _, pic := range p.View.Pictures {
		if !pic.terrain() || len(good) >= 96 {
			continue
		}
		for i := 0; i < 289; i++ {
			id := a.cells[point{pic.X + i%17, pic.Z + 16 - i/17}]
			if id == 0 {
				continue
			}
			j, ok := index[id]
			if !ok {
				if len(good) >= 96 {
					continue
				}
				j = len(good)
				index[id] = j
				good = append(good, [11]int{id})
			}
			good[j][1+i/30] |= 1 << (i % 30)
		}
	}
	msg["confirmed"] = good
	msg["repair"] = bad
}

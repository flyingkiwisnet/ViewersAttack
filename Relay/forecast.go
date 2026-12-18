package main

import (
	"encoding/binary"
	"sync"
	"time"
)

// Compress each immutable terrain revision once, even for simultaneous viewers.
type forecastSection struct {
	fromHost  bool // first variant is fully installed before publication
	v4        [5]sectionDifference
	once      sync.Once
	data      []byte
	deltaOnce sync.Once
	parent    int
	delta     []byte
}

func forecastRecords(pixels []byte) []byte {
	records := make([]byte, 289*2306)
	for i := 0; i < 289; i++ {
		rec := records[i*2306:]
		binary.LittleEndian.PutUint16(rec, uint16(i))
		offset := (i/17*24*408 + i%17*24) * 4
		for j := 0; j < 24; j++ {
			copy(rec[2+j*96:2+(j+1)*96], pixels[offset:offset+96])
			offset += 408 * 4
		}
	}
	return planarCells(records)
}
func (s *forecastSection) packet(id int, pixels []byte) []byte {
	s.once.Do(func() {
		compressors <- struct{}{}
		defer func() { <-compressors }()
		s.data = append(cacheHeader(3, id), fragment(forecastRecords(pixels))...)
		s.data = append(s.data, 3, 0)
	})
	return s.data
}

// An exact, previously installed revision of this same location is required.
func (s *forecastSection) difference(id, base int, pixels, old []byte) []byte {
	s.deltaOnce.Do(func() {
		compressors <- struct{}{}
		defer func() { <-compressors }()
		// XOR the two planar records. Client retains the same lossless representation.
		a, b := forecastRecords(pixels), forecastRecords(old)
		for i := range a {
			a[i] ^= b[i]
		}
		packed := append(binary.LittleEndian.AppendUint32(cacheHeader(5, id), uint32(base)), fragment(a)...)
		if len(packed)+2 < len(s.data) {
			s.parent = base
			s.delta = append(packed, 3, 0)
		}
	})
	if s.parent == base {
		return s.delta
	}
	return nil
}

type forwardCache struct {
	positions map[int][2]int
	installed map[int]bool
	retry     map[int]bool

	slots map[int]*forecastSection
	order []int
	next  time.Time
}

// Match the clients' FIFO. An invalidated revision loses its data reference
// immediately but still occupies its place until all three FIFOs rotate.
func (f *forwardCache) remember(id int, s *forecastSection) {
	if f.slots == nil {
		f.slots = make(map[int]*forecastSection)
	}
	if len(f.order) >= 48 {
		delete(f.positions, f.order[0])
		delete(f.installed, f.order[0])
		delete(f.retry, f.order[0])
		delete(f.slots, f.order[0])
		f.order = f.order[1:]
	}
	f.order = append(f.order, id)
	f.slots[id] = s
}

func cacheHeader(kind byte, id int) []byte {
	return binary.LittleEndian.AppendUint32([]byte{kind}, uint32(id))
}

func (b *picturePack) forecast(r *room, key string, user account) []byte {
	if !b.local || time.Now().Before(b.ahead.next) {
		return nil
	}
	b.ahead.next = time.Now().Add(150 * time.Millisecond)
	r.Lock()
	p := r.players[key]
	combat := r.game.Phase == "assault"
	if !r.live() || (!combat && r.game.Phase != "staging") || r.game.Raid != b.raid || r.stalled() || p == nil || p.away || p.subject != user.ID || p.graphicsPawn() != b.pawn || b.pawn == 0 {
		r.Unlock()
		return nil
	}
	a := r.byID[b.pawn]
	if a == nil || a.sight == nil {
		r.Unlock()
		return nil
	}
	for id, slot := range b.ahead.slots {
		if slot != r.forecasts[id] {
			b.ahead.slots[id] = nil
		}
	}
	// Prefer nearby sections along the mod's ranked corridors. Keep the
	// working set below the FIFO size so an unchanged route cannot thrash.
	var pos [2]int
	best, score := -1, 1<<30
	for rank, pic := range r.game.Ahead {
		if rank >= 40 {
			break
		}
		if _, sent := b.ahead.slots[pic.ID]; sent || pic.Pawn != nil || pic.Icon || pic.ProjectileSpan > 0 || pic.size() != 408 || len(r.pictures[pic.ID]) != 408*408*4 {
			continue
		}
		dx, dz := pic.X+8-a.sight.X, pic.Z+8-a.sight.Z
		dist := max(dx, -dx, dz, -dz)
		if combat && dist > 85 {
			continue
		}
		known := b.terrain[[2]int{pic.X, pic.Z}]
		if known != nil {
			missing := 0
			for i, v := range known {
				if v == 0 && !a.sight.visible(pic.X+i%17, pic.Z+16-i/17) {
					missing++
				}
			}
			if missing < 48 {
				continue
			}
		}
		if cost := dist + rank*2; cost < score {
			best, score = pic.ID, cost
			pos = [2]int{pic.X, pic.Z}
		}
	}
	if best < 0 {
		r.Unlock()
		return nil
	}
	if r.forecasts == nil {
		r.forecasts = make(map[int]*forecastSection)
	}
	section := r.forecasts[best]
	if section == nil {
		if len(r.forecasts) >= 96 {
			r.Unlock()
			return nil
		}
		section = new(forecastSection)
		r.forecasts[best] = section
	}
	pixels := r.pictures[best]
	var old []byte
	base := 0
	if b.smart && !b.ahead.retry[best] {
		for j := len(b.ahead.order) - 1; j >= 0; j-- {
			id := b.ahead.order[j]
			if !b.ahead.installed[id] || b.ahead.positions[id] != pos {
				continue
			}
			old = r.pictures[id]
			if old == nil {
				for _, prev := range r.retired {
					if prev.id == id {
						old = prev.pixels
						break
					}
				}
			}
			if len(old) == len(pixels) {
				base = id
				break
			}
		}
	}
	r.Unlock()
	body := section.packet(best, pixels)
	full := len(body)
	if base > 0 {
		if patch := section.difference(best, base, pixels, old); patch != nil {
			body = patch
		}
	}
	r.Lock()
	defer r.Unlock()
	p = r.players[key]
	if r.forecasts[best] != section || r.game.Raid != b.raid || p == nil || p.away || p.subject != user.ID || p.graphicsPawn() != b.pawn {
		return nil
	}
	if b.ahead.positions == nil {
		b.ahead.positions = map[int][2]int{}
	}
	b.ahead.positions[best] = pos
	b.ahead.remember(best, section)
	if len(body) < full {
		r.interval.SectionDeltas++
		r.interval.SectionSaved += full - len(body)
	}
	rate := 400000
	if combat {
		rate = 150000
	}
	b.ahead.next = time.Now().Add(max(100*time.Millisecond, time.Duration(len(body))*time.Second/time.Duration(rate)))
	r.interval.ForecastCells += 289
	r.interval.ForecastBytes += len(body)
	return body
}

// Only the ordinary sight-filtered media response can promote cells to the map.
func visibleIndices(id int, data []byte) []byte {
	out := cacheHeader(4, id)
	for len(data) >= 2306 {
		out = append(out, data[:2]...)
		data = data[2306:]
	}
	return out
}

package main

import (
	"bytes"
	"compress/zlib"
	"io"
	"math"
	"slices"
	"sync/atomic"
)

type deltaInfo struct {
	ancestors [32]int
	changed   [289]uint32
}

func (d *deltaInfo) unchanged(cell, known int) bool {
	if known <= 0 {
		return false
	}
	for generation, id := range d.ancestors {
		if d.changed[cell]&(1<<generation) != 0 {
			return false
		}
		if id == known {
			return true
		}
	}
	return false
}

type media struct {
	charged          int
	journal          editJournal
	forecasts        map[int]*forecastSection
	retired          [24]oldSection
	cursor           int
	packed           *graphicsCache
	warm             map[int]bool
	patches          map[int]*deltaInfo
	lifetime         cacheCounts
	pictures, sounds map[int][]byte
	sizes            map[int]int
	heard            map[int]bool
}

// Rooms share one hosted process. Charge retained decoded images, retired
// delta bases and audio across rooms. Temporary buffers and encoded caches
// need separate headroom. Only the owning room lock protects its charge.
type retainedBudget struct {
	limit int64
	used  atomic.Int64
}

func (r *room) reserveMedia(n int) bool {
	if r.budget == nil || r.budget.limit == 0 {
		return true
	}
	for {
		used := r.budget.used.Load()
		if used+int64(n) > r.budget.limit {
			// A retired base is optional. Prefer new data to old revisions.
			index := r.cursor
			for i := 0; i < len(r.retired) && r.retired[index].pixels == nil; i++ {
				index = (index + 1) % len(r.retired)
			}
			if r.retired[index].pixels == nil {
				return false
			}
			r.freeMedia(len(r.retired[index].pixels))
			r.retired[index] = oldSection{}
			continue
		}
		if r.budget.used.CompareAndSwap(used, used+int64(n)) {
			r.charged += n
			return true
		}
	}
}

func (r *room) freeMedia(n int) {
	if r.budget != nil && r.budget.limit > 0 {
		r.budget.used.Add(-int64(n))
		r.charged -= n
	}
}

func (s *scan) withinLimits() bool {
	// Enforce the same bounds for JSON, deltas and compact snapshots before
	// forwarding any dimensions to a viewer's canvas.
	n := int(math.Sqrt(float64(len(s.Cells))))
	if n > 81 || n*n != len(s.Cells) || (n != 0 && n%2 == 0) ||
		len(s.Sounds) > 24 || len(s.Pictures) > 2048 || len(s.Abilities) > 256 ||
		len(s.Contacts) > 4096 || len(s.Shots) > 4096 {
		return false
	}
	for _, p := range s.Pictures {
		if p.Width != 0 && p.Width != p.size() {
			return false
		}
	}
	return true
}

func (s *scan) visible(x, z int) bool {
	n := int(math.Sqrt(float64(len(s.Cells))))
	i, j := x-s.X+n/2, s.Z-z+n/2
	return n*n == len(s.Cells) && i >= 0 && i < n && j >= 0 && j < n && s.Cells[j*n+i] != '?'
}
func (s *scan) audible(id int) bool {
	if s == nil {
		return false
	}
	for _, c := range s.Sounds {
		if c.Clip != id {
			continue
		}
		if p := c.MuffledPan; p != nil {
			if *p >= -1 && *p <= 1 && c.X == s.X && c.Z == s.Z {
				return true
			}
		} else if s.visible(c.X, c.Z) {
			return true
		}
	}
	return false
}
func (p picture) size() int {
	if p.Icon || p.ProjectileSpan > 0 {
		return 64
	}
	if p.Pawn != nil {
		return 128
	}
	return 408
}
func retain(m map[int][]byte, ids []int) map[int]bool {
	keep := make(map[int]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	for id := range m {
		if !keep[id] {
			delete(m, id)
		}
	}
	return keep
}

// Pixels and patch metadata are immutable once published. A parallel upload
// can inflate and apply its delta without preventing commands or polling.
type preparedPixels struct {
	edge        *editEdge
	forward     *forecastSection
	width       int
	base, data  []byte
	prev, patch *deltaInfo
}

func (p *preparedPixels) decode(u upload) {
	z, err := zlib.NewReader(bytes.NewReader(u.Compressed))
	if err != nil {
		return
	}
	n := p.width * p.width * 4
	data := make([]byte, n+1)
	count, err := io.ReadFull(z, data)
	z.Close()
	if err != io.ErrUnexpectedEOF || count != n {
		return
	}
	p.data = data[:n:n]
	if u.Parent == 0 {
		return
	}
	patch := &deltaInfo{}
	patch.ancestors[0] = u.Parent
	if p.prev != nil {
		copy(patch.ancestors[1:], p.prev.ancestors[:])
		for i, mask := range p.prev.changed {
			patch.changed[i] = mask << 1
		}
	}
	if p.forward != nil {
		p.edge = collectChanges(u.ID, u.Parent, p.data, patch)
		d := &p.forward.v4[0]
		d.parent.Store(int64(u.Parent))
		d.encode(p.data, nil, patch)
	}
	for i, v := range p.data {
		if p.forward == nil && v != 0 {
			pixel := i / 4
			patch.changed[(pixel/408/24)*17+pixel%408/24] |= 1
		}
		p.data[i] ^= p.base[i]
	}
	p.patch = patch
}

func (r *room) mediaStatus(f frame) int {
	if !r.live() || f.Game != r.game.Game || f.Raid == "" || f.Raid != r.game.Raid || len(f.Uploads) > 8 || len(f.SoundUploads) > 4 {
		return 409
	}
	if f.Sequence > r.game.Sequence {
		return 425
	}
	return 200
}

// The manifest can advance during decoding. Validate it again and check
// the exact parent buffer and width before committing any prepared pixels.
func (r *room) preparePixels(f *frame) {
	r.Lock()
	if r.mediaStatus(*f) != 200 {
		r.Unlock()
		return
	}
	f.Uploads = append([]upload(nil), f.Uploads...)
	for i := range f.Uploads {
		u := &f.Uploads[i]
		if r.pictures[u.ID] != nil || len(u.Compressed) == 0 || !slices.Contains(r.game.Retain, u.ID) {
			continue
		}
		w := r.sizes[u.ID]
		if w == 0 {
			w = u.Width
		}
		if w != 408 && w != 128 && w != 64 {
			continue
		}
		p := &preparedPixels{width: w}
		if u.Parent != 0 {
			p.base, p.prev = r.pictures[u.Parent], r.patches[u.Parent]
			// A parent earlier in this batch may only exist at commit.
			if w != 408 || len(p.base) != 408*408*4 {
				continue
			}
		}
		if u.Parent > 0 && r.game.TerrainV4 {
			p.forward = &forecastSection{fromHost: true}
		}
		u.decoded = p
	}
	r.Unlock()
	for _, u := range f.Uploads {
		if u.decoded != nil {
			u.decoded.decode(u)
		}
	}
}

func (r *room) updateMedia(f frame) bool {
	m := &r.media
	ok := true
	if m.pictures == nil {
		m.pictures = map[int][]byte{}
		m.sounds = map[int][]byte{}
		m.sizes = map[int]int{}
		m.heard = map[int]bool{}
		m.warm = map[int]bool{}
		m.patches = map[int]*deltaInfo{}
	}
	keep := make(map[int]bool, len(f.Retain))
	for _, id := range f.Retain {
		keep[id] = true
	}
	for id, pixels := range m.pictures {
		if keep[id] {
			continue
		}
		if len(pixels) == 408*408*4 {
			r.freeMedia(len(m.retired[m.cursor].pixels))
			m.retired[m.cursor] = oldSection{id, pixels}
			m.cursor = (m.cursor + 1) % len(m.retired)
		} else {
			r.freeMedia(len(pixels))
		}
		delete(m.pictures, id)
		delete(m.forecasts, id)
	}
	for id := range m.warm {
		if !keep[id] {
			delete(m.warm, id)
		}
	}
	for id := range m.patches {
		if !keep[id] {
			delete(m.patches, id)
		}
	}
	if len(f.KeepSounds) > 64 {
		f.KeepSounds = nil
	}
	for id, clip := range m.sounds {
		if !slices.Contains(f.KeepSounds, id) {
			r.freeMedia(len(clip))
		}
	}
	audio := retain(m.sounds, f.KeepSounds)
	// A delayed upload may arrive after a facing change or the end of a cue.
	// Only keep manifest metadata for revisions still retained by this game.
	for id := range m.sizes {
		if !keep[id] {
			delete(m.sizes, id)
		}
	}
	for id := range m.heard {
		if !audio[id] {
			delete(m.heard, id)
		}
	}
	for _, p := range f.Pawns {
		if p.sight == nil {
			continue
		}
		for _, pic := range p.sight.Pictures {
			if keep[pic.ID] {
				m.sizes[pic.ID] = pic.size()
			}
		}
		for _, cue := range p.sight.Sounds {
			if audio[cue.Clip] && !m.heard[cue.Clip] && p.sight.audible(cue.Clip) {
				m.heard[cue.Clip] = true
			}
		}
	}
	for _, a := range f.SoundUploads {
		if !audio[a.ID] || len(a.Audio) <= 4 || len(a.Audio) > 192004 || m.sounds[a.ID] != nil {
			continue
		}
		if m.heard[a.ID] && r.reserveMedia(len(a.Audio)) {
			m.sounds[a.ID] = a.Audio
		}
	}
	if len(f.Uploads) == 0 {
		return true
	}
	sizes := m.sizes
	// Account for decoded pixels, independently of compression ratio.
	used := 0
	for _, data := range m.pictures {
		used += len(data)
	}
	for _, u := range f.Uploads {
		w := sizes[u.ID]
		if w == 0 && keep[u.ID] && (u.Width == 408 || u.Width == 128 || u.Width == 64) {
			w = u.Width
			sizes[u.ID] = w
		}
		if u.Parent != 0 && keep[u.ID] && m.pictures[u.ID] == nil && (w != 408 || len(m.pictures[u.Parent]) != 408*408*4) {
			r.bump(func(c *cacheCounts) { c.Fallbacks++ })
			ok = false
			continue
		}
		if used+w*w*4 > 128<<20 || m.pictures[u.ID] != nil || w == 0 || !keep[u.ID] || len(u.Compressed) == 0 {
			continue
		}
		p := u.decoded
		if p == nil {
			// Inline legacy upload or a delta against an earlier upload in this batch.
			p = &preparedPixels{width: w, base: m.pictures[u.Parent], prev: m.patches[u.Parent]}
			p.decode(u)
		}
		if p.width != w || (u.Parent != 0 && (len(p.base) != 408*408*4 || &p.base[0] != &m.pictures[u.Parent][0] || p.prev != m.patches[u.Parent])) {
			if u.Parent != 0 {
				r.bump(func(c *cacheCounts) { c.Fallbacks++ })
				ok = false
			}
			continue
		}
		if p.data != nil {
			if !r.reserveMedia(len(p.data)) {
				continue
			}
			if u.Parent != 0 {
				m.patches[u.ID] = p.patch
				m.journal.add(p.edge)
				if p.forward != nil && len(m.forecasts) < 128 {
					if m.forecasts == nil {
						m.forecasts = map[int]*forecastSection{}
					}
					m.forecasts[u.ID] = p.forward
				}
				r.bump(func(c *cacheCounts) {
					c.Deltas++
					c.DeltaBytes += len(u.Compressed)
					if u.FullBytes > len(u.Compressed) && u.FullBytes <= 1<<20 {
						c.Saved += u.FullBytes - len(u.Compressed)
					}
				})
			}
			if u.Preload {
				m.warm[u.ID] = true
				if w == 408 {
					r.interval.WarmSections++
					r.interval.WarmBytes += len(u.Compressed)
				} else {
					r.interval.WarmSprites++
				}
				r.bump(func(c *cacheCounts) { c.Preloads++; c.PreloadBytes += len(u.Compressed) })
			}
			m.pictures[u.ID] = p.data
			used += len(p.data)
		} else if u.Parent != 0 {
			ok = false
		}
	}
	return ok
}
func (r *room) readMedia(q input, user account, sound bool) ([]byte, int) {
	data, status := r.authorizedMedia(q, user, sound)
	if !sound {
		if status == 200 && len(data) > 0 {
			r.bump(func(c *cacheCounts) { c.Hits++ })
			if r.warm[q.ID] {
				delete(r.warm, q.ID)
				if len(r.pictures[q.ID]) == 408*408*4 {
					r.interval.UsedSections++
				} else {
					r.interval.UsedSprites++
				}
				r.bump(func(c *cacheCounts) { c.Used++ })
			}
		} else if status == 404 {
			r.bump(func(c *cacheCounts) { c.Misses++ })
		}
	}
	return data, status
}
func (r *room) authorizedMedia(q input, user account, sound bool) ([]byte, int) {
	v := r.players[q.Key]
	if !r.live() || r.stalled() || q.Raid != r.game.Raid || v == nil || v.subject != user.ID || v.away || v.graphicsPawn() == 0 || (v.pawn == 0 && (!r.game.PodsIncoming || sound)) {
		return nil, 404
	}
	a := r.byID[v.graphicsPawn()]
	if a == nil || a.sight == nil {
		return nil, 404
	}
	s := a.sight
	if sound {
		if b := r.sounds[q.ID]; b != nil && v.sound && !r.game.Paused && s.audible(q.ID) {
			return b, 200
		}
		return nil, 404
	}
	b := r.pictures[q.ID]
	for _, pic := range s.Pictures {
		if pic.ID != q.ID || len(b) != pic.size()*pic.size()*4 {
			continue
		}
		if pic.Icon {
			for _, a := range s.Abilities {
				if a.Icon == pic.ID {
					return b, 200
				}
			}
			return nil, 404
		}
		if pic.ProjectileSpan > 0 {
			for _, shot := range s.Shots {
				if shot.Sprite == pic.ID && len(shot.Trail) > 0 {
					return b, 200
				}
			}
			return nil, 404
		}
		if pic.Pawn != nil {
			if *pic.Pawn == a.ID {
				return b, 200
			}
			for _, p := range s.Contacts {
				if p.ID == *pic.Pawn {
					return b, 200
				}
			}
			return nil, 404
		}
		// Each cell is a little-endian index and 24 north-first RGBA rows.
		if q.Cells == nil || len(q.Cells) > 289 {
			return nil, 400
		}
		history := v.terrain.section(pic.X, pic.Z)
		var used [289]bool
		out := make([]byte, 0, len(q.Cells)*2306)
		for index, i := range q.Cells {
			if i < 0 || i >= 289 || used[i] {
				continue
			}
			used[i] = true
			x, y := i%17, i/17
			if !s.visible(pic.X+x, pic.Z+16-y) {
				continue
			}
			// Only attest unchanged cells that are still in sight. The high bit
			// indicates a two-byte record, supported only by opt-in clients.
			known := 0
			if index < len(q.Known) {
				known = q.Known[index]
			}
			if patch := r.patches[q.ID]; patch != nil && patch.unchanged(i, known) {
				if history[i].id == known {
					history[i].id = q.ID
				}
				out = append(out, byte(i), byte(i>>8)|128)
				r.bump(func(c *cacheCounts) { c.ReusedCells++ })
				continue
			}
			start := len(out)
			out = append(out, byte(i), byte(i>>8))
			for row := 0; row < 24; row++ {
				offset := ((y*24+row)*408 + x*24) * 4
				out = append(out, b[offset:offset+96]...)
			}
			// Compare only authorized cells previously delivered to this viewer.
			if history[i].remember(q.ID, known, out[start+2:]) {
				out = append(out[:start], byte(i), byte(i>>8)|128)
				r.interval.HashReuse++
				r.bump(func(c *cacheCounts) { c.ReusedCells++ })
			}
		}
		return out, 200
	}
	return nil, 404
}

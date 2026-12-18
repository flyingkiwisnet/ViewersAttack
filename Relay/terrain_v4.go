package main

import (
	"encoding/binary"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// One writer and one installation history per authenticated graphics seat.
// Only the binding and ready flag are shared with the room under its lock.
type terrainLink struct {
	key, raid string
	pawn      int
	ready     bool
}
type bulkStats struct {
	chainPatches, chainBytes, baseLost, dense, overflow, retries, fallback, spriteHits, stateCopies, stateSaved, stateSeeds             int
	sessions, full, fullBytes, patch, patchBytes, ahead, aheadBytes, applied, repairs, coalesced, ackMax, expired, rebases, rebaseBytes int
}
type spot [2]int
type terrainSlot struct {
	pos                        spot
	valid                      bool
	installed, pending, latest int
	touched                    uint64
	dirtySince                 time.Time
}
type pendingGraphic struct {
	seq            uint32
	revision, slot int
	sent           time.Time
}
type installReceipt struct {
	Seq uint32
	OK  bool
}
type terrainPipe struct {
	lastProgress time.Time
	receiptDelay time.Duration
	terrainLink
	pack                              picturePack
	slots                             [48]terrainSlot
	generation                        uint64
	ack                               atomic.Uint32
	pending                           [32]pendingGraphic
	next, terrainAfter, forecastAfter time.Time
	failures                          int
}
type sectionDifference struct {
	parent atomic.Int64
	once   sync.Once
	data   []byte
}

// The host sends raster-order XOR. Repack validated differences once in
// cell order, skipping unchanged cells. With a lagging viewer, reconstruct
// the difference against its actual acknowledged pixels instead.
func (d *sectionDifference) encode(pixels, old []byte, changes *deltaInfo, chain ...*editEdge) {
	d.once.Do(func() {
		compressors <- struct{}{}
		defer func() { <-compressors }()
		buf := make([]byte, 289*2306)
		if len(chain) > 0 {
			combineChanges(buf, chain)
		} else {
			for i := 0; i < 289; i++ {
				if changes != nil && changes.changed[i]&1 == 0 {
					continue
				}
				for y := 0; y < 24; y++ {
					src := ((i/17*24+y)*408 + i%17*24) * 4
					dst := i*2306 + 2 + y*96
					if old == nil {
						copy(buf[dst:dst+96], pixels[src:src+96])
						continue
					}
					for j, b := range pixels[src : src+96] {
						buf[dst+j] = b ^ old[src+j]
					}
				}
			}
		}
		data := append(fragment(buf), 3, 0)
		// Bound retained memory independently of the choice of wire format.
		if len(data) < 192<<10 {
			d.data = data
		}
	})
}

// Both encodings share a header. Compare actual compressed lengths, including
// on the first request for a revision. Never nest the two compressor leases.
func (s *forecastSection) version(id, base int, pixels, old []byte) (int, []byte) {
	p, body, _ := s.bestVersion(id, base, pixels, old, nil)
	return p, body
}

type patchMode int

const (
	initial patchMode = iota
	directPatch
	historyPatch
	extraPatch
	missingBase
	denseChange
)

// Share common pairs. A sixth distinct parent is still eligible for a
// one-off patch. Never force a full replacement just because the cache filled.
func (s *forecastSection) bestVersion(id, base int, pixels, old []byte, chain []*editEdge) (int, []byte, patchMode) {
	full := s.packet(id, pixels)[5:]
	if base <= 0 {
		return 0, full, initial
	}
	mode := directPatch
	var chosen *sectionDifference
	if s.fromHost && s.v4[0].parent.Load() == int64(base) {
		chosen = &s.v4[0]
	} else {
		if len(old) != 408*408*4 {
			if len(chain) == 0 || chain[0].id != id || chain[len(chain)-1].parent != base {
				return 0, full, missingBase
			}
			mode = historyPatch
		}
		for i := range s.v4 {
			d := &s.v4[i]
			d.parent.CompareAndSwap(0, int64(base))
			if d.parent.Load() == int64(base) {
				chosen = d
				break
			}
		}
		if chosen == nil {
			chosen = new(sectionDifference)
			if mode == directPatch {
				mode = extraPatch
			}
		}
		chosen.encode(pixels, old, nil, chain...)
	}
	if chosen.data != nil && len(chosen.data) < len(full) {
		return base, chosen.data, mode
	}
	return 0, full, denseChange
}

func (b *terrainPipe) seat(r *room, user account) *pawn {
	p := r.players[b.key]
	if p == nil || p.bulk != &b.terrainLink || !p.wantTerrain || p.subject != user.ID || p.away || p.graphicsPawn() != b.pawn ||
		!r.live() || r.game.Raid != b.raid || !r.game.TerrainV4 || r.blocked[p.identity()] != "" {
		return nil
	}
	return r.byID[b.pawn]
}

func (b *terrainPipe) accept(a installReceipt, stats *bulkStats) bool {
	f := b.pending[a.Seq%32]
	if a.Seq != b.ack.Load()+1 || f.seq != a.Seq || f.sent.IsZero() {
		return false
	}
	b.ack.Store(a.Seq)
	b.lastProgress = time.Now()
	lag := b.lastProgress.Sub(f.sent)
	b.receiptDelay = (3*b.receiptDelay + lag) / 4
	if f.slot < 0 {
		return a.OK
	}
	slot := &b.slots[f.slot]
	if f.revision != slot.pending {
		return false
	}
	slot.pending = 0
	stats.ackMax = max(stats.ackMax, int(time.Since(f.sent).Milliseconds()))
	if !a.OK {
		slot.installed = 0
		stats.repairs++
		b.failures++
		return b.failures <= 3
	}
	slot.installed = f.revision
	slot.dirtySince = time.Time{}
	stats.applied++
	return true
}

type area struct {
	pos      spot
	id, rank int
	ahead    bool
}

// Full map images are cache-only. Positions and sight come exclusively from
// the main manifest. Never include live contacts, predicted targets or orders.
func terrainPlan(r *room, s *scan) []area {
	var out []area
	distance := func(x, z int) int { return max(x+8-s.X, s.X-x-8, z+8-s.Z, s.Z-z-8) }
	for _, pic := range s.Pictures {
		if pic.size() != 408 || pic.ID <= 0 || distance(pic.X, pic.Z) > 48 || len(r.pictures[pic.ID]) != 408*408*4 {
			continue
		}
		out = append(out, area{spot{pic.X, pic.Z}, pic.ID, distance(pic.X, pic.Z), false})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank < out[j].rank })
	start := len(out)
	// Include every visible section. Spend the balance of a 16-section
	// starter on nearby approach terrain, always aiming for three ahead.
	limit := max(16, start+3)
	if r.game.Phase == "assault" {
		limit = start + 5
	}
	for rank, pic := range r.game.Ahead {
		if rank >= 40 {
			break
		}
		if pic.ID <= 0 || pic.size() != 408 || distance(pic.X, pic.Z) > 85 || len(r.pictures[pic.ID]) != 408*408*4 {
			continue
		}
		pos := spot{pic.X, pic.Z}
		seen := false
		for _, item := range out {
			if item.pos == pos {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, area{pos, pic.ID, distance(pic.X, pic.Z) + rank*2, true})
		}
	}
	sort.SliceStable(out[start:], func(i, j int) bool { return out[start+i].rank < out[start+j].rank })
	return out[:min(len(out), limit)]
}

// Pending slots cannot be evicted or used as delta bases. Collapse newer
// edits to the current manifest while the client installs an earlier update.
func (b *terrainPipe) choose(plan []area, allowAhead bool, stats *bulkStats) (area, int) {
	b.generation++
	b.ready = len(plan) > 0
	pick := -1
	best := 10000
	var chosen area
	for _, item := range plan {
		slot := -1
		for i := range b.slots {
			if b.slots[i].valid && b.slots[i].pos == item.pos {
				slot = i
				break
			}
		}
		rank := item.rank
		if slot >= 0 {
			s := &b.slots[slot]
			s.touched = b.generation
			if s.installed == item.id {
				s.dirtySince = time.Time{}
				continue
			}
			if s.pending != 0 {
				if s.latest != item.id {
					stats.coalesced++
					s.latest = item.id
				}
				b.ready = false
				continue
			}
			if s.installed != 0 {
				if s.dirtySince.IsZero() {
					s.dirtySince = time.Now()
				}
				// Promote an older revision rather than starving it behind movement.
				rank += 32 - min(160, int(time.Since(s.dirtySince)/(25*time.Millisecond)))
			}
		}
		b.ready = false
		if item.ahead {
			if !allowAhead {
				continue
			}
			rank += 200
		}
		if rank < best {
			best = rank
			pick = slot
			chosen = item
		}
	}
	if chosen.id == 0 {
		return area{}, -1
	}
	if pick < 0 {
		for i := range b.slots {
			s := &b.slots[i]
			if s.pending == 0 && s.touched != b.generation && (pick < 0 || s.touched < b.slots[pick].touched) {
				pick = i
			}
		}
		if pick < 0 {
			return area{}, -1
		}
		b.slots[pick] = terrainSlot{pos: chosen.pos, valid: true, touched: b.generation}
	}
	return chosen, pick
}

// Cap startup bursts on shared links. Slow but advancing decoders retain
// their installed sections. A silent connection still gets a finite timeout.
func (b *terrainPipe) expiredAt(now time.Time) bool {
	if b.pack.sent == b.ack.Load() {
		return false
	}
	since := b.pending[(b.ack.Load()+1)%32].sent
	if b.lastProgress.After(since) {
		since = b.lastProgress
	}
	return now.Sub(since) > 9*time.Second
}
func (b *terrainPipe) step(ws *websocket.Conn, m *meter, r *room, user account) bool {
	now := time.Now()
	pending := b.pack.sent - b.ack.Load()
	if b.expiredAt(now) {
		r.Lock()
		r.interval.expired++
		r.Unlock()
		return false
	}
	if now.Before(b.next) || pending >= 12 {
		return true
	}
	bytes := 0
	for i := uint32(0); i < pending; i++ {
		bytes += b.pack.flight[(b.pack.sent-i)%32].size
	}
	r.Lock()
	a := b.seat(r, user)
	if a == nil {
		r.Unlock()
		return false
	}
	if r.stalled() || a.sight == nil {
		r.Unlock()
		return true
	}
	combat := r.game.Phase == "assault"
	limit := 512 << 10
	if combat {
		limit = 320 << 10
	}
	if b.ack.Load() == 0 || b.receiptDelay > 850*time.Millisecond {
		limit = 192 << 10
	}
	if bytes >= limit {
		r.Unlock()
		return true
	}
	sight := a.sight
	// Use the existing sprite permission checks and compression on this socket.
	var sprite int
	for _, pic := range sight.Pictures {
		if pic.size() == 408 || b.pack.sprites[pic.ID] {
			continue
		}
		if sprite == 0 {
			sprite = pic.ID
		}
		if pic.Pawn != nil && *pic.Pawn == b.pawn {
			sprite = pic.ID
			break
		}
	}
	var item area
	idx := -1
	if !now.Before(b.terrainAfter) {
		item, idx = b.choose(terrainPlan(r, sight), now.After(b.forecastAfter) && pending < 5, &r.interval.bulkStats)
	}
	if sprite != 0 && (idx < 0 || item.ahead || b.pack.sent%3 != 0) {
		r.Unlock()
		b.pack.queue = []packPart{{id: sprite}}
		seq := b.pack.sent
		if err := b.pack.send(ws, m, r, b.key, user, &b.ack, 12); err != nil {
			return false
		}
		if seq != b.pack.sent {
			b.pending[b.pack.sent%32] = pendingGraphic{b.pack.sent, sprite, -1, now}
		}
		return true
	}
	if idx < 0 {
		r.Unlock()
		b.next = now.Add(45 * time.Millisecond)
		return true
	}
	slot := &b.slots[idx]
	id, base := item.id, slot.installed
	pixels, old := r.pictures[id], r.pictures[base]
	if base > 0 && old == nil {
		for _, prior := range r.retired {
			if prior.id == base {
				old = prior.pixels
				break
			}
		}
	}
	if r.forecasts == nil {
		r.forecasts = map[int]*forecastSection{}
	}
	var chain []*editEdge
	if base > 0 && old == nil {
		chain = r.journal.path(id, base)
	}
	section := r.forecasts[id]
	if section == nil {
		section = new(forecastSection)
		if len(r.forecasts) < 128 {
			r.forecasts[id] = section
		}
	}
	r.Unlock()

	parent, body, mode := section.bestVersion(id, base, pixels, old, chain)
	r.Lock()
	a = b.seat(r, user)
	allowed := false
	if a != nil && a.sight != nil && !r.stalled() && r.pictures[id] != nil {
		for _, current := range terrainPlan(r, a.sight) {
			if current.pos == item.pos && current.id == id {
				allowed = true
				break
			}
		}
	}
	r.Unlock()
	if !allowed {
		return true
	}
	payload := append(cacheHeader(6, id), byte(idx))
	payload = binary.LittleEndian.AppendUint32(payload, uint32(parent))
	payload = append(payload, body...)
	if b.pack.write(ws, 0, payload, false, packPart{}) != nil {
		return false
	}
	slot.pending = id
	slot.latest = id
	b.pending[b.pack.sent%32] = pendingGraphic{b.pack.sent, id, idx, time.Now()}
	wire := int(m.bytes.Swap(0))
	rate := 540000
	if combat {
		rate = 280000
	}
	// Limit per-seat throughput, keeping sprite and state delivery responsive.
	b.terrainAfter = now.Add(time.Second * time.Duration(wire) / time.Duration(rate))
	if item.ahead && combat {
		b.forecastAfter = now.Add(time.Second * time.Duration(wire) / 110000)
	}
	r.Lock()
	r.record(r.now, "/picture", wire)
	v := &r.interval
	v.TerrainBytes += wire
	v.Pictures++
	v.PackFrames++
	v.PackBytes += wire
	v.RawPictures += int64(len(pixels))
	switch mode {
	case historyPatch:
		v.chainPatches++
		v.chainBytes += wire
	case missingBase:
		v.baseLost++
	case denseChange:
		v.dense++
	case extraPatch:
		v.overflow++
	}
	if parent != 0 {
		v.patch++
		v.patchBytes += wire
	} else {
		if base != 0 {
			v.rebases++
			v.rebaseBytes += wire
		}
		v.full++
		v.fullBytes += wire
	}
	if item.ahead {
		v.ahead++
		v.aheadBytes += wire
	}
	r.Unlock()
	return true
}

func (s *server) terrainStream(w http.ResponseWriter, c *http.Request, r *room, user account) {
	up := websocket.Upgrader{Subprotocols: []string{"va.terrain.v4"}, HandshakeTimeout: 3 * time.Second}
	wr := &upgradeWriter{ResponseWriter: w}
	ws, err := up.Upgrade(wr, c, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	if ws.Subprotocol() != "va.terrain.v4" {
		return
	}
	ws.SetReadLimit(1024)
	ws.SetReadDeadline(time.Now().Add(4 * time.Second))
	var hello struct {
		Key, Raid string
		Pawn      int
		Retry     bool
	}
	if ws.ReadJSON(&hello) != nil || hello.Pawn == 0 || hello.Raid == "" {
		return
	}
	wr.conn.bytes.Store(0)
	b := terrainPipe{terrainLink: terrainLink{key: hello.Key, raid: hello.Raid, pawn: hello.Pawn}}
	b.pack = picturePack{raid: b.raid, pawn: b.pawn, revisions: true, sprites: map[int]bool{}}
	r.Lock()
	p := r.players[b.key]
	if p == nil || !p.wantTerrain || p.subject != user.ID || p.graphicsPawn() != b.pawn || r.game.Raid != b.raid || !r.game.TerrainV4 {
		r.Unlock()
		return
	}
	p.bulk = &b.terrainLink
	r.interval.sessions++
	if hello.Retry {
		r.interval.retries++
	}
	r.Unlock()
	defer func() {
		r.Lock()
		if p.bulk == &b.terrainLink {
			p.bulk = nil
		}
		r.Unlock()
	}()
	ws.SetReadDeadline(time.Time{})
	receipts := make(chan installReceipt, 16)
	go func() {
		defer close(receipts)
		for {
			var msg installReceipt
			if ws.ReadJSON(&msg) != nil {
				return
			}
			select {
			case receipts <- msg:
			default:
				return
			}
		}
	}()
	pace := time.NewTicker(15 * time.Millisecond)
	defer pace.Stop()
	audit := time.NewTicker(3 * time.Second)
	defer audit.Stop()
	for {
		select {
		case <-r.done:
			return
		case msg, ok := <-receipts:
			if !ok {
				return
			}
			r.Lock()
			ok = b.accept(msg, &r.interval.bulkStats)
			r.Unlock()
			if !ok {
				return
			}
		case <-pace.C:
			if !b.step(ws, wr.conn, r, user) {
				return
			}
		case <-audit.C:
			if user.ID != "" {
				current, e := s.auth.current(c)
				if e != nil || current.ID != user.ID {
					return
				}
			}
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) != nil {
				return
			}
		}
	}
}

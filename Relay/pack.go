package main

import (
	"encoding/binary"
	"github.com/gorilla/websocket"
	"sort"
	"sync/atomic"
	"time"
)

// Per socket, per assignment. Track delivery only, never keep copies of pixels.
// V3 pushes visible revisions. Older clients fetch changes over HTTP.
type flight struct {
	size int
	part packPart
}
type picturePack struct {
	local, smart bool
	confirmed    map[int][11]int
	ahead        forwardCache
	flight       [32]flight
	raid         string
	pawn         int
	sprites      map[int]bool
	terrain      map[[2]int]*[289]int
	queue        []packPart
	sent         uint32
	revisions    bool
}
type packPart struct {
	unlock   bool
	id, rank int
	cells    []int
	marked   *[289]int
}

func (b *picturePack) plan(raid string, pawn int, s *scan) {
	if b.pawn != pawn || b.raid != raid {
		*b = picturePack{raid: raid, pawn: pawn, revisions: b.revisions, sent: b.sent, local: b.local, smart: b.smart, sprites: make(map[int]bool), terrain: make(map[[2]int]*[289]int)}
	}
	b.queue = nil
	if s == nil || pawn == 0 {
		return
	}
	for _, pic := range s.Pictures {
		if pic.Icon || pic.Pawn != nil || pic.ProjectileSpan > 0 {
			if b.sprites[pic.ID] || len(b.sprites) >= 2048 {
				continue
			}
			rank := 2
			if b.revisions {
				rank = 4
			}
			if pic.Pawn != nil && *pic.Pawn == pawn {
				rank = 0
			}
			b.queue = append(b.queue, packPart{id: pic.ID, rank: rank})
			continue
		}
		pos := [2]int{pic.X, pic.Z}
		marked := b.terrain[pos]
		if marked == nil {
			if len(b.terrain) >= 512 {
				continue
			}
			marked = new([289]int)
			b.terrain[pos] = marked
		}
		if b.smart && b.ahead.installed[pic.ID] {
			continue
		}
		var rings [5][]int
		slot := b.ahead.slots[pic.ID]
		for i, done := range marked {
			if done == pic.ID || done != 0 && !b.revisions {
				continue
			}
			x, z := pic.X+i%17, pic.Z+16-i/17
			if !s.visible(x, z) {
				continue
			}
			dist := max(x-s.X, s.X-x, z-s.Z, s.Z-z)
			band := min(2, dist/9)
			if done != 0 {
				band = 4
			} else if slot != nil && !b.smart {
				band = 3
			}
			rings[band] = append(rings[band], i)
		}
		for band, cells := range rings {
			for len(cells) > 0 {
				n := min(len(cells), 48)
				if b.revisions && band >= 3 {
					n = min(len(cells), 144)
				}
				b.queue = append(b.queue, packPart{id: pic.ID, unlock: band == 3, rank: []int{1, 2, 3, 1, 5}[band], cells: cells[:n], marked: marked})
				cells = cells[n:]
			}
		}
	}
	sort.SliceStable(b.queue, func(i, j int) bool { return b.queue[i].rank < b.queue[j].rank })
}

// Recheck the current lease, manifest and sight just before each bounded write.
// Never hold the room lock during compression or network I/O.
func (b *picturePack) send(ws *websocket.Conn, m *meter, r *room, key string, user account, ack *atomic.Uint32, window uint32) error {
	pending := b.sent - ack.Load()
	if pending >= window {
		return nil
	}
	bytes := 0
	for i := uint32(0); i < pending; i++ {
		bytes += b.flight[(b.sent-i)%32].size
	}
	// Leave space for at least one ACK group to avoid a byte-window deadlock.
	if b.revisions && pending >= 4 && bytes >= 384<<10 {
		return nil
	}
	if len(b.queue) == 0 {
		if pending >= 8 || bytes > 128<<10 {
			return nil
		}
		payload := b.forecast(r, key, user)
		if len(payload) == 0 {
			return nil
		}
		if err := b.write(ws, 0, payload, false, packPart{}); err != nil {
			return err
		}
		wire := int(m.bytes.Swap(0))
		r.Lock()
		r.record(r.now, "/picture", wire)
		r.interval.Pictures++
		r.interval.PackFrames++
		r.interval.PackBytes += wire
		r.interval.TerrainBytes += wire
		r.Unlock()
		return nil
	}
	part := b.queue[0]
	b.queue = b.queue[1:]
	r.Lock()
	p := r.players[key]
	if p == nil || p.graphicsPawn() != b.pawn || r.game.Raid != b.raid || r.stalled() {
		r.Unlock()
		b.queue = nil
		return nil
	}
	data, status := r.readMedia(input{Key: key, Raid: b.raid, ID: part.id, Cells: part.cells}, user, false)
	var bases map[int][]byte
	var indices []byte
	applied := part.marked
	if b.revisions && part.marked != nil && status == 200 && len(data) > 0 {
		if slot := b.ahead.slots[part.id]; part.unlock && slot != nil && r.forecasts[part.id] == slot {
			indices = visibleIndices(part.id, data)
		} else {
			bases = r.deltaBases(part)
			if b.smart {
				// Use only pixels the client actually installed, including parked cells.
				copyOf := *part.marked
				for _, i := range part.cells {
					id := copyOf[i]
					if b.confirmed[id][1+i/30]&(1<<(i%30)) == 0 {
						copyOf[i] = 0
					}
				}
				applied = &copyOf
			}
		}
	}
	r.Unlock()
	if status != 200 || len(data) == 0 {
		return nil
	}
	// Legacy clients lack per-cell confirmations, so exclude whole in-flight bases.
	for i := uint32(0); !b.smart && i < pending && len(bases) > 0; i++ {
		prior := b.flight[(b.sent-i)%32].part
		if prior.marked == part.marked {
			delete(bases, prior.id)
		}
	}
	payload := data
	v2 := ws.Subprotocol() == "va.pack.v2" || b.revisions
	var reuse, patch, reveals int
	id := part.id
	if len(indices) > 0 {
		payload = indices
		id = 0
		reveals = len(data) / 2306
	} else {
		if len(bases) > 0 {
			payload, reuse, patch = revisionRecords(data, applied, bases)
		}
		if v2 {
			payload = r.encodeGraphics(b.raid, payload, part.marked != nil && reuse+patch == 0)
		}
	}
	if err := b.write(ws, id, payload, !v2, part); err != nil {
		return err
	}
	if part.marked == nil {
		b.sprites[part.id] = true
	} else {
		for i := 0; i+2306 <= len(data); i += 2306 {
			part.marked[binary.LittleEndian.Uint16(data[i:])] = part.id
		}
	}
	wire := int(m.bytes.Swap(0))
	r.Lock()
	r.record(r.now, "/picture", wire)
	r.interval.Pictures++
	r.interval.RawPictures += int64(len(data))
	if part.marked == nil {
		r.interval.SpriteBytes += wire
	} else {
		r.interval.TerrainBytes += wire
		r.interval.PushReuse += reuse
		r.interval.PushXor += patch
		r.interval.PushFull += len(data)/2306 - reuse - patch - reveals
		r.interval.Revealed += reveals
	}
	r.interval.PackFrames++
	r.interval.PackBytes += wire
	r.Unlock()
	return nil
}

func (b *picturePack) write(ws *websocket.Conn, id int, payload []byte, compress bool, part packPart) error {
	b.sent++
	packet := make([]byte, 8, 8+len(payload))
	binary.LittleEndian.PutUint32(packet, b.sent)
	binary.LittleEndian.PutUint32(packet[4:], uint32(id))
	packet = append(packet, payload...)
	b.flight[b.sent%32] = flight{len(packet), part}
	ws.SetWriteDeadline(time.Now().Add(1500 * time.Millisecond))
	ws.EnableWriteCompression(compress)
	return ws.WriteMessage(websocket.BinaryMessage, packet)
}

func (b *picturePack) receipt(msg viewerMessage) {
	if !msg.FastCache || msg.Raid != b.raid || msg.CachePawn != b.pawn || b.pawn == 0 {
		return
	}
	f := &b.ahead
	f.installed = map[int]bool{}
	b.confirmed = map[int][11]int{}
	for _, id := range msg.Installed {
		if _, ok := f.slots[id]; ok {
			f.installed[id] = true
		}
	}
	for _, mask := range msg.Confirmed {
		id := mask[0]
		b.confirmed[id] = mask
		// A locally promoted forecast may have bypassed the visible pack.
		if pos, ok := f.positions[id]; ok && f.installed[id] && b.terrain[pos] != nil {
			marked := b.terrain[pos]
			for i, old := range marked {
				if id > old && mask[1+i/30]&(1<<(i%30)) != 0 {
					marked[i] = id
				}
			}
		}
	}
	// Negative reports also undo the sent markers, forcing a full visible repair.
	for _, id := range msg.Repair {
		if _, ok := f.slots[id]; ok {
			delete(f.slots, id)
			delete(f.installed, id)
			delete(f.positions, id)
			if f.retry == nil {
				f.retry = map[int]bool{}
			}
			if len(f.retry) < 96 {
				f.retry[id] = true
			}
			for j, val := range f.order {
				if val == id {
					f.order = append(f.order[:j], f.order[j+1:]...)
					break
				}
			}
		}
		delete(b.confirmed, id)
		for _, section := range b.terrain {
			for i, x := range section {
				if x == id {
					section[i] = 0
				}
			}
		}
	}
}

// Carry exact, confirmed pixels forward in the same message as the new manifest.
// Only include cells visible to this assignment. All other cells follow normal delivery.
func (b *picturePack) carry(r *room, s *scan) [][12]int {
	var changes [][12]int
	for _, pic := range s.Pictures {
		marked := b.terrain[[2]int{pic.X, pic.Z}]
		patch := r.patches[pic.ID]
		if marked == nil || patch == nil || pic.size() != 408 || b.ahead.installed[pic.ID] {
			continue
		}
		groups := map[int]int{}
		for i, base := range marked {
			if base <= 0 || base >= pic.ID || b.confirmed[base][1+i/30]&(1<<(i%30)) == 0 ||
				!s.visible(pic.X+i%17, pic.Z+16-i/17) || !patch.unchanged(i, base) {
				continue
			}
			j, ok := groups[base]
			if !ok {
				j = len(changes)
				groups[base] = j
				changes = append(changes, [12]int{pic.ID, base})
			}
			changes[j][2+i/30] |= 1 << (i % 30)
			marked[i] = pic.ID
			r.interval.Carry++
		}
	}
	return changes
}

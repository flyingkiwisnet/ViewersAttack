package main

import "hash/maphash"

// No shared pixel hashes are sent to clients. Each viewer can attest only
// the last cell they were actually served at a particular world position.
var cellSeed = maphash.MakeSeed()

type cellStamp struct {
	id   int
	hash uint64
}
type cellHistory struct {
	blocks map[[2]int]*[289]cellStamp
	ring   [96][2]int
	next   int
}

func (h *cellHistory) section(x, z int) *[289]cellStamp {
	if h.blocks == nil {
		h.blocks = make(map[[2]int]*[289]cellStamp)
	}
	pos := [2]int{x, z}
	if block := h.blocks[pos]; block != nil {
		return block
	}
	if len(h.blocks) == len(h.ring) {
		delete(h.blocks, h.ring[h.next])
	}
	h.ring[h.next] = pos
	h.next = (h.next + 1) % len(h.ring)
	block := new([289]cellStamp)
	h.blocks[pos] = block
	return block
}
func (c *cellStamp) remember(id, known int, pixels []byte) bool {
	digest := maphash.Bytes(cellSeed, pixels)
	match := known > 0 && c.id == known && c.hash == digest
	*c = cellStamp{id, digest}
	return match
}

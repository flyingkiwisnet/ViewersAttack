package main

import "encoding/binary"

// Store exact changes by revision, not a copy of each viewer's map. IDs are
// immutable within a raid. Only validated host deltas enter this journal.
// Entries are immutable so a captured path can be applied outside the room lock.
const (
	editBudget = 12 << 20
	maxEdges   = 1024
	maxSteps   = 64
	maxWords   = 16 << 10
)

type changedWord struct{ offset, xor uint32 }
type editEdge struct {
	id, parent int
	words      []changedWord
}
type editJournal struct {
	edges               map[int]*editEdge
	ring                [maxEdges]*editEdge
	start, count, bytes int
}

// The wire layout has two empty index bytes before each 24 by 24 cell.
func collectChanges(id, parent int, pixels []byte, mask *deltaInfo) *editEdge {
	edge := &editEdge{id: id, parent: parent}
	for off := 0; off < len(pixels); off += 4 {
		diff := binary.LittleEndian.Uint32(pixels[off:])
		if diff == 0 {
			continue
		}
		z, x := off/4/408, off/4%408
		cell := z/24*17 + x/24
		mask.changed[cell] |= 1
		if edge != nil {
			if len(edge.words) >= maxWords {
				edge = nil
				continue
			}
			offset := cell*2306 + 2 + (z%24*24+x%24)*4
			edge.words = append(edge.words, changedWord{uint32(offset), diff})
		}
	}
	return edge
}

func (j *editJournal) add(e *editEdge) {
	if e == nil || e.parent <= 0 || e.parent == e.id {
		return
	}
	if j.edges == nil {
		j.edges = make(map[int]*editEdge)
	}
	if j.edges[e.id] != nil {
		return
	}
	n := 8 * cap(e.words)
	for j.count >= maxEdges || j.bytes+n > editBudget {
		old := j.ring[j.start]
		j.ring[j.start] = nil
		j.start = (j.start + 1) % maxEdges
		j.count--
		j.bytes -= 8 * cap(old.words)
		delete(j.edges, old.id)
	}
	j.bytes += n
	j.ring[(j.start+j.count)%maxEdges] = e
	j.count++
	j.edges[e.id] = e
}

func (j *editJournal) path(id, base int) []*editEdge {
	if base <= 0 || id == base {
		return nil
	}
	var path []*editEdge
	for id != base {
		e := j.edges[id]
		if e == nil || len(path) >= maxSteps {
			return nil
		}
		path = append(path, e)
		id = e.parent
	}
	return path
}

func combineChanges(dst []byte, path []*editEdge) {
	for _, e := range path {
		for _, w := range e.words {
			p := dst[w.offset:]
			binary.LittleEndian.PutUint32(p, binary.LittleEndian.Uint32(p)^w.xor)
		}
	}
}

package main

import "encoding/binary"

type oldSection struct {
	id     int
	pixels []byte
}

// Called under the room lock. Bases are immutable, scoped to the raid and
// selected from this socket's delivery history, never a client-provided ID.
func (r *room) deltaBases(part packPart) map[int][]byte {
	var result map[int][]byte
	for _, cell := range part.cells {
		id := part.marked[cell]
		if id == 0 {
			continue
		}
		if result == nil {
			result = make(map[int][]byte)
		}
		if _, ok := result[id]; ok {
			continue
		}
		result[id] = r.pictures[id]
		if result[id] == nil {
			for _, old := range r.retired {
				if old.id == id {
					result[id] = old.pixels
					break
				}
			}
		}
	}
	return result
}

// Input is exclusively the visible records returned by readMedia.
// v3 uses 8000 + base ID for reuse and c000 + base ID + XOR for sparse
// changes. Full blocks retain the v2 format including the planar predictor.
func revisionRecords(src []byte, sent *[289]int, bases map[int][]byte) ([]byte, int, int) {
	dst := make([]byte, 0, len(src))
	reused, patched := 0, 0
	for len(src) >= 2306 {
		index := binary.LittleEndian.Uint16(src)
		id := sent[index]
		base := bases[id]
		rec := src[:2306]
		src = src[2306:]
		if len(base) != 408*408*4 {
			dst = append(dst, rec...)
			continue
		}
		start := len(dst)
		dst = binary.LittleEndian.AppendUint16(dst, index|0xc000)
		dst = binary.LittleEndian.AppendUint32(dst, uint32(id))
		offset := (int(index)/17*24*408 + int(index)%17*24) * 4
		changed := 0
		for row := 0; row < 24; row++ {
			for j, v := range base[offset : offset+96] {
				x := v ^ rec[2+row*96+j]
				if x != 0 {
					changed++
				}
				dst = append(dst, x)
			}
			offset += 408 * 4
		}
		switch {
		case changed == 0:
			dst = dst[:start+6]
			dst[start+1] &= 0xbf
			reused++
		case changed < 1152:
			patched++
		default:
			dst = append(dst[:start], rec...)
		}
	}
	return dst, reused, patched
}

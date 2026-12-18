package main

import (
	"bytes"
	"encoding/binary"
	"strconv"
)

// Only HTTP, pod previews and older clients need a JSON expansion. The
// effects field is the last field written by reconstruct for every VAS2 view.
func (p *pawn) withEffects() *pawn {
	const end = `,"effects":null}`
	if p.fx == nil || !bytes.HasSuffix(p.View, []byte(end)) {
		return p
	}
	v := *p
	v.parts = nil
	v.fx = nil
	dst := make([]byte, 0, len(p.View)+40*len(p.fx)/8)
	dst = append(dst, p.View[:len(p.View)-len(end)]...)
	dst = append(dst, `,"effects":[`...)
	le := binary.LittleEndian
	for i := 0; i < len(p.fx); i += 8 {
		if i != 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, `{"cell":`...)
		dst = strconv.AppendUint(dst, uint64(le.Uint16(p.fx[i:])), 10)
		dst = append(dst, `,"gas":`...)
		dst = strconv.AppendUint(dst, uint64(le.Uint32(p.fx[i+2:])), 10)
		dst = append(dst, `,"fire":`...)
		dst = strconv.AppendUint(dst, uint64(le.Uint16(p.fx[i+6:])), 10)
		dst = append(dst, '}')
	}
	v.View = append(dst, ']', '}')
	return &v
}

// One history per ordered gameplay socket. Cell numbers are relative to the
// NEW view. A disappearing or newly hidden cell gets a zero tombstone.
type effectHistory struct {
	raid      string
	pawn, age int
	cells     []byte
}

func diffEffects(base, next []byte) []byte {
	patch := []byte{1}
	a, b := base, next
	le := binary.LittleEndian
	for len(a) > 0 || len(b) > 0 {
		if len(patch) > len(next) && len(next) > 0 {
			return nil
		}
		switch {
		case len(b) == 0 || len(a) > 0 && le.Uint16(a) < le.Uint16(b):
			patch = append(patch, a[0], a[1], 0, 0, 0, 0, 0, 0)
			a = a[8:]
		case len(a) == 0 || le.Uint16(b) < le.Uint16(a):
			patch = append(patch, b[:8]...)
			b = b[8:]
		default:
			if !bytes.Equal(a[:8], b[:8]) {
				patch = append(patch, b[:8]...)
			}
			a, b = a[8:], b[8:]
		}
	}
	if len(patch) > 1 && len(patch) > len(next) {
		return nil
	}
	return patch
}

func (h *effectHistory) send(a *pawn, out object, history *scanHistory) {
	if out["sameView"] == true {
		return
	}
	if a.fx == nil {
		if h.cells != nil {
			history.base = nil
		}
		*h = effectHistory{}
		return
	}
	raid, _ := out["raid"].(string)
	var payload []byte
	if h.cells != nil && h.raid == raid && h.pawn == a.ID && h.age < 63 && (len(a.fx) != 0 || len(h.cells) == 0) {
		payload = diffEffects(h.cells, a.fx)
	}
	if payload == nil {
		payload = append([]byte{0}, a.fx...)
		h.age = 0
	} else {
		h.age++
	}
	out["effectData"] = payload
	h.cells, h.raid, h.pawn = a.fx, raid, a.ID
}

package main

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
	"viewersattack/relay/internal/viewpatch"
)

// Offsets into one immutable authorised view, recorded during reconstruction.
// Do not send a keep marker for shots, which change and expire independently.
var viewKeys = [...]string{"contacts", "pictures", "shots", "objects", "cells", "landscape", "abilities", "pickups", "effects"}

type viewParts struct {
	base   int
	fields [len(viewKeys)][]byte
}

func (h *viewHistory) compactParts(a *pawn, out object) bool {
	prev := h.parts
	h.parts = a.parts
	h.last = nil
	if prev == nil || h.age >= 31 {
		h.age = 0
		return false
	}
	h.age++
	var keep []string
	var omit [len(viewKeys)]bool
	size := len(a.View)
	for i, field := range a.parts.fields {
		if viewKeys[i] != "shots" && len(field) >= 64+len(viewKeys[i])+4 && bytes.Equal(field, prev.fields[i]) {
			keep = append(keep, viewKeys[i])
			omit[i] = true
			size -= len(field)
		}
	}
	if len(keep) == 0 {
		return false
	}
	buf := make([]byte, 0, size)
	buf = append(buf, a.View[:a.parts.base]...)
	for i, field := range a.parts.fields {
		if !omit[i] {
			buf = append(buf, field...)
		}
	}
	brief := *a
	brief.View = append(buf, '}')
	brief.parts = nil
	out["pawn"] = &brief
	out["viewKeep"] = keep
	return true
}

// This baseline belongs to one ordered WebSocket. HTTP, first assignment,
// reconnects and periodic refreshes always get independent snapshots.
type viewHistory struct {
	raid      string
	pawn, age int
	last      map[string]json.RawMessage
	parts     *viewParts
}

func (h *viewHistory) compact(out object) bool {
	a, _ := out["pawn"].(*pawn)
	raid, _ := out["raid"].(string)
	if a == nil || a.ID != h.pawn || raid != h.raid {
		*h = viewHistory{raid: raid}
		if a == nil {
			return false
		}
		h.pawn = a.ID
	}
	if out["sameView"] == true {
		return false
	}
	if a.parts != nil {
		return h.compactParts(a, out)
	}
	h.parts = nil
	var fields map[string]json.RawMessage
	if len(a.View) < 512 || json.Unmarshal(a.View, &fields) != nil || fields == nil {
		h.last = nil
		return false
	}
	old := h.last
	h.last = fields
	if old == nil || h.age >= 31 {
		h.age = 0
		return false
	}
	h.age++
	var keep []string
	for _, key := range []string{"cells", "landscape", "objects", "contacts", "pictures", "abilities", "pickups", "effects"} {
		if len(fields[key]) >= 64 && bytes.Equal(fields[key], old[key]) {
			keep = append(keep, key)
		}
	}
	if len(keep) == 0 {
		return false
	}
	patch := make(map[string]json.RawMessage, len(fields))
	for k, v := range fields {
		patch[k] = v
	}
	for _, key := range keep {
		delete(patch, key)
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return false
	}
	brief := *a
	brief.View = raw
	out["pawn"] = &brief
	out["viewKeep"] = keep
	return true
}

// A fresh seed establishes exact bytes even when JSON whitespace, escaping,
// floating point or UTF-8 would change on a browser parse/stringify round trip.
type scanHistory struct {
	raid      string
	pawn, age int
	base      []byte
	encoder   viewpatch.Encoder
}

func (h *scanHistory) reduce(a *pawn, out object) (bool, int) {
	if out["sameView"] == true {
		return false, 0
	}
	raid, _ := out["raid"].(string)
	if h.raid != raid || h.pawn != a.ID {
		h.base = nil
		h.raid = raid
		h.pawn = a.ID
	}
	raw := a.View
	if len(raw) < 512 || len(raw) > viewpatch.Limit || !utf8.Valid(raw) {
		h.base = nil
		return false, 0
	}
	brief := *a
	brief.View = nil
	brief.parts = nil
	out["pawn"] = &brief
	if h.base != nil && h.age < 63 {
		h.age++
		if bytes.Equal(h.base, raw) {
			out["sameView"] = true
			return true, len(raw)
		}
		if diff := h.encoder.Encode(h.base, raw); diff != nil {
			out["viewPatch"] = diff
			h.base = raw
			return true, len(raw) - 4*((len(diff)+2)/3)
		}
	}
	h.age = 0
	h.base = raw
	out["viewSeed"] = string(raw)
	return false, 0
}

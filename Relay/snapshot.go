package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"time"
)

// VAS1 is host-only. Only reconstructed individual views enter the room.
// Multi-cell target positions and visibility never come from another pawn.
const snapshotType = "application/vnd.va.snapshot"
const snapshotLimit = 12 << 20
const nullList = 65535

type snapshotRows []json.RawMessage

func (rows *snapshotRows) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := d.Token(); e != nil || tok != json.Delim('[') {
		return errWire
	}
	for d.More() {
		var row json.RawMessage
		if len(*rows) >= nullList || d.Decode(&row) != nil || len(row) < 2 || row[0] != '{' {
			return errWire
		}
		*rows = append(*rows, row)
	}
	_, err := d.Token()
	return err
}

// Object rows are consumed only in their canonical form. Decode directly
// from the array and exclude the observer-specific cell from the table.
type objectRows snapshotRows

func (rows *objectRows) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := d.Token(); e != nil || tok != json.Delim('[') {
		return errWire
	}
	type target struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		Hp     int    `json:"hp"`
		MaxHp  int    `json:"maxHp"`
		Ranged bool   `json:"ranged"`
		Melee  bool   `json:"melee"`
		// Preserve false on current scans and absence on older clients.
		Ignite *bool `json:"ignite,omitempty"`
	}
	var obj target
	for d.More() {
		obj = target{}
		if len(*rows) >= nullList || d.Decode(&obj) != nil || obj.ID == 0 {
			return errWire
		}
		row, err := json.Marshal(&obj)
		if err != nil {
			return err
		}
		*rows = append(*rows, row)
	}
	_, err := d.Token()
	return err
}

type snapshotHeader struct {
	Frame                     frame
	Contacts, Pictures, Shots snapshotRows
	Objects                   objectRows
}
type snapshotInfo struct {
	combat                                               *combatInfo
	rawBytes, contacts, pictures, shots, objects, points int
	sample                                               *snapshotDetail
	badDetail                                            bool
	records, refs, masked, literal, visible, unique      int
}

type tilePlane struct {
	left, top, w, h int
	cells, land     []byte
}

func readPlane(raw []byte, info *snapshotInfo) (tilePlane, []byte, error) {
	var t tilePlane
	if len(raw) < 12 {
		return t, nil, errWire
	}
	t.left = int(int32(binary.LittleEndian.Uint32(raw)))
	t.top = int(int32(binary.LittleEndian.Uint32(raw[4:])))
	t.w = int(binary.LittleEndian.Uint16(raw[8:]))
	t.h = int(binary.LittleEndian.Uint16(raw[10:]))
	n := t.w * t.h
	if t.w == 0 || t.h == 0 || t.w > 1024 || t.h > 1024 || len(raw)-12 < 2*n ||
		t.left < -255 || t.left > 65535 || t.top < 0 || t.top > 65790 {
		return t, nil, errWire
	}
	t.cells, t.land = raw[12:12+n], raw[12+n:12+2*n]
	for i, b := range t.cells {
		if b == 0 && t.land[i] == 0 {
			continue
		}
		if b < '!' || b > '~' || b == '?' || t.land[i] < '!' || t.land[i] > '~' {
			return t, nil, errWire
		}
		info.unique++
	}
	return t, raw[12+2*n:], nil
}

func (t tilePlane) restore(m map[string]json.RawMessage, raw []byte, info *snapshotInfo) (string, []byte, error) {
	var x, z *int
	if len(raw) == 0 || json.Unmarshal(m["x"], &x) != nil || json.Unmarshal(m["z"], &z) != nil || x == nil || z == nil ||
		*x < 0 || *z < 0 || *x > 65535 || *z > 65535 {
		return "", nil, errWire
	}
	n := int(raw[0])
	raw = raw[1:]
	if n == 0 {
		var cells, land string
		if json.Unmarshal(m["cells"], &cells) != nil || json.Unmarshal(m["landscape"], &land) != nil {
			return "", nil, errWire
		}
		n = int(math.Sqrt(float64(len(cells))))
		if n%2 == 0 || n > 255 || n*n != len(cells) || len(land) != 0 && len(land) != len(cells) {
			return "", nil, errWire
		}
		info.literal++
		return cells, raw, nil
	}
	col, row := *x-t.left-n/2, t.top-*z-n/2
	size := (n*n + 7) / 8
	if n%2 == 0 || col < 0 || row < 0 || col+n > t.w || row+n > t.h || len(raw) < size ||
		string(m["cells"]) != "null" || string(m["landscape"]) != "null" {
		return "", nil, errWire
	}
	cells := bytes.Repeat([]byte{'?'}, n*n)
	art := bytes.Clone(cells)
	for i := range cells {
		if raw[i/8]&(1<<(i%8)) == 0 {
			continue
		}
		pos := (row+i/n)*t.w + col + i%n
		if t.cells[pos] == 0 {
			return "", nil, errWire
		}
		cells[i], art[i] = t.cells[pos], t.land[pos]
		info.visible++
	}
	info.masked++
	m["cells"], _ = json.Marshal(string(cells))
	m["landscape"], _ = json.Marshal(string(art))
	return string(cells), raw[size:], nil
}

// The private projection uses the same indices as the wire view. Decode the
// permission fields of each shared row once, before entering the room lock.
type permissions struct {
	contacts []scanContact
	pictures []picture
	shots    []scanShot
}

func parseTable[T any](rows snapshotRows) ([]T, error) {
	out := make([]T, len(rows))
	for i, row := range rows {
		if json.Unmarshal(row, &out[i]) != nil {
			return nil, errWire
		}
	}
	return out, nil
}

type refList struct {
	count              int
	indices, positions []byte
	table              snapshotRows
}

func (l refList) at(i int) int   { return int(binary.LittleEndian.Uint16(l.indices[i*2:])) }
func (l refList) cell(i int) int { return int(binary.LittleEndian.Uint16(l.positions[i*2:])) }

// Preflight the whole list before allocating output. Budget for the comma,
// brackets and the largest possible local cell index.
func (l *refList) read(raw []byte, table snapshotRows, objects bool, cells string, limit int) ([]byte, int, error) {
	if len(raw) < 2 {
		return nil, 0, errWire
	}
	n := int(binary.LittleEndian.Uint16(raw))
	raw = raw[2:]
	if n == nullList {
		l.count = -1
		return raw, 4, nil
	}
	length := n * 2
	if objects {
		length *= 2
	}
	if length > len(raw) {
		return nil, 0, errWire
	}
	l.count, l.table, l.indices = n, table, raw[:n*2]
	if objects {
		l.positions = raw[n*2 : length]
	}
	size := 2
	for i := 0; i < n; i++ {
		id := l.at(i)
		if id >= len(table) {
			return nil, 0, errWire
		}
		size += len(table[id]) + 1
		if objects {
			cell := l.cell(i)
			if cell >= len(cells) || cells[cell] == '?' {
				return nil, 0, errWire
			}
			size += 13
		}
		if size > limit {
			return nil, 0, errWire
		}
	}
	return raw[length:], size, nil
}

func (l refList) appendTo(dst []byte) []byte {
	if l.count < 0 {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := 0; i < l.count; i++ {
		if i > 0 {
			dst = append(dst, ',')
		}
		row := l.table[l.at(i)]
		if l.positions == nil {
			dst = append(dst, row...)
			continue
		}
		dst = append(dst, row[:len(row)-1]...)
		dst = append(dst, `,"cell":`...)
		dst = strconv.AppendInt(dst, int64(l.cell(i)), 10)
		dst = append(dst, '}')
	}
	return append(dst, ']')
}

func project[T any](list refList, table []T) []T {
	if list.count < 0 {
		return nil
	}
	out := make([]T, list.count)
	for i := range out {
		out[i] = table[list.at(i)]
	}
	return out
}

func reconstruct(p *pawn, plane tilePlane, h *snapshotHeader, perms permissions, data []byte, info *snapshotInfo, limit int) ([]byte, error) {
	var m map[string]json.RawMessage
	if json.Unmarshal(p.View, &m) != nil || len(m) > 128 {
		return nil, errWire
	}
	// Parse only the thin metadata for abilities, sounds and movement.
	var sight scan
	if json.Unmarshal(p.View, &sight) != nil || len(sight.Sounds) > 24 {
		return nil, errWire
	}
	cells, tail, err := plane.restore(m, data, info)
	if err != nil {
		return nil, err
	}
	sight.Cells = cells
	if info.combat != nil && string(m["effects"]) != "null" {
		return nil, errWire
	}
	var lists [4]refList
	tables := [4]snapshotRows{h.Contacts, h.Pictures, h.Shots, snapshotRows(h.Objects)}
	var values [len(viewKeys)]json.RawMessage
	size := 0
	for j, key := range viewKeys {
		values[j] = m[key]
		delete(m, key)
		if j < len(lists) {
			if string(values[j]) != "null" {
				return nil, errWire
			}
			var n int
			tail, n, err = lists[j].read(tail, tables[j], j == 3, cells, limit-size)
			if err != nil {
				return nil, err
			}
			size += n
			info.refs += max(0, lists[j].count)
		} else {
			size += len(values[j])
		}
		size += len(key) + 4
	}
	meta, err := json.Marshal(m)
	if err != nil || len(meta)+size > limit {
		return nil, errWire
	}
	sight.Contacts = project(lists[0], perms.contacts)
	sight.Pictures = project(lists[1], perms.pictures)
	sight.Shots = project(lists[2], perms.shots)
	p.sight = &sight
	dst := make([]byte, 0, len(meta)+size)
	dst = append(dst, meta[:len(meta)-1]...)
	parts := &viewParts{base: len(dst)}
	for j, key := range viewKeys {
		if j >= len(lists) && values[j] == nil {
			continue
		}
		start := len(dst)
		dst = append(dst, ',', '"')
		dst = append(dst, key...)
		dst = append(dst, '"', ':')
		if j < len(lists) {
			dst = lists[j].appendTo(dst)
		} else {
			dst = append(dst, values[j]...)
		}
		parts.fields[j] = dst[start:len(dst):len(dst)]
	}
	p.View = append(dst, '}')
	p.parts = parts
	return tail, nil
}

func decodeSnapshot(raw []byte, f *frame) error { return decodeForRoom(raw, f, nil) }

func decodeForRoom(raw []byte, f *frame, r *room) error {
	if len(raw) < 8 || len(raw) > snapshotLimit || (string(raw[:4]) != "VAS1" && string(raw[:4]) != "VAS2") || f.Sequence == 0 {
		return errWire
	}
	size := int(binary.LittleEndian.Uint32(raw[4:]))
	if size <= 0 || size > len(raw)-8 {
		return errWire
	}
	var h snapshotHeader
	if json.Unmarshal(raw[8:8+size], &h) != nil || len(h.Frame.Pawns) > 2048 || h.Frame.Raid == "" ||
		len(h.Frame.Uploads) != 0 || len(h.Frame.SoundUploads) != 0 {
		return errWire
	}
	var perms permissions
	var err error
	if perms.contacts, err = parseTable[scanContact](h.Contacts); err != nil {
		return err
	}
	if perms.pictures, err = parseTable[picture](h.Pictures); err != nil {
		return err
	}
	if perms.shots, err = parseTable[scanShot](h.Shots); err != nil {
		return err
	}
	info := snapshotInfo{rawBytes: len(raw), contacts: len(h.Contacts), pictures: len(h.Pictures), shots: len(h.Shots), objects: len(h.Objects)}
	info.records = info.contacts + info.pictures + info.shots + info.objects
	plane, data, err := readPlane(raw[8+size:], &info)
	if err != nil {
		return err
	}
	var masks []byte
	if raw[3] == '2' {
		info.combat = new(combatInfo)
		data, masks, err = info.combat.read(data, &h, perms.shots, f.Sequence, r)
		if err != nil {
			return err
		}
	}
	for _, shot := range perms.shots {
		info.points += len(shot.Trail)
	}
	budget := snapshotLimit - size
	h.Frame.timing.tablesDone = time.Now()
	for i := range h.Frame.Pawns {
		p := &h.Frame.Pawns[i]
		if bytes.Equal(p.View, []byte("null")) {
			continue
		}
		if info.masked+info.literal >= 256 || len(data) < 5 || p.ID == 0 || int(int32(binary.LittleEndian.Uint32(data))) != p.ID {
			return errWire
		}
		budget += len(p.View)
		data, err = reconstruct(p, plane, &h, perms, data[4:], &info, budget)
		if err != nil {
			return err
		}
		if info.combat != nil {
			masks, err = info.combat.project(p, masks, budget-len(p.View))
			if err != nil {
				return err
			}
		}
		budget -= len(p.View) + len(p.fx)
		if budget < 0 {
			return errWire
		}
	}
	if len(masks) != 0 || len(data) != 0 || info.masked+info.literal == 0 {
		return errWire
	}
	h.Frame.Sequence = f.Sequence
	h.Frame.snapshot = &info
	*f = h.Frame
	return nil
}

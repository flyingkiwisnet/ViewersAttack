package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"math/bits"
	"strconv"
)

// VAS2 shares positions and effects, never an observer's authority to see
// them. A missing dependency requests a fresh frame without publishing it.
var errGridBase = errors.New("missing effect grid")

type effectGrid struct {
	game, raid string
	seq        uint64
	cells      map[uint32]uint64
}
type gridWindow [12]*effectGrid
type combatInfo struct {
	grid                                                  *effectGrid
	delta                                                 bool
	changes, projections, points, effectBytes, trailBytes int
}

func (r *room) gridBase(game, raid string, seq uint64) *effectGrid {
	if r == nil {
		return nil
	}
	r.Lock()
	defer r.Unlock()
	for _, g := range r.grids {
		if g != nil && g.seq == seq && g.game == game && g.raid == raid {
			return g
		}
	}
	return nil
}
func (r *room) installGrid(f frame) {
	if old := r.grids[0]; old != nil && (old.game != f.Game || old.raid != f.Raid) {
		r.grids = gridWindow{}
	}
	if f.snapshot == nil || f.snapshot.combat == nil {
		return
	}
	copy(r.grids[1:], r.grids[:len(r.grids)-1])
	r.grids[0] = f.snapshot.combat.grid
}

func (c *combatInfo) readGrid(buf []byte, f *frame, seq uint64, r *room) ([]byte, error) {
	if len(buf) < 12 {
		return nil, errWire
	}
	le := binary.LittleEndian
	base := le.Uint64(buf)
	count := int(le.Uint32(buf[8:]))
	buf = buf[12:]
	if base >= seq || count > 65535 || count > len(buf)/10 {
		return nil, errWire
	}
	g := &effectGrid{game: f.Game, raid: f.Raid, seq: seq}
	c.grid, c.delta, c.changes = g, base != 0, count
	if base == 0 {
		g.cells = make(map[uint32]uint64, count)
	} else {
		prior := r.gridBase(f.Game, f.Raid, base)
		if prior == nil {
			return nil, errGridBase
		}
		g.cells = prior.cells
		if count != 0 {
			g.cells = maps.Clone(g.cells)
		}
	}
	var last uint32
	for i := 0; i < count; i++ {
		k := le.Uint32(buf)
		v := uint64(le.Uint32(buf[4:])) | uint64(le.Uint16(buf[8:]))<<32
		if i > 0 && k <= last {
			return nil, errWire
		}
		if v == 0 {
			if g.cells[k] == 0 {
				return nil, errWire
			}
			delete(g.cells, k)
		} else {
			g.cells[k] = v
		}
		last = k
		buf = buf[10:]
	}
	if len(g.cells) > 65535 {
		return nil, errWire
	}
	return buf, nil
}

// Emit only the set bits of the mod's effect mask, also requiring the
// observer's own restored visibility. No JSON array allocation or reparse.
func (c *combatInfo) project(p *pawn, raw []byte, budget int) ([]byte, error) {
	if len(raw) == 0 || raw[0] > 2 {
		return nil, errWire
	}
	mode := raw[0]
	raw = raw[1:]
	if mode == 0 {
		return raw, nil
	}
	p.fx = []byte{}
	if mode == 1 {
		return raw, nil
	}
	v := p.sight
	n := int(math.Sqrt(float64(len(v.Cells))))
	size := (len(v.Cells) + 7) / 8
	if n == 0 || n*n != len(v.Cells) || len(raw) < size {
		return nil, errWire
	}
	mask := raw[:size]
	count := 0
	for _, b := range mask {
		count += bits.OnesCount8(b)
	}
	if count == 0 || count*8 > budget {
		return nil, errWire
	}
	dst := make([]byte, 0, count*8)
	le := binary.LittleEndian
	for i, b := range mask {
		for b != 0 {
			cell := 8*i + bits.TrailingZeros8(b)
			b &= b - 1
			if cell >= len(v.Cells) || v.Cells[cell] == '?' {
				return nil, errWire
			}
			x, z := v.X+cell%n-n/2, v.Z+n/2-cell/n
			if uint(x) > 65535 || uint(z) > 65535 {
				return nil, errWire
			}
			value := c.grid.cells[uint32(z<<16|x)]
			if value == 0 {
				return nil, errWire
			}
			dst = le.AppendUint16(dst, uint16(cell))
			dst = le.AppendUint32(dst, uint32(value))
			dst = le.AppendUint16(dst, uint16(value>>32))
		}
	}
	p.fx = dst
	c.projections += count
	return raw[size:], nil
}

// Rebuild each distinct authorised shot row once. Keep the original metadata
// (including hidden shooters) and exact sample times even when clocks differ
// slightly between observers. Never interpolate across gaps.
func (c *combatInfo) readTrails(raw []byte, rows snapshotRows, shots []scanShot) error {
	if len(raw) < 4 {
		return errWire
	}
	le := binary.LittleEndian
	count := int(le.Uint32(raw))
	if count > 32768 || len(raw) < 4+16*count {
		return errWire
	}
	c.points = count
	bank := raw[4 : 4+16*count]
	data := raw[4+16*count:]
	left := snapshotLimit
	for i, row := range rows {
		if len(data) == 0 {
			return errWire
		}
		n := int(data[0])
		data = data[1:]
		// System.Text.Json emits one canonical null trail field.
		const field = `"trail":null`
		pos := bytes.Index(row, []byte(field))
		if pos < 0 || shots[i].Trail != nil {
			return errWire
		}
		if n == 255 {
			continue
		}
		if n > 48 || len(data) < 4*n || n*100 > left {
			return errWire
		}
		dst := make([]byte, 0, len(row)+n*64)
		dst = append(dst, row[:pos+8]...)
		dst = append(dst, '[')
		shots[i].Trail = make([]json.RawMessage, n)
		for j := 0; j < n; j++ {
			ref := le.Uint16(data)
			offset := int(ref&32767) * 16
			if offset >= len(bank) {
				return errWire
			}
			point := bank[offset:]
			x, z := math.Float32frombits(le.Uint32(point)), math.Float32frombits(le.Uint32(point[4:]))
			ms := int64(le.Uint64(point[8:])) + int64(int16(le.Uint16(data[2:])))
			if !(x >= -1 && x <= 65536 && z >= -1 && z <= 65536) || ms < 0 || ms > 1<<53 {
				return errWire
			}
			if j != 0 {
				dst = append(dst, ',')
			}
			start := len(dst)
			dst = append(dst, `{"x":`...)
			dst = strconv.AppendFloat(dst, float64(x), 'g', -1, 32)
			dst = append(dst, `,"z":`...)
			dst = strconv.AppendFloat(dst, float64(z), 'g', -1, 32)
			dst = append(dst, `,"ms":`...)
			dst = strconv.AppendInt(dst, ms, 10)
			dst = append(dst, `,"start":`...)
			dst = strconv.AppendBool(dst, ref&32768 != 0)
			dst = append(dst, '}')
			shots[i].Trail[j] = dst[start:len(dst):len(dst)]
			data = data[4:]
		}
		dst = append(dst, ']')
		rows[i] = append(dst, row[pos+len(field):]...)
		left -= n * 100
	}
	if len(data) != 0 {
		return errWire
	}
	return nil
}

func (c *combatInfo) read(data []byte, h *snapshotHeader, shots []scanShot, seq uint64, r *room) ([]byte, []byte, error) {
	if len(data) < 8 {
		return nil, nil, errWire
	}
	a, b := int(binary.LittleEndian.Uint32(data)), int(binary.LittleEndian.Uint32(data[4:]))
	data = data[8:]
	if a > len(data) || b > len(data)-a {
		return nil, nil, errWire
	}
	c.effectBytes, c.trailBytes = a+8, b
	masks, err := c.readGrid(data[:a], &h.Frame, seq, r)
	if err != nil {
		return nil, nil, err
	}
	if err = c.readTrails(data[a:a+b], h.Shots, shots); err != nil {
		return nil, nil, err
	}
	return data[a+b:], masks, nil
}

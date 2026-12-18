// Package viewpatch encodes an authorised scan relative to the immediately
// previous scan on one ordered socket. References never cross viewers.
package viewpatch

import (
	"encoding/binary"
	"errors"
)

const Limit = 1 << 20
const maxRun = 32767

var bad = errors.New("invalid viewer patch")

// The first word gives decoded length. Each 16-bit run is either a literal
// byte count or a copy count (high bit set) followed by a 32-bit base offset.
// Index only aligned anchors. Verify all copied bytes, including collisions.
type Encoder struct{ index [8192]uint32 }

func anchor(p []byte) uint32 {
	return uint32(binary.LittleEndian.Uint64(p) * 0x9e3779b97f4a7c15 >> 51)
}

func literal(dst, src []byte) []byte {
	for len(src) > 0 {
		n := min(len(src), maxRun)
		dst = binary.LittleEndian.AppendUint16(dst, uint16(n))
		dst = append(dst, src[:n]...)
		src = src[n:]
	}
	return dst
}

func (e *Encoder) Encode(base, next []byte) []byte {
	if len(base) < 16 || len(base) > Limit || len(next) < 16 || len(next) > Limit {
		return nil
	}
	clear(e.index[:])
	for i := 0; i+8 <= len(base); i += 8 {
		e.index[anchor(base[i:])] = uint32(i)
	}
	out := binary.LittleEndian.AppendUint32(make([]byte, 0, 512), uint32(len(next)))
	from, shift := 0, 0
	for i := 0; i+16 <= len(next); {
		k := i + shift
		if k < 0 || k+8 > len(base) || binary.LittleEndian.Uint64(base[k:]) != binary.LittleEndian.Uint64(next[i:]) {
			k = int(e.index[anchor(next[i:])])
		}
		n := 0
		end := min(len(base)-k, len(next)-i, maxRun)
		for n+8 <= end && binary.LittleEndian.Uint64(base[k+n:]) == binary.LittleEndian.Uint64(next[i+n:]) {
			n += 8
		}
		for n < end && base[k+n] == next[i+n] {
			n++
		}
		if n < 16 {
			i++
			continue
		}
		for i > from && k > 0 && n < maxRun && base[k-1] == next[i-1] {
			k--
			i--
			n++
		}
		out = literal(out, next[from:i])
		out = binary.LittleEndian.AppendUint16(out, uint16(n)|0x8000)
		out = binary.LittleEndian.AppendUint32(out, uint32(k))
		shift = k - i
		i += n
		from = i
	}
	out = literal(out, next[from:])
	// JSON base64, field names and framing must leave a useful margin.
	if len(out)*2 >= len(next) {
		return nil
	}
	return out
}

func Apply(base, patch []byte) ([]byte, error) {
	if len(patch) < 4 || len(base) == 0 || len(base) > Limit {
		return nil, bad
	}
	size := int(binary.LittleEndian.Uint32(patch))
	if size < 1 || size > Limit {
		return nil, bad
	}
	out := make([]byte, 0, size)
	for patch = patch[4:]; len(patch) > 0; {
		if len(patch) < 2 {
			return nil, bad
		}
		tag := binary.LittleEndian.Uint16(patch)
		patch = patch[2:]
		n := int(tag & 0x7fff)
		if n == 0 || n > size-len(out) {
			return nil, bad
		}
		if tag&0x8000 == 0 {
			if len(patch) < n {
				return nil, bad
			}
			out = append(out, patch[:n]...)
			patch = patch[n:]
		} else {
			if len(patch) < 4 {
				return nil, bad
			}
			off := int(binary.LittleEndian.Uint32(patch))
			patch = patch[4:]
			if off < 0 || off > len(base)-n {
				return nil, bad
			}
			out = append(out, base[off:off+n]...)
		}
	}
	if len(out) != size {
		return nil, bad
	}
	return out, nil
}

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
)

var errWire = errors.New("invalid upload")

const maxAnchor = 4 << 20

// VAM1: length-prefixed JSON metadata followed by one compressed stream per image.
func decodeMedia(raw []byte, f *frame) error {
	if len(raw) < 8 || string(raw[:4]) != "VAM1" {
		return errWire
	}
	n := int(binary.LittleEndian.Uint32(raw[4:]))
	raw = raw[8:]
	if n <= 0 || n > len(raw) || json.Unmarshal(raw[:n], f) != nil || len(f.Uploads) > 8 || len(f.SoundUploads) > 4 {
		return errWire
	}
	raw = raw[n:]
	for i := range f.Uploads {
		if len(raw) < 4 {
			return errWire
		}
		n = int(binary.LittleEndian.Uint32(raw))
		raw = raw[4:]
		if n <= 0 || n > len(raw) {
			return errWire
		}
		f.Uploads[i].Compressed = raw[:n:n]
		raw = raw[n:]
	}
	if len(raw) != 0 {
		return errWire
	}
	return nil
}

type stateBase struct {
	key, game, raid string
	seq             uint64
	data            []byte
}

func (r *room) anchor(id string) *stateBase {
	r.Lock()
	defer r.Unlock()
	for _, a := range r.bases {
		if a != nil && a.key == id {
			return a
		}
	}
	r.interval.Resyncs++
	return nil
}
func expandState(base, patch []byte) ([]byte, error) {
	if len(patch) < 4 {
		return nil, errWire
	}
	n := int(binary.LittleEndian.Uint32(patch))
	if n <= 0 || n > maxAnchor {
		return nil, errWire
	}
	out := make([]byte, 0, n)
	for patch = patch[4:]; len(patch) > 0; {
		if len(patch) < 4 {
			return nil, errWire
		}
		count := int64(int32(binary.LittleEndian.Uint32(patch)))
		patch = patch[4:]
		if count == 0 || count > int64(n-len(out)) || -count > int64(n-len(out)) {
			return nil, errWire
		}
		if count > 0 {
			if count > int64(len(patch)) {
				return nil, errWire
			}
			out = append(out, patch[:count]...)
			patch = patch[count:]
		} else {
			if len(patch) < 4 {
				return nil, errWire
			}
			offset := int64(binary.LittleEndian.Uint32(patch))
			patch = patch[4:]
			if offset-count > int64(len(base)) {
				return nil, errWire
			}
			out = append(out, base[offset:offset-count]...)
		}
	}
	if len(out) != n {
		return nil, errWire
	}
	return out, nil
}

func (r *room) decodeFrame(raw []byte, key, delta string, f *frame) int {
	var base *stateBase
	if key != "" && (len(key) != 32 || len(raw) > maxAnchor || delta != "" || f.Sequence == 0) {
		return 400
	}
	if delta != "" {
		if len(delta) != 32 {
			return 400
		}
		base = r.anchor(delta)
		if base == nil {
			return 412
		}
		if base.seq >= f.Sequence {
			return 400
		}
		var err error
		before := len(raw)
		raw, err = expandState(base.data, raw)
		if err != nil {
			return 400
		}
		f.deltaSaved = len(raw) - before
	}
	if json.Unmarshal(raw, f) != nil {
		return 400
	}
	if base != nil && (base.game != f.Game || base.raid != f.Raid) {
		return 412
	}
	if key != "" && f.Raid != "" {
		f.anchor = &stateBase{key, f.Game, f.Raid, f.Sequence, bytes.Clone(raw)}
	}
	return 200
}

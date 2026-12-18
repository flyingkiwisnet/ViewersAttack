package main

import (
	"bytes"
	"compress/flate"
	"container/list"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"sync"
)

// Only feed this cache the result of readMedia, never an unmasked section.
// Hashing the exact records includes indices, reuse flags and every pixel.
// The packet sequence and picture revision stay outside the cached bytes.
const (
	blockCells       = 12
	maxPackedBytes   = 8 << 20
	maxPackedEntries = 4096
)

type blockKey struct {
	terrain bool
	hash    [32]byte
}
type packedBlock struct {
	key     blockKey
	done    chan struct{}
	data    []byte
	saved   int
	element *list.Element
}
type graphicsCache struct {
	mu      sync.Mutex
	entries map[blockKey]*packedBlock
	recent  list.List
	used    int
}

// Detach the whole cache on raid end, even when a worker is finishing a send.
func (r *room) graphicsFor(raid string) *graphicsCache {
	r.Lock()
	defer r.Unlock()
	if raid == "" || raid != r.game.Raid {
		return new(graphicsCache)
	}
	if r.media.packed == nil {
		r.media.packed = new(graphicsCache)
	}
	return r.media.packed
}

var blockWriters = sync.Pool{New: func() any { w, _ := flate.NewWriter(io.Discard, 2); return w }}

// Bound simultaneous memory use on the small relay, independently of client count.
var compressors = make(chan struct{}, 2)

// Flush emits a non-final DEFLATE block ending at a byte boundary. Each fresh
// writer uses no prior dictionary, so its output can follow any other block.
func fragment(src []byte) []byte {
	w := blockWriters.Get().(*flate.Writer)
	var buf bytes.Buffer
	w.Reset(&buf)
	w.Write(src)
	w.Flush()
	blockWriters.Put(w)
	return buf.Bytes()
}

// Lossless planar predictor. Put green and the two chroma differences into
// separate planes, so near-constant alpha and chroma compress independently.
// 0x8000 stays the reuse marker. 0x4000 marks a transformed cell.
func planarCells(src []byte) []byte {
	out := make([]byte, len(src))
	for off := 0; off < len(src); {
		out[off], out[off+1] = src[off], src[off+1]
		off += 2
		if src[off-1]&128 != 0 {
			continue
		}
		out[off-1] |= 64
		var r, g, b, a byte
		for j := 0; j < 576; j++ {
			i := off + j*4
			green := src[i+1]
			red, blue, alpha := src[i]-green, src[i+2]-green, src[i+3]
			out[off+j] = green - g
			out[off+576+j] = red - r
			out[off+1152+j] = blue - b
			out[off+1728+j] = alpha - a
			r, g, b, a = red, green, blue, alpha
		}
		off += 2304
	}
	return out
}

func (c *graphicsCache) block(src []byte, terrain bool) (*packedBlock, bool) {
	k := blockKey{terrain, sha256.Sum256(src)}
	c.mu.Lock()
	if hit := c.entries[k]; hit != nil {
		if hit.element != nil {
			c.recent.MoveToFront(hit.element)
		}
		c.mu.Unlock()
		<-hit.done
		return hit, true
	}
	if c.entries == nil {
		c.entries = make(map[blockKey]*packedBlock)
	}
	item := &packedBlock{key: k, done: make(chan struct{})}
	c.entries[k] = item
	c.mu.Unlock()

	compressors <- struct{}{}
	best := fragment(src)
	if terrain && len(src) >= 2306 {
		if predicted := fragment(planarCells(src)); len(predicted) < len(best) {
			item.saved = len(best) - len(predicted)
			best = predicted
		}
	}
	<-compressors
	item.data = bytes.Clone(best)
	c.mu.Lock()
	item.element = c.recent.PushFront(item)
	c.used += len(item.data)
	for c.used > maxPackedBytes || c.recent.Len() > maxPackedEntries {
		old := c.recent.Remove(c.recent.Back()).(*packedBlock)
		delete(c.entries, old.key)
		c.used -= len(old.data)
	}
	close(item.done)
	c.mu.Unlock()
	return item, false
}

// Group by stable section indices. A different visible edge changes only
// the affected group. No extra pixels are included to fill a partial group.
func (r *room) encodeGraphics(raid string, src []byte, terrain bool) []byte {
	c := r.graphicsFor(raid)
	var out []byte
	hits, misses, saved := 0, 0, 0
	for len(src) > 0 {
		n := len(src)
		if terrain {
			n = 0
			group := int(binary.LittleEndian.Uint16(src)&0x7fff) / blockCells
			for n < len(src) {
				i := binary.LittleEndian.Uint16(src[n:]) & 0x7fff
				if int(i)/blockCells != group {
					break
				}
				n += 2
				if src[n-1]&128 == 0 {
					n += 2304
				}
			}
		}
		block, hit := c.block(src[:n], terrain)
		if hit {
			hits++
		} else {
			misses++
		}
		saved += block.saved
		out = append(out, block.data...)
		src = src[n:]
	}
	r.Lock()
	if r.media.packed == c {
		r.bump(func(v *cacheCounts) {
			v.CompressionHits += hits
			v.CompressionMisses += misses
			v.PredictorSaved += saved
		})
	}
	r.Unlock()
	// Final empty fixed-Huffman block closes the single raw DEFLATE stream.
	return append(out, 3, 0)
}

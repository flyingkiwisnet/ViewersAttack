package main

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type installedImage struct {
	id, old, size int
	records       []byte
	sprite        bool
}
type bulkFeed struct {
	pawn   int
	raid   string
	cancel context.CancelFunc
	images chan installedImage
}

func startFeed(ctx context.Context, l lobby, key, raid string, pawn int, retry bool) *bulkFeed {
	ctx, cancel := context.WithCancel(ctx)
	feed := &bulkFeed{pawn, raid, cancel, make(chan installedImage, 16)}
	go feed.listen(ctx, l, key, retry)
	return feed
}

// Match the browser's installed cache. Decode outside the state/command loop.
func (f *bulkFeed) listen(ctx context.Context, l lobby, key string, retry bool) {
	defer close(f.images)
	d := websocket.Dialer{Subprotocols: []string{"va.terrain.v4"}, HandshakeTimeout: 5 * time.Second}
	ws, _, err := d.DialContext(ctx, "ws"+strings.TrimPrefix(l.origin, "http")+"/ws"+l.query+"&terrain=4", http.Header{"Origin": {l.origin}})
	if err != nil {
		return
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(1 << 20)
	ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if ws.WriteJSON(map[string]any{"key": key, "raid": f.raid, "pawn": f.pawn, "retry": retry}) != nil {
		return
	}
	var cache [48]installedImage
	for {
		ws.SetReadDeadline(time.Now().Add(12 * time.Second))
		ws.SetPingHandler(func(data string) error {
			ws.SetReadDeadline(time.Now().Add(12 * time.Second))
			return ws.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
		})
		typ, msg, e := ws.ReadMessage()
		if e != nil || typ != websocket.BinaryMessage || len(msg) < 9 {
			return
		}
		seq := binary.LittleEndian.Uint32(msg)
		id := int(binary.LittleEndian.Uint32(msg[4:]))
		img := installedImage{id: id, sprite: id > 0}
		off, slot, base := 8, 0, 0
		if !img.sprite {
			if len(msg) < 19 || msg[8] != 6 || msg[13] >= 48 {
				return
			}
			img.id = int(binary.LittleEndian.Uint32(msg[9:]))
			off, slot, base = 18, int(msg[13]), int(binary.LittleEndian.Uint32(msg[14:]))
			img.old = cache[slot].id
		}
		rdr := flate.NewReader(bytes.NewReader(msg[off:]))
		raw, e := io.ReadAll(io.LimitReader(rdr, 289*2306+1))
		rdr.Close()
		if e != nil {
			return
		}
		ok := true
		if img.sprite {
			if len(raw) != 128*128*4 && len(raw) != 64*64*4 {
				return
			}
		} else {
			if len(raw) != 289*2306 {
				return
			}
			ok = base == 0 || img.old == base
			if ok {
				if base != 0 {
					for i, v := range cache[slot].records {
						raw[i] ^= v
					}
				} else if !decodeSection(raw) {
					return
				}
				img.records = raw
				cache[slot] = img
			}
		}
		if ok {
			img.size = len(msg)
			select {
			case f.images <- img:
			case <-ctx.Done():
				return
			}
		}
		ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if ws.WriteJSON(map[string]any{"seq": seq, "ok": ok}) != nil {
			return
		}
	}
}

func decodeSection(raw []byte) bool {
	for i := 0; i < 289; i++ {
		rec := raw[2306*i:][:2306]
		if binary.LittleEndian.Uint16(rec) != (uint16(i) | 0x4000) {
			return false
		}
		binary.LittleEndian.PutUint16(rec, uint16(i))
		var planes [2304]byte
		copy(planes[:], rec[2:])
		var r, g, b, a byte
		for j := 0; j < 576; j++ {
			g += planes[j]
			r += planes[j+576]
			b += planes[j+1152]
			a += planes[j+1728]
			k := 2 + j*4
			rec[k], rec[k+1], rec[k+2], rec[k+3] = r+g, g, b+g, a
		}
	}
	return true
}

func (b *bot) drainFeed(f *bulkFeed) bool {
	for {
		select {
		case img, ok := <-f.images:
			if !ok {
				return false
			}
			b.received.Add(int64(img.size))
			b.images.Add(1)
			if img.sprite {
				b.art.rememberSprite(img.id)
				continue
			}
			delete(b.art.sections, img.old)
			b.art.sections[img.id] = img.records
			b.art.promote(img.id)
		default:
			return true
		}
	}
}

//go:build terrainreview

// Opt-in measurements for Benchmarks/TerrainReview.md.
// These experiments deliberately vary the receipt state. Only the synthetic
// data and a loopback WebSocket are used. Do not extrapolate bytes to AWS.
package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// A synthetic, fully visible 17x17 section. No game or viewer data.
func reviewScene(changed int) (base, next, xor []byte) {
	rng := rand.New(rand.NewPCG(44, 22))
	base = make([]byte, 408*408*4)
	for i := 0; i < len(base); i += 4 {
		g := byte(82 + rng.IntN(32))
		base[i] = g - byte(rng.IntN(4))
		base[i+1] = g
		base[i+2] = g - byte(rng.IntN(4))
		base[i+3] = 255
	}
	next = bytes.Clone(base)
	for k := 0; k < changed; k++ {
		cell := k * 103 % 289
		for i := 0; i < 125; i++ {
			pixel := (i*101 + k*13) % 576
			off := ((cell/17*24+pixel/24)*408 + cell%17*24 + pixel%24) * 4
			for j := 0; j < 3; j++ {
				next[off+j] ^= byte(1 + rng.IntN(63))
			}
		}
	}
	xor = bytes.Clone(next)
	for i := range xor {
		xor[i] ^= base[i]
	}
	return
}

// Measure the actual queued v3 application messages. No TLS, socket headers,
// unrelated state messages, browser rendering or simulated RTT.
func TestTerrainDeliveryReview(t *testing.T) {
	server := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upgrader := websocket.Upgrader{Subprotocols: []string{"va.pack.v3"}}
		ws, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			t.Error(err)
		}
		server <- ws
	}))
	defer srv.Close()
	dial := websocket.Dialer{Subprotocols: []string{"va.pack.v3"}}
	receiver, _, err := dial.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	sender := <-server
	if sender == nil {
		t.Fatal("upgrade failed")
	}
	defer sender.Close()
	received := make(chan int, 16)
	go func() {
		defer close(received)
		for {
			_, data, err := receiver.ReadMessage()
			if err != nil {
				return
			}
			received <- len(data)
		}
	}()
	for _, n := range []int{4, 146} {
		base, next, xor := reviewScene(n)
		whole := new(forecastSection)
		checkpoint := whole.packet(2, next)
		delta := whole.difference(2, 1, next, base)
		t.Logf("%d changed cells: full forecast %d, planar section delta %d, raw XOR DEFLATE %d", n, len(checkpoint), len(delta), len(fragment(xor))+2)
		for _, scenario := range []string{"installed-current", "confirmed-previous", "receipt-pending", "confirmed-http-only", "evicted-previous", "cold"} {
			r := newRoom("", "")
			r.tick(1)
			r.prefs.Share = 100
			f := frameFor(1)
			f.Retain = []int{1}
			send(t, r, f)
			key := join(r, "Probe")
			confirm(r, key)
			f.Phase = "assault"
			view := func(id int) json.RawMessage {
				return json.RawMessage(fmt.Sprintf(`{"x":8,"z":8,"cells":"%s","pictures":[{"id":%d}]}`, strings.Repeat(".", 289), id))
			}
			f.Pawns[0].View = view(1)
			send(t, r, f)
			r.pictures[1] = base
			pack := picturePack{smart: true, local: true, revisions: true}
			pack.plan(f.Raid, 1, r.byID[1].sight)
			// In the HTTP-only case the client confirms the previous pixels,
			// but no ordinary WS send or forecast populated the send markers.
			var mask [11]int
			mask[0] = 1
			for i := 0; i < 289; i++ {
				if scenario != "cold" && scenario != "confirmed-http-only" {
					pack.terrain[[2]int{}][i] = 1
				}
				mask[1+i/30] |= 1 << (i % 30)
			}
			f.Pawns[0].View = view(2)
			f.Retain = []int{1, 2}
			f.Uploads = []upload{{ID: 2, Width: 408, Parent: 1, Compressed: packedPixels(xor)}}
			send(t, r, f)
			if !bytes.Equal(next, r.pictures[2]) {
				t.Fatal("corrupt source")
			}
			msg := viewerMessage{FastCache: true, CachePawn: 1}
			msg.Raid = f.Raid
			if scenario != "cold" && scenario != "receipt-pending" {
				msg.Confirmed = [][11]int{mask}
			}
			if scenario == "installed-current" {
				pack.ahead.remember(2, whole)
				msg.Installed = []int{2}
			}
			if scenario == "evicted-previous" {
				delete(r.pictures, 1)
			}
			pack.receipt(msg)
			s := r.byID[1].sight
			masks := pack.carry(r, s)
			extra := 0
			if len(masks) > 0 {
				m, err := json.Marshal(masks)
				if err != nil {
					t.Fatal(err)
				}
				extra = len(m)
			}
			pack.plan(f.Raid, 1, s)
			var ack atomic.Uint32
			total := 0
			for len(pack.queue) > 0 {
				seq := pack.sent
				if err := pack.send(sender, new(meter), r, key, account{}, &ack, 24); err != nil {
					t.Fatal(err)
				}
				if pack.sent == seq {
					t.Fatal("expected packet")
				}
				select {
				case length, ok := <-received:
					if !ok {
						t.Fatal("stream closed")
					}
					total += length
				case <-time.After(3 * time.Second):
					t.Fatal("packet timeout")
				}
				ack.Store(pack.sent)
			}
			v := r.interval
			if scenario != "installed-current" && v.PushFull+v.PushXor+v.PushReuse+v.Carry != 289 {
				t.Fatal("incomplete test delivery")
			}
			t.Logf("%d %-23s binary bytes=%d, full=%d, XOR=%d, carry=%d (mask JSON=%d)", n, scenario, total, v.PushFull, v.PushXor, v.Carry, extra)
		}
	}
}

// Compare prepaid coverage under the same synthetic scene and 25 fixed
// footprints. An estimate of payload cost, not a simulation of real movement.
// The client keeps the old block until replacement is complete.
func TestTerrainPackSizing(t *testing.T) {
	base, next, xor := reviewScene(146)
	packed := forecastRecords(base)
	for _, span := range []int{1, 2, 4, 8, 17} {
		type cost struct{ start, update int }
		costs := map[int]cost{}
		for top := 0; top < 17; top += span {
			for left := 0; left < 17; left += span {
				var checkpoint, patch []byte
				for y := top; y < min(top+span, 17); y++ {
					for x := left; x < min(left+span, 17); x++ {
						cell := y*17 + x
						checkpoint = append(checkpoint, packed[2306*cell:2306*(cell+1)]...)
						changed := false
						start := len(patch)
						patch = binary.LittleEndian.AppendUint16(patch, uint16(cell))
						for v := 0; v < 24; v++ {
							off := ((y*24+v)*408 + x*24) * 4
							for _, b := range xor[off : off+96] {
								if b != 0 {
									changed = true
								}
								patch = append(patch, b)
							}
						}
						if !changed {
							patch = patch[:start]
						}
					}
				}
				frame := func(src []byte) int {
					if len(src) == 0 {
						return 0
					}
					data := append(fragment(src), 3, 0)
					z := flate.NewReader(bytes.NewReader(data))
					raw, err := io.ReadAll(z)
					z.Close()
					if err != nil || !bytes.Equal(raw, src) {
						t.Fatal("round trip")
					}
					return 16 + len(data)
				}
				costs[top*17+left] = cost{frame(checkpoint), frame(patch)}
			}
		}
		for _, w := range []int{5, 10, 17} {
			var total cost
			used := map[int]bool{}
			for viewer := 0; viewer < 25; viewer++ {
				left, top := (viewer%5)*(17-w)/4, (viewer/5)*(17-w)/4
				for k, c := range costs {
					x, y := k%17, k/17
					if x >= left+w || x+span <= left || y >= top+w || y+span <= top {
						continue
					}
					total.start += c.start
					total.update += c.update
					used[k] = true
				}
			}
			t.Logf("width=%2d coverage=%2dx%2d blocks=%3d initial=%7d update=%6d", span, w, w, len(used), total.start, total.update)
		}
	}
	for i, b := range xor {
		if base[i]^b != next[i] {
			t.Fatal("wrong patch")
		}
	}
}

// Geometric sensitivity, no byte or latency prediction. A 5x5 formation
// moves east for 85 tiles with open sight. Also test brief zoom-outs.
// 225 section edits are an illustrative count from test 22. Locate each
// edit within a radius of 30 cells of the formation's centre, or in its
// central section for the concentrated case. Count offered changed cells
// at each edit. Changes missed before (re)entry are not in that count.
func TestTerrainInterestReview(t *testing.T) {
	type point struct{ x, z int }
	const steps = 85
	for _, mode := range []string{"full", "r13", "r13-with-zoom", "wide-50", "wide-80", "r11"} {
		var start, distinct, distributed, central int
		for seat := 0; seat < 25; seat++ {
			seen := map[point]bool{}
			rng := rand.New(rand.NewPCG(99, 22))
			for step := 0; step <= steps; step++ {
				cx, cz := 36+step, 42
				px, pz := cx+3*(seat%5-2), cz+3*(seat/5-2)
				radius := 13
				if mode == "full" || (mode == "r13-with-zoom" && (step == 30 || step == 60)) {
					radius = 30
				}
				if mode == "wide-50" && step%10 < 5 || mode == "wide-80" && step%10 < 8 {
					radius = 30
				}
				if mode == "r11" {
					radius = 11
				}
				inside := func(x, z int) bool {
					dx, dz := x-px, z-pz
					return dx*dx+dz*dz <= 900 && max(dx, -dx, dz, -dz) <= radius
				}
				for dz := -radius; dz <= radius; dz++ {
					for dx := -radius; dx <= radius; dx++ {
						x, z := px+dx, pz+dz
						if inside(x, z) {
							seen[point{x, z}] = true
						}
					}
				}
				if step == 0 {
					start += len(seen)
				}
				for edit := step * 225 / (steps + 1); edit < (step+1)*225/(steps+1); edit++ {
					var dx, dz int
					for {
						dx, dz = rng.IntN(61)-30, rng.IntN(61)-30
						if dx*dx+dz*dz <= 900 {
							break
						}
					}
					for k := 0; k < 146; k++ {
						cell := (103*k + edit) % 289
						if inside((cx+dx)/17*17+cell%17, (cz+dz)/17*17+cell/17) {
							distributed++
						}
						if inside(cx/17*17+cell%17, cz/17*17+cell/17) {
							central++
						}
					}
				}
			}
			distinct += len(seen)
		}
		t.Logf("%s initial=%d distinct=%d changed-at-edit distributed=%d central=%d", mode, start, distinct, distributed, central)
	}
}

// Downsample an artificial texture with a per-cell area filter. Count both
// full and sparse-XOR versions with the same codec at each resolution.
// This is a size sensitivity test only. It cannot certify visual fidelity.
func TestTerrainOverviewReview(t *testing.T) {
	base, next, _ := reviewScene(146)
	for _, size := range []int{12, 16, 19, 24} {
		sample := func(src []byte, cell int) []byte {
			dst := make([]byte, size*size*4)
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					var rgba [4]int
					for v := y * 24 / size; v < (y*24+24+size-1)/size; v++ {
						wy := min((v+1)*size, y*24+24) - max(v*size, y*24)
						for u := x * 24 / size; u < (x*24+24+size-1)/size; u++ {
							wx := min((u+1)*size, x*24+24) - max(u*size, x*24)
							k := 4 * ((cell/17*24+v)*408 + cell%17*24 + u)
							for c := range rgba {
								rgba[c] += int(src[k+c]) * wx * wy
							}
						}
					}
					for c := range rgba {
						dst[4*(y*size+x)+c] = byte((rgba[c] + 288) / 576)
					}
				}
			}
			return dst
		}
		var full, patch []byte
		for cell := 0; cell < 289; cell++ {
			a, b := sample(base, cell), sample(next, cell)
			full = binary.LittleEndian.AppendUint16(full, uint16(cell)|0x4000)
			var prev [4]byte
			for plane := 0; plane < 4; plane++ {
				for j := 0; j < len(a); j += 4 {
					value := [4]byte{a[j+1], a[j] - a[j+1], a[j+2] - a[j+1], a[j+3]}[plane]
					full = append(full, value-prev[plane])
					prev[plane] = value
				}
			}
			if bytes.Equal(a, b) {
				continue
			}
			patch = binary.LittleEndian.AppendUint16(patch, uint16(cell))
			for j := range a {
				patch = append(patch, a[j]^b[j])
			}
		}
		if size == 24 && !bytes.Equal(full, forecastRecords(base)) {
			t.Fatal("native checkpoint mismatch")
		}
		t.Logf("pixels/cell=%d initial=%d update=%d", size, len(fragment(full))+18, len(fragment(patch))+18)
	}
}

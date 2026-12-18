package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPackStream(t *testing.T) {
	for _, protocol := range []string{"va.pack.v1", "va.pack.v2"} {
		t.Run(protocol, func(t *testing.T) { checkPackStream(t, protocol) })
	}
}
func checkPackStream(t *testing.T, protocol string) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	r := s.game(token())
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	send(t, r, f)
	key := join(r, "Scout")
	confirm(r, key)
	f.SampleMs = 12
	f.Phase = "assault"
	f.Retain = []int{1, 2, 3}
	cells := strings.Repeat(".", 17*17-1) + "?"
	f.Pawns[0].View = []byte(fmt.Sprintf(`{"x":8,"z":8,"cells":"%s","pictures":[{"id":1},{"id":2,"pawn":1},{"id":3,"pawn":2}]}`, cells))
	send(t, r, f)
	r.pictures[1] = make([]byte, 408*408*4)
	r.pictures[2] = make([]byte, 128*128*4)
	r.pictures[3] = make([]byte, 128*128*4)
	h := httptest.NewServer(s)
	defer h.Close()
	s.origin = h.URL
	s.host = strings.TrimPrefix(h.URL, "http://")
	d := websocket.Dialer{EnableCompression: true, Subprotocols: []string{protocol}}
	ws, _, err := d.Dial("ws://"+s.host+"/ws?lobby="+r.code+"&test=1", http.Header{"Origin": {h.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(2200 * time.Millisecond))
	poll := object{"action": "poll", "key": key, "pack": true, "echo": 1}
	if err = ws.WriteJSON(poll); err != nil {
		t.Fatal(err)
	}
	count := 0
	seen := map[int]bool{}
	for {
		kind, data, e := ws.ReadMessage()
		if e != nil {
			t.Fatal(e)
		}
		if kind == websocket.TextMessage {
			var out struct {
				Precache bool
				Echo     int
			}
			if json.Unmarshal(data, &out) != nil || !out.Precache {
				t.Fatal("no cache negotiation")
			}
			if out.Echo == 2 {
				break
			}
			continue
		}
		count++
		id := binary.LittleEndian.Uint32(data[4:])
		if protocol == "va.pack.v2" {
			body := unpackGraphics(t, data[8:], id == 1)
			data = append(data[:8], body...)
		}
		require(t, int(binary.LittleEndian.Uint32(data)) == count, "bad sequence")
		if count == 1 {
			require(t, id == 2 && len(data) == 8+128*128*4, "self first")
			continue
		}
		require(t, id == 1 && len(data) <= 8+48*2306, "unexpected sprite or oversized frame")
		for i := 8; i < len(data); i += 2306 {
			cell := int(binary.LittleEndian.Uint16(data[i:]))
			require(t, cell < 288 && !seen[cell], "duplicate or hidden cell")
			seen[cell] = true
		}
		if len(seen) == 288 {
			r.Lock()
			f.SampleMs++
			send(t, r, f)
			r.Unlock()
			poll["echo"] = 2
			ws.WriteJSON(poll)
		}
	}
	require(t, len(seen) == 288 && count == 7, "incomplete pack")
	r.Lock()
	defer r.Unlock()
	require(t, r.interval.PackFrames == 7 && r.interval.PackBytes > 0 && int64(r.interval.PackBytes) == r.interval.PictureBytes, "traffic accounting")
}
func TestPackPriorities(t *testing.T) {
	s := &scan{X: 8, Z: 8, Cells: strings.Repeat(".", 55*55), Pictures: []picture{{ID: 1, X: 17}, {ID: 2}}}
	var p picturePack
	p.plan("r", 4, s)
	require(t, p.queue[0].id == 2, "near terrain should win")
	for _, part := range p.queue {
		for _, cell := range part.cells {
			part.marked[cell] = part.id
		}
	}
	s.Pictures[0].ID = 7
	p.plan("r", 4, s)
	require(t, len(p.queue) == 0, "known cells belong to the delta path")
	p.plan("r", 9, s)
	require(t, len(p.queue) > 0, "assignment must reset cache")
}

func TestStagingMapWindow(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	r := s.game(token())
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	f.Retain = []int{1, 2}
	f.SampleMs = 10
	f.Pawns[0].View = []byte(fmt.Sprintf(`{"x":17,"z":25,"cells":"%s","pictures":[{"id":1,"x":0,"z":17},{"id":2,"x":17,"z":17}]}`, strings.Repeat(".", 35*35)))
	send(t, r, f)
	key := join(r, "Planner")
	confirm(r, key)
	r.draw()
	for _, id := range f.Retain {
		r.pictures[id] = make([]byte, 408*408*4)
	}
	h := httptest.NewServer(s)
	defer h.Close()
	s.origin = h.URL
	s.host = strings.TrimPrefix(h.URL, "http://")
	dial := websocket.Dialer{EnableCompression: true, Subprotocols: []string{"va.pack.v1"}}
	ws, _, err := dial.Dial("ws://"+s.host+"/ws?lobby="+r.code+"&test=1", http.Header{"Origin": {h.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err = ws.WriteJSON(object{"action": "poll", "key": key, "pack": true, "echo": 1}); err != nil {
		t.Fatal(err)
	}
	// Withhold all packet ACKs to model the first long-distance round trip.
	count, cells := 0, 0
	for cells < 578 {
		kind, data, e := ws.ReadMessage()
		if e != nil {
			t.Fatal(e)
		}
		if kind == websocket.BinaryMessage {
			count++
			cells += (len(data) - 8) / 2306
		}
	}
	require(t, cells == 578 && count > 10 && count <= 16, "staging burst size")
	t.Logf("staging sent %d cells in %d packets before first ACK", cells, count)
}

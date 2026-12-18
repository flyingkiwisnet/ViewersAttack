package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestHostOrders(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	secret := token()
	r := s.game(secret)
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	send(t, r, f)
	key := join(r, "Scout")
	confirm(r, key)
	f.Phase = "assault"
	send(t, r, f)
	p := r.players[key]
	p.pending = &order{Number: 1, Action: "move"}
	p.sent = 1
	require(t, send(t, r, f)[0].Order != nil, "HTTP fallback lost order")
	h := httptest.NewServer(s)
	defer h.Close()
	s.host = strings.TrimPrefix(h.URL, "http://")
	url := "ws://" + s.host + "/ws?control=1"
	headers := http.Header{"X-Va-Game": {secret}, "X-Va-Session": {f.Game}, "X-Va-Raid": {"old"}}
	_, resp, err := websocket.DefaultDialer.Dial(url, headers)
	require(t, err != nil && resp != nil && resp.StatusCode == 409, "accepted stale raid")
	headers.Set("X-VA-Raid", f.Raid)
	headers.Set("Origin", h.URL)
	_, resp, err = websocket.DefaultDialer.Dial(url, headers)
	require(t, err != nil && resp != nil && resp.StatusCode == 403, "accepted browser origin")
	headers.Del("Origin")
	ws, _, err := websocket.DefaultDialer.Dial(url, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(time.Second))
	var packet struct {
		Raid   string
		Orders []lease
	}
	if err = ws.ReadJSON(&packet); err != nil {
		t.Fatal(err)
	}
	require(t, packet.Raid == f.Raid && len(packet.Orders) == 1 && packet.Orders[0].Order.Number == 1, "wrong dispatch")
	a := controlAck{1, 1, "Moving"}
	if err = ws.WriteJSON([]controlAck{{1, 2, "stale"}, a, a}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); ; {
		r.Lock()
		ok := p.pending == nil
		r.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ack timed out")
		}
		time.Sleep(time.Millisecond)
	}
	r.Lock()
	defer r.Unlock()
	require(t, p.quickAck == a && r.interval.ControlAck == 1, "duplicate or stale ack")
	f.Pawns[0].Ack = 1
	send(t, r, f)
	require(t, p.summary.Orders == 1, "counted twice")
}

func TestCarryVisibilityAndRepair(t *testing.T) {
	r := newRoom("test", "")
	d := &deltaInfo{ancestors: [32]int{1}}
	d.changed[145] = 1
	r.patches = map[int]*deltaInfo{2: d}
	b := picturePack{smart: true, revisions: true}
	v := &scan{X: 8, Z: 8, Cells: "...?...?.", Pictures: []picture{{ID: 1}}}
	b.plan("r", 1, v)
	marked := b.terrain[[2]int{}]
	mask := [11]int{1}
	for _, i := range []int{143, 144, 145, 161} {
		marked[i] = 1
		mask[1+i/30] |= 1 << (i % 30)
	}
	marked[127] = 1
	b.receipt(viewerMessage{FastCache: true, CachePawn: 1, input: input{Raid: "r"}, Confirmed: [][11]int{mask}})
	v.Pictures[0].ID = 2
	changes := b.carry(r, v)
	require(t, len(changes) == 1 && marked[144] == 2 && marked[143] == 1 && marked[145] == 1 && marked[161] == 1 && marked[127] == 1, "carried hidden, changed or unconfirmed cell")
	b.receipt(viewerMessage{FastCache: true, CachePawn: 1, input: input{Raid: "r"}, Repair: []int{2}})
	require(t, marked[144] == 0, "repair didn't clear optimistic marker")
}

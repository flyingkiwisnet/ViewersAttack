package main

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type controlAck struct {
	Pawn, Number int
	Result       string
}

// The host socket accelerates existing leases. Only /game can create or renew them.
func (s *server) control(w http.ResponseWriter, c *http.Request) {
	if c.Method != "GET" || c.Header.Values("Origin") != nil || !websocket.IsWebSocketUpgrade(c) {
		w.WriteHeader(403)
		return
	}
	session, raid := c.Header.Get("X-VA-Session"), c.Header.Get("X-VA-Raid")
	r := s.game(c.Header.Get("X-VA-Game"))
	if r == nil || session == "" || raid == "" {
		w.WriteHeader(403)
		return
	}
	valid := func() bool {
		return r.live() && r.game.Game == session && r.game.Raid == raid && time.Since(s.started).Milliseconds()+1-r.seen <= 2500
	}
	r.Lock()
	ok := valid()
	r.Unlock()
	if !ok {
		w.WriteHeader(409)
		return
	}
	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		w.WriteHeader(503)
		return
	}
	up := websocket.Upgrader{HandshakeTimeout: 3 * time.Second}
	ws, err := up.Upgrade(w, c, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(32768)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			ws.SetReadDeadline(time.Now().Add(5 * time.Second))
			var receipts []controlAck
			if ws.ReadJSON(&receipts) != nil || len(receipts) > 128 {
				return
			}
			r.Lock()
			if !valid() {
				r.Unlock()
				return
			}
			now := time.Since(s.started).Milliseconds() + 1
			for _, a := range receipts {
				if len(a.Result) > 512 || a.Pawn == 0 {
					continue
				}
				for _, p := range r.players {
					if p.pawn != a.Pawn || p.pending == nil || p.pending.Number != a.Number {
						continue
					}
					r.ack(now, max(0, now-p.sent))
					r.interval.ControlAck++
					p.pending = nil
					p.quickAck = a
					if r.game.Report == nil && p.summary != nil {
						p.summary.Orders++
					}
					break
				}
			}
			r.Unlock()
		}
	}()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	sent := map[int]int{}
	var last time.Time
	for {
		select {
		case <-r.done:
			return
		case <-done:
			return
		case <-ticker.C:
		}
		r.Lock()
		if !valid() {
			r.Unlock()
			return
		}
		var orders []lease
		now := time.Since(s.started).Milliseconds() + 1
		for _, p := range r.players {
			if p.pending == nil || p.away || p.pawn == 0 || !r.playingFor(p) || now-p.sent > 2000 || p.pending.Number <= sent[p.pawn] {
				continue
			}
			o := *p.pending
			sent[p.pawn] = o.Number
			orders = append(orders, lease{p.pawn, p.name, &o, p.sound})
		}
		r.interval.ControlSent += len(orders)
		r.Unlock()
		if len(orders) == 0 && time.Since(last) < time.Second {
			continue
		}
		last = time.Now()
		ws.SetWriteDeadline(last.Add(time.Second))
		if ws.WriteJSON(object{"raid": raid, "orders": orders}) != nil {
			return
		}
	}
}

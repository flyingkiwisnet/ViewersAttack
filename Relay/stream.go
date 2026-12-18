package main

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// Count compressed bytes including framing, excluding the HTTP handshake.
type meter struct {
	net.Conn
	bytes atomic.Int64
}

func (m *meter) Write(b []byte) (int, error) {
	n, e := m.Conn.Write(b)
	m.bytes.Add(int64(n))
	return n, e
}

type upgradeWriter struct {
	http.ResponseWriter
	conn *meter
}

func (w *upgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, b, e := http.NewResponseController(w.ResponseWriter).Hijack()
	if e != nil {
		return nil, nil, e
	}
	w.conn = &meter{Conn: c}
	return w.conn, b, nil
}

type coverageSample struct{ SpriteHits, AgeMs, PaintMax, PaintMiss, ViewCells, ViewBlank, StaleCells, Instant, Visible, Blank, Unpublished, HttpErrors, Limited, BaseMiss, CacheDecoded, CacheMiss int }
type viewerMessage struct {
	EffectDelta                    bool
	ViewPatch                      bool
	TerrainV4                      bool
	Quick, ReceiptOnly             bool
	SectionCache, FastCache, Sharp bool
	CachePawn                      int
	Installed, Repair              []int
	Confirmed                      [][11]int
	Coverage                       *coverageSample
	input
	Echo            int64
	Pack, ViewDelta bool
	PackAck         uint32
}

func (s *server) stream(w http.ResponseWriter, c *http.Request, r *room, user account) {
	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		w.WriteHeader(503)
		return
	}
	if c.URL.Query().Get("terrain") == "4" {
		s.terrainStream(w, c, r, user)
		return
	}
	up := websocket.Upgrader{Subprotocols: []string{"va.pack.v3", "va.pack.v2", "va.pack.v1"}, EnableCompression: true, HandshakeTimeout: 3 * time.Second}
	wrapped := &upgradeWriter{ResponseWriter: w}
	ws, err := up.Upgrade(wrapped, c, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	wrapped.conn.bytes.Store(0)
	ws.SetReadLimit(16 << 10)
	var ack atomic.Uint32
	var pack picturePack
	var views viewHistory
	var history scanHistory
	var effects effectHistory
	var effectDelta bool
	var usePatch bool
	var compact, local, smart, quick, terrain bool
	enabled := false
	incoming := make(chan viewerMessage, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		window := time.Now()
		count := 0
		for {
			ws.SetReadDeadline(time.Now().Add(4 * time.Second))
			var msg viewerMessage
			kind, reader, e := ws.NextReader()
			if e != nil || kind != websocket.TextMessage {
				return
			}
			if time.Since(window) >= time.Second {
				count = 0
				window = time.Now()
			}
			count++
			if count > 55 {
				return
			}
			raw, e := io.ReadAll(io.LimitReader(reader, (16<<10)+1))
			if e != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &msg) != nil {
				return
			}
			if msg.PackAck != 0 {
				ack.Store(msg.PackAck)
				continue
			}
			select {
			case incoming <- msg:
			default:
				return
			}
		}
	}()
	// One writer, no queue of snapshots. A slow write skips intermediate scans.
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	pace := time.NewTicker(15 * time.Millisecond)
	window := uint32(10)
	defer pace.Stop()
	var poll input
	var last time.Time
	var received time.Time
	for {
		var q input
		var echo int64
		var cachePawn int
		var push, sharp bool
		var coverage *coverageSample
		select {
		case <-r.done:
			return
		case <-done:
			return
		case <-pace.C:
			if enabled && len(incoming) == 0 && (len(pack.queue) > 0 || pack.local && time.Now().After(pack.ahead.next)) && time.Since(received) < 3500*time.Millisecond {
				if err := pack.send(ws, wrapped.conn, r, poll.Key, user, &ack, window); err != nil {
					return
				}
			}
			continue
		case msg := <-incoming:
			if len(msg.Installed) > 48 || len(msg.Confirmed) > 96 || len(msg.Repair) > 64 {
				return
			}
			if msg.ReceiptOnly {
				if quick {
					pack.receipt(msg)
				}
				continue
			}
			cachePawn = msg.CachePawn
			terrain = msg.TerrainV4 && ws.Subprotocol() == "va.pack.v3"
			quick = msg.Quick
			smart = msg.FastCache && msg.SectionCache
			pack.smart = smart
			pack.receipt(msg)
			compact = msg.ViewDelta
			usePatch = msg.ViewPatch
			effectDelta = msg.EffectDelta && usePatch && compact
			local = msg.SectionCache && ws.Subprotocol() == "va.pack.v3"
			enabled = msg.Pack && ws.Subprotocol() != ""
			q = msg.input
			coverage = msg.Coverage
			sharp = msg.Sharp
			if q.Key == "" || (poll.Key != "" && poll.Key != q.Key) || (poll.Key == "" && q.Action != "poll") {
				return
			}
			received = time.Now()
			echo = msg.Echo
			poll.Key, poll.Action, poll.Sound, poll.PingMs = q.Key, "poll", q.Sound, q.PingMs
		case <-ticker.C:
			if poll.Key == "" {
				continue
			}
			if time.Since(received) > 3500*time.Millisecond {
				return
			}
			q = poll
			push = true
		}
		if user.ID != "" {
			current, e := s.auth.current(c)
			if e != nil || current.ID != user.ID {
				return
			}
			user = current
		}
		r.Lock()
		if echo == 0 && q.Action == "poll" && time.Since(last) < 250*time.Millisecond &&
			(poll.KnownPawn == 0 || (r.demo == nil && r.game.SampleMs == poll.KnownSample && r.game.Raid == poll.Raid)) {
			r.Unlock()
			continue
		}
		if r.isClosed() {
			r.Unlock()
			return
		}
		if r.gameHash == "" {
			r.touched.Store(time.Now().Unix())
		}
		r.tick(time.Since(s.started).Milliseconds() + 1)
		var seen int64
		if push {
			p := r.players[q.Key]
			if p == nil || p.subject != user.ID || p.away {
				r.Unlock()
				return
			}
			seen = p.seen
		}
		q.KnownSample, q.KnownPawn = poll.KnownSample, poll.KnownPawn
		v4 := enabled && terrain && r.live() && r.game.TerrainV4
		if pp := r.players[q.Key]; pp != nil && pp.subject == user.ID && !push {
			if pp.wantTerrain && !terrain && enabled && r.game.TerrainV4 && pp.graphicsPawn() != 0 {
				r.interval.fallback++
			}
			pp.wantTerrain = v4
			if v4 && pp.graphicsPawn() != 0 && pp.graphicsPawn() == cachePawn && q.Raid == r.game.Raid {
				pp.bufferPawn = cachePawn
				pp.bufferAt = r.now
				pp.bufferRaid = q.Raid
				pp.sharp = sharp
			}
		}
		if v4 {
			pack.queue = nil
			pack.local = false
		}
		if !v4 && !push && q.Raid == r.game.Raid && r.game.Phase == "staging" {
			if pp := r.players[q.Key]; pp != nil && pp.subject == user.ID && pp.graphicsPawn() == pack.pawn && smart && pack.pawn != 0 {
				pp.bufferPawn = pack.pawn
				pp.bufferAt = r.now
				pp.bufferRaid = q.Raid
				pp.installed = maps.Clone(pack.ahead.installed)
				pp.sharp = sharp
			}
		}
		q.compactEffects = effectDelta && r.live()
		out := r.view(q, user)
		if echo != 0 {
			out["echo"] = echo
		}
		poll.KnownSample, poll.KnownPawn, poll.Raid = 0, 0, r.game.Raid
		if p := r.players[q.Key]; p != nil && p.subject == user.ID {
			if a := r.byID[p.graphicsPawn()]; a != nil {
				if v := coverage; p.pawn != 0 && v != nil && q.Raid == r.game.Raid && q.KnownPawn == a.ID && v.Visible > 0 && v.Visible <= 65536 && v.Unpublished >= 0 && v.Unpublished <= v.Blank && v.Blank <= v.Visible {
					r.interval.CoverageSamples++
					r.interval.spriteHits += max(0, min(v.SpriteHits, 65536))
					if v.AgeMs > 0 && v.AgeMs < 60000 {
						d := r.interval.delivery()
						if len(d.viewer) < 4096 {
							d.viewer = append(d.viewer, v.AgeMs)
						}
					}
					r.interval.PaintMax = max(r.interval.PaintMax, min(60000, v.PaintMax))
					r.interval.PaintMiss += max(0, min(65536, v.PaintMiss))
					r.interval.ViewCells += max(0, min(v.ViewCells, v.Visible))
					r.interval.ViewBlank += max(0, min(v.ViewBlank, v.ViewCells, v.Visible))
					r.interval.StaleCells += max(0, min(v.StaleCells, v.Visible))
					r.interval.Instant += max(0, min(v.Instant, 65536))
					r.interval.Visible += v.Visible
					r.interval.Blank += v.Blank
					r.interval.Unpublished += v.Unpublished
					r.interval.ViewErrors += max(0, min(1000, v.HttpErrors))
					r.interval.ViewLimited += max(0, min(1000, v.Limited))
					r.interval.BaseMiss += max(0, min(65536, v.BaseMiss))
					r.interval.CacheDecoded += max(0, min(65536, v.CacheDecoded))
					r.interval.CacheMiss += max(0, min(65536, v.CacheMiss))
				}
				poll.KnownPawn = a.ID
				if a.View != nil {
					poll.KnownSample = r.game.SampleMs
				}
			}
			// A server push is not proof that the browser is still alive.
			if push {
				p.seen = seen
			}
		}
		var sight *scan
		if enabled && r.live() && !r.stalled() && poll.KnownPawn != 0 {
			sight = r.byID[poll.KnownPawn].sight
			if sight != nil {
				out["precache"] = true
				if ws.Subprotocol() == "va.pack.v3" {
					out["revisionPush"] = true
				}
			}
		}
		if v4 && sight != nil {
			out["terrainV4"] = true
		}
		if a, _ := out["pawn"].(*pawn); !v4 && a != nil && quick && local && smart && sight != nil && pack.raid == poll.Raid && pack.pawn == a.ID && out["sameView"] != true {
			if masks := pack.carry(r, sight); len(masks) > 0 {
				out["carry"] = masks
			}
		}
		// Only active game pawn snapshots are immutable after unlocking.
		// Marshal mutable summaries and demo state under the room lock.
		var data []byte
		var e error
		delta := false
		saved := 0
		if a, _ := out["pawn"].(*pawn); compact && a != nil && r.live() && out["summary"] == nil {
			r.Unlock()
			if usePatch {
				views = viewHistory{}
				effects.send(a, out, &history)
				delta, saved = history.reduce(a, out)
			} else {
				history.base = nil
				effects = effectHistory{}
				delta = views.compact(out)
			}
			data, e = json.Marshal(out)
		} else {
			views = viewHistory{}
			history.base = nil
			effects = effectHistory{}
			data, e = json.Marshal(out)
			r.Unlock()
		}
		if e != nil {
			return
		}
		if ws.Subprotocol() == "va.pack.v3" {
			if window != 24 {
				window = 24
				pace.Reset(8 * time.Millisecond)
			}
		} else if sight != nil && out["phase"] == "staging" {
			if window != 16 {
				window = 16
				pace.Reset(10 * time.Millisecond)
			}
		} else if window != 10 {
			window = 10
			pace.Reset(15 * time.Millisecond)
		}
		if sight == nil {
			pack.queue = nil
		}
		if poll.KnownPawn == 0 {
			pack = picturePack{sent: pack.sent}
		}
		last = time.Now()
		ws.SetWriteDeadline(last.Add(2 * time.Second))
		ws.EnableWriteCompression(len(data) > 1024)
		if ws.WriteMessage(websocket.TextMessage, data) != nil {
			return
		}
		r.Lock()
		if payload, ok := out["effectData"].([]byte); ok {
			d := &r.interval.delivery().combat
			if payload[0] == 0 {
				d.seeds++
			} else {
				d.patches++
			}
			d.viewerBytes += int64(len(payload))
		}
		r.interval.StreamFrames++
		if saved > 0 {
			r.interval.stateCopies++
			r.interval.stateSaved += saved
		}
		if out["viewSeed"] != nil {
			r.interval.stateSeeds++
		}
		if delta {
			r.interval.ViewerDeltas++
		}
		r.record(r.now, "/viewer", int(wrapped.conn.bytes.Swap(0)))
		r.Unlock()
		if !v4 && sight != nil && (out["sameView"] != true || pack.pawn != poll.KnownPawn || pack.raid != poll.Raid) {
			pack.revisions = ws.Subprotocol() == "va.pack.v3"
			pack.local = local
			pack.smart = smart
			pack.plan(poll.Raid, poll.KnownPawn, sight)
		}
		if out["expired"] == true {
			return
		}
	}
}

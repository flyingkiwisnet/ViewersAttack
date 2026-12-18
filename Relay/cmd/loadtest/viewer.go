package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"viewersattack/relay/internal/viewpatch"
)

type state struct {
	EffectData                                                       []byte
	ViewPatch                                                        []byte
	ViewSeed                                                         string
	TerrainV4                                                        bool
	StateAgeMs                                                       int64
	Carry                                                            [][12]int
	ViewKeep                                                         []string
	Key, Raid, Phase, Decision                                       string
	Full, Blocked, Expired, Open, Paused, Pending, Stalled, SameView bool
	Sequence                                                         int
	SampleMs, Echo                                                   int64
	Pawn, Preview                                                    *pawn
}
type pawn struct {
	ID, Ack int
	Result  string
	View    *scan
}
type contact struct {
	ID, X, Z   int
	Side, Kind string
}
type scan struct {
	X, Z, Bearings int
	Cells          string
	Airborne       bool
	Contacts       []contact
	Pictures       []picture
}
type command struct {
	Action       string
	Target, X, Z int
}
type bot struct {
	lobby
	*stats
	name, key, raid        string
	assignedID, waitingAck int
	confirmed              bool
	brain                  brain
	retreat                withdrawal
	art                    cache
}

func (b *bot) run(ctx context.Context) error {
	data, _, err := b.request(ctx, "/viewer", map[string]string{"action": "join", "name": b.name})
	if err != nil {
		return err
	}
	var initial state
	if err = json.Unmarshal(data, &initial); err != nil {
		return err
	}
	if initial.Key == "" {
		return errors.New("lobby full or join refused")
	}
	b.key = initial.Key
	defer func() {
		if b.assignedID != 0 {
			b.active.Add(-1)
		}
		leave, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_, _, err := b.request(leave, "/viewer", map[string]string{"action": "leave", "key": b.key})
		if err != nil {
			fmt.Println(b.name, "leave failed, waiting for relay expiry:", err)
		}
	}()
	if initial.Blocked {
		return errors.New("guest blocked by host")
	}
	b.joined.Add(1)
	b.art.init()
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
			b.reconnects.Add(1)
		}
		err = b.session(ctx)
		if err == nil {
			b.finished.Add(1)
			return nil
		}
		if errors.Is(err, errDenied) || ctx.Err() != nil {
			break
		}
	}
	return err
}

var errDenied = errors.New("guest session expired or blocked")

func (b *bot) session(ctx context.Context) error {
	d := websocket.Dialer{Subprotocols: []string{"va.pack.v3", "va.pack.v2"}, HandshakeTimeout: 6 * time.Second, EnableCompression: true}
	ws, _, err := d.DialContext(ctx, "ws"+strings.TrimPrefix(b.origin, "http")+"/ws"+b.query, http.Header{"Origin": []string{b.origin}})
	if err != nil {
		return err
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(4 << 20)
	b.online.Add(1)
	defer b.online.Add(-1)
	write := func(msg any) error { ws.SetWriteDeadline(time.Now().Add(2 * time.Second)); return ws.WriteJSON(msg) }
	last := time.Now()
	ping := int64(0)
	if err = write(map[string]any{"key": b.key, "action": "poll", "viewDelta": true, "viewPatch": true, "effectDelta": true, "terrainV4": !*useTerrainV3, "pack": true, "quick": true, "fastCache": true, "sectionCache": true, "echo": last.UnixMilli()}); err != nil {
		return err
	}
	var previous state
	var lastScan []byte
	var effects map[uint16]bool
	var feed *bulkFeed
	var retryAt time.Time
	retries := 0
	disabled := *useTerrainV3
	defer func() {
		if feed != nil {
			feed.cancel()
		}
	}()
	var nextReady, lastReceipt, nextRefresh time.Time
	for {
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		kind, raw, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		if kind == websocket.BinaryMessage {
			if len(raw) < 8 {
				return errors.New("short graphics pack")
			}
			seq := binary.LittleEndian.Uint32(raw)
			id := int(binary.LittleEndian.Uint32(raw[4:]))
			b.art.push(id, raw[8:], true, b.stats, ws.Subprotocol() == "va.pack.v3")
			if seq%4 == 0 {
				if err = write(map[string]uint32{"packAck": seq}); err != nil {
					return err
				}
			}
			continue
		}
		var st state
		if err = json.Unmarshal(raw, &st); err != nil {
			return err
		}
		if st.Expired || st.Blocked {
			return errDenied
		}
		now := time.Now()
		if st.Echo > 0 {
			ping = max(0, now.UnixMilli()-st.Echo)
		}
		if st.ViewSeed != "" || st.ViewPatch != nil {
			if st.Pawn == nil {
				return errors.New("missing view owner")
			}
			if st.ViewSeed != "" {
				lastScan = []byte(st.ViewSeed)
			} else {
				if previous.Raid != st.Raid || previous.Pawn == nil || previous.Pawn.ID != st.Pawn.ID {
					return errors.New("wrong view owner")
				}
				lastScan, err = viewpatch.Apply(lastScan, st.ViewPatch)
				if err != nil {
					return err
				}
			}
			if err = json.Unmarshal(lastScan, &st.Pawn.View); err != nil {
				return err
			}
		}
		if st.SameView && st.Pawn != nil && previous.Pawn != nil && st.Raid == previous.Raid && previous.Pawn.ID == st.Pawn.ID {
			st.Pawn.View = previous.Pawn.View
		}
		if len(st.ViewKeep) > 0 {
			if st.Pawn == nil || st.Pawn.View == nil || previous.Pawn == nil || previous.Pawn.View == nil || st.Raid != previous.Raid || st.Pawn.ID != previous.Pawn.ID {
				return errors.New("missing view baseline")
			}
			for _, k := range st.ViewKeep {
				switch k {
				case "cells":
					st.Pawn.View.Cells = previous.Pawn.View.Cells
				case "contacts":
					st.Pawn.View.Contacts = previous.Pawn.View.Contacts
				case "pictures":
					st.Pawn.View.Pictures = previous.Pawn.View.Pictures
				}
			}
		}
		if data := st.EffectData; data != nil {
			if st.Pawn == nil || st.Pawn.View == nil || len(data)%8 != 1 || data[0] > 1 {
				return errors.New("bad effect frame")
			}
			if data[0] == 0 {
				effects = make(map[uint16]bool)
			} else if effects == nil || previous.Raid != st.Raid || previous.Pawn == nil || previous.Pawn.ID != st.Pawn.ID {
				return errors.New("missing effect baseline")
			}
			for i := 1; i < len(data); i += 8 {
				id := binary.LittleEndian.Uint16(data[i:])
				if binary.LittleEndian.Uint32(data[i+2:]) == 0 && binary.LittleEndian.Uint16(data[i+6:]) == 0 {
					delete(effects, id)
				} else {
					effects[id] = true
				}
			}
			for id := range effects {
				if int(id) >= len(st.Pawn.View.Cells) || st.Pawn.View.Cells[id] == '?' {
					return errors.New("hidden effect")
				}
			}
		}
		previous = st
		if b.raid != "" && st.Raid != b.raid {
			return nil
		}
		if (st.Decision == "ready" || st.Pawn != nil) && !b.confirmed {
			b.confirmed = true
			b.ready.Add(1)
		}
		if st.Pawn != nil && b.assignedID == 0 {
			b.assignedID = st.Pawn.ID
			b.assigned.Add(1)
			b.active.Add(1)
			b.brain.next = now.Add(time.Duration(200+rand.IntN(900)) * time.Millisecond)
		}
		if st.Pawn == nil && (b.assignedID != 0 || b.raid != "" && st.Decision == "" && !st.Open) {
			return nil
		}
		if st.Pawn != nil && b.waitingAck > 0 && st.Pawn.Ack >= b.waitingAck {
			b.acks.Add(1)
			b.waitingAck = 0
		}
		subject := st.Pawn
		if subject == nil {
			subject = st.Preview
		}
		if feed != nil && (!st.TerrainV4 || subject == nil || subject.ID != feed.pawn || st.Raid != feed.raid) {
			feed.cancel()
			feed = nil
			b.art.bulk = false
		}
		if subject != nil && subject.View != nil && st.TerrainV4 && !disabled {
			if feed == nil && !now.Before(retryAt) {
				if b.art.pawn != subject.ID || retries == 0 {
					b.art.init()
					b.art.pawn = subject.ID
				}
				b.art.bulk = true
				feed = startFeed(ctx, b.lobby, b.key, st.Raid, subject.ID, retries > 0)
			}
			if feed != nil && !b.drainFeed(feed) {
				feed.cancel()
				feed = nil
				retries++
				disabled = retries > 2
				retryAt = now.Add(time.Duration(350*retries+rand.IntN(200)) * time.Millisecond)
				// Keep rendered cells and sprites during the retry. New sockets
				// always start with an empty set of acknowledged terrain slots.
				b.art.bulk = !disabled
				b.art.sections = map[int][]byte{}
			}
		}
		if subject != nil && subject.View != nil && (!st.SameView || b.art.current == nil || !now.Before(nextRefresh)) {
			nextRefresh = now.Add(300 * time.Millisecond)
			b.art.v3 = ws.Subprotocol() == "va.pack.v3"
			b.art.update(ctx, b, st.Raid, subject, now, st.Carry)
		}
		order := command{Action: "poll"}
		playing := st.Pawn != nil && st.Phase == "assault" && !st.Paused && !st.Stalled
		b.retreat.advance(now, playing)
		if st.Open && st.Decision == "" && !b.confirmed && now.After(nextReady) {
			b.raid = st.Raid
			order.Action = "ready"
			nextReady = now.Add(time.Second)
		} else if playing && st.Pawn.View != nil && !st.Pending && !st.Pawn.View.Airborne {
			if b.withdrawNow.Load() || b.withdrawAfter > 0 && b.retreat.active >= b.withdrawAfter {
				order = b.retreat.choose(st.Pawn)
				if order.Action == "release" {
					b.returned.Add(1)
					fmt.Println(b.name, "could not complete withdrawal. Releasing to AI:", st.Pawn.Result)
					return nil // run's deferred leave releases the pawn
				}
			} else {
				order = b.brain.choose(st.Pawn, now)
			}
		}
		if order.Action == "poll" && now.Sub(last) < 900*time.Millisecond {
			if st.Pawn != nil && st.Pawn.View != nil && b.art.v3 && now.Sub(lastReceipt) >= 200*time.Millisecond {
				msg := map[string]any{"receiptOnly": true, "fastCache": true, "raid": st.Raid}
				b.art.receipt(msg, st.Pawn, nil)
				if err = write(msg); err != nil {
					return err
				}
				lastReceipt = now
			}
			continue
		}
		last = now
		lastReceipt = now
		msg := map[string]any{"key": b.key, "raid": st.Raid, "action": order.Action, "terrainV4": !disabled, "viewDelta": true, "viewPatch": true, "effectDelta": true, "pack": true, "quick": true, "fastCache": true, "sectionCache": true, "echo": now.UnixMilli(), "pingMs": ping, "number": st.Sequence + 1, "target": order.Target, "x": order.X, "z": order.Z}
		if subject != nil && subject.View != nil {
			c := b.art.coverage(subject.View)
			b.art.receipt(msg, subject, c)
			if st.Pawn != nil {
				if st.StateAgeMs > 0 && ping > 0 {
					c["ageMs"] = int(st.StateAgeMs + ping/2)
				}
				msg["coverage"] = c
			}
			if st.Phase == "staging" {
				msg["loadedPawn"] = -1
				if c["visible"] > 0 && c["blank"]*20 <= c["visible"] {
					msg["loadedPawn"] = subject.ID
				}
			}
		}
		if err = write(msg); err != nil {
			return err
		}
		switch order.Action {
		case "withdraw":
			b.withdrawals.Add(1)
			b.waitingAck = st.Sequence + 1
		case "move":
			b.moves.Add(1)
			b.waitingAck = st.Sequence + 1
		case "attack":
			b.attacks.Add(1)
			b.waitingAck = st.Sequence + 1
		}
	}
}

type brain struct {
	target        int
	next, present time.Time
	heading       float64
	lastX, lastZ  int
}

func (a *brain) choose(p *pawn, now time.Time) command {
	v := p.View
	poll := command{Action: "poll"}
	if now.Before(a.next) {
		return poll
	}
	a.next = now.Add(time.Duration(1200+rand.IntN(1500)) * time.Millisecond)
	best, id := math.MaxInt, 0
	for _, c := range v.Contacts {
		if c.Side != "enemy" || c.ID == 0 {
			continue
		}
		score := (c.X-v.X)*(c.X-v.X) + (c.Z-v.Z)*(c.Z-v.Z)
		if c.Kind == "Colonist" {
			score -= 100000
		}
		if c.ID == a.target {
			score -= 200000
		}
		if score < best {
			best = score
			id = c.ID
		}
	}
	if id != 0 {
		if id == a.target && (strings.HasPrefix(p.Result, "Firing at ") || strings.HasPrefix(p.Result, "Melee attacking ") || strings.HasPrefix(p.Result, "Moving into range of ")) {
			if now.After(a.present) {
				a.present = now.Add(6 * time.Second)
				return command{Action: "present"}
			}
			return poll
		}
		a.target = id
		return command{Action: "attack", Target: id}
	}
	a.target = 0
	// Only the viewer's visible grid and approximate streamer bearings are available.
	if v.Bearings != 0 {
		var sectors []int
		for i := 0; i < 16; i++ {
			if v.Bearings&(1<<i) != 0 {
				sectors = append(sectors, i)
			}
		}
		a.heading = float64(sectors[rand.IntN(len(sectors))]) * math.Pi / 8
	} else if a.heading == 0 {
		a.heading = rand.Float64() * 2 * math.Pi
	}
	if a.lastX == v.X && a.lastZ == v.Z {
		a.heading += math.Pi * (rand.Float64() + 0.5)
	}
	a.lastX, a.lastZ = v.X, v.Z
	a.heading += rand.Float64()*.9 - .45
	n := int(math.Sqrt(float64(len(v.Cells))))
	if n*n != len(v.Cells) {
		return poll
	}
	highest := -math.MaxFloat64
	for i, c := range v.Cells {
		if c != '.' && c != 'T' {
			continue
		}
		dx, dz := i%n-n/2, n/2-i/n
		if dx*dx+dz*dz > 100 || dx == 0 && dz == 0 {
			continue
		}
		score := float64(dx)*math.Sin(a.heading) + float64(dz)*math.Cos(a.heading) + rand.Float64()*3
		if score > highest {
			highest = score
			poll = command{Action: "move", X: v.X + dx, Z: v.Z + dz}
		}
	}
	return poll
}

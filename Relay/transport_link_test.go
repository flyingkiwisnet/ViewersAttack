package main

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Real loopback WebSocket. Replay only part of the sequence as would happen
// with coalescing or reconnection. No route is installed on the actual relay.
func TestTransportCoalescing(t *testing.T) {
	packets := benchRead(t, "combat_tiles-full")
	deltas := benchRead(t, "combat_tiles")
	if deltas[1].key <= 0 {
		t.Fatal("expected dependent frame")
	}
	if benchApply(newRoom("", ""), deltas[1], 2, "tiles") != 412 {
		t.Fatal("missing base was accepted")
	}

	r := newRoom("", "")
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ws, err := up.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(12 << 20)
		for {
			kind, body, err := ws.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage || len(body) < 5 {
				return
			}
			seq := int(binary.LittleEndian.Uint32(body))
			r.Lock()
			status := benchApply(r, benchPacket{key: -1, data: body[4:]}, seq, "tiles-full")
			accepted := int(r.game.Sequence)
			r.Unlock()
			if ws.WriteJSON([]int{status, accepted}) != nil {
				return
			}
		}
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	high := 0
	for _, batch := range [][]int{{1, 2, 6, 27, 32}, {34, 30, 34, 48, 64}} {
		ws, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		for _, seq := range batch {
			packet := binary.LittleEndian.AppendUint32(nil, uint32(seq))
			if err = ws.WriteMessage(websocket.BinaryMessage, append(packet, packets[seq-1].data...)); err != nil {
				t.Fatal(err)
			}
		}
		for _, seq := range batch {
			var reply []int
			if err = ws.ReadJSON(&reply); err != nil {
				t.Fatal(err)
			}
			want := []int{200, seq}
			if seq <= high {
				want = []int{204, high}
			} else {
				high = seq
			}
			if !slices.Equal(reply, want) {
				t.Fatalf("frame %d returned %v, expected %v", seq, reply, want)
			}
		}
		ws.Close()
	}
	srv.Close()
	if r.game.Sequence != 64 || r.interval.Stale != 2 {
		t.Fatal("sequence regression")
	}
	checkBenchViews(t, r, packets[63])
	damaged := packets[63]
	damaged.data = bytes.Clone(damaged.data[:len(damaged.data)/2])
	if benchApply(r, damaged, 65, "tiles-full") != 400 || r.game.Sequence != 64 {
		t.Fatal("truncated frame replaced valid view")
	}
}

// Virtual uplink, not a network speed test. Same byte budget and fixed
// propagation for all policies. Each seventh transmission takes an extra
// 180 ms to reach the relay. An ordered stream must wait behind it.
// Only replaceable snapshots are modelled, never commands or reports.
type arrival struct{ sample, at, ack int }

func modelLink(packets []benchPacket, mbps int, policy string) (accepted, stale, p50, p95 int) {
	const period = 75
	const duration = period * 64 * 5
	var flight, deliveries []arrival
	nextFree, lastArrival, sent := 0, 0, 0
	for tick := 0; tick < duration; tick += period {
		flight = slices.DeleteFunc(flight, func(a arrival) bool { return a.ack <= tick })
		if len(flight) >= 5 {
			continue
		}
		if strings.HasSuffix(policy, "latest") && nextFree >= tick+period {
			continue
		}
		size := len(packets[(tick/period)%len(packets)].data)
		sent++
		nextFree = max(tick, nextFree) + (size*8+mbps*1000-1)/(mbps*1000)
		at := nextFree + 100
		if sent%7 == 0 {
			at += 180
		}
		if strings.HasPrefix(policy, "ordered") {
			at = max(at, lastArrival)
		}
		lastArrival = at
		a := arrival{tick, at, at + 100}
		flight = append(flight, a)
		deliveries = append(deliveries, a)
	}
	slices.SortStableFunc(deliveries, func(a, b arrival) int { return a.at - b.at })
	latest := -1
	var ages []int
	for t := 0; t < duration; t += 5 {
		for len(deliveries) > 0 && deliveries[0].at <= t {
			if deliveries[0].sample <= latest {
				stale++
			} else {
				accepted++
				latest = deliveries[0].sample
			}
			deliveries = deliveries[1:]
		}
		if t >= 2000 {
			ages = append(ages, t-latest)
		}
	}
	slices.Sort(ages)
	return accepted, stale, ages[len(ages)/2], ages[len(ages)*95/100]
}

func TestTransportScheduling(t *testing.T) {
	for _, method := range []string{"current", "tiles-full"} {
		packets := benchRead(t, "combat_"+method)
		for _, rate := range []int{3, 6, 12} {
			for _, policy := range []string{"parallel", "ordered", "latest", "ordered-latest"} {
				a, s, p50, p95 := modelLink(packets, rate, policy)
				t.Logf("%-11s %2d Mbps %-9s %3d accepted %2d stale age p50 %d p95 %d ms", method, rate, policy, a, s, p50, p95)
				if a == 0 || strings.HasPrefix(policy, "ordered") && s != 0 {
					t.Fatal("invalid link simulation")
				}
			}
		}
	}
}

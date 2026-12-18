package main

import (
	"fmt"
	"testing"
)

func TestAdaptiveLoading(t *testing.T) {
	for _, pods := range []bool{false, true} {
		r := newRoom("", "")
		r.tick(100)
		r.prefs.Share = 100
		f := frameFor(10)
		f.Paused = true
		f.Adaptive = true
		f.Immediate = true
		f.PodsIncoming = pods
		var keys []string
		for i := 0; i < 10; i++ {
			keys = append(keys, join(r, fmt.Sprintf("Seat%d", i)))
		}
		send(t, r, f)
		for _, key := range keys {
			confirm(r, key)
		}
		send(t, r, f)
		require(t, r.deployment != nil && r.deployment.WaitMs == 15000 && r.briefing() == 0, "loading before scans")
		f.Armed = []int{1}
		for i := range f.Pawns {
			f.Pawns[i].View = []byte(fmt.Sprintf(`{"x":8,"z":8,"cells":".........","pictures":[{"id":21},{"id":22,"pawn":%d},{"id":23,"pawn":%d,"equipment":true}]}`, i+1, i+1))
		}
		f.Retain = []int{21, 22, 23}
		art := func(id, width int) upload {
			return upload{ID: id, Width: width, Compressed: packedPixels(make([]byte, width*width*4))}
		}
		f.Uploads = []upload{art(21, 408), art(22, 128)}
		send(t, r, f)
		require(t, r.deployment.Equipped == 9 && r.deployment.Terrain == 100 && r.deployment.Loaded == 0, "missing weapon")
		f.Uploads = []upload{art(23, 128)}
		load := func(key string) {
			r.view(input{Key: key, Raid: f.Raid, LoadedPawn: r.players[key].graphicsPawn(), order: order{Action: "poll"}}, account{})
		}
		for _, key := range keys[:8] {
			load(key)
		}
		send(t, r, f)
		f.Uploads = nil
		require(t, r.deployment.Loaded == 8 && r.deployment.WaitMs > 0, "under quorum")
		load(keys[8])
		send(t, r, f)
		require(t, r.deployment.Ready && r.briefing() == 5000, "planning after quorum")
		r.tick(1100)
		send(t, r, f)
		require(t, r.briefing() == 4000, "countdown restarted")
	}
}

func TestDeploymentDeadline(t *testing.T) {
	r := newRoom("", "")
	r.tick(1)
	r.prefs.Share = 100
	key := join(r, "Seat")
	f := frameFor(1)
	f.Adaptive = true
	send(t, r, f)
	confirm(r, key)
	r.deadline = r.now
	send(t, r, f)
	require(t, r.deployment.WaitMs == 0 && !r.deployment.Ready && r.loadUntil == 0, "preparation should not pause")
	f.Immediate = true
	f.Paused = true
	for i := 0; i <= 20; i++ {
		r.tick(1 + int64(i*1000))
		r.view(input{Key: key, order: order{Action: "poll"}}, account{})
		send(t, r, f)
		if i < 15 {
			require(t, r.deployment.WaitMs > 0, "timeout early")
		} else {
			require(t, r.deployment.TimedOut && r.briefing() == int64(20-i)*1000, "deadline or planning")
		}
	}
	f.Phase = "assault"
	f.Immediate = false
	f.Paused = false
	send(t, r, f)
	require(t, r.deployment == nil && r.briefing() == 0, "stale deployment")
}
func TestForwardPauseBound(t *testing.T) {
	for _, finish := range []bool{false, true} {
		r := newRoom("", "")
		r.tick(100)
		r.prefs.Share = 100
		r.prefs.AllowOne = true
		f := frameFor(1)
		f.Immediate = true
		f.Adaptive = true
		f.Paused = true
		key := join(r, "waiting")
		send(t, r, f)
		confirm(r, key)
		send(t, r, f)
		p := r.players[key]
		f.Pawns[0].View = []byte(`{"x":8,"z":8,"cells":".........","pictures":[{"id":21},{"id":22,"pawn":1}]}`)
		f.Retain = []int{21, 22, 23}
		f.Ahead = []picture{{ID: 23, X: 17}}
		r.pictures[21] = make([]byte, 408*408*4)
		r.pictures[22] = make([]byte, 128*128*4)
		r.pictures[23] = r.pictures[21]
		report := func(now int64) {
			r.tick(now)
			r.view(input{Key: key, Raid: f.Raid, LoadedPawn: 1, order: order{Action: "poll"}}, account{})
			p.bufferAt = now
			p.sharp = true
			p.bufferPawn = 1
			p.bufferRaid = f.Raid
			send(t, r, f)
		}
		report(100)
		require(t, r.briefing() == 5000, "briefing")
		for ms := int64(1100); ms <= 5100; ms += 1000 {
			report(ms)
		}
		require(t, r.deployment.WaitMs == 4000 && r.deployment.Buffered == 0, "missing corridor should extend pause")
		if finish {
			p.installed = map[int]bool{23: true}
		}
		report(6100)
		if finish {
			require(t, r.deployment.WaitMs == 0 && r.extraWait == 1000 && r.forwardReady == 1, "early release")
		} else {
			report(7100)
			report(8100)
			report(9100)
			require(t, r.deployment.WaitMs == 0 && r.extraWait == 4000, "hold exceeded cap")
		}
	}
}

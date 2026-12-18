package main

import "testing"

func TestIncomingPods(t *testing.T) {
	for _, immediate := range []bool{true, false} {
		r := newRoom("", "")
		r.tick(100)
		r.prefs.Share = 100
		one := join(r, "One")
		f := frameFor(3)
		f.Immediate, f.Paused, f.PodsIncoming = immediate, immediate, true
		send(t, r, f)
		require(t, r.open(), "ready at notification")
		confirm(r, one)
		if !immediate {
			r.deadline = r.now
		}
		reply, status := r.exchange(f)
		require(t, status == 200 && reply["preload"] == true && !r.open() && len(reply["leases"].([]lease)) == 0, "wait with private preload")
		if immediate {
			require(t, reply["readyCount"] == 1 && reply["readyMs"] == int64(0), "release pause")
		}
		f.Immediate = false
		r.tick(1400)
		require(t, len(send(t, r, f)) == 0 && r.players[one].decision == "ready", "still waiting")
		f.Paused, f.PodsIncoming = false, false
		if immediate {
			f.Phase = "assault"
		}
		f.Pawns = f.Pawns[1:2]
		result := send(t, r, f)
		require(t, len(result) == 1 && result[0].Pawn == f.Pawns[0].ID && !r.open(), "draw landed survivors once")
		require(t, len(send(t, r, f)) == 1 && r.deadline == 0, "stable assignment")
	}
}
func TestPodsManualClose(t *testing.T) {
	r := newRoom("", "")
	r.tick(100)
	r.prefs.Share = 100
	one := join(r, "One")
	two := join(r, "Two")
	f := frameFor(2)
	f.PodsIncoming, f.Immediate = true, true
	send(t, r, f)
	confirm(r, one)
	f.Immediate, f.PodsClosed = false, true
	require(t, len(send(t, r, f)) == 0 && !r.open(), "manual close waits for landing")
	confirm(r, two)
	f.PodsIncoming, f.PodsClosed = false, false
	f.Phase = "assault"
	result := send(t, r, f)
	require(t, len(result) == 1 && result[0].Viewer == "One", "only confirmed before close")
}

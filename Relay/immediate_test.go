package main

import "testing"

func TestImmediateReady(t *testing.T) {
	r := newRoom("", "")
	r.tick(100)
	idle := frameFor(0)
	idle.Phase = "idle"
	idle.Raid = ""
	minimum := func() int {
		reply, status := r.exchange(idle)
		require(t, status == 200, "idle")
		return reply["immediateMin"].(int)
	}
	require(t, minimum() == 0, "empty lobby")
	one := join(r, "One")
	two := join(r, "Two")
	require(t, minimum() == 1, "small raids allowed by default")
	r.prefs.AllowOne = false
	require(t, minimum() == 4, "25 percent")
	r.prefs.AllowOne = true
	require(t, minimum() == 1, "small raids")
	r.prefs.Share = 0
	require(t, minimum() == 0, "disabled")
	r.prefs.Share = 100
	f := frameFor(1)
	f.Immediate = true
	f.Paused = true
	send(t, r, f)
	require(t, r.open() && r.deadline == 15100, "ready while paused")
	confirm(r, one)
	require(t, len(send(t, r, f)) == 0, "waiting on second viewer")
	q := action("skip")
	q.Key = two
	q.Raid = "raid"
	r.view(q, account{})
	leases := send(t, r, f)
	require(t, len(leases) == 1 && leases[0].Viewer == "One" && !r.open(), "early draw")
	r.tick(1000)
	f.Pawns[0].View = []byte(`{"x":1,"z":1,"cells":"."}`)
	send(t, r, f)
	require(t, r.briefing() == 5000, "planning starts on first scan")
	q = action("hold")
	q.Raid = "raid"
	q.Key = one
	q.Number = 1
	r.view(q, account{})
	require(t, r.players[one].pending == nil, "planning order")
	for i := int64(2); i <= 6; i++ {
		r.tick(i * 1000)
		r.view(input{Key: one, order: order{Action: "poll"}}, account{})
		require(t, len(send(t, r, f)) == 1, "lost assignment")
	}
	require(t, r.briefing() == 0 && r.active == 0, "planning clock")
	f.Phase = "assault"
	f.Immediate = false
	f.Paused = false
	send(t, r, f)
	r.view(q, account{})
	require(t, send(t, r, f)[0].Order != nil, "orders after pause")
}

func TestImmediateWaitingAndOverride(t *testing.T) {
	for _, mode := range []string{"timeout", "start", "skip", "away", "staged"} {
		t.Run(mode, func(t *testing.T) {
			r := newRoom("", "")
			r.tick(1)
			r.prefs.Share = 100
			key := join(r, "One")
			other := join(r, "Two")
			f := frameFor(2)
			f.Paused = true
			f.Immediate = mode != "staged"
			send(t, r, f)
			confirm(r, key)
			switch mode {
			case "timeout":
				for i := int64(1001); i <= 15001; i += 1000 {
					r.tick(i)
					for _, k := range []string{key, other} {
						r.view(input{Key: k, order: order{Action: "poll"}}, account{})
					}
					send(t, r, f)
				}
			case "start":
				f.Phase = "assault"
				f.Immediate = false
				f.Paused = false
			case "skip":
				r.host(action("stop"))
			case "away":
				r.tick(5001)
			case "staged":
				confirm(r, other)
				require(t, len(send(t, r, f)) == 0 && r.open(), "staged raid closed early")
				return
			}
			got := send(t, r, f)
			if mode == "skip" || mode == "away" {
				require(t, len(got) == 0 && !r.open(), "empty draw")
				return
			}
			require(t, len(got) == 1 && got[0].Viewer == "One" && !r.open(), "wrong draw")
		})
	}
}

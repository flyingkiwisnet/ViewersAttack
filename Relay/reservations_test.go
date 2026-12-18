package main

import "testing"

func TestPassengerReservation(t *testing.T) {
	for _, immediate := range []bool{true, false} {
		r := newRoom("", "")
		r.tick(100)
		r.prefs.Share, r.prefs.Limit = 100, 2
		keys := []string{join(r, "A"), join(r, "B"), join(r, "C")}
		f := frameFor(4)
		f.PodsIncoming, f.Immediate = true, immediate
		send(t, r, f)
		for _, k := range keys {
			confirm(r, k)
		}
		if !immediate {
			r.deadline = r.now
		}
		require(t, len(send(t, r, f)) == 0, "early lease")
		var seats []string
		var standby string
		for _, k := range keys {
			if r.players[k].reserved != 0 {
				seats = append(seats, k)
			} else {
				standby = k
			}
		}
		require(t, len(seats) == 2 && standby != "", "reservation cap")
		a, b := r.players[seats[0]], r.players[seats[1]]
		lost, keep := a.reserved, b.reserved
		require(t, lost != keep && a.summary == nil && b.summary == nil, "unique seats without early outcomes")
		f.Retain = []int{91}
		f.Pawns[lost-1].View = []byte(`{"x":8,"z":8,"cells":"????.????","pictures":[{"id":91}]}`)
		f.Uploads = []upload{{ID: 91, Width: 408, Compressed: packedPixels(make([]byte, 408*408*4))}}
		send(t, r, f)
		q := input{Key: seats[0], Raid: f.Raid, ID: 91, Cells: []int{143, 144, 145}}
		data, status := r.readMedia(q, account{}, false)
		require(t, status == 200 && len(data) == 2306, "reserved sight mask")
		for _, key := range []string{seats[1], standby} {
			q.Key = key
			_, status = r.readMedia(q, account{}, false)
			require(t, status == 404, "other passenger's terrain exposed")
		}
		require(t, a.reserved == lost && b.reserved == keep, "no redraw")
		f.Pawns = append(f.Pawns[:lost-1], f.Pawns[lost:]...)
		f.PodsIncoming, f.Immediate = false, false
		f.Uploads = nil
		if immediate {
			f.Phase = "assault"
		}
		require(t, len(send(t, r, f)) == 2 && b.pawn == keep && a.pawn != 0 && a.pawn != lost && a.pawn != keep && r.players[standby].pawn == 0, "replacement displaced surviving reservation")
		require(t, a.reserved == 0 && b.reserved == 0, "reservation cleanup")
	}
}

func TestPassengerCancellation(t *testing.T) {
	r := newRoom("", "")
	r.tick(100)
	r.prefs.Share = 100
	key := join(r, "A")
	f := frameFor(1)
	f.PodsIncoming, f.Immediate = true, true
	send(t, r, f)
	confirm(r, key)
	send(t, r, f)
	require(t, r.players[key].graphicsPawn() == 1, "reservation")
	r.host(action("stop"))
	require(t, r.players[key].graphicsPawn() == 0, "host revoked reservation")
	f.PodsIncoming, f.Immediate = false, false
	f.Phase = "assault"
	require(t, len(send(t, r, f)) == 0, "revoked reservation restored")
}

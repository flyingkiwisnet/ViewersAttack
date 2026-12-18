package main

import "testing"

func TestExplicitMelee(t *testing.T) {
	r := newRoom("", "")
	r.tick(100)
	r.prefs.Share = 100
	key := join(r, "One")
	f := frameFor(1)
	send(t, r, f)
	confirm(r, key)
	f.Phase = "assault"
	send(t, r, f)
	q := action("melee")
	q.Key, q.Raid, q.Target, q.Number = key, f.Raid, 23, 1
	r.view(q, account{})
	l := send(t, r, f)
	require(t, len(l) == 1 && l[0].Order != nil && l[0].Order.Action == "melee" && l[0].Order.Target == 23, "explicit melee did not reach game")
}

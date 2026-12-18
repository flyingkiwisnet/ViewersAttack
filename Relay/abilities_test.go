package main

import (
	"encoding/json"
	"testing"
)

func TestPrivateAbilityOrders(t *testing.T) {
	r := newRoom("", "")
	r.prefs.Share = 100
	r.tick(100)
	f := frameFor(1)
	send(t, r, f)
	key := join(r, "Cast")
	confirm(r, key)
	f.Pawns[0].View = json.RawMessage(`{"x":4,"z":5,"cells":"????..???","contacts":[{"id":72}],"abilities":[{"key":"FireSpew","mode":"ground","icon":10},{"key":"Coagulate","mode":"ally"},{"key":"smoke-77","mode":"self"},{"key":"FireBurst","mode":"self","disabled":"Cooling down"}],"pictures":[{"id":10,"icon":true},{"id":11,"icon":true}]}`)
	q := input{Key: key, Raid: f.Raid}
	if err := json.Unmarshal([]byte(`{"number":1,"action":"cast","ability":"FireSpew","x":5,"z":5}`), &q); err != nil {
		t.Fatal(err)
	}
	r.view(q, account{})
	require(t, r.players[key].pending == nil, "staging cast")
	f.Phase = "assault"
	f.Retain = []int{10, 11}
	send(t, r, f)
	for _, id := range []int{10, 11} {
		r.pictures[id] = make([]byte, 64*64*4)
		_, code := r.readMedia(input{ID: id, Key: key, Raid: f.Raid}, account{}, false)
		require(t, (id == 10 && code == 200) || (id == 11 && code == 404), "icon visibility")
	}
	p := r.byID[1]
	p.sight.Abilities = append(p.sight.Abilities, ability{Key: "Longjump", Mode: "jump"}, ability{Key: "AnimalWarcall", Mode: "animal", Targets: []int{72, 73}})
	jump := order{Action: "cast", Ability: "Longjump", X: 5, Z: 5}
	call := order{Action: "cast", Ability: "AnimalWarcall", Target: 72}
	require(t, p.accepts(jump) && p.accepts(call), "visible jump and animal")
	jump.X = 3
	call.Target = 73
	require(t, !p.accepts(jump) && !p.accepts(call), "hidden target")
	call.Target = 72
	p.sight.Abilities[len(p.sight.Abilities)-1].Targets = nil
	require(t, !p.accepts(call), "ineligible animal")
	p.sight.Airborne = true
	require(t, !p.accepts(q.order) && !p.accepts(order{Action: "move"}), "airborne order")
	p.sight.Airborne = false
	require(t, p.accepts(order{Action: "cast", Ability: "Coagulate", Target: 72}) && p.accepts(order{Action: "cast", Ability: "smoke-77"}), "valid target")
	for _, bad := range []order{{Ability: "FireBurst"}, {Ability: "unknown"}, {Ability: "FireSpew", X: 3, Z: 5}, {Ability: "Coagulate", Target: 81}, {Ability: "smoke-77", Target: 72}} {
		bad.Action = "cast"
		bad.Number = 1
		r.view(input{Key: key, Raid: f.Raid, order: bad}, account{})
		require(t, r.players[key].pending == nil, "invalid cast")
	}
	r.view(q, account{})
	leases := send(t, r, f)
	require(t, len(leases) == 1 && leases[0].Order != nil && *leases[0].Order == q.order, "ability lost in transit")
}

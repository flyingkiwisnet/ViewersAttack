package main

import (
	"encoding/json"
	"testing"
)

func TestIgnite(t *testing.T) {
	var rows objectRows
	err := json.Unmarshal([]byte(`[{"id":23,"ignite":true},{"id":24}]`), &rows)
	require(t, err == nil && len(rows) == 2, "objects")
	for i, row := range rows {
		var target struct{ Ignite bool }
		require(t, json.Unmarshal(row, &target) == nil && target.Ignite == (i == 0), "ignite flag lost or leaked")
	}
	r := newRoom("", "")
	r.tick(100)
	key := join(r, "One")
	f := frameFor(1)
	send(t, r, f)
	confirm(r, key)
	f.Phase = "assault"
	send(t, r, f)
	q := action("ignite")
	q.Key, q.Raid, q.Target, q.Number, q.X, q.Z = key, f.Raid, 23, 1, 12, 14
	r.view(q, account{})
	l := send(t, r, f)
	require(t, len(l) == 1 && l[0].Order != nil && l[0].Order.Action == "ignite" && l[0].Order.Target == 23 && l[0].Order.X == 12 && l[0].Order.Z == 14, "ignite order")
}

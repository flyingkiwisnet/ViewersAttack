package main

import "testing"

func TestGroupDistribution(t *testing.T) {
	pawns := []pawn{{Group: 1}, {Group: 2}, {Group: 2}, {Group: 2}, {Group: 3}, {Group: 3}}
	for n := 0; n < 100; n++ {
		pick := assignmentOrder(pawns)
		seen := map[int]bool{}
		first := map[int]bool{}
		for i, index := range pick {
			if seen[index] {
				t.Fatal("duplicate pawn")
			}
			seen[index] = true
			if i < 3 {
				first[pawns[index].Group] = true
			}
		}
		require(t, len(seen) == 6 && len(first) == 3 && pawns[pick[3]].Group != pawns[pick[4]].Group, "uneven groups")
	}
}

func TestSplitRaid(t *testing.T) {
	for _, immediate := range []bool{false, true} {
		r := newRoom("", "")
		r.tick(1)
		r.prefs.Share = 50
		f := frameFor(4)
		f.Immediate = immediate
		f.Paused = immediate
		for i := range f.Pawns {
			f.Pawns[i].Group = i/2 + 1
			f.Pawns[i].Preparing = !immediate
		}
		keys := []string{join(r, "One"), join(r, "Two"), join(r, "Three")}
		send(t, r, f)
		for _, k := range keys {
			confirm(r, k)
		}
		leases := send(t, r, f)
		if immediate {
			require(t, len(leases) == 2, "early immediate draw")
		} else {
			require(t, len(leases) == 0, "premature draw")
		}
		f.Phase = "assault"
		f.Immediate = false
		f.Paused = false
		for i := range f.Pawns {
			f.Pawns[i].Preparing = i >= 2 && !immediate
			if i < 2 {
				f.Pawns[i].Objective = "Looting"
			} else {
				f.Pawns[i].Objective = "Assault"
			}
		}
		leases = send(t, r, f)
		require(t, len(leases) == 2, "raid cap")
		var first, second string
		for _, k := range keys {
			id := r.players[k].pawn
			if id > 2 {
				second = k
			} else if id != 0 {
				first = k
			}
		}
		require(t, first != "" && second != "", "one per group")
		attempt := func(k, actionName string) object {
			q := action(actionName)
			q.Number = 1
			q.Key = k
			q.Raid = f.Raid
			return r.view(q, account{})
		}
		early := attempt(first, "steal")
		require(t, early["pending"] == true && early["objective"] == "Looting", "first group mission")
		late := attempt(second, "steal")
		require(t, late["pending"] == false && late["objective"] == "Assault", "mission leak")
		if !immediate {
			require(t, late["phase"] == "staging" && late["idleMs"] == nil, "planning phase")
			require(t, attempt(second, "move")["pending"] == false, "orders while preparing")
		}
		survivor := r.players[second].pawn
		f.Pawns = f.Pawns[2:]
		for i := range f.Pawns {
			f.Pawns[i].Preparing = false
		}
		leases = send(t, r, f)
		require(t, len(leases) == 1 && leases[0].Pawn == survivor, "group withdrawal changed survivor")
		require(t, attempt(second, "move")["pending"] == true, "surviving group still locked")
	}
}

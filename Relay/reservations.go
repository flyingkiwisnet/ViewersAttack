package main

import (
	"math/rand/v2"
	"sort"
)

// A reservation grants access only to the incoming scan. It never counts
// as a lease, starts an outcome report or enables orders.
func (p *player) graphicsPawn() int {
	if p.pawn == 0 && p.queued && p.decision == "ready" {
		return p.reserved
	}
	return p.pawn
}

func (r *room) reservePassengers() {
	if r.reservationsMade {
		return
	}
	r.reservationsMade = true
	var pool []*player
	for _, p := range r.players {
		if p.queued && !p.away && p.decision == "ready" {
			pool = append(pool, p)
		}
	}
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	order := assignmentOrder(r.game.Pawns)
	for i, p := range pool[:min(len(pool), r.slots())] {
		p.reserved = r.game.Pawns[order[i]].ID
	}
}

// Keep surviving seats first. Only then allocate replacements and standby
// viewers, using the final cap and the usual group-balanced random order.
func (r *room) reconcile(pool []*player, pick []int) {
	if !r.reservationsMade {
		return
	}
	defer func() {
		r.reservationsMade = false
		for _, p := range r.players {
			p.reserved = 0
		}
	}()
	rank := func(p *player) int {
		if p.reserved == 0 {
			return 2
		}
		if r.byID[p.reserved] == nil {
			return 1
		}
		return 0
	}
	sort.SliceStable(pool, func(i, j int) bool { return rank(pool[i]) < rank(pool[j]) })
	positions := map[int]int{}
	for i, j := range pick {
		positions[r.game.Pawns[j].ID] = i
	}
	for i, p := range pool[:min(len(pool), r.slots())] {
		if rank(p) != 0 {
			break
		}
		j := positions[p.reserved]
		positions[r.game.Pawns[pick[i]].ID] = j
		pick[i], pick[j] = pick[j], pick[i]
	}
}

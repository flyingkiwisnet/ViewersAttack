package main

import "math/rand/v2"

// One draw and cap per incident. Shuffle raiders within each group and
// shuffle the groups before each pass, filling one slot per group per pass.
func assignmentOrder(pawns []pawn) []int {
	groups := make(map[int][]int)
	for i, p := range pawns {
		groups[p.Group] = append(groups[p.Group], i)
	}
	if len(groups) < 2 {
		return rand.Perm(len(pawns))
	}
	pending := make([][]int, 0, len(groups))
	for _, indices := range groups {
		rand.Shuffle(len(indices), func(i, j int) { indices[i], indices[j] = indices[j], indices[i] })
		pending = append(pending, indices)
	}
	result := make([]int, 0, len(pawns))
	for len(pending) > 0 {
		rand.Shuffle(len(pending), func(i, j int) { pending[i], pending[j] = pending[j], pending[i] })
		next := pending[:0]
		for _, indices := range pending {
			result = append(result, indices[0])
			if len(indices) > 1 {
				next = append(next, indices[1:])
			}
		}
		pending = next
	}
	return result
}

func (r *room) playingFor(p *player) bool {
	a := r.byID[p.pawn]
	return r.playing() && a != nil && !a.Preparing
}

func (r *room) objectiveFor(id int) string {
	if a := r.byID[id]; a != nil && a.Objective != "" {
		return a.Objective
	}
	return r.game.Objective
}

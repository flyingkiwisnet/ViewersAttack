package main

import "math"

type deployment struct {
	Buffered int   `json:"buffered"`
	Assigned int   `json:"assigned"`
	Equipped int   `json:"equipped"`
	Terrain  int   `json:"terrain"`
	Loaded   int   `json:"loaded"`
	Ready    bool  `json:"ready"`
	WaitMs   int64 `json:"waitMs"`
	TimedOut bool  `json:"timedOut"`
}

// Measure only published, cached art for the assigned scan. A predicted
// section in the private cache cannot contribute until it is in sight.
func (r *room) deploymentScan(a *pawn, armed bool) (bool, int, int) {
	if a == nil || a.sight == nil {
		return false, 0, 0
	}
	s := a.sight
	n := int(math.Sqrt(float64(len(s.Cells))))
	if n == 0 || n*n != len(s.Cells) {
		return false, 0, 0
	}
	portrait, weapon := false, !armed
	sections := map[[2]int]bool{}
	for _, pic := range s.Pictures {
		if len(r.pictures[pic.ID]) != pic.size()*pic.size()*4 {
			continue
		}
		if pic.Pawn != nil && *pic.Pawn == a.ID {
			if pic.Equipment {
				weapon = true
			} else {
				portrait = true
			}
		} else if pic.size() == 408 {
			sections[[2]int{pic.X, pic.Z}] = true
		}
	}
	visible, cached := 0, 0
	for i, c := range s.Cells {
		if c == '?' {
			continue
		}
		x, z := s.X+i%n-n/2, s.Z+n/2-i/n
		visible++
		if x >= 0 && z >= 0 && sections[[2]int{x / 17 * 17, z / 17 * 17}] {
			cached++
		}
	}
	return portrait && weapon, visible, cached
}

// Called only on accepted game frames. Normal preparation measures readiness
// without starting a timeout. Only the mod can request the timed pause.
func (r *room) measureDeployment(f frame) *deployment {
	if !f.Adaptive || f.Phase != "staging" || r.deadline != 0 && !r.reservationsMade {
		r.loadUntil = 0
		return nil
	}
	d := &deployment{}
	armed := map[int]bool{}
	for _, id := range f.Armed {
		armed[id] = true
	}
	total, cached := 0, 0
	extra, capAfterLoad := int64(4000), int64(7200)
	for _, p := range r.players {
		id := p.graphicsPawn()
		if id == 0 || p.away {
			continue
		}
		d.Assigned++
		ready := p.bufferRaid == f.Raid && p.bufferPawn == id && r.now-p.bufferAt <= 2500 && p.sharp
		if f.TerrainV4 && p.wantTerrain {
			extra, capAfterLoad = 8000, 13000
			ready = ready && p.bulk != nil && p.bulk.raid == f.Raid && p.bulk.pawn == id && p.bulk.ready
		} else {
			ready = ready && forwardLoaded(f, r.byID[id], p.installed)
		}
		if ready {
			d.Buffered++
		}
		ok, visible, available := r.deploymentScan(r.byID[id], armed[id])
		if ok {
			d.Equipped++
		}
		total += visible
		cached += available
		if visible > 0 && p.loadedPawn == id && p.loadedRaid == f.Raid && r.now-p.loadedAt <= 2500 {
			d.Loaded++
		}
	}
	if d.Assigned == 0 {
		return nil
	}
	if total > 0 {
		d.Terrain = cached * 100 / total
	}
	d.Ready = d.Equipped == d.Assigned && d.Terrain >= 95 && d.Loaded*10 >= d.Assigned*9
	if f.Immediate {
		if r.loadUntil == 0 {
			r.loadUntil = r.now + 15000
		}
		if r.briefUntil == 0 {
			if d.Ready || r.now >= r.loadUntil {
				r.briefUntil = r.now + 5000
			} else {
				d.WaitMs = r.loadUntil - r.now
			}
		}
		if r.briefUntil != 0 && !r.holdDone {
			r.releaseLoaded = d.Loaded
			r.forwardReady = d.Buffered
			if r.now >= r.briefUntil {
				r.extraWait = min(extra, r.now-r.briefUntil)
				if r.deploymentAtStart != nil && !r.deploymentAtStart.TimedOut && d.Buffered < d.Assigned && r.extraWait < extra && r.now < r.loadUntil+capAfterLoad {
					r.holding = true
					d.WaitMs = min(extra-r.extraWait, r.loadUntil+capAfterLoad-r.now)
				} else {
					if !r.holding {
						r.extraWait = 0
					}
					r.holdDone = true
				}
			}
		}
		if r.briefUntil != 0 {
			if r.deploymentAtStart == nil {
				d.TimedOut = !d.Ready
				r.deploymentAtStart = d
				r.deploymentMs = r.now - (r.loadUntil - 15000)
			} else {
				d.TimedOut = r.deploymentAtStart.TimedOut
			}
		}
	}
	return d
}

// Inspect up to three nearby ranked sections with a significant unseen edge.
// The mod supplies the corridor in priority order. Off-route groups need not
// wait on one another's distant forecasts.
func forwardLoaded(f frame, a *pawn, installed map[int]bool) bool {
	if a == nil || a.sight == nil {
		return false
	}
	s := a.sight
	radius := int(math.Sqrt(float64(len(s.Cells)))) / 2
	checked := 0
	for rank, pic := range f.Ahead {
		if rank >= 40 || checked == 3 {
			break
		}
		dx, dz := pic.X+8-s.X, pic.Z+8-s.Z
		if max(dx, -dx, dz, -dz) > radius+24 {
			continue
		}
		hidden := 0
		for i := 0; i < 289 && hidden < 48; i++ {
			if !s.visible(pic.X+i%17, pic.Z+16-i/17) {
				hidden++
			}
		}
		if hidden < 48 {
			continue
		}
		checked++
		if !installed[pic.ID] {
			return false
		}
	}
	return true
}

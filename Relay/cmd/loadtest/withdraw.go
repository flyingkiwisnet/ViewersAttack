package main

import "time"

// Once withdrawal starts, never replace the RimWorld exit job with a
// combat or movement order. Only presence updates keep the lease alive.
type withdrawal struct {
	last                                     time.Time
	active, retryAt, presentAt, lastProgress time.Duration
	attempts                                 int
	x, z                                     int
}

func (w *withdrawal) advance(now time.Time, playing bool) {
	if !playing {
		w.last = time.Time{}
		return
	}
	if !w.last.IsZero() {
		// Do not charge long socket outages to the assault timer.
		if elapsed := now.Sub(w.last); elapsed < 4*time.Second {
			w.active += elapsed
		}
	}
	w.last = now
}

func (w *withdrawal) choose(p *pawn) command {
	if p.View.X != w.x || p.View.Z != w.z {
		w.lastProgress = w.active
		w.x, w.z = p.View.X, p.View.Z
	}
	walking := p.Result == "Withdrawing" && w.active-w.lastProgress < 30*time.Second
	if !walking && w.active >= w.retryAt {
		if w.attempts >= 3 {
			return command{Action: "release"}
		}
		w.attempts++
		w.lastProgress = w.active
		w.retryAt = w.active + 5*time.Second
		w.presentAt = w.active + 6*time.Second
		return command{Action: "withdraw"}
	}
	if w.active >= w.presentAt {
		w.presentAt = w.active + 6*time.Second
		return command{Action: "present"}
	}
	return command{Action: "poll"}
}

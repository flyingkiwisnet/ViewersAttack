package main

func (r *room) responses() (ready, waiting int) {
	for _, p := range r.players {
		if !p.queued || p.away || r.blocked[p.identity()] != "" {
			continue
		}
		switch p.decision {
		case "ready":
			ready++
		case "":
			waiting++
		}
	}
	return
}

// Idle heartbeats let the game avoid even a round-trip pause for empty rooms.
func (r *room) immediateMinimum() int {
	if r.prefs.Share <= 0 || r.prefs.Limit <= 0 {
		return 0
	}
	_, waiting := r.responses()
	if waiting == 0 {
		return 0
	}
	if r.prefs.AllowOne {
		return 1
	}
	return (100 + r.prefs.Share - 1) / r.prefs.Share
}

func (r *room) briefing() int64 {
	if r.game.Adaptive {
		if !r.game.Immediate || r.game.Phase != "staging" || r.deployment == nil {
			return 0
		}
		return max(0, r.briefUntil-r.now)
	}
	if !r.game.Immediate || r.game.Phase != "staging" || r.deadline != 0 {
		return 0
	}
	if r.briefUntil == 0 {
		return 5000
	}
	return max(0, r.briefUntil-r.now)
}

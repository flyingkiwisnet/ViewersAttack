package main

import (
	"net/http"
)

// This is a fixed render from the practice save. Never read live media here.
var practiceAtlas []byte

// Source-only builds supply their own public Twitch ID at runtime.
var defaultClientID string

func (s *server) practice(w http.ResponseWriter, c *http.Request, r *room, user account, allowed bool) {
	if r == nil || !allowed {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	key := c.Header.Get("X-VA-Viewer")
	r.Lock()
	p := r.players[key]
	ok := !r.isClosed() && key != "" && p != nil && p.subject == user.ID && p.queued && !p.away && r.blocked[p.identity()] == "" && r.game.Raid == ""
	r.Unlock()
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if len(practiceAtlas) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	select {
	case s.inFlight <- struct{}{}:
		defer func() { <-s.inFlight }()
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Write(practiceAtlas)
}

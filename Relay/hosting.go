package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Read once at startup. An empty allowlist permits signing in to learn
// your Twitch ID, but cannot grant a room. Only the explicit "1" is open.
func (s *server) configureHosts(value, clientID string) error {
	value = strings.TrimSpace(value)
	switch value {
	case "", "0":
		return nil
	case "1":
		s.hosting = clientID != ""
		return nil
	}
	mode, ids, hasIDs := strings.Cut(value, ":")
	if mode != "allowlist" {
		return errors.New("VA_TWITCH_HOSTS must be 0, 1, allowlist or allowlist:<Twitch IDs>")
	}
	if clientID == "" {
		return errors.New("Twitch host allowlist requires VA_TWITCH_CLIENT_ID")
	}
	if len(s.allowedGames) != 0 {
		return errors.New("unset VA_GAME_HASHES before restricting hosts to Twitch accounts")
	}
	allowed := make(map[string]bool)
	if hasIDs {
		for _, raw := range strings.Split(ids, ",") {
			id := strings.TrimSpace(raw)
			n, err := strconv.ParseUint(id, 10, 64)
			if err != nil || n == 0 || id != strconv.FormatUint(n, 10) {
				return errors.New("VA_TWITCH_HOSTS allowlist requires comma-separated numeric Twitch user IDs")
			}
			allowed[id] = true
		}
	}
	s.hostIDs = allowed
	s.hosting = true
	return nil
}

func (s *server) canHost(subject string) bool {
	return s.hosting && subject != "" && (s.hostIDs == nil || s.hostIDs[subject])
}

// Only a digest of the private installation key enters the setup flow.
// Neither the key nor the Twitch token is part of a browser URL.
func installation(secret string) string {
	if len(secret) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(secret); err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

const setupCookie = "va_host_setup"

type pendingHost struct {
	hash, match, confirm string
	until                time.Time
}

// Before Twitch verification a ticket takes no lobby, game or media slot.
// Probes carry no game state. The mod can wait for consent without uploading
// a colony or leaking a game credential to the browser.
func (s *server) hostPair(w http.ResponseWriter, c *http.Request) bool {
	hash := installation(c.Header.Get("X-VA-Game"))
	if hash == "" {
		w.WriteHeader(403)
		return true
	}
	known := s.local || s.allowedGames[hash]
	if id := c.Header.Get("X-VA-Disconnect"); id != "" {
		if !known && s.disconnect(hash, id, nil, "") {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(403)
		}
		return true
	}
	if c.Header.Get("X-VA-Probe") == "1" {
		if r := s.authorizedGame(hash); r != nil {
			w.Header().Set("X-VA-Link", r.linkID)
			w.WriteHeader(204)
		} else if known {
			w.WriteHeader(204)
		} else if s.hosting {
			w.WriteHeader(202)
		} else {
			w.WriteHeader(403)
		}
		return true
	}
	if known {
		return false
	}
	if !s.hosting || c.Header.Get("X-VA-Setup") != "1" {
		w.WriteHeader(403)
		return true
	}
	s.mu.Lock()
	now := time.Now()
	for k, t := range s.tickets {
		if !now.Before(t.until) {
			delete(s.tickets, k)
		}
	}
	if len(s.tickets) >= 512 {
		s.mu.Unlock()
		w.WriteHeader(429)
		return true
	}
	key := token()
	s.tickets[key] = ticket{hash: hash, until: now.Add(time.Minute)}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("X-VA-Setup", "1")
	fmt.Fprint(w, key)
	return true
}

func (s *server) authorizedGame(hash string) *room {
	if !s.hosting || hash == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, r := range s.rooms {
		if r.streamer != "" && r.gameHash == hash && now.Before(r.linkUntil) {
			return r
		}
	}
	return nil
}

func (s *server) beginSetup(w http.ResponseWriter, c *http.Request, key string) {
	s.mu.Lock()
	t := s.tickets[key]
	delete(s.tickets, key)
	if !time.Now().Before(t.until) {
		s.mu.Unlock()
		w.WriteHeader(401)
		return
	}
	if t.lobby != nil {
		valid := s.rooms[t.lobby.code] == t.lobby
		s.mu.Unlock()
		if !valid {
			w.WriteHeader(401)
			return
		}
		s.grant(w, t.lobby)
		return
	}
	if !s.hosting || t.hash == "" || len(key) != 32 {
		s.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	delete(s.setups, cookie(c, setupCookie))
	if len(s.setups) >= 512 {
		s.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	browser := nonce()
	s.setups[browser] = pendingHost{t.hash, strings.ToUpper(key[:6]), nonce(), time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	s.auth.set(w, setupCookie, browser, 300)
	writeJSON(w, object{"setup": true})
}

func (s *server) setupInfo(c *http.Request, subject string) object {
	if !s.hosting {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.setups[cookie(c, setupCookie)]
	if !ok || !time.Now().Before(pending.until) {
		return nil
	}
	info := object{"match": pending.match, "confirm": pending.confirm}
	if s.hostIDs != nil && subject != "" {
		allowed := s.canHost(subject)
		info["twitchID"] = subject
		info["allowed"] = allowed
		if !allowed {
			delete(info, "confirm")
		}
	}
	return info
}

// Maps exist only for live sessions. A stable, installation-and-account
// scoped lobby code preserves preferences without saving the Twitch ID.
func (s *server) activate(browser, confirmation, subject string) (*room, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	setup, ok := s.setups[browser]
	if !s.canHost(subject) || !ok || !now.Before(setup.until) || confirmation != setup.confirm {
		return nil, 403
	}
	sum := sha256.Sum256([]byte(setup.hash + "\x00" + subject))
	code := fmt.Sprintf("%X", sum[:6])
	for id, existing := range s.rooms {
		if id != code && (existing.streamer == subject || existing.gameHash == setup.hash) && now.Before(existing.linkUntil) {
			return nil, 409
		}
	}
	r := s.rooms[code]
	if r == nil {
		if len(s.rooms) >= maxRooms {
			return nil, 503
		}
		r = newRoom(code, filepath.Join(s.root, "lobbies", code+".json"))
		r.budget = &s.mediaBudget
		r.gameHash, r.streamer, r.linkID = setup.hash, subject, token()
		s.rooms[code] = r
	} else if r.gameHash != setup.hash || r.streamer != subject {
		return nil, 409
	}
	r.linkUntil = now.Add(12 * time.Hour)
	delete(s.setups, browser)
	return r, 200
}

func (s *server) finishSetup(w http.ResponseWriter, c *http.Request, confirm string) {
	user, err := s.auth.current(c)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if user.ID == "" {
		w.WriteHeader(401)
		return
	}
	r, status := s.activate(cookie(c, setupCookie), confirm, user.ID)
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	s.auth.set(w, setupCookie, "", -1)
	s.grant(w, r)
}

func (s *server) owner(r *room, c *http.Request) bool {
	if !r.owns(c) {
		return false
	}
	if r.streamer == "" {
		return true
	}
	user, err := s.auth.current(c)
	return err == nil && user.ID == r.streamer
}

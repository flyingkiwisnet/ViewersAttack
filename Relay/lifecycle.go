package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const roomIdle = 30 * time.Minute
const settingsLife = 30 * 24 * time.Hour

// Hold server.mu before room.Mutex when removing a room. No room can
// reappear at the same code until the old generation has been retired.
func (s *server) retireLocked(r *room) {
	delete(s.rooms, r.code)
	close(r.done)
	r.owner, r.ownerUntil = "", time.Time{}
	r.linkUntil = time.Time{}
	r.end("The host disconnected the game.")
	clear(r.players)
	for ticket, t := range s.tickets {
		if t.lobby == r {
			delete(s.tickets, ticket)
		}
	}
	s.forgetSetupsLocked(r.gameHash)
}

func (s *server) forgetSetupsLocked(hash string) {
	for id, p := range s.setups {
		if p.hash == hash {
			delete(s.setups, id)
		}
	}
	for id, t := range s.tickets {
		if hash != "" && t.hash == hash {
			delete(s.tickets, id)
		}
	}
}

func (r *room) isClosed() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// The browser must still own this exact room. The game identifies only its
// own installation, with no user-supplied lobby code. Retries are harmless.
func (s *server) disconnect(hash, linkID string, browser *room, grant string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hash == "" || linkID == "" || !s.hosting || s.allowedGames[hash] {
		return false
	}
	for _, r := range s.rooms {
		if r.gameHash != hash || r.streamer == "" {
			continue
		}
		if linkID != r.linkID {
			return false
		}
		r.Lock()
		defer r.Unlock()
		if browser != nil && (browser != r || grant == "" || grant != r.owner || !time.Now().Before(r.ownerUntil)) {
			return false
		}
		r.stampActivity(true)
		s.retireLocked(r)
		return true
	}
	if browser != nil {
		return false
	}
	return true
}

// Called only after normal /host authentication (owner cookie and Twitch ID).
func (s *server) disconnectHost(w http.ResponseWriter, c *http.Request, r *room, linkID string) {
	name := "va_host_" + r.code
	if !s.disconnect(r.gameHash, linkID, r, cookie(c, name)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

// Use the settings file's mtime for retention. Never write on each game
// frame or create a settings file for a host who only used the defaults.
func (r *room) stampActivity(final bool) {
	if r.config == "" || r.lastGame == 0 || r.lastGame <= r.stamped ||
		!final && r.stamped != 0 && r.lastGame-r.stamped < 300 {
		return
	}
	t := time.Unix(r.lastGame, 0)
	info, err := os.Lstat(r.config)
	if err == nil && info.Mode().IsRegular() {
		err = os.Chtimes(r.config, t, t)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Print("Lobby activity timestamp: ", err)
		return
	}
	r.stamped = r.lastGame
}

func (s *server) maintainRooms(now time.Time) {
	for _, r := range s.rooms {
		r.Lock()
		expired := now.Sub(time.Unix(r.touched.Load(), 0)) >= roomIdle ||
			r.streamer != "" && !now.Before(r.linkUntil)
		if !s.local {
			r.stampActivity(expired)
		}
		if expired {
			s.retireLocked(r)
		}
		r.Unlock()
	}
}

var lobbyFile = regexp.MustCompile(`^[0-9A-F]{12}\.json$`)

// Apply retention only to the hosted relay's own saved settings. Protect
// activation and the final age check together, including on the cutoff day.
func (s *server) pruneSettings(now time.Time) {
	if s.local {
		return
	}
	dir := filepath.Join(s.root, "lobbies")
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		log.Print(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !lobbyFile.MatchString(name) {
			continue
		}
		s.mu.Lock()
		if s.rooms[name[:12]] == nil {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if err == nil && info.Mode().IsRegular() && !info.ModTime().After(now.Add(-settingsLife)) {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					log.Print(err)
				}
			}
		}
		s.mu.Unlock()
	}
}

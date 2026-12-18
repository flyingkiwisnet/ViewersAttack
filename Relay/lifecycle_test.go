package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func publicRoom(t *testing.T) (*server, *room, string) {
	t.Helper()
	t.Setenv("VA_TWITCH_HOSTS", "1")
	t.Setenv("VA_GAME_HASHES", "")
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", false)
	if err != nil {
		t.Fatal(err)
	}
	secret := token()
	r := signHost(t, s, secret, "player")
	return s, r, secret
}
func signHost(t *testing.T, s *server, secret, subject string) *room {
	t.Helper()
	s.setups["test"] = pendingHost{installation(secret), "code", "ok", time.Now().Add(time.Minute)}
	r, status := s.activate("test", "ok", subject)
	require(t, status == 200, "activation")
	return r
}
func TestDisconnectGame(t *testing.T) {
	s, r, secret := publicRoom(t)
	other := signHost(t, s, token(), "other")
	r.save(settings{60, 8, true, 15, 60})
	r.players["viewer"] = &player{}
	r.owner = "owner"
	r.ownerUntil = time.Now().Add(time.Hour)
	s.setups["pending"] = pendingHost{r.gameHash, "code", "confirm", time.Now().Add(time.Minute)}
	s.tickets["ticket"] = ticket{hash: r.gameHash, until: time.Now().Add(time.Minute)}
	req := func(path, key, id string, web bool) int {
		c := httptest.NewRequest("POST", s.origin+path, strings.NewReader("{}"))
		if web {
			c.Header.Set("Origin", s.origin)
		}
		c.Header.Set("X-VA-Game", key)
		c.Header.Set("X-VA-Disconnect", id)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		return w.Code
	}
	require(t, req("/pair", secret, r.linkID, true) == 403 && req("/pair", secret, other.linkID, false) == 403, "wrong origin or link")
	require(t, req("/pair", token(), r.linkID, false) == 204 && s.game(secret) == r, "unrelated installation")
	require(t, req("/pair", secret, r.linkID, false) == 204, "game disconnect")
	require(t, s.game(secret) == nil && s.lookup(r.code) == nil && r.isClosed() && len(r.players) == 0 && r.owner == "", "still connected")
	require(t, len(s.setups) == 0 && len(s.tickets) == 0 && !other.isClosed(), "pending setup or unrelated room changed")
	_, status := r.handle(s.started, "/host", frame{}, input{}, account{}, 0)
	require(t, status == 403, "in-flight request")
	require(t, req("/game", secret, "", false) == 403 && req("/media", secret, "", false) == 403, "old game still allowed")
	again := signHost(t, s, secret, "player")
	require(t, again.code == r.code && again.prefs.Share == 60 && again.linkID != r.linkID, "settings or link lost")
	require(t, req("/pair", secret, r.linkID, false) == 403 && s.game(secret) == again, "stale disconnect")
	require(t, req("/pair", secret, again.linkID, false) == 204, "disconnect retry")
	signHost(t, s, token(), "player")
}

func TestGameIdleLifetime(t *testing.T) {
	s, r, secret := publicRoom(t)
	now := time.Now().Truncate(time.Second)
	r.touched.Store(now.Add(-roomIdle).Unix())
	_, code := r.handle(s.started, "/host", frame{}, input{}, account{}, 0)
	require(t, code == 200, "poll")
	s.cleanup(now)
	require(t, r.isClosed() && s.game(secret) == nil, "browser kept room alive")
	r = signHost(t, s, secret, "player")
	r.touched.Store(now.Add(-roomIdle).Unix())
	_, code = r.handle(s.started, "/game", frame{Game: token(), Phase: "idle", Pawns: []pawn{}}, input{}, account{}, 0)
	s.cleanup(now)
	require(t, code == 200 && !r.isClosed(), "active game expired")
	r.linkUntil = now
	s.cleanup(now)
	require(t, r.isClosed(), "expired link reserved a slot")
}
func TestSettingsRetention(t *testing.T) {
	s, r, secret := publicRoom(t)
	now := time.Now().Truncate(time.Second)
	r.save(settings{50, 7, false, 15, 60})
	stamp := func(path string, age time.Duration) {
		t.Helper()
		dt := now.Add(-age)
		if err := os.Chtimes(path, dt, dt); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	folder := filepath.Dir(r.config)
	stale := filepath.Join(folder, "123456789ABC.json")
	recent := filepath.Join(folder, "ABCDEF123456.json")
	keep := filepath.Join(folder, "not-a-lobby.json")
	for _, p := range []string{stale, recent, keep} {
		if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		stamp(p, settingsLife)
	}
	stamp(recent, settingsLife-time.Hour)
	stamp(r.config, settingsLife+time.Hour)
	r.save(settings{55, 7, false, 15, 60})
	before, _ := os.Stat(r.config)
	require(t, before.ModTime().Before(now.Add(-settingsLife)), "browser edit changed last game time")
	s.prune(now)
	require(t, exists(r.config) && !exists(stale) && exists(recent) && exists(keep), "retention boundary")
	_, code := r.handle(s.started, "/game", frame{Game: token(), Phase: "idle", Pawns: []pawn{}}, input{}, account{}, 0)
	require(t, code == 200, "frame")
	s.cleanup(now)
	require(t, s.disconnect(installation(secret), r.linkID, nil, ""), "disconnect")
	s.prune(now.Add(29 * 24 * time.Hour))
	require(t, exists(r.config), "recently connected settings deleted")
	s.prune(now.Add(31 * 24 * time.Hour))
	require(t, !exists(r.config) && exists(keep), "cleanup")
}

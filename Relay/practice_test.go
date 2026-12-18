package main

import (
	"net/http/httptest"
	"testing"
)

func TestPracticeScene(t *testing.T) {
	s, err := newServer(t.TempDir(), "47831", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	r := s.game(token())
	k := join(r, "Practice")
	fetch := func(key string) int {
		c := httptest.NewRequest("POST", s.origin+"/practice?test=1&lobby="+r.code, nil)
		c.Header.Set("Origin", s.origin)
		c.Header.Set("X-VA-Viewer", key)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		if w.Code == 200 {
			require(t, w.Header().Get("Content-Type") == "image/webp" && w.Body.Len() > 0 && w.Body.Len() == len(practiceAtlas), "atlas")
		}
		return w.Code
	}
	want := 200
	if len(practiceAtlas) == 0 {
		want = 204
	}
	require(t, fetch("") == 403 && fetch(token()) == 403 && fetch(k) == want, "viewer access")
	r.players[k].queued = false
	require(t, fetch(k) == 403, "not queued")
	r.players[k].queued = true
	r.game.Raid = "real"
	require(t, fetch(k) == 403, "live raid")
}

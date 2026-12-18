package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLimitsAndExpiry(t *testing.T) {
	secret := token()
	t.Setenv("VA_GAME_HASHES", fmt.Sprintf("%x", sha256.Sum256([]byte(secret))))
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "", true)
	require(t, err == nil && !s.dev && s.game(token()) == nil, "registration")
	r := s.game(secret)
	require(t, r != nil, "approved game")
	grant := func() *http.Request {
		w := httptest.NewRecorder()
		s.grant(w, r)
		req := httptest.NewRequest("POST", s.origin+"/host", nil)
		req.AddCookie(w.Result().Cookies()[0])
		return req
	}
	first := grant()
	second := grant()
	require(t, !r.owns(first) && r.owns(second), "rotate grants")
	r.ownerUntil = time.Now().Add(-time.Minute)
	require(t, !r.owns(second), "expired grant")
	s.cleanup(time.Now().Add(time.Hour))
	require(t, s.lookup(r.code) == nil, "room expiry")
}
func TestCancelledRevalidation(t *testing.T) {
	a := newTwitch("client", "https://example.org")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, object{"client_id": "client", "user_id": "id", "login": "Name", "expires_in": 3600})
	}))
	defer provider.Close()
	a.provider = provider.URL + "/"
	a.sessions["local"] = &session{account: account{"id", "Name"}, bearer: "fixture", expires: time.Now().Add(2 * time.Hour), deadline: time.Now().Add(time.Minute), check: time.Now().Add(-time.Minute)}
	c := httptest.NewRequest("GET", "https://example.org/info", nil)
	c.AddCookie(&http.Cookie{Name: "va_twitch", Value: "local"})
	ctx, cancel := context.WithCancel(c.Context())
	cancel()
	user, err := a.current(c.WithContext(ctx))
	require(t, err == nil && user.ID == "id", "poll cancellation logged out user")
	a.cleanup(time.Now().Add(61 * time.Minute))
	user, _ = a.current(c)
	require(t, user.ID == "", "dormant session")
}
func TestIdleAndOrderValidation(t *testing.T) {
	r := newRoom("", "")
	r.prefs.Share = 100
	r.prefs.IdleSeconds = 30
	r.tick(1)
	f := frameFor(1)
	send(t, r, f)
	k := join(r, "Review")
	confirm(r, k)
	f.Phase = "assault"
	send(t, r, f)
	q := action("move")
	q.Key = k
	q.Raid = f.Raid
	q.Number = 1
	q.X = 50000
	r.view(q, account{})
	require(t, r.players[k].sequence == 0, "invalid order consumed")
	q.X = 4
	r.view(q, account{})
	require(t, r.players[k].pending != nil, "valid order")
	f.Paused = true
	require(t, send(t, r, f)[0].Order == nil, "paused order")
	f.Paused = false
	send(t, r, f)
	q.Action = "poll"
	for j := 1; j <= 40; j++ {
		r.tick(1 + 1000*int64(j))
		send(t, r, f)
		if j%5 == 0 {
			r.view(q, account{})
		}
	}
	require(t, r.players[k].pawn == 0, "poll extended idle lease")
}
func TestDenseScans(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	secret := token()
	r := s.game(secret)
	r.prefs = settings{100, 100, true, 5, 90}
	f := frameFor(100)
	f.SampleMs = 1234
	send(t, r, f)
	var keys []string
	for i := 0; i < 100; i++ {
		k := join(r, fmt.Sprint(i))
		confirm(r, k)
		keys = append(keys, k)
	}
	f.Phase = "assault"
	contacts := []object{}
	for j := 0; j < 99; j++ {
		contacts = append(contacts, object{"id": j + 1, "name": fmt.Sprint("Pawn", j), "x": j % 10, "z": j / 10, "look": strings.Repeat("a", 440)})
	}
	view, _ := json.Marshal(object{"contacts": contacts, "cells": strings.Repeat(".", 3721), "landscape": strings.Repeat("g", 3721)})
	for i := range f.Pawns {
		f.Pawns[i].View = view
	}
	data, _ := json.Marshal(f)
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	z.Write(data)
	z.Close()
	t.Logf("%d bytes -> %d gzip", len(data), b.Len())
	require(t, len(data) > 4<<20, "sample too small")
	req := httptest.NewRequest("POST", s.origin+"/game", &b)
	req.Header.Set("X-VA-Game", secret)
	req.Header.Set("Content-Encoding", "gzip")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	require(t, w.Code == 200, "large update")
	assigned := 0
	for _, k := range keys {
		q := action("poll")
		q.Key = k
		q.Raid = f.Raid
		q.KnownSample = f.SampleMs
		q.KnownPawn = r.players[k].pawn
		result := r.view(q, account{})
		if q.KnownPawn == 0 {
			require(t, result["pawn"].(*pawn) == nil, "standby viewer received a scan")
			continue
		}
		assigned++
		require(t, result["sameView"] == true && result["pawn"].(*pawn).View == nil, "duplicate scan")
		q.KnownSample = 0
		require(t, len(r.view(q, account{})["pawn"].(*pawn).View) > 0, "missing full scan")
	}
	require(t, assigned == 30, "dense scan viewer limit")
}
func TestDelayedMedia(t *testing.T) {
	r := newRoom("", "")
	f := frameFor(1)
	f.KeepSounds = []int{3}
	f.Pawns[0].View = json.RawMessage(`{"cells":".","sounds":[{"clip":3}]}`)
	send(t, r, f)
	f.Pawns[0].View = json.RawMessage(`{"cells":"."}`)
	send(t, r, f)
	upload := frame{Game: f.Game, Raid: f.Raid}
	upload.SoundUploads = append(upload.SoundUploads, struct {
		ID    int
		Audio []byte
	}{3, []byte{1, 2, 3, 4, 5, 6}})
	_, status := r.handle(time.Now(), "/media", upload, input{}, account{}, 64)
	require(t, status == 200 && len(r.sounds[3]) == 6, "late sound lost")
	upload.Raid = "other"
	_, status = r.handle(time.Now(), "/media", upload, input{}, account{}, 64)
	require(t, status == 409, "accepted stale media")
}

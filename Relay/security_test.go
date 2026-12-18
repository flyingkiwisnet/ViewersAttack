package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicFilesAndOrigin(t *testing.T) {
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", true)
	require(t, err == nil && !s.dev, "public development mode")
	for _, path := range []string{"/appsettings.json", "/private_defaults.go", "/practice.webp", "/.env", "/host-settings.json"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", s.origin+path, nil))
		require(t, w.Code == 404, path)
	}
	w := httptest.NewRecorder()
	c := httptest.NewRequest("POST", s.origin+"/auth/logout", nil)
	c.Header.Add("Origin", s.origin)
	c.Header.Add("Origin", "https://example.net")
	s.ServeHTTP(w, c)
	require(t, w.Code == 403, "ambiguous origin")
}

func TestViewerDimensions(t *testing.T) {
	for _, tc := range []struct {
		view string
		ok   bool
	}{
		{`{"cells":".........","pictures":[{"width":408}]}`, true},
		{`{"cells":".........","pictures":[{"width":4096}]}`, false},
		{`{"cells":".."}`, false},
		{`{"cells":"` + strings.Repeat(".", 81*81) + `"}`, true},
		{`{"cells":"` + strings.Repeat(".", 83*83) + `"}`, false},
	} {
		f := frameFor(1)
		f.Pawns[0].View = []byte(tc.view)
		require(t, f.prepareViews() == tc.ok, "invalid scan admission")
	}
}

func TestHostedCacheBudget(t *testing.T) {
	t.Setenv("VA_TWITCH_HOSTS", "1")
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", false)
	require(t, err == nil && s.mediaBudget.limit > 0, "missing hosted budget")
	const size = 408 * 408 * 4
	s.mediaBudget.limit = size
	a, b := newRoom("A", ""), newRoom("B", "")
	a.budget, b.budget = &s.mediaBudget, &s.mediaBudget
	f := frameFor(1)
	f.Retain = []int{1}
	f.Uploads = []upload{{ID: 1, Width: 408, Compressed: packedPixels(make([]byte, size))}}
	a.updateMedia(f)
	b.updateMedia(f)
	require(t, len(a.pictures) == 1 && len(b.pictures) == 0, "aggregate cap")
	a.updateMedia(frame{})
	require(t, s.mediaBudget.used.Load() == size, "retired section still in memory")
	f.Retain[0], f.Uploads[0].ID = 2, 2
	a.updateMedia(f)
	require(t, len(a.pictures[2]) == size && s.mediaBudget.used.Load() == size, "retired base prevents replacement")
	a.end("done")
	b.updateMedia(f)
	require(t, len(b.pictures[2]) == size, "charge leaked across raids")
	b.end("done")
	require(t, s.mediaBudget.used.Load() == 0, "unreleased media")
}

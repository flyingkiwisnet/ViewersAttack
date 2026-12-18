package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWireBounds(t *testing.T) {
	for _, p := range [][]byte{nil, {1, 0, 0, 0, 255, 255, 255, 255, 1, 0, 0, 0}, {1, 0, 0, 0, 1, 0, 0, 0}, {1, 0, 0, 0, 0, 0, 0, 128}, {1, 0, 0, 0, 0, 0, 0, 0}} {
		_, err := expandState([]byte("x"), p)
		require(t, err != nil, "bad patch accepted")
	}
	var f frame
	require(t, decodeMedia([]byte("VAM1xxxx"), &f) != nil, "bad media accepted")
	require(t, newRoom("", "").decodeFrame(nil, "", strings.Repeat("a", 32), &f) == 412, "missing key")
}

func TestViewReset(t *testing.T) {
	var h viewHistory
	v := &pawn{ID: 1, View: []byte(`{"cells":"` + strings.Repeat(".", 600) + `","contacts":[1]}`)}
	next := func() object { return object{"pawn": v, "raid": "first"} }
	require(t, !h.compact(next()), "first view")
	v.View = bytes.ReplaceAll(v.View, []byte("[1]"), []byte("[]"))
	o := next()
	require(t, h.compact(o) && string(o["pawn"].(*pawn).View) == `{"contacts":[]}`, "stale contacts")
	v.ID++
	require(t, !h.compact(next()), "changed pawn")
}

func TestModWire(t *testing.T) {
	dir := os.Getenv("VA_WIRE_DIR")
	if dir == "" {
		t.Skip("run RaidChecks with VA_WIRE_DIR first")
	}
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	b, err := expandState(read("base"), read("delta"))
	require(t, err == nil && bytes.Equal(b, read("next")), "C# frame mismatch")
	s, err := newServer(t.TempDir(), "47831", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("b", 32)
	post := func(path, name, seq, header, key string, want int) {
		c := httptest.NewRequest("POST", s.origin+path, bytes.NewReader(read(name)))
		c.Header.Set("X-VA-Game", secret)
		c.Header.Set("X-VA-Sequence", seq)
		c.Header.Set(header, key)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		if w.Code != want {
			t.Fatalf("%s %d want %d", name, w.Code, want)
		}
	}
	k := strings.Repeat("d", 32)
	post("/game", "base", "1", "X-VA-Key", k, 200)
	post("/game", "delta", "2", "X-VA-Delta", k, 200)
	post("/media", "media", "2", "Content-Type", "application/vnd.va.media", 200)
	r := s.game(secret)
	require(t, bytes.Equal(r.pictures[1], read("pixels")), "C# terrain mismatch")
	post("/game", "delta", "3", "X-VA-Delta", strings.Repeat("c", 32), 412)
	post("/game", "next", "4", "X-VA-Key", strings.Repeat("c", 32), 200)
}

package main

import (
	"bytes"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestViewerStream(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	r := s.game(token())
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	send(t, r, f)
	key := join(r, "A")
	confirm(r, key)
	f.Phase = "assault"
	f.SampleMs = 42
	f.Pawns[0].View = []byte(`{"cells":"` + strings.Repeat(".", 51*51) + `"}`)
	send(t, r, f)
	h := httptest.NewServer(s)
	defer h.Close()
	s.origin = h.URL
	s.host = strings.TrimPrefix(h.URL, "http://")
	url := "ws://" + s.host + "/ws?lobby=" + r.code + "&test=1"
	dial := websocket.Dialer{EnableCompression: true}
	for _, origin := range []string{"", "https://example.org"} {
		_, res, _ := dial.Dial(url, http.Header{"Origin": {origin}})
		require(t, res != nil && res.StatusCode == 403, "origin guard")
	}
	ws, _, e := dial.Dial(url, http.Header{"Origin": {h.URL}})
	if e != nil {
		t.Fatal(e)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if e = ws.WriteJSON(object{"action": "poll", "key": key, "echo": 123}); e != nil {
		t.Fatal(e)
	}
	var first struct {
		Echo, SampleMs int
		Pawn           pawn
	}
	if e = ws.ReadJSON(&first); e != nil {
		t.Fatal(e)
	}
	require(t, first.Echo == 123 && first.SampleMs == 42 && len(first.Pawn.View) > 2500, "first scan")
	r.Lock()
	f.SampleMs++
	send(t, r, f)
	r.Unlock()
	for {
		var next struct {
			SampleMs int
			Pawn     pawn
		}
		if e = ws.ReadJSON(&next); e != nil {
			t.Fatal(e)
		}
		if next.SampleMs == 43 {
			require(t, len(next.Pawn.View) > 2500, "new view missing")
			break
		}
	}
	r.Lock()
	defer r.Unlock()
	require(t, r.interval.StreamFrames > 0 && r.interval.DownloadBytes > 0 && r.interval.DownloadBytes < 2500, "compressed output accounting")
}
func TestFilterCells(t *testing.T) {
	data := []byte{144, 128}
	for cell := 0; cell < 32; cell++ {
		data = append(data, byte(cell), 0)
		for i := 0; i < 576; i++ {
			g := byte((i*7 + cell*31 + i/24) % 240)
			data = append(data, g+45, g, g-23, byte(255-i/440))
		}
	}
	b := filterCells(data)
	t.Logf("synthetic terrain gzip %d, predicted gzip %d", len(compressResponse(data)), len(compressResponse(b)))
	require(t, len(compressResponse(b)) < len(compressResponse(data)), "predictor ineffective")
	for i := 4; i < len(b); i += 2 {
		var r, g, blue, a byte
		for end := i + 2304; i < end; i += 4 {
			r += b[i]
			g += b[i+1]
			blue += b[i+2]
			a += b[i+3]
			b[i], b[i+1], b[i+2], b[i+3] = r+g, g, blue+g, a
		}
	}
	require(t, bytes.Equal(data, b), "RGBA round trip")
	d := deltaInfo{ancestors: [32]int{19, 17, 15, 8}}
	d.changed[3] = 2
	require(t, d.unchanged(3, 19) && !d.unchanged(3, 17) && !d.unchanged(3, 8) && d.unchanged(4, 8) && !d.unchanged(4, 2), "revision chain")
}

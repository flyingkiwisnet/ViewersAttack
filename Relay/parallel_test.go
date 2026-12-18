package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestParallelMedia(t *testing.T) {
	s, err := newServer(t.TempDir(), "47831", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	secret := token()
	r := s.game(secret)
	f := frameFor(2)
	post := func(path string, seq int, body frame) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", s.origin+path, bytes.NewReader(data))
		req.Header.Set("X-VA-Game", secret)
		req.Header.Set("X-VA-Sequence", strconv.Itoa(seq))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	start := post("/game", 1, f)
	require(t, start.Code == 200 && start.Header().Get("X-VA-Parallel") == "1", "negotiation")
	raw := bytes.Repeat([]byte{83, 12, 51, 255}, 408*408)
	media := func(id int) frame {
		return frame{Game: f.Game, Raid: f.Raid, Uploads: []upload{{ID: id, Width: 408, Compressed: packedPixels(raw)}}}
	}
	// Send three batches before their game frames. Release the first two with
	// frame 3, then deliver the older frame and verify it cannot rewind the cache.
	results := make(chan int, 3)
	for _, id := range []int{4, 3, 2} {
		go func() { results <- post("/media", id, media(id)).Code }()
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for {
		r.Lock()
		waiting := r.manifestChanged != nil
		r.Unlock()
		if waiting && len(s.mediaCapacity) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("three batches did not overlap")
		}
		time.Sleep(time.Millisecond)
	}
	require(t, len(results) == 0 && len(s.gameCapacity) == 0, "media used game slots")
	f.Retain = []int{2, 3}
	f.Performance = json.RawMessage(`{"mediaInFlight":3,"mediaFailures":0}`)
	require(t, post("/game", 3, f).Code == 200, "newer manifest")
	require(t, post("/game", 2, f).Code == 204, "stale frame")
	for i := 0; i < 2; i++ {
		require(t, <-results == 200, "early media")
	}
	f.Retain = []int{2, 3, 4}
	require(t, post("/game", 4, f).Code == 200 && <-results == 200, "last media")
	for _, id := range f.Retain {
		require(t, bytes.Equal(r.pictures[id], raw), "lost concurrent batch")
	}
	require(t, r.interval.MediaPeak == 3, "peak not recorded")
	require(t, post("/media", 2, media(2)).Code == 200, "idempotent retry")
	require(t, post("/media", 3, media(9)).Code == 409, "acknowledged absent revision")
	stale := media(3)
	stale.Raid = "other"
	require(t, post("/media", 4, stale).Code == 409, "foreign raid")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	later := media(8)
	later.Sequence = 8
	require(t, r.awaitManifest(ctx, later) == 425, "cancelled wait")
	f.Retain = []int{4}
	require(t, post("/game", 5, f).Code == 200 && post("/media", 2, media(2)).Code == 409, "retired revision resurrected")
	require(t, len(r.pictures) == 1 && bytes.Equal(r.pictures[4], raw), "unrelated image evicted")
}

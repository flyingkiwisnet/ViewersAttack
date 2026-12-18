package main

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFrameFence(t *testing.T) {
	r := newRoom("", "")
	f := frameFor(1)
	f.Sequence = 10
	send(t, r, f)
	f.Sequence = 12
	f.Phase = "assault"
	send(t, r, f)
	f.Sequence = 11
	f.Phase = "staging"
	_, code := r.exchange(f)
	require(t, code == 204 && r.game.Phase == "assault" && r.interval.Stale == 1, "old frame rewound game")
}
func TestGraphicsAndHistory(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	r := s.game(token())
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	f.Pawns[0].View = []byte(`{"cells":".","pictures":[{"id":2,"pawn":1}]}`)
	send(t, r, f)
	key := join(r, "Tester")
	confirm(r, key)
	f.Phase = "assault"
	send(t, r, f)
	raw := bytes.Repeat([]byte{100, 55, 76, 255}, 128*128)
	r.pictures[2] = raw
	picture := func(enc string) *httptest.ResponseRecorder {
		c := httptest.NewRequest("POST", s.origin+"/picture?lobby="+r.code, strings.NewReader(`{"key":"`+key+`","raid":"raid","id":2}`))
		c.Header.Set("Origin", s.origin)
		c.Header.Set("Accept-Encoding", enc)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		return w
	}
	w := picture("gzip, br")
	size := w.Body.Len()
	require(t, w.Code == 200 && w.Header().Get("Content-Encoding") == "gzip" && size < len(raw), "compressed portrait")
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	z.Close()
	require(t, err == nil && bytes.Equal(b, raw), "changed pixels")
	require(t, bytes.Equal(picture("gzip;q=0").Body.Bytes(), raw), "raw fallback")
	require(t, r.interval.RawPictures == int64(2*len(raw)) && r.interval.PictureBytes == int64(size+len(raw)), "wire accounting")
	now := time.Now()
	file := s.historyPath(r.code, now)
	os.MkdirAll(filepath.Dir(file), 0700)
	row := r.sample(now, 5, 100, "1.2")
	if err := appendSample(file, row); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", s.origin+"/history?lobby="+r.code, nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	require(t, w.Code == 403, "history requires pairing")
	grant := httptest.NewRecorder()
	s.grant(grant, r)
	req.AddCookie(grant.Result().Cookies()[0])
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	rows, e := csv.NewReader(w.Body).ReadAll()
	require(t, e == nil && len(rows) == 2 && !strings.Contains(strings.Join(rows[1], ","), "Tester"), "invalid export")
	s.prune(now.AddDate(0, 0, 30))
	_, err = os.Stat(file)
	require(t, os.IsNotExist(err), "retention")
}

func TestTransferCSV(t *testing.T) {
	r := newRoom("", "")
	r.tick(1)
	f := frameFor(1)
	f.Performance = []byte(`{"traffic":{"media429":3,"recovered":2,"fromFogOfWar":123}}`)
	send(t, r, f)
	r.interval.PushXor = 4
	row := r.sample(time.Now(), 5, 1, "0")
	names := strings.Split(columns, ",")
	require(t, len(row) == len(names), "CSV width")
	got := map[string]string{}
	for i, k := range names {
		got[k] = row[i]
	}
	require(t, got["media_429_total"] == "3" && got["media_recovered_total"] == "2" && got["dirty_pixels_fogofwar_total"] == "123" && got["push_xor_cells"] == "4", "transfer counters")
}

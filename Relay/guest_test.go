package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuestViewerOnly(t *testing.T) {
	for _, enabled := range []string{"0", "1"} {
		t.Setenv("VA_TEST_GUESTS", enabled)
		s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", true)
		if err != nil {
			t.Fatal(err)
		}
		r := s.sandbox()
		post := func(path string) *httptest.ResponseRecorder {
			c := httptest.NewRequest("POST", s.origin+path, strings.NewReader(`{"action":"join","name":"Scout"}`))
			c.Header.Set("Origin", s.origin)
			c.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, c)
			return w
		}
		lobby := "?lobby=" + r.code
		require(t, !s.dev && post("/dev-lobby").Code != 200, "sandbox must stay disabled")
		require(t, post("/viewer"+lobby).Code == 401, "implicit guest")
		require(t, post("/host"+lobby+"&guest=1").Code == 403, "guest host access")
		w := post("/viewer" + lobby + "&guest=1")
		if enabled == "0" {
			require(t, w.Code == 401, "guest flag disabled")
			continue
		}
		require(t, w.Code == 200 && strings.Contains(w.Body.String(), `"name":"Guest-Scout"`), "guest join")
	}
}

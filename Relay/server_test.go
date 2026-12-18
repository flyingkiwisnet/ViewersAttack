package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestServer(t *testing.T) {
	s, err := newServer(t.TempDir(), "47831", "", "client", true)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		c := httptest.NewRequest(method, s.origin+path, strings.NewReader(body))
		if path == "/pair" {
			c.Header.Set("X-VA-Game", strings.Repeat("a", 32))
		} else if method == "POST" {
			c.Header.Set("Origin", s.origin)
		}
		for _, v := range cookies {
			c.AddCookie(v)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		return w
	}
	require(t, request("GET", "/", "").Code == 200, "embedded website")
	ticket := request("POST", "/pair", "").Body.String()
	require(t, len(ticket) == 32, "pair ticket")
	claim := func() *httptest.ResponseRecorder { return request("POST", "/claim", `{"ticket":"`+ticket+`"}`) }
	granted := claim()
	require(t, granted.Code == 200 && claim().Code == 401, "ticket replay")
	var invite struct{ Code string }
	json.Unmarshal(granted.Body.Bytes(), &invite)
	host := granted.Result().Cookies()[0]
	r := s.lookup(invite.Code)
	require(t, r == s.game(strings.Repeat("a", 32)), "stable code")
	other := s.sandbox()
	require(t, request("POST", "/host?lobby="+other.code, "{}", host).Code == 403, "host isolation")
	require(t, request("POST", "/host?lobby="+r.code, "{}", host).Code == 200, "host rejected")
	s.dev = false
	require(t, request("POST", "/viewer?lobby="+r.code+"&test=1", `{"action":"join"}`).Code == 401, "fake user in normal mode")
	var challenge string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, c *http.Request) {
		switch c.URL.Path {
		case "/token":
			sum := sha256.Sum256([]byte(c.FormValue("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || c.FormValue("client_secret") != "" || c.FormValue("redirect_uri") != s.origin+"/auth/callback" {
				t.Error("PKCE")
			}
			writeJSON(w, object{"access_token": "fixture"})
		case "/validate":
			if c.Header.Get("Authorization") != "OAuth fixture" {
				t.Error("missing token")
			}
			writeJSON(w, object{"client_id": "client", "user_id": "123", "login": "verified", "expires_in": 3600})
		default:
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	s.auth.provider = provider.URL + "/"
	start := request("GET", "/auth/twitch?lobby="+r.code, "")
	location, _ := url.Parse(start.Header().Get("Location"))
	challenge = location.Query().Get("code_challenge")
	callback := "/auth/callback?code=abc&state=" + location.Query().Get("state")
	require(t, request("GET", callback, "").Header().Get("Location") == "/?loginFailed", "state not bound")
	ok := request("GET", callback, "", start.Result().Cookies()[0])
	require(t, ok.Header().Get("Location") == "/?viewer&lobby="+r.code, "callback")
	cookies := ok.Result().Cookies()
	login := cookies[len(cookies)-1]
	join := func() object {
		w := request("POST", "/viewer?lobby="+r.code, `{"name":"forged","action":"join"}`, login)
		var result object
		json.Unmarshal(w.Body.Bytes(), &result)
		return result
	}
	require(t, join()["name"] == "verified" && join()["duplicate"] == true, "verified identity")
	request("POST", "/auth/logout", "", login)
	require(t, request("POST", "/viewer?lobby="+r.code, "{}", login).Code == 401, "logout")
	public, err := newServer(t.TempDir(), "47831", "https://example.org", "client", true)
	require(t, err == nil && !public.dev, "public origin enabled dev")
}
func TestConcurrentPolls(t *testing.T) {
	s, _ := newServer(t.TempDir(), "47831", "", "", true)
	r := s.sandbox()
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := action("join")
			q.Name = fmt.Sprint(i)
			for j := 0; j < 10; j++ {
				data, code := r.handle(start, "/viewer", frame{}, q, account{}, 0)
				var result struct{ Key string }
				if code != 200 || json.Unmarshal(data, &result) != nil || result.Key == "" {
					t.Error("poll")
					return
				}
				q.Key = result.Key
				q.Action = "poll"
			}
		}(i)
	}
	wg.Wait()
	require(t, len(r.players) == 100, "lost participant")
}

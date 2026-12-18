package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostAllowlistConfig(t *testing.T) {
	t.Setenv("VA_GAME_HASHES", "")
	open := func(mode, client string) (*server, error) {
		t.Setenv("VA_TWITCH_HOSTS", mode)
		return newServer(t.TempDir(), "47831", "https://example.org", client, false)
	}
	for _, mode := range []string{"", "0"} {
		s, err := open(mode, "client")
		require(t, err == nil && !s.hosting && !s.canHost("45"), "hosting disabled")
	}
	s, err := open("1", "client")
	require(t, err == nil && s.canHost("45") && !s.canHost(""), "existing open hosting")
	s, err = open("allowlist", "client")
	require(t, err == nil && s.hosting && !s.canHost("45"), "ID lookup should not grant hosting")
	s, err = open("allowlist:45, 234,45", "client")
	require(t, err == nil && s.canHost("45") && s.canHost("234") && !s.canHost("4") && !s.canHost(""), "exact IDs only")
	for _, mode := range []string{"all", "allowlist:", "allowlist:45,", "allowlist:,45", "allowlist:0", "allowlist:045", "allowlist:45,name", "allowlist:*", "allowlist:18446744073709551616"} {
		_, err := open(mode, "client")
		require(t, err != nil, "bad host setting accepted: "+mode)
	}
	_, err = open("allowlist:45", "")
	require(t, err != nil, "missing Twitch app accepted")
	t.Setenv("VA_GAME_HASHES", installation(token()))
	_, err = open("allowlist:45", "client")
	require(t, err != nil, "direct registrations bypassed restricted hosting")
	local, err := newServer(t.TempDir(), "47831", "", "", true)
	require(t, err == nil && local.dev && local.game(token()) != nil, "local development affected")
}

func TestHostSignIn(t *testing.T) {
	t.Setenv("VA_TWITCH_HOSTS", "allowlist:45,123456789")
	t.Setenv("VA_TEST_GUESTS", "1")
	t.Setenv("VA_GAME_HASHES", "")
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", false)
	if err != nil {
		t.Fatal(err)
	}
	var verifiedID atomic.Int64
	verifiedID.Store(46)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, c *http.Request) {
		switch c.URL.Path {
		case "/token":
			if c.FormValue("redirect_uri") != s.origin+"/auth/callback" || c.FormValue("code_verifier") == "" {
				t.Error("wrong callback")
			}
			writeJSON(w, object{"access_token": "fixture"})
		case "/validate":
			writeJSON(w, object{"client_id": "client", "user_id": strconv.FormatInt(verifiedID.Load(), 10), "login": "streamer", "expires_in": 3600})
		default:
			w.WriteHeader(404)
		}
	}))
	defer fake.Close()
	s.auth.provider = fake.URL + "/"
	secret := token()
	request := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		c := httptest.NewRequest(method, s.origin+path, strings.NewReader(body))
		switch c.URL.Path {
		case "/pair", "/game":
			c.Header.Set("X-VA-Game", secret)
			if c.URL.RawQuery == "probe" {
				c.Header.Set("X-VA-Probe", "1")
			} else {
				c.Header.Set("X-VA-Setup", "1")
			}
		default:
			if method == "POST" {
				c.Header.Set("Origin", s.origin)
			}
		}
		for _, cookie := range cookies {
			c.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, c)
		return w
	}
	require(t, request("POST", "/pair?probe", "").Code == 202 && request("POST", "/game", "{}").Code == 403, "game before consent")
	require(t, request("GET", "/auth/twitch?host=1", "").Code == 403, "orphan sign-in")
	pair := request("POST", "/pair", "")
	key := pair.Body.String()
	require(t, len(key) == 32 && pair.Header().Get("X-VA-Setup") == "1" && len(s.rooms) == 0, "pending pair")
	body := `{"ticket":"` + key + `"}`
	begun := request("POST", "/claim", body)
	require(t, begun.Code == 200 && request("POST", "/claim", body).Code == 401, "reused ticket")
	browser := begun.Result().Cookies()[0]
	require(t, browser.HttpOnly && browser.Secure && browser.MaxAge == 300, "setup cookie")
	info := request("GET", "/info", "", browser)
	var cfg struct {
		HostSetup struct{ Match, Confirm string }
	}
	json.Unmarshal(info.Body.Bytes(), &cfg)
	require(t, cfg.HostSetup.Match == strings.ToUpper(key[:6]) && cfg.HostSetup.Confirm != "" && !strings.Contains(info.Body.String(), secret), "matching code")
	confirm := `{"confirm":"` + cfg.HostSetup.Confirm + `"}`
	require(t, request("POST", "/claim", confirm, browser).Code == 401, "unsigned claim")
	login := func(swap bool) *httptest.ResponseRecorder {
		start := request("GET", "/auth/twitch?host=1", "", browser)
		u, _ := url.Parse(start.Header().Get("Location"))
		challenge := start.Result().Cookies()[0]
		callback := "/auth/callback?code=ok&state=" + u.Query().Get("state")
		if swap {
			return request("GET", callback, "", challenge)
		}
		return request("GET", callback, "", challenge, browser)
	}
	require(t, login(true).Header().Get("Location") == "/?setup&loginFailed", "swapped browser accepted")
	// Same login, different verified ID. Even with the confirmation from
	// before sign-in, this user must be unable to create or take over a room.
	viewer := login(false).Result().Cookies()[1]
	denied := request("GET", "/info", "", viewer, browser).Body.String()
	require(t, strings.Contains(denied, `"hostRestricted":true`) && strings.Contains(denied, `"twitchID":"46"`) && strings.Contains(denied, `"allowed":false`), "missing host restriction")
	require(t, !strings.Contains(denied, "123456789") && !strings.Contains(denied, cfg.HostSetup.Confirm), "other hosts or confirmation exposed")
	require(t, request("POST", "/claim", confirm, browser, viewer).Code == 403 && len(s.rooms) == 0 && s.game(secret) == nil, "unlisted host accepted")
	verifiedID.Store(45)
	logged := login(false)
	require(t, logged.Header().Get("Location") == "/?setup" && s.game(secret) == nil, "host callback bypassed consent")
	auth := logged.Result().Cookies()[1]
	require(t, request("POST", "/claim", confirm, auth).Code == 403 && request("POST", "/claim", `{"confirm":"stale"}`, auth, browser).Code == 403, "wrong setup")
	grant := request("POST", "/claim", confirm, browser, auth)
	require(t, grant.Code == 200 && request("POST", "/claim", confirm, browser, auth).Code == 403, "claim replay")
	r := s.game(secret)
	require(t, r != nil && len(s.rooms) == 1 && request("POST", "/pair?probe", "").Code == 204, "game not authorized")
	owner := grant.Result().Cookies()[1]
	require(t, owner.HttpOnly && owner.Secure && owner.SameSite == http.SameSiteStrictMode, "host cookie")
	suffix := "?lobby=" + r.code
	require(t, request("POST", "/host"+suffix, "{}", owner, viewer).Code == 403, "viewer became owner")
	require(t, request("POST", "/viewer"+suffix, `{"action":"join"}`, viewer).Code == 200, "unlisted viewer denied")
	require(t, !strings.Contains(request("GET", "/info"+suffix, "", viewer).Body.String(), "twitchID"), "ID outside setup")
	require(t, request("POST", "/host"+suffix, "{}", owner).Code == 403 && request("POST", "/host"+suffix, "{}", auth).Code == 403, "missing credential")
	require(t, request("POST", "/host"+suffix, "{}", owner, auth).Code == 200, "owned lobby inaccessible")
	require(t, request("GET", "/history"+suffix, "", owner).Code == 403, "private history")
	require(t, request("POST", "/viewer"+suffix+"&guest=1", `{"name":"fake","action":"join"}`).Code == 401, "guest login leaked")
	require(t, request("POST", "/viewer"+suffix, `{"action":"join"}`, auth).Code == 200, "Twitch viewer denied")
	require(t, request("POST", "/game", `{"game":"`+token()+`","phase":"idle","pawns":[]}`).Code == 200, "game upload denied")
	require(t, request("POST", "/auth/logout", "", auth).Code == 200 && request("POST", "/host"+suffix, "{}", owner, auth).Code == 403, "logout")
	r.linkUntil = time.Now().Add(-time.Second)
	require(t, s.game(secret) == nil, "expired link")
}

func TestHostCapacity(t *testing.T) {
	t.Setenv("VA_TWITCH_HOSTS", "1")
	s, err := newServer(t.TempDir(), "47831", "https://example.org", "client", false)
	if err != nil {
		t.Fatal(err)
	}
	bind := func(hash, subject string) (*room, int) {
		cookie := nonce()
		s.setups[cookie] = pendingHost{hash, "match", "ok", time.Now().Add(time.Minute)}
		return s.activate(cookie, "ok", subject)
	}
	id := installation(token())
	r, status := bind(id, "one")
	require(t, status == 200 && r != nil, "first setup")
	_, status = bind(id, "two")
	require(t, status == 409, "installation taken over")
	_, status = bind(installation(token()), "one")
	require(t, status == 409, "multiple installations")
	for i := 1; i < maxRooms; i++ {
		_, status = bind(installation(token()), token())
		require(t, status == 200, "admission")
	}
	_, status = bind(installation(token()), token())
	require(t, status == 503 && len(s.rooms) == maxRooms, "capacity")
	same, status := bind(id, "one")
	require(t, status == 200 && same == r, "reopening own lobby")
	s.cleanup(time.Now().Add(time.Hour))
	require(t, len(s.rooms) == 0 && len(s.setups) == 0, "session cleanup")
	again, status := bind(id, "one")
	require(t, status == 200 && again.code == r.code, "unstable viewer link")
}

// Exercise the production HTTPS/cookie path without sending any data to
// Twitch. Both the identity provider and relay use throwaway loopback ports.
func TestHostBrowser(t *testing.T) {
	if os.Getenv("VA_HOST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	t.Setenv("VA_TWITCH_HOSTS", "allowlist:1")
	t.Setenv("VA_TEST_GUESTS", "1")
	t.Setenv("VA_GAME_HASHES", "")
	ts := httptest.NewUnstartedServer(nil)
	origin := "https://" + ts.Listener.Addr().String()
	s, err := newServer(t.TempDir(), "47831", origin, "client", false)
	if err != nil {
		t.Fatal(err)
	}
	var next atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, c *http.Request) {
		switch c.URL.Path {
		case "/authorize":
			if c.URL.Query().Get("redirect_uri") != origin+"/auth/callback" {
				w.WriteHeader(400)
				return
			}
			http.Redirect(w, c, origin+"/auth/callback?code="+strconv.FormatInt(next.Add(1), 10)+"&state="+url.QueryEscape(c.URL.Query().Get("state")), 302)
		case "/token":
			writeJSON(w, object{"access_token": c.FormValue("code")})
		case "/validate":
			id := strings.TrimPrefix(c.Header.Get("Authorization"), "OAuth ")
			writeJSON(w, object{"client_id": "client", "user_id": id, "login": "TestUser" + id, "expires_in": 3600})
		default:
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	s.auth.provider = provider.URL + "/"
	ts.Config.Handler = s
	ts.StartTLS()
	defer ts.Close()
	cmd := exec.Command("node", "../Tests/Hosting.cjs", origin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v %s", err, out)
	} else {
		t.Log(string(out))
	}
}

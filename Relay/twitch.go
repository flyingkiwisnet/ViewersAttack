package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type account struct{ ID, Login string }
type flow struct {
	hostSetup               string
	code, verifier, browser string
	until                   time.Time
}
type session struct {
	sync.Mutex
	account
	bearer                          string
	expires, check, deadline, retry time.Time
}
type twitch struct {
	mu                   sync.Mutex
	id, origin, provider string
	client               *http.Client
	flows                map[string]flow
	sessions             map[string]*session
}

func newTwitch(id, origin string) *twitch {
	return &twitch{id: id, origin: origin, provider: "https://id.twitch.tv/oauth2/", client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, flows: map[string]flow{}, sessions: map[string]*session{}}
}
func nonce() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func (a *twitch) set(w http.ResponseWriter, name, value string, ttl int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Secure: strings.HasPrefix(a.origin, "https://"), HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: ttl})
}
func (a *twitch) cleanup(now time.Time) {
	a.mu.Lock()
	for k, f := range a.flows {
		if !now.Before(f.until) {
			delete(a.flows, k)
		}
	}
	list := make(map[string]*session, len(a.sessions))
	for k, s := range a.sessions {
		list[k] = s
	}
	a.mu.Unlock()
	for k, s := range list {
		s.Lock()
		if !now.Before(s.expires) || !now.Before(s.deadline) {
			a.remove(k)
		}
		s.Unlock()
	}
}
func (a *twitch) route(w http.ResponseWriter, c *http.Request, r *room) {
	switch c.Method + " " + c.URL.Path {
	case "GET /auth/twitch":
		host := c.URL.Query().Get("host") == "1"
		if a.id == "" || !host && r == nil || host && cookie(c, setupCookie) == "" {
			w.WriteHeader(404)
			return
		}
		state, verifier, browser := nonce(), nonce(), nonce()
		a.mu.Lock()
		for k, f := range a.flows {
			if time.Now().After(f.until) {
				delete(a.flows, k)
			}
		}
		for k, s := range a.sessions {
			if time.Now().After(s.expires) {
				delete(a.sessions, k)
			}
		}
		if len(a.flows) >= 512 || len(a.sessions) >= maxSessions {
			a.mu.Unlock()
			w.WriteHeader(503)
			return
		}
		pending := flow{verifier: verifier, browser: browser, until: time.Now().Add(5 * time.Minute)}
		if host {
			pending.hostSetup = cookie(c, setupCookie)
		} else {
			pending.code = r.code
		}
		a.flows[state] = pending
		a.mu.Unlock()
		a.set(w, "va_flow_"+state, browser, 300)
		challenge := sha256.Sum256([]byte(verifier))
		q := url.Values{"client_id": {a.id}, "response_type": {"code"}, "redirect_uri": {a.origin + "/auth/callback"}, "scope": {"openid"}, "state": {state}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}}
		http.Redirect(w, c, a.provider+"authorize?"+q.Encode(), 302)
	case "GET /auth/callback":
		http.Redirect(w, c, a.finish(w, c), 302)
	case "POST /auth/logout":
		a.remove(cookie(c, "va_twitch"))
		a.set(w, "va_twitch", "", -1)
		w.WriteHeader(200)
	default:
		w.WriteHeader(404)
	}
}
func (a *twitch) remove(key string) { a.mu.Lock(); defer a.mu.Unlock(); delete(a.sessions, key) }

var unavailable = errors.New("Twitch temporarily unavailable")

const maxSessions = 2048

func (a *twitch) request(req *http.Request, result any) error {
	resp, err := a.client.Do(req)
	if err != nil {
		return unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 || resp.StatusCode >= 500 {
		return unavailable
	}
	if resp.StatusCode != 200 {
		return errors.New("provider unavailable")
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
}
func (a *twitch) validate(ctx context.Context, bearer string) (account, time.Time, error) {
	var v struct {
		Client string `json:"client_id"`
		ID     string `json:"user_id"`
		Login  string
		TTL    int `json:"expires_in"`
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", a.provider+"validate", nil)
	req.Header.Set("Authorization", "OAuth "+bearer)
	if err := a.request(req, &v); err != nil {
		return account{}, time.Time{}, err
	}
	if bearer == "" || v.Client != a.id || v.ID == "" || v.Login == "" || v.TTL <= 0 {
		return account{}, time.Time{}, errors.New("invalid Twitch identity")
	}
	return account{v.ID, v.Login}, time.Now().Add(time.Duration(min(v.TTL, 28800)) * time.Second), nil
}
func (a *twitch) finish(w http.ResponseWriter, c *http.Request) string {
	q := c.URL.Query()
	state := q.Get("state")
	a.mu.Lock()
	f, ok := a.flows[state]
	valid := ok && time.Now().Before(f.until) && cookie(c, "va_flow_"+state) == f.browser
	if valid {
		delete(a.flows, state)
	}
	a.mu.Unlock()
	if !valid {
		return "/?loginFailed"
	}
	a.set(w, "va_flow_"+state, "", -1)
	back := "/?viewer&lobby=" + f.code
	if f.hostSetup != "" {
		if f.hostSetup != cookie(c, setupCookie) {
			return "/?setup&loginFailed"
		}
		back = "/?setup"
	}
	fail := back + "&loginFailed"
	if q.Get("code") == "" {
		return fail
	}
	form := url.Values{"client_id": {a.id}, "grant_type": {"authorization_code"}, "redirect_uri": {a.origin + "/auth/callback"}, "code": {q.Get("code")}, "code_verifier": {f.verifier}}
	req, _ := http.NewRequestWithContext(c.Context(), "POST", a.provider+"token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var result struct {
		Token string `json:"access_token"`
	}
	if a.request(req, &result) != nil {
		return fail
	}
	user, expires, err := a.validate(c.Context(), result.Token)
	if err != nil {
		return fail
	}
	key := nonce()
	a.mu.Lock()
	// Concurrent callbacks can complete after the initial admission check.
	old := cookie(c, "va_twitch")
	if len(a.sessions) >= maxSessions && a.sessions[old] == nil {
		a.mu.Unlock()
		return fail
	}
	delete(a.sessions, old)
	a.sessions[key] = &session{account: user, bearer: result.Token, expires: expires, check: time.Now().Add(55 * time.Minute), deadline: time.Now().Add(time.Hour)}
	a.mu.Unlock()
	a.set(w, "va_twitch", key, 28800)
	return back
}
func (a *twitch) current(c *http.Request) (account, error) {
	key := cookie(c, "va_twitch")
	if key == "" {
		return account{}, nil
	}
	a.mu.Lock()
	s := a.sessions[key]
	a.mu.Unlock()
	if s == nil {
		return account{}, nil
	}
	// Serialize revalidation only for this session. Other players keep polling.
	s.Lock()
	defer s.Unlock()
	if time.Now().After(s.expires) || time.Now().After(s.deadline) {
		a.remove(key)
		return account{}, nil
	}
	if time.Now().Before(s.retry) {
		return account{}, unavailable
	}
	if time.Now().After(s.check) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		user, expires, err := a.validate(ctx, s.bearer)
		if errors.Is(err, unavailable) {
			s.retry = time.Now().Add(3 * time.Second)
			return account{}, err
		}
		if err != nil || user.ID != s.ID {
			a.remove(key)
			return account{}, nil
		}
		s.account = user
		s.deadline = time.Now().Add(time.Hour)
		s.check = time.Now().Add(55 * time.Minute)
		if expires.Before(s.check) {
			s.check = expires
		}
	}
	a.mu.Lock()
	active := a.sessions[key] == s
	a.mu.Unlock()
	if !active {
		return account{}, nil
	}
	return s.account, nil
}

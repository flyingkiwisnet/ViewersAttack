package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Only reviewed browser assets belong in the server. Never expose local
// settings, source maps or backups placed in the web directory.
//
//go:embed wwwroot/index.html wwwroot/colony.css wwwroot/radio.css
//go:embed wwwroot/abilities.js wwwroot/battle.js wwwroot/colony.js wwwroot/combat.js
//go:embed wwwroot/game-art.js wwwroot/lobby.js wwwroot/map-overlays.js wwwroot/practice.js
//go:embed wwwroot/radio.js wwwroot/viewer-audio.js
var bundle embed.FS

func token() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func cookie(c *http.Request, name string) string {
	v, err := c.Cookie(name)
	if err != nil {
		return ""
	}
	return v.Value
}

type ticket struct {
	hash  string
	lobby *room
	until time.Time
}
type server struct {
	mediaBudget                           retainedBudget
	hosting                               bool
	hostIDs                               map[string]bool
	setups                                map[string]pendingHost
	mu                                    sync.Mutex
	address, origin, host, root           string
	local, dev, testGuests                bool
	rooms                                 map[string]*room
	tickets                               map[string]ticket
	allowedGames                          map[string]bool
	streams                               chan struct{}
	inFlight, gameCapacity, mediaCapacity chan struct{}
	web                                   http.Handler
	auth                                  *twitch
	started                               time.Time
}

func newServer(root, port, origin, clientID string, dev bool) (*server, error) {
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return nil, errors.New("invalid VA_PORT")
	}
	origin = strings.TrimRight(origin, "/")
	if origin == "" {
		origin = "http://localhost:" + port
	}
	local := origin == "http://localhost:"+port
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || (!local && u.Scheme != "https") || origin != u.Scheme+"://"+u.Host {
		return nil, errors.New("VA_PUBLIC_ORIGIN must be an HTTPS origin without a path")
	}
	assets, err := fs.Sub(bundle, "wwwroot")
	if err != nil {
		return nil, err
	}
	s := &server{address: "127.0.0.1:" + port, origin: origin, host: u.Host, root: root, local: local, dev: local && dev, rooms: map[string]*room{}, tickets: map[string]ticket{}, web: http.FileServer(http.FS(assets)), started: time.Now()}
	s.streams = make(chan struct{}, 160)
	if !local {
		s.mediaBudget.limit = 128 << 20
	}
	s.inFlight = make(chan struct{}, 128)
	s.gameCapacity = make(chan struct{}, 8)
	s.mediaCapacity = make(chan struct{}, 4)
	s.allowedGames = map[string]bool{}
	if !local {
		for _, value := range strings.Split(os.Getenv("VA_GAME_HASHES"), ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			raw, e := hex.DecodeString(value)
			if e != nil || len(raw) != 32 {
				return nil, errors.New("invalid VA_GAME_HASHES")
			}
			s.allowedGames[strings.ToLower(value)] = true
		}
	}
	s.testGuests = os.Getenv("VA_TEST_GUESTS") == "1"
	if !local {
		if err := s.configureHosts(os.Getenv("VA_TWITCH_HOSTS"), clientID); err != nil {
			return nil, err
		}
	}
	s.setups = map[string]pendingHost{}
	s.auth = newTwitch(clientID, origin)
	return s, nil
}
func (s *server) lookup(code string) *room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rooms[strings.ToUpper(code)]
}
func (s *server) game(secret string) *room {
	hash := installation(secret)
	if hash == "" {
		return nil
	}
	if !s.local && !s.allowedGames[hash] {
		return s.authorizedGame(hash)
	}
	code := strings.ToUpper(hash[:12])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rooms[code] == nil {
		if len(s.rooms) >= maxRooms {
			return nil
		}
		s.rooms[code] = newRoom(code, filepath.Join(s.root, "lobbies", code+".json"))
		s.rooms[code].budget = &s.mediaBudget
		s.rooms[code].gameHash = hash
	}
	r := s.rooms[code]
	if r.gameHash != hash {
		return nil
	}
	return r
}
func (s *server) pair(r *room) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, t := range s.tickets {
		if time.Now().After(t.until) {
			delete(s.tickets, k)
		}
	}
	key := token()
	s.tickets[key] = ticket{lobby: r, until: time.Now().Add(time.Minute)}
	return key
}
func (s *server) sandbox() *room {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rooms) >= maxRooms {
		return nil
	}
	for {
		code := strings.ToUpper(token()[:12])
		if s.rooms[code] == nil {
			r := newRoom(code, "")
			s.rooms[code] = r
			return r
		}
	}
}

const maxRooms = 8

func (s *server) cleanup(now time.Time) {
	s.mu.Lock()
	for key, pending := range s.setups {
		if !now.Before(pending.until) {
			delete(s.setups, key)
		}
	}
	for id, t := range s.tickets {
		if !now.Before(t.until) {
			delete(s.tickets, id)
		}
	}
	s.maintainRooms(now)
	s.mu.Unlock()
	s.auth.cleanup(now)
}
func (r *room) owns(c *http.Request) bool {
	if r == nil {
		return false
	}
	r.Lock()
	defer r.Unlock()
	return time.Now().Before(r.ownerUntil) && cookie(c, "va_host_"+r.code) == r.owner
}
func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}
func (s *server) grant(w http.ResponseWriter, r *room) {
	if r == nil {
		w.WriteHeader(401)
		return
	}
	r.Lock()
	if r.isClosed() {
		r.Unlock()
		w.WriteHeader(401)
		return
	}
	owner := token()
	r.owner = owner
	r.ownerUntil = time.Now().Add(12 * time.Hour)
	r.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "va_host_" + r.code, Value: owner, Path: "/", HttpOnly: true, Secure: !s.local, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	writeJSON(w, object{"code": r.code})
}
func (s *server) ServeHTTP(w http.ResponseWriter, c *http.Request) {
	path := c.URL.Path
	game := path == "/game" || path == "/pair" || path == "/media"
	origin := s.origin
	if s.local && c.Host == s.address {
		origin = "http://" + s.address
	} else if c.Host != s.host {
		w.WriteHeader(403)
		return
	}
	if path == "/ws" && c.URL.Query().Get("control") == "1" {
		s.control(w, c)
		return
	}
	origins := c.Header.Values("Origin")
	if game && origins != nil || !game && (c.Method == "POST" || path == "/ws") && (len(origins) != 1 || origins[0] != origin) {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	query := c.URL.Query()
	r := s.lookup(query.Get("lobby"))
	if strings.HasPrefix(path, "/auth/") {
		if c.Host != s.host {
			w.WriteHeader(400)
			return
		}
		if path == "/auth/twitch" && query.Get("host") == "1" && s.setupInfo(c, "") == nil {
			w.WriteHeader(403)
			return
		}
		s.auth.route(w, c, r)
		return
	}
	var user account
	if (path == "/ws" || path == "/info" || path == "/viewer" || path == "/picture" || path == "/sound" || path == "/practice") && !(s.dev && query.Get("test") == "1") {
		var authErr error
		user, authErr = s.auth.current(c)
		if authErr != nil {
			w.WriteHeader(503)
			return
		}
	}
	// Anonymous test users must opt in on every viewer request. Never
	// override an authenticated Twitch account or enable sandbox creation.
	guestAllowed := s.testGuests && r != nil && r.streamer == ""
	guest := guestAllowed && user.ID == "" && query.Get("guest") == "1"
	viewerAllowed := user.ID != "" || s.dev || guest
	if path == "/ws" {
		if !viewerAllowed {
			w.WriteHeader(401)
			return
		}
		if r == nil {
			w.WriteHeader(404)
			return
		}
		s.stream(w, c, r, user)
		return
	}
	if c.Method == "GET" || c.Method == "HEAD" {
		if path == "/history" {
			if !s.owner(r, c) {
				w.WriteHeader(403)
				return
			}
			s.history(w, r.code)
			return
		}
		if path == "/info" {
			var login any
			if user.ID != "" {
				login = user.Login
			}
			owner := s.owner(r, c)
			var link string
			if owner {
				link = r.linkID
			}
			writeJSON(w, object{"origin": s.origin, "local": s.local, "dev": s.dev, "testGuests": guestAllowed, "hostSetup": s.setupInfo(c, user.ID), "hosting": s.hosting, "hostRestricted": s.hostIDs != nil, "twitch": s.auth.id != "", "login": login, "found": r != nil, "owner": owner, "disconnect": link, "history": r != nil && r.config != "", "practiceArt": len(practiceAtlas) != 0})
			return
		}
		s.web.ServeHTTP(w, c)
		return
	}
	if c.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if path == "/dev-lobby" && s.dev {
		demo := s.sandbox()
		if demo == nil {
			w.WriteHeader(503)
			return
		}
		s.grant(w, demo)
		return
	}
	if path == "/practice" {
		s.practice(w, c, r, user, viewerAllowed)
		return
	}
	if path == "/pair" && s.hostPair(w, c) {
		return
	}
	if game {
		r = s.game(c.Header.Get("X-VA-Game"))
		if r == nil {
			w.WriteHeader(403)
			return
		}
		if !r.beginGame(path) {
			w.WriteHeader(429)
			return
		}

	} else if path == "/host" && !s.owner(r, c) {
		w.WriteHeader(403)
		return
	} else if (path == "/viewer" || path == "/sound" || path == "/picture") && !viewerAllowed {
		w.WriteHeader(401)
		return
	}
	gate := s.inFlight
	if game {
		gate = s.gameCapacity
	}
	if path == "/media" {
		gate = s.mediaCapacity
	}
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	default:
		w.WriteHeader(503)
		return
	}
	limit := int64(16 << 10)
	if path == "/media" {
		limit = 2 << 20
	}
	if path == "/game" {
		w.Header().Set("X-VA-Pipeline", "1")
		w.Header().Set("X-VA-Media", "1")
		w.Header().Set("X-VA-Parallel", "1")
		limit = 12 << 20
		w.Header().Set("X-VA-Gzip", "1")
		w.Header().Set("X-VA-Binary", "1")
		w.Header().Set("X-VA-State", "1")
		w.Header().Set("X-VA-Snapshot", "1")
		w.Header().Set("X-VA-Combat", "1")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, c.Body, limit))
	size := len(body)
	decodeStart := time.Now()
	if err == nil && path == "/game" && c.Header.Get("Content-Encoding") == "gzip" {
		z, e := gzip.NewReader(bytes.NewReader(body))
		if e != nil {
			w.WriteHeader(400)
			return
		}
		body, err = io.ReadAll(io.LimitReader(z, limit+1))
		z.Close()
		if int64(len(body)) > limit {
			w.WriteHeader(413)
			return
		}
	}
	if err != nil {
		w.WriteHeader(413)
		return
	}
	if path == "/claim" {
		var q struct{ Ticket, Confirm string }
		if json.Unmarshal(body, &q) != nil {
			w.WriteHeader(400)
			return
		}
		if q.Confirm != "" {
			s.finishSetup(w, c, q.Confirm)
		} else {
			s.beginSetup(w, c, q.Ticket)
		}
		return
	}

	if r == nil {
		w.WriteHeader(404)
		return
	}
	inflated := time.Now()
	var f frame
	var q input
	switch path {
	case "/pair":
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, s.pair(r))
		return
	case "/game", "/media":
		if value := c.Header.Get("X-VA-Sequence"); value != "" {
			f.Sequence, err = strconv.ParseUint(value, 10, 64)
			if f.Sequence == 0 {
				w.WriteHeader(400)
				return
			}
		}
		if err == nil {
			if path == "/game" {
				if c.Header.Get("Content-Type") == snapshotType {
					err = errWire
					if c.Header.Get("X-VA-Delta") == "" && c.Header.Get("X-VA-Key") == "" {
						err = decodeForRoom(body, &f, r)
					}
					if err != nil {
						r.Lock()
						code := 400
						if err == errGridBase {
							code = 412
							r.interval.delivery().combat.resync++
						} else {
							r.interval.delivery().rejected++
						}
						r.interval.UploadBytes += int64(size)
						r.Unlock()
						w.WriteHeader(code)
						return
					}
					if header := c.Header.Get("X-VA-Detail"); header != "" {
						f.snapshot.sample = parseSnapshotDetail(header, len(body))
						f.snapshot.badDetail = f.snapshot.sample == nil
					}
				} else if status := r.decodeFrame(body, c.Header.Get("X-VA-Key"), c.Header.Get("X-VA-Delta"), &f); status != 200 {
					w.WriteHeader(status)
					return
				}
				tablesDone := f.timing.tablesDone
				if tablesDone.IsZero() {
					tablesDone = time.Now()
				}
				f.timing = timingHeaders(c.Header, decodeStart)
				f.timing.inflated, f.timing.tablesDone = inflated, tablesDone
			} else if c.Header.Get("Content-Type") == "application/vnd.va.media" {
				err = decodeMedia(body, &f)
				f.binaryMedia = true
			} else {
				err = json.Unmarshal(body, &f)
			}
		}
	case "/host", "/viewer", "/picture", "/sound":
		if path == "/host" {
			if !s.owner(r, c) {
				w.WriteHeader(403)
				return
			}
		} else if !viewerAllowed {
			w.WriteHeader(401)
			return
		}
		err = json.Unmarshal(body, &q)
		if err == nil && path == "/host" && q.Action == "disconnect" {
			s.disconnectHost(w, c, r, q.Key)
			return
		}
		if guest && path == "/viewer" && q.Action == "join" {
			q.Name = "Guest-" + q.Name
		}
	default:
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if path == "/media" && f.Sequence > 0 {
		if status := r.awaitManifest(c.Context(), f); status != 200 {
			w.WriteHeader(status)
			return
		}
	}
	data, status := r.handle(s.started, path, f, q, user, size)
	if path == "/game" {
		w.Header().Set("X-VA-Now", strconv.FormatInt(time.Since(s.started).Milliseconds()+1, 10))
	}
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	if path == "/sound" || path == "/picture" {
		w.Header().Set("Content-Type", "application/octet-stream")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	rawSize := len(data)
	if path == "/picture" || path == "/viewer" {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if path == "/picture" {
		w.Header().Add("Vary", "X-VA-Filter")
	}
	if path == "/picture" && len(data) > 2048 && c.Header.Get("X-VA-Filter") == "2" {
		terrain := rawSize != 128*128*4 && rawSize != 64*64*4
		if packed := r.encodeGraphics(q.Raid, data, terrain); len(packed) < len(data) {
			data = packed
			w.Header().Set("X-VA-Filter", "2")
		}
	} else if (path == "/picture" || path == "/viewer") && len(data) > 2048 && acceptsGzip(c.Header.Get("Accept-Encoding")) {
		w.Header().Set("Content-Encoding", "gzip")
		packed := compressResponse(data)
		sprite := rawSize == 128*128*4 || rawSize == 64*64*4
		if path == "/picture" && !sprite && q.Cells != nil && c.Header.Get("X-VA-Filter") == "1" {
			if predicted := filterCells(data); predicted != nil {
				if alt := compressResponse(predicted); len(alt) < len(packed) && len(alt) < len(data) {
					packed = alt
					w.Header().Set("X-VA-Filter", "1")
				}
			}
		}
		if len(packed) < len(data) {
			data = packed
		} else {
			w.Header().Del("Content-Encoding")
		}
	}
	if path == "/viewer" || path == "/picture" || path == "/sound" {
		r.Lock()
		if path == "/picture" {
			r.interval.RawPictures += int64(rawSize)
			r.interval.Pictures++
			if len(data) > 0 && (rawSize == 128*128*4 || rawSize == 64*64*4) {
				r.interval.SpriteBytes += len(data)
			} else {
				r.interval.TerrainBytes += len(data)
			}
		}
		r.record(r.now, path, len(data))
		r.Unlock()
	}
	w.Write(data)
}
func compressResponse(data []byte) []byte {
	var buf bytes.Buffer
	z := gzipWriters.Get().(*gzip.Writer)
	z.Reset(&buf)
	z.Write(data)
	z.Close()
	z.Reset(io.Discard)
	gzipWriters.Put(z)
	return buf.Bytes()
}

func (r *room) handle(start time.Time, path string, f frame, q input, user account, size int) ([]byte, int) {
	if path == "/game" {
		if !f.prepareViews() {
			return nil, 400
		}
		f.timing.prepared = time.Now()
	} else if path == "/media" && len(f.Uploads) > 0 {
		r.preparePixels(&f)
	}
	r.Lock()
	if path == "/game" {
		f.timing.locked = time.Now()
	}
	defer r.Unlock()
	if r.isClosed() {
		return nil, 403
	}
	if r.gameHash == "" {
		r.touched.Store(time.Now().Unix())
	}
	r.tick(time.Since(start).Milliseconds() + 1)
	var out object
	var data []byte
	status := 200
	switch path {
	case "/game":
		out, status = r.exchangePrepared(f)
		if status == 200 {
			r.lastGame = time.Now().Unix()
			r.touched.Store(r.lastGame)
		}
		if status == 204 {
			r.interval.delivery().staleBytes += size
		}
		if status == 200 && (f.snapshot != nil || f.timing.fallback) {
			r.interval.delivery().frame(f, size, time.Since(start).Milliseconds()+1)
		}
	case "/media":
		if code := r.mediaStatus(f); code != 200 {
			return nil, code
		}
		if f.binaryMedia {
			r.interval.BinaryUploads++
		}
		current := r.game
		current.Uploads = f.Uploads
		current.SoundUploads = f.SoundUploads
		if !r.updateMedia(current) {
			r.record(r.now, path, size)
			return nil, 412
		}
		// A parallel sender only publishes acknowledged revisions. Do not
		// acknowledge discarded, malformed or over-budget pictures as cached.
		if f.Sequence > 0 {
			for _, u := range f.Uploads {
				if r.pictures[u.ID] == nil {
					r.record(r.now, path, size)
					return nil, 409
				}
			}
		}
	case "/host":
		out = r.host(q)
	case "/viewer":
		out = r.view(q, user)
	default:
		data, status = r.readMedia(q, user, path == "/sound")
	}
	if status != 200 {
		if path == "/picture" {
			r.interval.PictureMisses++
		}
		if path == "/game" {
			r.interval.UploadBytes += int64(size)
		}
		return nil, status
	}
	if out != nil {
		var err error
		data, err = json.Marshal(out)
		if err != nil {
			return nil, 500
		}
	}
	if path == "/game" || path == "/media" {
		r.record(r.now, path, size)
	}
	return data, 200
}

func main() {
	root := os.Getenv("VA_DATA_DIR")
	if root == "" {
		root = "."
	}
	config := []byte("{}")
	if b, e := os.ReadFile(filepath.Join(root, "appsettings.json")); e == nil {
		config = b
	}
	var settings map[string]string
	if err := json.Unmarshal(config, &settings); err != nil {
		log.Fatal(err)
	}
	id := defaultClientID
	if configured, ok := settings["VA_TWITCH_CLIENT_ID"]; ok {
		id = configured
	}
	if value, set := os.LookupEnv("VA_TWITCH_CLIENT_ID"); set {
		id = value
	}
	port := os.Getenv("VA_PORT")
	if port == "" {
		port = "47831"
	}
	app, err := newServer(root, port, os.Getenv("VA_PUBLIC_ORIGIN"), id, os.Getenv("VA_DEV_MODE") == "1")
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: app.address, Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Viewers Attack! Go relay at %s/ (development users: %t)", app.origin, app.dev)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go app.monitor(ctx)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				app.cleanup(now)
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		<-ctx.Done()
		deadline, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		srv.Shutdown(deadline)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

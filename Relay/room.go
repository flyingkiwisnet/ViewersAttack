package main

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

type player struct {
	wantTerrain                          bool
	bulk                                 *terrainLink
	bufferPawn                           int
	bufferAt                             int64
	bufferRaid                           string
	installed                            map[int]bool
	sharp                                bool
	loadedPawn                           int
	loadedRaid                           string
	loadedAt                             int64
	terrain                              cellHistory
	id, name, subject, decision, message string
	queued, away, sound                  bool
	pawn, sequence, reserved             int
	ping                                 *int
	seen, activity, sent                 int64
	pending                              *order
	quickAck                             controlAck
	summary                              *debrief
}

func (p *player) identity() string {
	if p.subject != "" {
		return "twitch:" + p.subject
	}
	return "dev:" + strings.ToLower(p.name)
}

// All mutations, including the snapshot used for a viewer response, are
// serialized per lobby. No network reads or writes under the lobby lock.
type room struct {
	budget                      *retainedBudget
	done                        chan struct{}
	linkID                      string // Unique to a single Twitch-hosted room lifetime.
	lastGame, stamped           int64
	streamer                    string    // Immutable Twitch ID for self-service lobbies only.
	linkUntil                   time.Time // Protected by server.mu.
	grids                       gridWindow
	holding, holdDone           bool
	releaseLoaded, forwardReady int
	extraWait                   int64
	deploymentAtStart           *deployment
	deploymentMs                int64
	loadUntil                   int64
	deployment                  *deployment
	bases                       [2]*stateBase
	reservationsMade            bool
	manifestChanged             chan struct{}
	sync.Mutex
	gameHash                                      string
	touched                                       atomic.Int64
	ownerUntil                                    time.Time
	gameGate                                      sync.Mutex
	window                                        time.Time
	frames, pairs                                 int
	code, owner, config, settingsError, completed string
	players                                       map[string]*player
	blocked                                       map[string]string
	prefs                                         settings
	game                                          frame
	byID                                          map[int]*pawn
	lastReport                                    *report
	briefUntil                                    int64
	now, active, deadline, seen                   int64
	demo                                          *simulation
	media
	stats
}

func (r *room) beginGame(path string) bool {
	r.gameGate.Lock()
	defer r.gameGate.Unlock()
	if time.Since(r.window) >= time.Second {
		r.window = time.Now()
		r.frames = 0
		r.pairs = 0
	}
	if path == "/pair" {
		r.pairs++
	} else {
		r.frames++
	}
	if path == "/pair" {
		return r.pairs <= 4
	}
	return r.frames <= 40
}

func newRoom(code, config string) *room {
	r := &room{done: make(chan struct{}), code: code, owner: token(), config: config, players: map[string]*player{}, blocked: map[string]string{}, prefs: settings{25, 10, true, 20, 90}}
	r.touched.Store(time.Now().Unix())
	r.game.Phase = "idle"
	if config != "" {
		b, err := os.ReadFile(config)
		if os.IsNotExist(err) {
			b, err = os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(config)), "host-settings.json"))
		}
		v := r.prefs
		if err == nil && json.Unmarshal(b, &v) == nil {
			r.prefs = v.clamp()
		} else if !os.IsNotExist(err) {
			r.settingsError = "Could not read settings. Using defaults."
		}
	}
	return r
}
func (r *room) save(s settings) {
	r.prefs = s.clamp()
	r.settingsError = ""
	if r.config == "" {
		return
	}
	// Saving from an idle browser must not renew an old game connection.
	last := r.lastGame
	if r.streamer != "" && last == 0 {
		if fi, err := os.Lstat(r.config); err == nil && fi.Mode().IsRegular() {
			last = fi.ModTime().Unix()
		}
	}
	b, _ := json.Marshal(r.prefs)
	if os.MkdirAll(filepath.Dir(r.config), 0700) != nil || os.WriteFile(r.config+".tmp", b, 0600) != nil || os.Rename(r.config+".tmp", r.config) != nil {
		r.settingsError = "Settings applied in memory only. Could not save lobby settings."
	} else if r.streamer != "" && last != 0 {
		stamp := time.Unix(last, 0)
		if os.Chtimes(r.config, stamp, stamp) != nil {
			r.stamped = 0
		}
	}
}
func (r *room) live() bool    { return r.game.Game != "" && r.demo == nil }
func (r *room) stalled() bool { return r.live() && r.now-r.seen > 2500 }
func (r *room) playing() bool { return r.game.Phase == "assault" && !r.game.Paused && !r.stalled() }
func (r *room) left(p *player) int64 {
	return max(0, int64(r.prefs.IdleSeconds)*1000-r.active+p.activity)
}
func (r *room) slots() int {
	n := len(r.game.Pawns) * r.prefs.Share / 100
	if n == 0 && len(r.game.Pawns) > 0 && r.prefs.AllowOne && r.prefs.Share > 0 {
		n = 1
	}
	return min(maxViewerRaiders, r.prefs.Limit, n)
}
func (r *room) open() bool { return r.game.Phase == "staging" && r.deadline > r.now && r.slots() > 0 }
func (r *room) release(p *player, msg string) {
	if p.pawn != 0 {
		if r.demo != nil {
			r.demo.stop(p.pawn)
		}
		if s := p.summary; s != nil && (s.Outcome == "Planning" || s.Outcome == "Assault") {
			s.Outcome = "Control released"
		}
	}
	p.quickAck = controlAck{}
	p.terrain = cellHistory{}
	p.reserved = 0
	p.loadedPawn = 0
	p.pawn = 0
	p.pending = nil
	p.message = msg
}
func (r *room) end(msg string) {
	if r.game.Raid != "" {
		r.completed = r.game.Raid
	}
	results := []outcome{}
	for _, p := range r.players {
		p.terrain = cellHistory{}
		if p.pawn != 0 || p.decision == "ready" {
			r.release(p, msg)
		}
		p.decision = ""
		if s := p.summary; r.demo != nil && s != nil && s.Raid == r.game.Raid {
			result := s.Outcome
			if result == "" {
				result = "Control released"
			}
			results = append(results, outcome{s.ID, p.name, s.Pawn, result, s.LastStatus, s.Orders, ""})
		}
	}
	if r.demo != nil {
		r.lastReport = &report{r.game.Raid, &msg, results}
	}
	r.reservationsMade = false
	r.demo = nil
	r.deadline = 0
	r.briefUntil = 0
	r.loadUntil = 0
	r.deployment = nil
	r.deploymentAtStart = nil
	r.deploymentMs = 0
	r.holdDone = false
	r.holding = false
	r.extraWait = 0
	r.releaseLoaded = 0
	r.forwardReady = 0
	r.bases = [2]*stateBase{}
	r.grids = gridWindow{}
	r.game = frame{Phase: "idle"}
	r.byID = nil
	r.freeMedia(r.media.charged)
	r.media = media{}
}
func (r *room) tick(now int64) {
	if r.game.Phase == "assault" && !r.game.Paused {
		end := now
		if r.live() {
			end = min(end, r.seen+2500)
		}
		r.active += max(0, end-r.now)
	}
	r.now = now
	for key, p := range r.players {
		gap := now - p.seen
		if gap > 4500 && !p.away {
			p.away = true
			r.interval.Disconnects++
			p.pending = nil
			p.ping = nil
			if r.demo != nil && p.pawn != 0 {
				r.demo.stop(p.pawn)
			}
		}
		if gap > 20000 {
			if p.pawn != 0 {
				r.release(p, "Reconnect window expired. AI took over.")
			} else if p.queued {
				p.message = "Reconnect window expired. Join the queue again."
			}
			p.queued = false
			p.reserved = 0
			p.decision = ""
			if gap > 60000 {
				delete(r.players, key)
			}
		} else if p.pawn != 0 && r.playingFor(p) && r.left(p) == 0 {
			r.release(p, "No activity. Your raider returned to AI.")
		}
		if r.stalled() || (p.pending != nil && now-p.sent > 2500) {
			p.pending = nil
		}
	}
	if r.stalled() && (now-r.seen > 30000 || r.game.Raid == "" && now-r.seen > 3500) {
		r.end("Game disconnected. Control released.")
	}
	if r.demo != nil && now-r.game.SampleMs >= 40 {
		r.demo.advance(now)
		r.update(r.demo.snapshot(now))
	}
}
func (r *room) draw() {
	r.deadline = 0
	var pool []*player
	for _, p := range r.players {
		if p.decision != "ready" || !p.queued {
			continue
		}
		p.decision = ""
		if p.away {
			p.message = "Offline at the draw. Queued for the next raid."
			continue
		}
		pool = append(pool, p)
	}
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	pick := assignmentOrder(r.game.Pawns)
	r.reconcile(pool, pick)
	for i, p := range pool {
		if i >= r.slots() {
			p.message = "Missed the draw. Queued for the next raid."
			continue
		}
		a := r.game.Pawns[pick[i]]
		p.pawn = a.ID
		p.activity = r.active
		p.queued = false
		p.message = "Assigned to " + a.Name
		p.summary = &debrief{Pawn: a.Name, LastStatus: a.Status, Raid: r.game.Raid, ID: a.ID}
	}
}
func (r *room) update(f frame) {
	if rep := f.Report; rep != nil && rep.Raid == r.game.Raid {
		if rep.Reason != nil {
			r.lastReport = rep
			r.interval.Completed++
			r.interval.Participants += len(rep.Outcomes)
			for _, o := range rep.Outcomes {
				if o.Extraction != "" {
					r.interval.Extractions++
				}
				if o.Result == "Died" {
					r.interval.Deaths++
				}
			}
		}
		rows := map[int]outcome{}
		for _, o := range rep.Outcomes {
			rows[o.ID] = o
		}
		for _, p := range r.players {
			if s := p.summary; s != nil && s.Raid == rep.Raid {
				if o, ok := rows[s.ID]; ok {
					s.Outcome = o.Result
					if o.Extraction != "" {
						s.Outcome += " · " + o.Extraction
					}
					s.LastStatus = o.Health
					s.Orders = o.Orders
					if rep.Reason != nil {
						s.Ending = *rep.Reason
					}
				}
			}
		}
	}
	if f.Raid != r.game.Raid {
		if r.game.Raid != "" {
			reason := f.ReleaseReason
			if reason == "" {
				reason = "Viewer control ended for this group."
			}
			r.end(reason)
		}
		r.briefUntil = 0
		r.loadUntil = 0
		r.deployment = nil
		r.deploymentAtStart = nil
		r.deploymentMs = 0
		r.holdDone = false
		r.holding = false
		r.extraWait = 0
		r.releaseLoaded = 0
		r.forwardReady = 0
		if f.Phase == "staging" && r.completed != f.Raid {
			r.deadline = r.now + int64(r.prefs.Seconds)*1000
			if f.Immediate {
				r.deadline = min(r.deadline, r.now+15000)
			}
		}
	}
	if f.Objective == "" {
		f.Objective = "Assault"
	}
	r.game = f
	r.byID = make(map[int]*pawn, len(f.Pawns))
	for i := range f.Pawns {
		a := &f.Pawns[i]
		r.byID[a.ID] = a
	}
	if r.deadline != 0 {
		closeCheck := f.Phase == "assault" || r.now >= r.deadline
		if f.Immediate {
			_, waiting := r.responses()
			closeCheck = closeCheck || waiting == 0 || r.slots() == 0
		}
		if f.PodsIncoming {
			// Expire the window but keep decisions until the actual roster arrives.
			// Zero is reserved for a consumed or cancelled draw.
			if closeCheck || f.PodsClosed {
				r.deadline = min(r.deadline, max(1, r.now))
				r.reservePassengers()
			}
		} else if closeCheck {
			r.draw()
		}
	}
	for _, p := range r.players {
		if p.pawn == 0 {
			continue
		}
		a := r.byID[p.pawn]
		if a == nil {
			if r.demo != nil {
				p.summary.Outcome = r.demo.outcome(p.pawn)
			}
			r.release(p, "Your raider is no longer available. Control released.")
			continue
		}
		if p.pending != nil && a.Ack >= p.pending.Number {
			r.ack(r.now, r.now-p.sent)
			p.pending = nil
			if f.Report == nil {
				p.summary.Orders++
			}
		}
		if a.Preparing {
			p.activity = r.active
		}
		if a.Preparing || f.Paused || (p.pending != nil && !allowed(p.pending.Action, r.objectiveFor(p.pawn))) {
			p.pending = nil
		}
		p.summary.LastStatus = a.Status
		p.summary.Assault = p.summary.Assault || f.Phase == "assault" && !a.Preparing
	}
}

// This validation touches only the request's private frame. Live HTTP
// requests prepare before locking. Session and sequence checks stay atomic.
func (f *frame) prepareViews() bool {
	if len(f.Ahead) > 64 || len(f.Uploads) > 8 || len(f.SoundUploads) > 4 || len(f.Retain) > 2048 || len(f.Pawns) > 2048 ||
		len(f.Raid) > 128 || len(f.ReleaseReason) > 4096 || len(f.Objective) > 128 || len(f.Performance) > 256<<10 ||
		len(f.Armed) > 2048 || len(f.KeepSounds) > 64 || f.Report != nil && len(f.Report.Outcomes) > 2048 {
		return false
	}
	if len(f.Game) != 32 || f.Pawns == nil || (f.Phase != "idle" && f.Phase != "assault" && f.Phase != "staging") {
		return false
	}
	ids := make(map[int]bool, len(f.Pawns))
	for i := range f.Pawns {
		p := &f.Pawns[i]
		if p.ID == 0 || ids[p.ID] || len(p.Name) > 1024 || len(p.Status) > 4096 || len(p.Result) > 4096 || len(p.View) > 2<<20 {
			return false
		}
		ids[p.ID] = true
		if p.parts == nil && len(p.View) > 0 && json.Unmarshal(p.View, &p.sight) != nil {
			return false
		}
	}
	for _, p := range f.Pawns {
		if p.sight != nil && !p.sight.withinLimits() {
			return false
		}
	}
	return true
}

func (r *room) exchange(f frame) (object, int) {
	if !f.prepareViews() {
		return nil, 400
	}
	return r.exchangePrepared(f)
}

func (r *room) exchangePrepared(f frame) (object, int) {
	if r.live() && r.game.Game != f.Game {
		return nil, 409
	}
	if r.live() && r.game.Sequence != 0 && f.Sequence <= r.game.Sequence {
		r.interval.Stale++
		return nil, 204
	}
	if r.demo != nil {
		r.end("Game connected. Simulation ended.")
	}
	r.seen = r.now
	body := f
	body.anchor = nil
	body.Uploads = nil
	body.SoundUploads = nil

	r.installGrid(f)
	r.update(body)
	if f.anchor != nil {
		r.bases = [2]*stateBase{f.anchor, r.bases[0]}
	}
	if f.deltaSaved > 0 {
		r.interval.StateDeltas++
		r.interval.StateSaved += f.deltaSaved
	}
	r.updateMedia(f)
	var perf struct{ MediaInFlight int }
	if len(f.Performance) > 0 && json.Unmarshal(f.Performance, &perf) == nil {
		r.interval.MediaPeak = max(r.interval.MediaPeak, perf.MediaInFlight)
	}
	if r.manifestChanged != nil {
		close(r.manifestChanged)
		r.manifestChanged = nil
	}
	leases := []lease{}
	waiting := 0
	for _, p := range r.players {
		if p.queued && !p.away && p.graphicsPawn() == 0 && r.blocked[p.identity()] == "" {
			waiting++
		}
		if p.pawn != 0 && !p.away {
			leases = append(leases, lease{p.pawn, p.name, p.pending, p.sound})
		}
	}
	reply := object{"waiting": waiting, "raid": f.Raid, "leases": leases, "cacheV2": true, "preload": f.Phase == "assault" && len(leases) > 0 || f.Phase == "staging" && (r.open() || len(leases) > 0 || f.PodsIncoming && r.deadline != 0 && r.slots() > 0)}
	if f.PodsIncoming && r.reservationsMade {
		var previews []int
		for _, p := range r.players {
			if id := p.graphicsPawn(); id != 0 && !p.away {
				previews = append(previews, id)
			}
		}
		reply["previewIds"] = previews
	}
	if f.Phase == "idle" {
		reply["immediateMin"] = r.immediateMinimum()
	}
	r.deployment = r.measureDeployment(f)
	if r.deployment != nil {
		reply["deploy"] = r.deployment
	}
	if f.Immediate && f.Phase == "staging" {
		ready, _ := r.responses()
		reply["readyCount"] = ready
		reply["readyMs"] = max(0, r.deadline-r.now)
		// Start planning once an assigned scan reaches the relay, not while
		// the game is still waiting to receive the draw.
		if f.Adaptive && r.deployment != nil {
			reply["briefMs"] = r.briefing()
		} else if !f.Adaptive && len(leases) > 0 {
			if r.briefUntil == 0 {
				for _, l := range leases {
					if a := r.byID[l.Pawn]; a != nil && a.sight != nil {
						r.briefUntil = r.now + 5000
						break
					}
				}
			}
			reply["briefMs"] = r.briefing()
		}
	}
	return reply, 200
}
func (r *room) common() object {
	return object{"deploy": r.deployment, "podsIncoming": r.game.PodsIncoming, "immediate": r.game.Immediate, "briefMs": r.briefing(), "live": r.live(), "stalled": r.stalled(), "raid": r.game.Raid, "phase": r.game.Phase, "paused": r.game.Paused, "objective": r.game.Objective, "remaining": max(0, r.deadline-r.now), "slots": r.slots()}
}
func (r *room) host(q input) object {
	switch q.Action {
	case "settings":
		if r.game.Phase == "idle" {
			r.save(q.settings)
		}
	case "stop":
		if r.demo != nil {
			r.end("Simulation complete. Join again to replay.")
		} else {
			r.deadline = 0
			r.completed = r.game.Raid
			r.reservationsMade = false
			for _, p := range r.players {
				p.reserved = 0
				p.decision = ""
				if p.pawn != 0 {
					r.release(p, "Host returned all raiders to AI.")
				}
			}
		}
	case "release", "block":
		for _, p := range r.players {
			if p.id != q.Participant {
				continue
			}
			if q.Action == "block" {
				r.blocked[p.identity()] = p.name
				for _, v := range r.players {
					if v.identity() == p.identity() {
						v.decision = ""
						v.queued = false
						r.release(v, "Blocked by the host.")
					}
				}
			} else if q.Raid == r.game.Raid && p.pawn != 0 {
				r.release(p, "Host returned your raider to AI.")
			}
		}
	case "unblock":
		delete(r.blocked, q.Participant)
		for _, p := range r.players {
			if p.identity() == q.Participant {
				p.message = "Unblocked. You can join the next raid."
			}
		}
	case "demo", "advance", "lootDemo", "kidnapDemo":
		r.simulate(q.Action)
	}
	out := r.common()
	out["diagnostics"] = r.diagnostics()
	out["settings"] = r.prefs
	out["settingsError"] = r.settingsError
	out["count"] = len(r.game.Pawns)
	out["demo"] = r.demo != nil
	out["lastReport"] = r.lastReport
	// Keep the roster stable across polls so that moderation buttons retain focus.
	roster, blocked := []object{}, []object{}
	for _, p := range r.players {
		var name any
		if a := r.byID[p.pawn]; a != nil {
			name = a.Name
		}
		roster = append(roster, object{"id": p.id, "name": p.name, "verified": p.subject != "", "blocked": r.blocked[p.identity()] != "", "queued": p.queued, "decision": p.decision, "away": p.away, "pingMs": p.ping, "delayed": !p.away && r.now-p.seen > 1500, "idleWarning": p.pawn != 0 && r.playingFor(p) && r.left(p) <= 15000, "pawn": name})
	}
	for id, name := range r.blocked {
		blocked = append(blocked, object{"id": id, "name": name})
	}
	for _, list := range [][]object{roster, blocked} {
		sort.Slice(list, func(i, j int) bool { return list[i]["id"].(string) < list[j]["id"].(string) })
	}
	out["roster"] = roster
	out["blocked"] = blocked
	return out
}

func (r *room) view(q input, user account) object {
	key := q.Key
	p := r.players[key]
	if key != "" && (p == nil || p.subject != user.ID) {
		return object{"expired": true}
	}
	if p == nil {
		if q.Action != "join" {
			return object{"expired": true}
		}

		key = token()
		if user.ID != "" {
			for old, v := range r.players {
				if v.subject == user.ID {
					if !v.away {
						return object{"duplicate": true}
					}
					delete(r.players, old)
					p = v
					p.name = user.Login
					break
				}
			}
		}
		if p == nil {
			if len(r.players) >= 150 {
				return object{"full": true}
			}
			name := user.Login
			if user.ID == "" {
				var runes []rune
				for _, ch := range q.Name {
					if unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '-' || ch == '_' {
						runes = append(runes, ch)
					}
					if len(runes) == 18 {
						break
					}
				}
				name = string(runes)
				if name == "" {
					name = "Scout-" + key[:4]
				}
			}
			p = &player{id: token(), name: name, subject: user.ID}
		}
		r.players[key] = p
	}

	p.ping = nil
	if !p.away && q.PingMs != nil && *q.PingMs >= 0 && *q.PingMs <= 60000 {
		p.ping = q.PingMs
	}
	if p.away {
		r.interval.Reconnects++
	}
	p.away = false
	p.seen = r.now
	p.sound = q.Sound
	blocked := r.blocked[p.identity()] != ""
	if blocked {
		p.message = "Blocked by the host."
	} else if q.Action == "join" && p.pawn == 0 && !p.queued {
		p.queued = true
		p.summary = nil
		p.message = "Standing by for the next raid."
	}
	if q.Action == "leave" {
		r.release(p, "")
		delete(r.players, key)
		return object{"expired": true}
	}
	if q.Raid == r.game.Raid && !blocked {
		if q.LoadedPawn == -1 {
			p.loadedPawn = 0
		}
		if q.LoadedPawn != 0 && q.LoadedPawn == p.graphicsPawn() && r.game.Phase == "staging" {
			p.loadedPawn = q.LoadedPawn
			p.loadedRaid = q.Raid
			p.loadedAt = r.now
		}
		if (q.Action == "ready" || q.Action == "skip") && r.open() && p.queued && p.decision == "" {
			p.decision = q.Action
			p.message = "Confirmed. Waiting for the draw."
			if q.Action == "skip" {
				p.message = "Skipping this raid."
			}
		}
		if q.Action == "release" && p.pawn != 0 {
			r.release(p, "Control handed back to AI.")
		}
		if p.pawn != 0 && r.playingFor(p) {
			if q.Action == "present" {
				p.activity = r.active
			}
			if allowed(q.Action, r.objectiveFor(p.pawn)) && q.validOrder() && r.byID[p.pawn].accepts(q.order) && q.Number > p.sequence && p.pending == nil {
				r.interval.Commands++
				p.sequence = q.Number
				p.pending = &q.order
				p.activity = r.active
				p.sent = r.now
				if r.demo != nil {
					r.demo.execute(p.pawn, q.order, r.now)
					r.update(r.demo.snapshot(r.now))
				}
			}
		}
	}
	out := r.common()
	out["key"] = key
	out["blocked"] = blocked
	out["name"] = p.name
	out["message"] = p.message
	out["queued"] = p.queued
	out["decision"] = p.decision
	out["sequence"] = p.sequence
	out["sampleMs"] = r.game.SampleMs
	if age := r.now - r.game.timing.capture; p.pawn != 0 && r.game.timing.capture > 0 && age >= 0 && age < 60000 {
		out["stateAgeMs"] = age
	}
	out["open"] = r.open()
	out["pending"] = p.pending != nil
	out["pawn"] = r.byID[p.pawn]
	if r.game.PodsIncoming && !blocked && p.reserved != 0 && !p.away {
		out["preview"] = r.byID[p.graphicsPawn()]
	}
	if a := r.byID[p.pawn]; a != nil {
		if a.Preparing {
			out["phase"] = "staging"
		}
		out["objective"] = r.objectiveFor(p.pawn)
	}
	if a := r.byID[p.pawn]; a != nil && a.View != nil && q.KnownSample > 0 && q.KnownSample == r.game.SampleMs && q.KnownPawn == a.ID && q.Raid == r.game.Raid {
		brief := *a
		brief.View = nil
		out["pawn"] = &brief
		out["sameView"] = true
	}
	if a, _ := out["pawn"].(*pawn); a != nil && p.quickAck.Pawn == a.ID && p.quickAck.Number > a.Ack {
		brief := *a
		brief.Ack, brief.Result = p.quickAck.Number, p.quickAck.Result
		out["pawn"] = &brief
	}
	if a, _ := out["preview"].(*pawn); a != nil && a.fx != nil {
		out["preview"] = a.withEffects()
	}
	if a, _ := out["pawn"].(*pawn); a != nil && a.fx != nil && !q.compactEffects && out["sameView"] != true {
		out["pawn"] = a.withEffects()
	}
	out["summary"] = nil
	out["idleMs"] = nil
	if p.pawn == 0 {
		out["summary"] = p.summary
	} else if r.playingFor(p) {
		out["idleMs"] = r.left(p)
	}
	return out
}

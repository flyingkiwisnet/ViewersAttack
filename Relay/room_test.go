package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func require(t *testing.T, ok bool, reason string) {
	t.Helper()
	if !ok {
		t.Fatal(reason)
	}
}
func action(s string) input { return input{order: order{Action: s}} }
func join(r *room, name string) string {
	q := action("join")
	q.Name = name
	return r.view(q, account{})["key"].(string)
}
func frameFor(count int) frame {
	f := frame{Game: strings.Repeat("a", 32), Raid: "raid", Phase: "staging", Pawns: []pawn{}}
	for i := 1; i <= count; i++ {
		f.Pawns = append(f.Pawns, pawn{ID: i, Name: fmt.Sprintf("Raider%d", i), Status: "100%"})
	}
	return f
}
func send(t *testing.T, r *room, f frame) []lease {
	t.Helper()
	o, status := r.exchange(f)
	require(t, status == 200, "game rejected")
	return o["leases"].([]lease)
}
func confirm(r *room, key string) {
	q := action("ready")
	q.Key = key
	q.Raid = "raid"
	r.view(q, account{})
}
func TestAllocation(t *testing.T) {
	for _, tc := range []struct {
		count, share, cap, pawns, want int
		one                            bool
	}{
		{100, 0, 10, 100, 0, true}, {4, 25, 10, 3, 0, false}, {10, 25, 10, 3, 1, true},
		{4, 100, 10, 8, 4, false}, {100, 25, 10, 42, 10, false}, {100, 25, 30, 100, 25, false},
		{100, 100, 30, 100, 30, false}, {100, 100, 31, 100, 30, false}, {150, 100, 100, 100, 30, false},
	} {
		r := newRoom("", "")
		r.tick(1)
		r.prefs = settings{tc.share, tc.cap, tc.one, 20, 90}
		f := frameFor(tc.pawns)
		send(t, r, f)
		for i := 0; i < tc.count; i++ {
			confirm(r, join(r, fmt.Sprint(i)))
		}
		f.Phase = "assault"
		leases := send(t, r, f)
		require(t, len(leases) == tc.want, "wrong draw size")
		queued := 0
		for _, p := range r.players {
			if p.queued {
				queued++
			}
		}
		require(t, queued == tc.count-tc.want, "unassigned viewers lost their queue position")
		ids := map[int]string{}
		for _, l := range leases {
			require(t, ids[l.Pawn] == "", "duplicate pawn")
			ids[l.Pawn] = l.Viewer
		}
		for _, l := range send(t, r, f) {
			require(t, ids[l.Pawn] == l.Viewer, "redraw")
		}
		for key, p := range r.players {
			q := action("poll")
			q.Key = key
			o := r.view(q, account{})
			a := o["pawn"].(*pawn)
			require(t, (a == nil && p.pawn == 0) || (a != nil && ids[a.ID] == p.name), "incorrect private view")
		}
	}
}
func TestSession(t *testing.T) {
	r := newRoom("", "")
	r.prefs = settings{100, 1, true, 5, 30}
	r.tick(1)
	key := join(r, "Scout")
	f := frameFor(1)
	send(t, r, f)
	confirm(r, key)
	q := action("hold")
	q.Raid = "raid"
	q.Key = key
	q.Number = 1
	for i := 1; i <= 5; i++ {
		r.tick(int64(i)*1000 + 1)
		send(t, r, f)
		r.view(q, account{})
	}
	p := r.players[key]
	require(t, p.pawn == 1 && p.pending == nil, "planning lock")
	f.Phase = "assault"
	send(t, r, f)
	r.view(q, account{})
	require(t, send(t, r, f)[0].Order != nil, "missing order")
	r.tick(r.now + 4600)
	require(t, len(send(t, r, f)) == 0, "failed AI handover")
	r.view(q, account{})
	require(t, send(t, r, f)[0].Order == nil, "old order replay")
	q.Number++
	r.view(q, account{})
	r.tick(r.now + 95)
	f.Pawns[0].Ack = 2
	send(t, r, f)
	require(t, r.diagnostics()["ackP95"] == int64(95), "latency")
	r.record(r.now, "/game", 5000)
	r.record(r.now, "/picture", 2500)
	require(t, r.diagnostics()["rates"].(object)["upload"] == 1000.0, "traffic")
	advance := func(seconds int, paused bool) {
		f.Paused = paused
		send(t, r, f)
		for i := 0; i < seconds; i++ {
			r.tick(r.now + 1000)
			send(t, r, f)
			r.view(q, account{})
		}
	}
	advance(40, true)
	advance(16, false)
	require(t, r.left(p) > 13000 && r.left(p) <= 14000, "idle counted while paused")
	q.Action = "present"
	r.view(q, account{})
	q.Action = "poll"
	advance(29, false)
	require(t, p.pawn == 1, "premature release")
	advance(1, false)
	require(t, p.pawn == 0, "idle release")
	q.Action = "join"
	r.view(q, account{})
	f.Raid = "second"
	q.Raid = f.Raid
	f.Phase = "staging"
	send(t, r, f)
	q.Action = "ready"
	r.view(q, account{})
	f.Phase = "assault"
	require(t, len(send(t, r, f)) == 1, "second draw")
	for i := 0; i < 21; i++ {
		r.tick(r.now + 1000)
		send(t, r, f)
	}
	r.view(q, account{})
	require(t, p.pawn == 0, "expired assignment resumed")
}
func TestSettings(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "lobbies", "abc.json")
	r := newRoom("", file)
	require(t, r.prefs.Limit == 10, "default viewer limit changed")
	r.save(settings{60, 10, true, 20, 55})
	require(t, newRoom("", file).prefs == r.prefs, "lost preferences")
	if err := os.WriteFile(file, []byte(`{"share":100,"limit":100}`), 0600); err != nil {
		t.Fatal(err)
	}
	r = newRoom("", file)
	require(t, r.prefs.Limit == 30 && r.prefs.Share == 100, "legacy viewer limit was not capped")
	q := action("settings")
	q.settings = settings{100, 31, true, 20, 55}
	require(t, r.host(q)["settings"].(settings).Limit == 30 && newRoom("", file).prefs.Limit == 30, "oversized host setting saved")
	os.WriteFile(file, []byte("invalid"), 0600)
	require(t, newRoom("", file).settingsError != "", "invalid settings")
}
func TestModerationAndReport(t *testing.T) {
	r := newRoom("", "")
	r.prefs.Share = 100
	r.tick(1)
	f := frameFor(2)
	send(t, r, f)
	first, other := join(r, "Finch"), join(r, "Moss")
	confirm(r, first)
	confirm(r, other)
	f.Phase = "assault"
	send(t, r, f)
	a, b := r.players[first], r.players[other]
	id := a.pawn
	h := action("release")
	h.Participant = a.id
	h.Raid = f.Raid
	r.host(h)
	require(t, len(send(t, r, f)) == 1 && b.pawn != 0, "wrong release")
	h.Action = "block"
	r.host(h)
	blocked := join(r, "FINCH")
	require(t, !r.players[blocked].queued, "case insensitive block")
	h.Action = "unblock"
	h.Participant = "dev:finch"
	r.host(h)
	require(t, len(r.blocked) == 0, "unblock")
	reason := "finished"
	rep := report{f.Raid, &reason, []outcome{{ID: id, Result: "Exited map", Extraction: "Rescued Reed"}, {ID: b.pawn, Result: "Captured"}}}
	send(t, r, frame{Game: f.Game, Phase: "idle", Pawns: []pawn{}, Report: &rep})
	require(t, a.summary.Outcome == "Exited map · Rescued Reed" && b.summary.Outcome == "Captured" && r.lastReport == &rep, "private and group reports")
}
func TestMediaSight(t *testing.T) {
	r := newRoom("", "")
	r.prefs.Share = 100
	r.tick(100)
	f := frameFor(1)
	send(t, r, f)
	key := join(r, "Viewer")
	confirm(r, key)
	r.players[key].sound = true
	f.Phase = "assault"
	f.Pawns[0].View = json.RawMessage(`{"x":8,"z":8,"cells":"????.????","pictures":[{"id":1,"x":0,"z":0}],"sounds":[{"clip":2,"x":8,"z":8,"muffledPan":1}],"futureField":"preserved"}`)
	var z bytes.Buffer
	writer := zlib.NewWriter(&z)
	writer.Write(bytes.Repeat([]byte{90}, 408*408*4))
	writer.Close()
	f.Uploads = append(f.Uploads, upload{ID: 1, Compressed: z.Bytes()})
	f.Retain = []int{1}
	f.SoundUploads = append(f.SoundUploads, struct {
		ID    int
		Audio []byte
	}{2, []byte{128, 62, 0, 0, 0, 0}})
	f.KeepSounds = []int{2}
	send(t, r, f)
	q := input{ID: 1, Key: key, Raid: f.Raid, Cells: []int{143, 144, 145, 144, -1, 289}}
	b, status := r.readMedia(q, account{}, false)
	require(t, status == 200 && len(b) == 2306 && b[0] == 144 && b[2] == 90, "tile visibility")
	q.ID = 2
	_, status = r.readMedia(q, account{}, true)
	require(t, status == 200, "muffled sound unavailable")
	f.Pawns[0].View = json.RawMessage(`{"x":8,"z":8,"cells":"?????????","pictures":[{"id":1}],"sounds":[{"clip":2,"x":7,"z":8,"muffledPan":1}]}`)
	send(t, r, f)
	_, status = r.readMedia(q, account{}, true)
	require(t, status == 404, "unredacted sound")
	q.ID = 1
	b, _ = r.readMedia(q, account{}, false)
	require(t, len(b) == 0, "stale tile")
	r.release(r.players[key], "")
	_, status = r.readMedia(q, account{}, false)
	require(t, status == 404, "released access")
}
func TestSimulation(t *testing.T) {
	for _, tc := range []struct {
		phase, cmd string
		id, x, z   int
		result     string
	}{{"", "rescue", 96, 14, 32, "Rescued Reed"}, {"kidnapDemo", "kidnap", 97, 19, 31, "Kidnapped June"}, {"lootDemo", "steal", 98, 16, 34, "Stole 43 × silver"}} {
		r := newRoom("", "")
		r.tick(100)
		r.simulate("demo")
		r.simulate("advance")
		d := r.demo
		o := order{Number: 1, Action: tc.cmd, X: tc.x, Z: tc.z, Target: tc.id}
		if tc.phase != "" {
			d.execute(1, o, 100)
			require(t, d.crew[0].fetch == nil, "premature extraction")
			r.simulate(tc.phase)
		}
		bad := o
		bad.X++
		d.execute(1, bad, 100)
		require(t, d.crew[0].fetch == nil, "stale target")
		d.execute(1, o, 100)
		d.execute(2, o, 100)
		require(t, d.crew[1].fetch == nil, "reservation")
		d.stop(1)
		d.advance(2000)
		require(t, d.outcome(1) == "", "credit for interruption")
		d.execute(1, o, 2000)
		d.advance(4000)
		require(t, d.crew[0].cargo != nil && d.outcome(1) == "", "premature credit")
		d.advance(20000)
		require(t, strings.Contains(d.outcome(1), tc.result), tc.cmd)
	}
}
func TestOverlayCounts(t *testing.T) {
	r := newRoom("", "")
	r.tick(1)
	r.prefs.Share = 100
	r.prefs.Limit = 1
	r.prefs.AllowOne = true
	f := frameFor(1)
	f.Phase = "idle"
	f.Raid = ""
	one := join(r, "First")
	two := join(r, "Second")
	check := func(waiting, active int) {
		reply, status := r.exchange(f)
		require(t, status == 200 && reply["waiting"] == waiting && len(reply["leases"].([]lease)) == active, "overlay counts")
	}
	check(2, 0)
	f.Raid = "raid"
	f.Phase = "staging"
	check(2, 0)
	confirm(r, one)
	f.Phase = "assault"
	check(1, 1)
	r.players[two].away = true
	check(0, 1)
}

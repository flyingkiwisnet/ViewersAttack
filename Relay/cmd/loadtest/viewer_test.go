package main

import (
	"bytes"
	"compress/flate"
	"strings"
	"testing"
	"time"
)

func TestLobby(t *testing.T) {
	for _, link := range []string{"aabbccddeeff", hosted + "/?viewer&lobby=AABBCCDDEEFF", "http://localhost:47831/?viewer&lobby=aabbccddeeff"} {
		l, err := parseLobby(link)
		if err != nil || l.query != "?lobby=AABBCCDDEEFF&guest=1" {
			t.Fatal(link, err)
		}
	}
	for _, bad := range []string{"", "https://example.org/?lobby=AABBCCDDEEFF", "123", "http://localhost.example.org:80/?lobby=AABBCCDDEEFF"} {
		if _, e := parseLobby(bad); e == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestVisibleActions(t *testing.T) {
	now := time.Now()
	a := brain{}
	v := &scan{X: 40, Z: 40, Cells: strings.Repeat("?", 12) + ".." + strings.Repeat("?", 11), Contacts: []contact{{ID: 1, Side: "ally"}, {ID: 2, Side: "down"}}}
	p := &pawn{View: v}
	if c := a.choose(p, now); c.Action != "move" || c.X != 41 || c.Z != 40 {
		t.Fatal(c)
	}
	v.Contacts = append(v.Contacts, contact{ID: 19, Side: "enemy", Kind: "Colonist", X: 41, Z: 40})
	if c := a.choose(p, now.Add(3*time.Second)); c.Action != "attack" || c.Target != 19 {
		t.Fatal(c)
	}
	p.Result = "Firing at pawn"
	if c := a.choose(p, now.Add(6*time.Second)); c.Action == "attack" {
		t.Fatal("interrupted an active attack")
	}
	v.Contacts = nil
	if c := a.choose(p, now.Add(9*time.Second)); c.Action != "move" {
		t.Fatal("followed an invisible target")
	}
}

func TestRevisionCoverage(t *testing.T) {
	var a cache
	a.init()
	a.manifest = map[int]picture{1: {ID: 1}, 2: {ID: 2}}
	v := &scan{X: 8, Z: 8, Cells: "????.????"}
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestSpeed)
	w.Write(append([]byte{144, 64}, make([]byte, 2304)...))
	w.Close()
	s := &stats{}
	a.consume(1, buf.Bytes(), true, s)
	if a.coverage(v)["blank"] != 0 || a.cells[point{8, 8}] != 1 {
		t.Fatal("missing visible terrain")
	}
	a.consume(2, []byte{144, 128}, false, s)
	if a.cells[point{8, 8}] != 2 {
		t.Fatal("missed reused cell")
	}
}

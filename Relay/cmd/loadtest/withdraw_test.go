package main

import (
	"testing"
	"time"
)

func TestWithdrawal(t *testing.T) {
	var w withdrawal
	now := time.Now()
	w.advance(now, true)
	w.advance(now.Add(time.Second), true)
	w.advance(now.Add(2*time.Second), false)
	w.advance(now.Add(time.Minute), true)
	if w.active != time.Second {
		t.Fatal("pause counted")
	}
	p := &pawn{View: &scan{X: 4, Z: 5}, Result: "Firing at pawn"}
	if w.choose(p).Action != "withdraw" {
		t.Fatal("combat continued")
	}
	p.Result = "Withdrawing"
	for i := 0; i < 80; i++ {
		w.active += time.Second
		p.View.X++
		if c := w.choose(p); c.Action != "present" && c.Action != "poll" {
			t.Fatal("interrupted walking", c)
		}
	}
	w.active += 31 * time.Second
	if w.choose(p).Action != "withdraw" {
		t.Fatal("no retry for stuck job")
	}
	p.Result = "No exit available"
	w.active += 6 * time.Second
	if w.choose(p).Action != "withdraw" {
		t.Fatal("no retry")
	}
	w.active += 6 * time.Second
	if w.choose(p).Action != "release" {
		t.Fatal("didn't release")
	}
}

package main

import (
	"context"
	"testing"
	"time"
)

func TestReturningSprite(t *testing.T) {
	var a cache
	a.init()
	a.pawn = 4
	a.rememberSprite(17)
	pawnID := 5
	p := &pawn{ID: 4, View: &scan{Cells: "."}}
	pic := picture{ID: 17, Pawn: &pawnID}
	now := time.Now()
	for _, pics := range [][]picture{{pic}, nil, {pic}} {
		p.View.Pictures = pics
		a.update(context.Background(), nil, "r", p, now, nil)
		now = now.Add(time.Second)
	}
	if a.spriteHits != 2 || !a.sprites[17] {
		t.Fatal("re-requested returning sprite")
	}
	for i := 100; i < 356; i++ {
		a.rememberSprite(i)
	}
	if a.sprites[17] || len(a.sprites) != 256 {
		t.Fatal("sprite capacity")
	}
	a.init()
	if len(a.sprites) != 0 {
		t.Fatal("assignment leak")
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"viewersattack/relay/internal/viewpatch"
)

func viewerSize(out object) int {
	data, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	if len(data) > 1024 {
		return len(fragment(data))
	}
	return len(data)
}
func TestViewPatchReplay(t *testing.T) {
	_, _, scene := snapshotFixture(t, "combat")
	var prior viewHistory
	var delta scanHistory
	var last []byte
	var costBefore, costAfter int
	// Same authorised scene with motion, shot and object list edits. Both
	// encoders see the identical synthetic edits including the first seed.
	for i := 0; i < 40; i++ {
		a := scene.Pawns[0]
		raw := bytes.Clone(a.View)
		for _, field := range []string{`"cell":`, `"fired":`, `"x":`, `"hp":`, `"id":`} {
			p := bytes.Index(raw, []byte(field))
			if p < 0 {
				t.Fatal(field)
			}
			p += len(field)
			for p+1 < len(raw) && raw[p+1] >= '0' && raw[p+1] <= '9' {
				p++
			}
			raw[p] = byte('0' + i%10)
		}
		a.View = raw
		old := object{"pawn": &a, "raid": scene.Raid}
		prior.compact(old)
		costBefore += viewerSize(old)
		out := object{"pawn": &a, "raid": scene.Raid}
		delta.reduce(&a, out)
		costAfter += viewerSize(out)
		if seed, ok := out["viewSeed"].(string); ok {
			last = []byte(seed)
		} else if diff, ok := out["viewPatch"].([]byte); ok {
			var e error
			last, e = viewpatch.Apply(last, diff)
			if e != nil {
				t.Fatal(e)
			}
		}
		if !bytes.Equal(last, raw) {
			t.Fatal("lost scan", i)
		}
	}
	t.Logf("40 synthetic frames including first seed, old %d new %d compressed bytes", costBefore, costAfter)
	if costAfter >= costBefore {
		t.Fatal("state size regression")
	}
}

func TestViewPatchScope(t *testing.T) {
	var history scanHistory
	for _, trial := range []struct {
		id   int
		raid string
		seed bool
	}{{1, "r", true}, {1, "r", false}, {2, "r", true}, {2, "next", true}} {
		a := &pawn{ID: trial.id, View: bytes.Repeat([]byte("x"), 1024)}
		out := object{"pawn": a, "raid": trial.raid}
		history.reduce(a, out)
		if (out["viewSeed"] != nil) != trial.seed {
			t.Fatal(trial)
		}
	}
}

func TestViewPatchMotion(t *testing.T) {
	for _, scene := range []string{"combat", "approach", "spread", "small"} {
		packets := benchRead(t, scene+"_tiles-full")
		r := newRoom("", "")
		prev := map[int]*viewHistory{}
		next := map[int]*scanHistory{}
		raw := map[int][]byte{}
		baseline, changed, frames := 0, 0, 0
		for i, p := range packets {
			if benchApply(r, p, i+1, "tiles-full") != 200 {
				t.Fatal(i)
			}
			for _, a := range r.byID {
				if a == nil || len(a.View) == 0 {
					continue
				}
				if prev[a.ID] == nil {
					prev[a.ID] = new(viewHistory)
					next[a.ID] = new(scanHistory)
				}
				old := object{"pawn": a, "raid": scene}
				prev[a.ID].compact(old)
				baseline += viewerSize(old)
				out := object{"pawn": a, "raid": scene}
				next[a.ID].reduce(a, out)
				changed += viewerSize(out)
				frames++
				if seed, ok := out["viewSeed"].(string); ok {
					raw[a.ID] = []byte(seed)
				} else if diff, ok := out["viewPatch"].([]byte); ok {
					decoded, err := viewpatch.Apply(raw[a.ID], diff)
					if err != nil {
						t.Fatal(err)
					}
					raw[a.ID] = decoded
				} else if out["sameView"] != true {
					raw[a.ID] = a.View
				}
				if !bytes.Equal(raw[a.ID], a.View) {
					t.Fatal("view mismatch", i, a.ID)
				}
			}
		}
		t.Logf("motion %s %d views. v3 %d bytes, new %d bytes", scene, frames, baseline, changed)
		if frames == 0 || changed >= baseline {
			t.Error("no improvement", scene)
		}
	}
}

package main

import (
	"fmt"
	"math"
	"slices"
)

type cell struct{ x, z int }
type pickup struct {
	cell
	id           int
	action, name string
	count        int
}

func (t pickup) label() string {
	if t.count > 1 {
		return fmt.Sprintf("%d × %s", t.count, t.name)
	}
	return t.name
}

type actor struct {
	cell
	id, ack, facing int
	name, result    string
	gone, exit      bool
	next            int64
	path            []cell
	fetch, cargo    *pickup
	cached          cell
	cells, land     string
}
type contact struct {
	cell
	id                          int
	name, kind, weapon, species string
	facing, hp                  int
}
type simulation struct {
	raid, phase, mission string
	crew                 []*actor
	defenders            []contact
	items                []*pickup
	damage               map[int]int
	smoke                map[cell]int64
}

func (r *room) simulate(action string) {
	switch action {
	case "demo":
		if r.live() || r.demo != nil {
			return
		}
		d := &simulation{raid: token(), phase: "staging", mission: "Assault", damage: map[int]int{}, smoke: map[cell]int64{},
			defenders: []contact{
				{cell{21, 32}, 90, "Sage", "Colonist", "Bolt-action rifle", "", 3, 68},
				{cell{25, 36}, 91, "Tess", "Colonist", "Unarmed", "", 2, 100},
				{cell{18, 54}, 92, "Ash", "Colonist", "Short bow", "", 2, 100},
				{cell{20, 37}, 93, "Biscuit", "Colony animal", "", "husky", 1, 86}},
			items: []*pickup{{cell{14, 32}, 96, "rescue", "Reed", 1}, {cell{19, 31}, 97, "kidnap", "June", 1}, {cell{16, 34}, 98, "steal", "silver", 43}}}
		for i, name := range []string{"Finch", "Moss", "Pip", "Lux", "Echo", "Ivy", "Oak", "Kip"} {
			d.crew = append(d.crew, &actor{cell: cell{15 + i%2*2, 29 + i/2*2}, id: i + 1, name: name, facing: 1, result: "Awaiting orders"})
		}
		r.demo = d
	case "advance":
		if r.demo == nil {
			return
		}
		r.demo.phase = "assault"
	default:
		if r.demo == nil || r.demo.phase != "assault" || r.demo.mission != "Assault" {
			return
		}
		if action == "lootDemo" {
			r.demo.mission = "Looting"
		} else {
			r.demo.mission = "Kidnapping"
		}
	}
	r.update(r.demo.snapshot(r.now))
}
func (c cell) objectID() int {
	if c == (cell{21, 35}) {
		return 95
	}
	return 1000 + c.z*71 + c.x
}
func (d *simulation) terrain(c cell) byte {
	x, z := c.x, c.z
	switch {
	case x < 0 || x > 70 || z < 0 || z > 64:
		return '?'
	case x == 0 || x == 70 || z == 0 || z == 64:
		return 'E'
	case d.damage[c.objectID()] >= 100:
		return '.'
	case x == 23 && z >= 27 && z <= 39 && z != 32 || z == 27 && x > 23 && x <= 31:
		return '#'
	case x == 23 && z == 32:
		return 'D'
	case z == 32 || x >= 14 && x <= 21 && z >= 28 && z <= 37:
		return '.'
	case (x*31+z*17)%23 == 0 || c == (cell{13, 34}) || c == (cell{19, 38}) || c == (cell{12, 30}) || c == (cell{21, 28}):
		return 'T'
	}
	return '.'
}
func (c cell) landscape(t byte) byte {
	x, z := c.x, c.z
	switch {
	case t == '?' || t == '#':
		return t
	case t == 'D':
		return 'o'
	case t == 'T':
		if (x+z)%3 == 0 {
			return 'P'
		}
		return 'T'
	case x >= 24 && x <= 31 && z >= 28 && z <= 39 || x >= 11 && x <= 12 && z >= 31 && z <= 33:
		return 'p'
	case x >= 19 && x <= 21 && z >= 34 && z <= 36:
		return 'c'
	case x == 11 || x == 10 && z%6 < 3:
		return 'w'
	case x == 12 && z%6 >= 3:
		return 's'
	case z == 32 || z == 31 && x%5 == 1:
		if x >= 19 {
			return 'f'
		}
		return 'd'
	case (x*17+z*31)%29 == 0:
		return 'b'
	}
	return 'g'
}
func abs(x int) int { return max(x, -x) }
func (d *simulation) visible(a *actor, c cell) bool {
	if d.terrain(c) == '?' {
		return false
	}
	dx, dz := c.x-a.x, c.z-a.z
	if dx*dx+dz*dz > 900 {
		return false
	}
	n := max(abs(dx), abs(dz))
	for i := 1; i < n; i++ {
		step := func(v int) int { return int(math.RoundToEven(float64(v*i) / float64(n))) }
		if d.terrain(cell{a.x + step(dx), a.z + step(dz)}) == '#' {
			return false
		}
	}
	return true
}
func (d *simulation) free(c cell) bool {
	if t := d.terrain(c); t == '?' || t == '#' {
		return false
	}
	for _, p := range d.crew {
		if !p.gone && p.cell == c {
			return false
		}
	}
	for _, p := range d.defenders {
		if p.cell == c {
			return false
		}
	}
	return true
}
func (a *actor) face(c cell) {
	dx, dz := c.x-a.x, c.z-a.z
	if dx == 0 && dz == 0 {
		return
	}
	if abs(dx) >= abs(dz) {
		a.facing = 1
		if dx < 0 {
			a.facing = 3
		}
	} else {
		a.facing = 0
		if dz < 0 {
			a.facing = 2
		}
	}
}
func (a *actor) position(now int64) object {
	x, z := float64(a.x), float64(a.z)
	if len(a.path) > 0 {
		t := max(0., min(1., 1-float64(a.next-now)/250))
		x += float64(a.path[0].x-a.x) * t
		z += float64(a.path[0].z-a.z) * t
	}
	return object{"x": x, "z": z}
}
func (d *simulation) walk(a *actor, to cell, exit bool, now int64) bool {
	a.result = "Destination unavailable"
	if exit {
		a.result = "No exit available"
	} else if !d.visible(a, to) {
		return false
	}
	prev := map[cell]cell{a.cell: a.cell}
	queue := []cell{a.cell}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if exit && d.terrain(c) == 'E' || !exit && c == to {
			a.path = nil
			for step := c; step != a.cell; step = prev[step] {
				a.path = append(a.path, step)
			}
			slices.Reverse(a.path)
			a.exit = exit
			a.next = now + 250
			if len(a.path) > 0 {
				a.face(a.path[0])
			}
			if exit {
				a.result = "Withdrawing"
				a.gone = len(a.path) == 0
			} else if len(a.path) == 0 {
				a.result = "Holding position"
			} else {
				a.result = fmt.Sprintf("Moving to %d / %d", c.x, c.z)
			}
			return true
		}
		for _, v := range []cell{{c.x - 1, c.z}, {c.x + 1, c.z}, {c.x, c.z - 1}, {c.x, c.z + 1}} {
			if _, ok := prev[v]; !ok && d.free(v) {
				prev[v] = c
				queue = append(queue, v)
			}
		}
	}
	return false
}
func (d *simulation) collect(a *actor, now int64) {
	a.cargo = a.fetch
	a.fetch = nil
	d.items = slices.DeleteFunc(d.items, func(v *pickup) bool { return v == a.cargo })
	if !d.walk(a, cell{}, true, now) {
		d.stop(a.id)
	}
}
func (d *simulation) stop(id int) {
	a := d.crew[id-1]
	if a.gone {
		return
	}
	a.path = nil
	a.fetch = nil
	a.exit = false
	if a.cargo != nil {
		a.cargo.cell = a.cell
		d.items = append(d.items, a.cargo)
		a.cargo = nil
	}
}
func (d *simulation) advance(now int64) {
	for c, until := range d.smoke {
		if until <= now {
			delete(d.smoke, c)
		}
	}
	for {
		var a *actor
		for _, p := range d.crew {
			if len(p.path) > 0 && p.next <= now && (a == nil || p.next < a.next) {
				a = p
			}
		}
		if a == nil {
			return
		}
		next := a.path[0]
		a.path = a.path[1:]
		if !d.free(next) {
			d.stop(a.id)
			a.result = "Path blocked · Holding position"
			continue
		}
		a.face(next)
		a.cell = next
		a.next += 250
		if len(a.path) > 0 {
			continue
		}
		if a.fetch != nil {
			d.collect(a, a.next-250)
			continue
		}
		a.gone = a.exit
		a.result = "Moved · Holding position"
	}
}
func (d *simulation) outcome(id int) string {
	a := d.crew[id-1]
	if !a.gone {
		return ""
	}
	s := "Exited map (simulation)"
	if v := a.cargo; v != nil {
		s += " · " + map[string]string{"steal": "Stole ", "kidnap": "Kidnapped ", "rescue": "Rescued "}[v.action] + v.label()
	}
	return s
}
func (d *simulation) execute(id int, o order, now int64) {
	a := d.crew[id-1]
	if a.gone {
		return
	}
	a.ack = o.Number
	c := cell{o.X, o.Z}
	if o.Action == "steal" || o.Action == "kidnap" || o.Action == "rescue" {
		a.result = "Target reserved or unavailable"
		if d.phase != "assault" || !allowed(o.Action, d.mission) || a.cargo != nil || !d.visible(a, c) {
			return
		}
		for _, t := range d.items {
			if t.id != o.Target || t.cell != c || t.action != o.Action {
				continue
			}
			for _, p := range d.crew {
				if p != a && p.fetch == t {
					return
				}
			}
			if !d.walk(a, c, false, now) {
				return
			}
			a.fetch = t
			a.result = "Collecting " + t.label() + " · then leaving map"
			if len(a.path) == 0 {
				d.collect(a, now)
			}
			return
		}
		return
	}
	if a.fetch != nil || a.cargo != nil {
		d.stop(id)
	}
	switch o.Action {
	case "move", "withdraw":
		d.walk(a, c, o.Action == "withdraw", now)
	case "hold":
		d.stop(id)
		a.result = "Holding position"
	case "attack", "melee":
		a.result = "Choose a visible hostile pawn"
		for i, v := range d.defenders {
			if v.id == o.Target && d.visible(a, v.cell) {
				d.stop(id)
				a.face(v.cell)
				d.defenders = slices.Delete(d.defenders, i, i+1)
				a.result = "Simulated hit · " + v.name
				break
			}
		}
	case "fire":
		if !d.visible(a, c) || !d.free(c) {
			a.result = "Choose visible ground without a pawn"
			return
		}
		d.stop(id)
		a.face(c)
		d.smoke[c] = now + 8000
		a.result = fmt.Sprintf("Simulated smoke at %d / %d", c.x, c.z)
	case "shootObject", "meleeObject":
		key := c.objectID()
		t := d.terrain(c)
		if !d.visible(a, c) || key != o.Target || d.damage[key] >= 100 || t != '#' && t != 'D' && key != 95 {
			a.result = "Object no longer available"
			return
		}
		d.stop(id)
		a.face(c)
		d.damage[key] += 35
		for _, p := range d.crew {
			p.cells = ""
		}
		if d.damage[key] >= 100 {
			a.result = "Simulated object destroyed"
		} else if o.Action == "meleeObject" {
			a.result = "Simulated melee hit"
		} else {
			a.result = "Simulated ranged hit"
		}
	}
}

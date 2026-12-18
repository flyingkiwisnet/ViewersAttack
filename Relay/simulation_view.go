package main

import (
	"encoding/json"
	"math"
)

func (d *simulation) snapshot(now int64) frame {
	f := frame{Game: "demo", Raid: d.raid, Objective: d.mission, Phase: d.phase, SampleMs: now}
	for _, a := range d.crew {
		if a.gone {
			continue
		}
		data, _ := json.Marshal(d.view(a, now))
		f.Pawns = append(f.Pawns, pawn{ID: a.id, Name: a.name, Status: "100%", Ack: a.ack, Result: a.result, View: data})
	}
	return f
}
func vitals(hp int, shield bool) object {
	return object{"health": hp, "wounded": hp < 100, "bleeding": hp < 100, "shield": shield}
}
func (d *simulation) view(a *actor, now int64) object {
	if a.cached != a.cell || a.cells == "" {
		cells, land := make([]byte, 0, 3721), make([]byte, 0, 3721)
		for z := a.z + 30; z >= a.z-30; z-- {
			for x := a.x - 30; x <= a.x+30; x++ {
				c := cell{x, z}
				t := byte('?')
				if d.visible(a, c) {
					t = d.terrain(c)
				}
				cells = append(cells, t)
				land = append(land, c.landscape(t))
			}
		}
		a.cells = string(cells)
		a.land = string(land)
		a.cached = a.cell
	}
	index := func(c cell) int { return (a.z+30-c.z)*61 + 30 + c.x - a.x }
	visible := func(c cell) bool { return abs(c.x-a.x) <= 30 && abs(c.z-a.z) <= 30 && a.cells[index(c)] != '?' }
	contacts, items, objects := []object{}, []object{}, []object{}
	for _, p := range d.crew {
		if p == a || p.gone || !visible(p.cell) {
			continue
		}
		contacts = append(contacts, object{"id": p.id, "x": p.x, "z": p.z, "name": p.name, "side": "ally", "kind": "Raider", "equipped": "Smoke grenades", "facing": p.facing, "draw": p.position(now), "vitals": vitals(100, p.id == 1)})
	}
	bearings := 0
	attack := d.phase == "assault"
	shots := []object{}
	for _, p := range d.defenders {
		if !visible(p.cell) {
			if p.kind == "Colonist" {
				bearings |= 1 << (int(math.Floor(math.Atan2(float64(p.x-a.x), float64(p.z-a.z))*8/math.Pi+.5)) & 15)
			}
			continue
		}
		contacts = append(contacts, object{"id": p.id, "x": p.x, "z": p.z, "side": "enemy", "name": p.name, "facing": p.facing, "kind": p.kind, "equipped": p.weapon, "species": p.species, "vitals": vitals(p.hp, false)})
		if p.id == 90 && attack && now%8000 < 2000 {
			fired := now - now%8000
			var trail []object
			for i := 0; i <= 12; i++ {
				trail = append(trail, object{"x": 21 + float64((a.x-21)*i)/12, "z": 32 + float64((a.z-32)*i)/12, "ms": fired + int64(i)*30, "start": i == 0})
			}
			shots = append(shots, object{"id": 1, "fired": fired, "incoming": true, "source": 90, "name": "Sage", "origin": object{"x": 21, "z": 32}, "trail": trail})
		}
	}
	for _, v := range d.items {
		if !visible(v.cell) {
			continue
		}
		if allowed(v.action, d.mission) {
			items = append(items, object{"id": v.id, "cell": index(v.cell), "action": v.action, "name": v.name, "count": v.count})
		}
		if v.action != "steal" {
			kind := "Raider"
			if v.action == "kidnap" {
				kind = "Colonist"
			}
			contacts = append(contacts, object{"id": v.id, "x": v.x, "z": v.z, "name": v.name, "side": "down", "kind": kind, "facing": 1, "vitals": vitals(32, false)})
		}
	}
	add := func(c cell) {
		id := c.objectID()
		hp := 100 - d.damage[id]
		if hp <= 0 || !visible(c) {
			return
		}
		name := "Wall"
		if id == 95 {
			name = "Demo turret"
		} else if d.terrain(c) == 'D' {
			name = "Door"
		}
		objects = append(objects, object{"id": id, "cell": index(c), "name": name, "hp": hp, "maxHp": 100, "ranged": true, "melee": true})
	}
	for z := 27; z <= 39; z++ {
		add(cell{23, z})
	}
	for x := 24; x <= 31; x++ {
		add(cell{x, 27})
	}
	add(cell{21, 35})
	effects := []object{}
	effect := func(c cell, gas, fire int) {
		if visible(c) {
			effects = append(effects, object{"cell": index(c), "gas": gas, "fire": fire})
		}
	}
	effect(cell{20, 30}, 0, 125)
	for i := -2; i <= 2; i++ {
		for j := -2; j <= 2; j++ {
			dist := i*i + j*j
			if dist > 5 {
				continue
			}
			density := 230 - 32*dist
			effect(cell{13 + i, 36 + j}, density, 0)
			effect(cell{19 + i, 34 + j}, density<<8, 0)
			for c, until := range d.smoke {
				if until > now {
					effect(cell{c.x + i, c.z + j}, density*int(min(until-now, 2000))/2000, 0)
				}
			}
		}
	}
	v := object{"x": a.x, "z": a.z, "cells": a.cells, "landscape": a.land, "contacts": contacts, "facing": a.facing, "vitals": vitals(100, a.id == 1), "draw": a.position(now), "equipped": "Smoke grenades", "underFire": len(shots) > 0, "shots": shots, "canTargetGround": true, "rangedWeapon": true, "effects": effects, "bearings": bearings, "objects": objects, "pickups": items}
	if len(shots) > 0 {
		v["sourceId"] = 90
	}
	if a.cargo != nil {
		v["carrying"] = a.cargo.label()
	}
	age := now % 4000
	if d.damage[95] < 100 && visible(cell{21, 35}) {
		state, angle := "Idle", 270
		if attack && age >= 1000 {
			angle = 231
			state = "Tracking"
			if age >= 3100 {
				state = "Offline"
			} else if age >= 2500 {
				state = "Firing"
			}
		}
		v["turrets"] = []object{{"id": 95, "x": 21, "z": 35, "name": "Demo turret", "state": state, "angle": angle}}
	}
	if visible(cell{21, 32}) {
		v["bubbles"] = []object{{"x": 21, "z": 32, "radius": 3.5}}
	}
	if attack && age >= 2700 && age < 3800 && visible(cell{14, 29}) {
		v["blasts"] = []object{{"x": 14, "z": 29, "radius": 2.4, "started": now - age + 2700, "emp": now%8000 < 4000}}
	}
	return v
}

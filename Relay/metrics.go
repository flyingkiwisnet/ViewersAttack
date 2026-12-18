package main

import "slices"

type bucket struct{ second, up, down, art, frames int64 }
type sample struct{ at, ms int64 }
type stats struct {
	interval counters
	buckets  [5]bucket
	orders   []sample
}

func (s *stats) record(now int64, path string, n int) {
	sec := now / 1000
	b := &s.buckets[sec%5]
	if b.second != sec {
		*b = bucket{second: sec}
	}
	switch path {
	case "/media":
		s.interval.MediaBytes += int64(n)
		s.interval.UploadBytes += int64(n)
		b.up += int64(n)
	case "/game":
		s.interval.UploadBytes += int64(n)
		s.interval.Frames++
		b.up += int64(n)
		b.frames++
	case "/picture", "/viewer", "/sound":
		b.down += int64(n)
		s.interval.DownloadBytes += int64(n)
		if path == "/sound" {
			s.interval.SoundBytes += int64(n)
		}
		if path == "/picture" {
			s.interval.PictureBytes += int64(n)
		}
		if path == "/picture" {
			b.art += int64(n)
		}
	}
}
func (s *stats) ack(now, ms int64) {
	s.interval.Acks++
	s.interval.AckTotalMs += ms
	s.interval.AckMaxMs = max(ms, s.interval.AckMaxMs)
	s.orders = append(s.orders, sample{now, ms})
	if len(s.orders) > 512 {
		s.orders = s.orders[1:]
	}
}
func (r *room) diagnostics() object {
	var connected, queued, control, away, pending int
	for _, p := range r.players {
		if p.away {
			if p.pawn != 0 {
				away++
			}
			continue
		}
		connected++
		if p.queued {
			queued++
		}
		if p.pawn != 0 {
			control++
		}
		if p.pending != nil {
			pending++
		}
	}
	var total bucket
	for _, b := range r.buckets {
		if r.now/1000-b.second < 5 {
			total.up += b.up
			total.down += b.down
			total.art += b.art
			total.frames += b.frames
		}
	}
	var ms []int64
	for _, v := range r.orders {
		if r.now-v.at <= 60000 {
			ms = append(ms, v.ms)
		}
	}
	slices.Sort(ms)
	var age, game, p95 any
	if len(ms) > 0 {
		p95 = ms[(95*len(ms)-1)/100]
	}
	if r.live() {
		age = r.now - r.seen
		if !r.stalled() {
			game = r.game.Performance
		}
	}
	return object{"cache": r.media.lifetime, "cacheImages": len(r.pictures), "cacheBytes": r.media.bytes(), "connected": connected, "queued": queued, "controlling": control, "reconnecting": away, "pending": pending, "frameAgeMs": age, "game": game, "ackCount": len(ms), "ackP95": p95,
		"rates": object{"upload": float64(total.up) / 5, "download": float64(total.down) / 5, "art": float64(total.art) / 5, "frames": float64(total.frames) / 5}}
}

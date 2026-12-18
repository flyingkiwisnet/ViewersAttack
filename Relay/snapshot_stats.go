package main

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type frameTiming struct {
	inflated, tablesDone, prepared, locked time.Time
	compare                                [3]int64
	capture                                int64
	encodeUs                               int
	skipped                                int64
	fallback                               bool
	decodeStart                            time.Time
}

func timingHeaders(h http.Header, start time.Time) frameTiming {
	read := func(k string, limit int64) int64 {
		v, err := strconv.ParseInt(h.Get(k), 10, 64)
		if err != nil || v < 0 || v > limit {
			return 0
		}
		return v
	}
	result := frameTiming{capture: read("X-VA-Captured", 1<<52), encodeUs: int(read("X-VA-Encode-Us", 60000000)), skipped: read("X-VA-Skipped", 1<<52), fallback: h.Get("X-VA-Fallback") == "1", decodeStart: start}
	if fields := strings.SplitN(h.Get("X-VA-Compare"), ",", 4); len(fields) == 3 {
		for i, s := range fields {
			n, err := strconv.ParseInt(s, 10, 52)
			if err != nil || n <= 0 {
				result.compare = [3]int64{}
				break
			}
			result.compare[i] = n
		}
	}
	return result
}

type snapshotCounters struct {
	combat  combatCounters
	detail  detailTotals
	stages  [5][]int
	compare [3]int64
	snapshotInfo
	frames, bytes, fallbacks, rejected, staleBytes int
	skipped                                        int64
	encode, decode, age, viewer                    []int
}

func (c *counters) delivery() *snapshotCounters {
	if c.transport == nil {
		c.transport = &snapshotCounters{}
	}
	return c.transport
}

func (d *snapshotCounters) frame(f frame, size int, now int64) {
	if s := f.snapshot; s != nil {
		d.addDetail(s, size)
		d.frames++
		d.bytes += size
		d.refs += s.refs
		d.records += s.records
		d.masked += s.masked
		d.literal += s.literal
		d.visible += s.visible
		d.unique += s.unique
	} else if f.timing.fallback {
		d.fallbacks++
	} else {
		return
	}
	if f.timing.compare[0] > d.compare[0] {
		d.compare = f.timing.compare
	}
	d.skipped = max(d.skipped, f.timing.skipped)
	if len(d.decode) >= 512 {
		return
	}
	if f.timing.encodeUs > 0 {
		d.encode = append(d.encode, f.timing.encodeUs)
	}
	t := f.timing
	end := time.Now()
	if !t.decodeStart.IsZero() {
		d.decode = append(d.decode, int(end.Sub(t.decodeStart).Microseconds()))
		if !t.locked.IsZero() && !t.inflated.IsZero() && !t.tablesDone.IsZero() && !t.prepared.IsZero() {
			start := t.decodeStart
			for i, stop := range [...]time.Time{t.inflated, t.tablesDone, t.prepared, t.locked, end} {
				d.stages[i] = append(d.stages[i], int(stop.Sub(start).Microseconds()))
				start = stop
			}
		}
	}
	if age := now - f.timing.capture; f.timing.capture > 0 && age >= 0 && age < 60000 {
		d.age = append(d.age, int(age))
	}
}

func (d *snapshotCounters) values() []any {
	if d == nil {
		d = &snapshotCounters{}
	}
	avgMs := func(a []int) any {
		if len(a) == 0 {
			return nil
		}
		var sum int64
		for _, n := range a {
			sum += int64(n)
		}
		return fmt.Sprintf("%.2f", float64(sum)/float64(len(a))/1000)
	}
	pct := func(a []int, q int) any {
		if len(a) == 0 {
			return nil
		}
		slices.Sort(a)
		return a[(len(a)*q-1)/100]
	}
	var skipped any
	if d.frames+d.fallbacks > 0 {
		skipped = d.skipped
	}
	p95Ms := func(a []int) any {
		if len(a) == 0 {
			return nil
		}
		return fmt.Sprintf("%.2f", float64(pct(a, 95).(int))/1000)
	}
	fields := []any{d.frames, d.bytes, d.fallbacks, d.rejected, d.staleBytes, d.refs, d.records, d.masked, d.literal, d.visible, d.unique,
		avgMs(d.encode), avgMs(d.decode), skipped, len(d.age), pct(d.age, 50), pct(d.age, 95), len(d.viewer), pct(d.viewer, 50), pct(d.viewer, 95), d.compare[0], d.compare[1], d.compare[2], p95Ms(d.decode)}
	for _, a := range d.stages {
		fields = append(fields, avgMs(a), p95Ms(a))
	}
	return fields
}

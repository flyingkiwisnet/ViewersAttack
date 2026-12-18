package main

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var gzipWriters = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return z }}

func acceptsGzip(header string) bool {
	for _, v := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(v), ";")
		if !strings.EqualFold(parts[0], "gzip") {
			continue
		}
		for _, opt := range parts[1:] {
			if q, ok := strings.CutPrefix(strings.TrimSpace(opt), "q="); ok {
				weight, err := strconv.ParseFloat(q, 64)
				return err == nil && weight > 0
			}
		}
		return true
	}
	return false
}

type cacheCounts struct {
	CompressionHits, CompressionMisses, PredictorSaved                                            int
	Hits, Misses, Preloads, Used, PreloadBytes, Deltas, DeltaBytes, Saved, Fallbacks, ReusedCells int
}

func (r *room) bump(add func(*cacheCounts)) {
	add(&r.interval.cacheCounts)
	add(&r.media.lifetime)
}
func (m *media) bytes() int {
	total := 0
	for _, b := range m.pictures {
		total += len(b)
	}
	return total
}

type counters struct {
	bulkStats
	transport                                                                                               *snapshotCounters
	ControlSent, ControlAck, Carry                                                                          int
	PaintMax, PaintMiss                                                                                     int
	ViewCells, ViewBlank, StaleCells, Instant, SectionDeltas, SectionSaved                                  int
	CacheDecoded, CacheMiss                                                                                 int
	ForecastCells, ForecastBytes, Revealed, WarmSections, WarmBytes, WarmSprites, UsedSections, UsedSprites int
	PushReuse, PushXor, PushFull, ViewErrors, ViewLimited, BaseMiss                                         int
	BinaryUploads, StateDeltas, StateSaved, Resyncs, HashReuse, ViewerDeltas                                int
	MediaPeak                                                                                               int
	CoverageSamples, Visible, Blank, Unpublished                                                            int
	StreamFrames, TerrainBytes, SpriteBytes, PackFrames, PackBytes                                          int
	cacheCounts
	UploadBytes, MediaBytes, DownloadBytes, PictureBytes, RawPictures, SoundBytes   int64
	Frames, Stale, Pictures, PictureMisses, Commands, Acks, Disconnects, Reconnects int
	AckTotalMs, AckMaxMs                                                            int64
	Completed, Participants, Deaths, Extractions                                    int
}

const columns = "utc,seconds,phase,paused,stalled,connected,queued,controlling,away,ping_avg_ms,ping_p95_ms,ping_max_ms,game_frames,stale_frames,game_upload_bytes,media_upload_bytes,viewer_download_bytes,picture_bytes,picture_raw_bytes,sound_bytes,pictures,picture_misses,commands,acks,ack_total_ms,ack_max_ms,ack_p95_last_minute_ms,disconnects,reconnects,ticks_per_second,prepare_ms,graphics_waiting,completed_raids,participants,deaths,extractions,relay_heap_bytes,relay_cpu_percent,cache_hits,cache_misses,cache_images,cache_bytes,preload_images,preload_used,preload_bytes,delta_updates,delta_bytes,delta_saved_bytes,delta_fallbacks,reused_cells,ws_frames,terrain_bytes,sprite_bytes,dirty_things_total,dirty_buildings_total,dirty_damage_total,dirty_terrain_total,dirty_snow_total,dirty_fog_total,sections_invalidated_total,facings_invalidated_total,sections_unchanged_total,sprites_unchanged_total,sections_updated_total,sprites_updated_total,pack_frames,pack_bytes,coverage_samples,visible_cells,blank_cells,unpublished_cells,media_peak,media_failures_total,compression_hits,compression_misses,predictor_saved_bytes,binary_uploads,state_deltas,state_raw_bytes_saved,state_resyncs,hash_reused_cells,viewer_deltas,push_reused_cells,push_xor_cells,push_full_cells,viewer_picture_errors,viewer_picture_429,viewer_patch_misses,media_429_total,media_409_total,media_412_total,media_425_total,media_timeout_total,media_other_total,media_retries_total,media_recovered_total,game_errors_total,game_429_total,media_avg_ms,media_p95_ms,graphics_oldest_ms,revision_oldest_ms,terrain_compared_total,terrain_pixels_changed_total,terrain_cells_changed_total,terrain_minor_total,terrain_no_base_total,dirty_pixels_things_total,dirty_pixels_buildings_total,dirty_pixels_buildingsdamage_total,dirty_pixels_terrain_total,dirty_pixels_snow_total,dirty_pixels_fogofwar_total,deploy_assigned,deploy_equipped,deploy_terrain_pct,deploy_loaded,deploy_wait_ms,deploy_timed_out,client_cache_cells,client_cache_bytes,client_cache_revealed,preload_terrain,preload_terrain_bytes,preload_sprites,used_terrain_preloads,used_sprite_preloads,client_cache_decoded,client_cache_misses,viewport_cells,viewport_blank,stale_cells,instant_cells,section_deltas,section_saved_bytes,brief_loaded_latest,brief_buffered_latest,extra_hold_ms,paint_waits,paint_max_ms,control_sent,control_acks,carry_cells,state_upload_bytes,snapshot_frames,snapshot_bytes,snapshot_fallbacks,snapshot_rejected,state_stale_bytes,snapshot_refs,snapshot_records,snapshot_mask_views,snapshot_literal_views,snapshot_visible_cells,snapshot_unique_cells,state_encode_avg_ms,state_process_avg_ms,state_skipped_total,state_age_samples,state_age_p50_ms,state_age_p95_ms,viewer_age_samples,viewer_age_p50_ms,viewer_age_p95_ms,compare_samples_total,compare_legacy_bytes_total,compare_snapshot_bytes_total,state_process_p95_ms,state_inflate_avg_ms,state_inflate_p95_ms,state_decode_avg_ms,state_decode_p95_ms,state_rebuild_avg_ms,state_rebuild_p95_ms,state_lock_wait_avg_ms,state_lock_wait_p95_ms,state_room_avg_ms,state_room_p95_ms,relay_alloc_bytes_s,relay_alloc_objects_s,relay_gc_cycles,relay_gc_pause_ms,relay_gc_cpu_pct,relay_next_gc_bytes,v4_sessions,v4_full,v4_full_bytes,v4_patches,v4_patch_bytes,v4_ahead,v4_ahead_bytes,v4_installed,v4_repairs,v4_coalesced,v4_ack_max_ms,v4_expired,v4_stable_draws_total,v4_rebases,v4_rebase_bytes,v4_chain_patches,v4_chain_bytes,v4_missing_base,v4_dense_full,v4_extra_patches,v4_retries,v4_fallbacks,sprite_cache_hits,view_copy_frames,view_raw_bytes_saved,view_seeds" + snapshotDetailColumns + combatColumns

func (r *room) sample(now time.Time, elapsed float64, heap uint64, cpu string) []string {
	return r.sampleRuntime(now, elapsed, heap, cpu, [6]any{})
}

func (r *room) sampleRuntime(now time.Time, elapsed float64, heap uint64, cpu string, gc [6]any) []string {
	r.Lock()
	defer r.Unlock()
	v := r.interval
	if v == (counters{}) {
		return nil
	}
	r.interval = counters{}
	d := r.diagnostics()
	var pings []int
	total := 0
	for _, p := range r.players {
		if !p.away && p.ping != nil {
			total += *p.ping
			pings = append(pings, *p.ping)
		}
	}
	slices.Sort(pings)
	var avg, p95, peak any
	if n := len(pings); n > 0 {
		avg = total / n
		p95 = pings[(95*n-1)/100]
		peak = pings[n-1]
	}
	var game struct {
		StableDraws     int
		MediaFailures   *int
		Traffic         *struct{ Media429, Media409, Media412, Media425, MediaTimeout, MediaOther, Retries, Recovered, GameErrors, Game429, MediaMs, MediaP95, QueueMs, RevisionMs, Compared, Pixels, ChangedCells, Minor, NoBase, FromThings, FromBuildings, FromBuildingsDamage, FromTerrain, FromSnow, FromFogOfWar int64 }
		TicksPerSecond  *int
		PrepareMs       float64
		GraphicsWaiting *int
		Changes         *struct{ Things, Buildings, Damage, Terrain, Snow, Fog, SectionsInvalidated, FacingsInvalidated, SectionsUnchanged, SpritesUnchanged, SectionsUpdated, SpritesUpdated int }
	}
	var ticks, prep, waiting any
	if r.live() && !r.stalled() && json.Unmarshal(r.game.Performance, &game) == nil {
		if game.TicksPerSecond != nil {
			ticks = *game.TicksPerSecond
		}
		prep = game.PrepareMs
		if game.GraphicsWaiting != nil {
			waiting = *game.GraphicsWaiting
		}
	}
	fields := []any{now.UTC().Format(time.RFC3339), fmt.Sprintf("%.3f", elapsed), r.game.Phase, r.game.Paused, r.stalled(), d["connected"], d["queued"], d["controlling"], d["reconnecting"], avg, p95, peak, v.Frames, v.Stale, v.UploadBytes, v.MediaBytes, v.DownloadBytes, v.PictureBytes, v.RawPictures, v.SoundBytes, v.Pictures, v.PictureMisses, v.Commands, v.Acks, v.AckTotalMs, v.AckMaxMs, d["ackP95"], v.Disconnects, v.Reconnects, ticks, prep, waiting, v.Completed, v.Participants, v.Deaths, v.Extractions, heap, cpu, v.Hits, v.Misses, len(r.pictures), r.media.bytes(), v.Preloads, v.Used, v.PreloadBytes, v.Deltas, v.DeltaBytes, v.Saved, v.Fallbacks, v.ReusedCells, v.StreamFrames, v.TerrainBytes, v.SpriteBytes}
	if ch := game.Changes; ch != nil {
		fields = append(fields, ch.Things, ch.Buildings, ch.Damage, ch.Terrain, ch.Snow, ch.Fog, ch.SectionsInvalidated, ch.FacingsInvalidated, ch.SectionsUnchanged, ch.SpritesUnchanged, ch.SectionsUpdated, ch.SpritesUpdated)
	} else {
		fields = append(fields, make([]any, 12)...)
	}
	fields = append(fields, v.PackFrames, v.PackBytes, v.CoverageSamples, v.Visible, v.Blank, v.Unpublished, v.MediaPeak)
	if game.MediaFailures != nil {
		fields = append(fields, *game.MediaFailures)
	} else {
		fields = append(fields, nil)
	}
	fields = append(fields, v.CompressionHits, v.CompressionMisses, v.PredictorSaved, v.BinaryUploads, v.StateDeltas, v.StateSaved, v.Resyncs, v.HashReuse, v.ViewerDeltas)
	fields = append(fields, v.PushReuse, v.PushXor, v.PushFull, v.ViewErrors, v.ViewLimited, v.BaseMiss)
	if a := game.Traffic; a != nil {
		fields = append(fields, a.Media429, a.Media409, a.Media412, a.Media425, a.MediaTimeout, a.MediaOther, a.Retries, a.Recovered, a.GameErrors, a.Game429, a.MediaMs, a.MediaP95, a.QueueMs, a.RevisionMs, a.Compared, a.Pixels, a.ChangedCells, a.Minor, a.NoBase, a.FromThings, a.FromBuildings, a.FromBuildingsDamage, a.FromTerrain, a.FromSnow, a.FromFogOfWar)
	} else {
		fields = append(fields, make([]any, 25)...)
	}
	// Keep the decision through combat even if the wait fits between samples.
	if d := r.deploymentAtStart; d != nil {
		fields = append(fields, d.Assigned, d.Equipped, d.Terrain, d.Loaded, r.deploymentMs, d.TimedOut)
	} else if d := r.deployment; d != nil {
		fields = append(fields, d.Assigned, d.Equipped, d.Terrain, d.Loaded, nil, nil)
	} else {
		fields = append(fields, make([]any, 6)...)
	}
	fields = append(fields, v.ForecastCells, v.ForecastBytes, v.Revealed, v.WarmSections, v.WarmBytes, v.WarmSprites, v.UsedSections, v.UsedSprites, v.CacheDecoded, v.CacheMiss)
	fields = append(fields, v.ViewCells, v.ViewBlank, v.StaleCells, v.Instant, v.SectionDeltas, v.SectionSaved, r.releaseLoaded, r.forwardReady, r.extraWait, v.PaintMiss, v.PaintMax, v.ControlSent, v.ControlAck, v.Carry)
	fields = append(fields, v.UploadBytes-v.MediaBytes)
	fields = append(fields, v.transport.values()...)
	fields = append(fields, gc[:]...)
	fields = append(fields, v.sessions, v.full, v.fullBytes, v.patch, v.patchBytes, v.ahead, v.aheadBytes, v.applied, v.repairs, v.coalesced, v.ackMax, v.expired, game.StableDraws, v.rebases, v.rebaseBytes)
	fields = append(fields, v.chainPatches, v.chainBytes, v.baseLost, v.dense, v.overflow, v.retries, v.fallback, v.spriteHits, v.stateCopies, v.stateSaved, v.stateSeeds)
	fields = append(fields, v.transport.detailValues()...)
	row := make([]string, len(fields))
	for i, value := range fields {
		if value != nil {
			row[i] = fmt.Sprint(value)
		}
	}
	return row
}
func (s *server) historyPath(code string, now time.Time) string {
	return filepath.Join(s.root, "diagnostics", now.UTC().Format(time.DateOnly)+"-"+code+"-v19.csv")
}
func (s *server) history(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename=viewers-attack.csv")
	path := s.historyPath(code, time.Now())
	io.WriteString(w, columns+"\n")
	// Preserve today's pre-upgrade samples, with the new fields left blank.
	for version := 6; version <= 19; version++ {
		name := strings.TrimSuffix(path, "-v19.csv") + fmt.Sprintf("-v%d.csv", version)
		file, err := os.Open(name)
		if err != nil {
			continue
		}
		reader := csv.NewReader(file)
		header, err := reader.Read()
		if err == nil {
			width := strings.Count(columns, ",") + 1
			writer := csv.NewWriter(w)
			for {
				row, e := reader.Read()
				if e != nil || len(row) != len(header) || len(row) > width {
					break
				}
				if writer.Write(append(row, make([]string, width-len(row))...)) != nil {
					break
				}
			}
			writer.Flush()
		}
		file.Close()
	}
}
func appendSample(path string, row []string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	out := csv.NewWriter(f)
	if stat.Size() == 0 {
		if err := out.Write(strings.Split(columns, ",")); err != nil {
			return err
		}
	}
	if err := out.Write(row); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}
func (s *server) prune(now time.Time) {
	s.pruneSettings(now)
	files, _ := filepath.Glob(filepath.Join(s.root, "diagnostics", "????-??-??-????????????.csv"))
	extra, _ := filepath.Glob(filepath.Join(s.root, "diagnostics", "????-??-??-????????????-v[23456789].csv"))
	latest, _ := filepath.Glob(filepath.Join(s.root, "diagnostics", "????-??-??-????????????-v1[0123456789].csv"))
	files = append(files, latest...)
	files = append(files, extra...)
	for _, f := range files {
		dt, e := time.Parse(time.DateOnly, filepath.Base(f)[:10])
		if e == nil && dt.Before(now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -29)) {
			if err := os.Remove(f); err != nil {
				log.Print(err)
			}
		}
	}
}

// These rates are process-wide, like cpu and heap, even when multiple
// lobbies share the relay. Keep the baseline current during idle intervals.
type runtimeReading struct {
	alloc, objects, pause, heap, goal uint64
	cycles                            uint32
	gcCPU                             float64
}

func readRuntime() runtimeReading {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	samples := []metrics.Sample{{Name: "/cpu/classes/gc/total:cpu-seconds"}, {Name: "/cpu/classes/gc/mark/idle:cpu-seconds"}}
	metrics.Read(samples)
	cpu := -1.0
	if samples[0].Value.Kind() == metrics.KindFloat64 && samples[1].Value.Kind() == metrics.KindFloat64 {
		cpu = samples[0].Value.Float64() - samples[1].Value.Float64()
	}
	return runtimeReading{m.TotalAlloc, m.Mallocs, m.PauseTotalNs, m.HeapAlloc, m.NextGC, m.NumGC, cpu}
}

func (v runtimeReading) interval(prev runtimeReading, seconds float64) [6]any {
	if seconds <= 0 {
		return [6]any{}
	}
	var cpu any
	if v.gcCPU >= prev.gcCPU && prev.gcCPU >= 0 {
		cpu = fmt.Sprintf("%.2f", 100*(v.gcCPU-prev.gcCPU)/seconds)
	}
	return [6]any{fmt.Sprintf("%.0f", float64(v.alloc-prev.alloc)/seconds), fmt.Sprintf("%.0f", float64(v.objects-prev.objects)/seconds), v.cycles - prev.cycles, fmt.Sprintf("%.3f", float64(v.pause-prev.pause)/1e6), cpu, v.goal}
}

func (s *server) monitor(ctx context.Context) {
	prev := readRuntime()
	last := time.Now()
	used := cpuSeconds()
	day := ""
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			elapsed := now.Sub(last).Seconds()
			last = now
			next := cpuSeconds()
			cpu := ""
			if next >= 0 && used >= 0 {
				cpu = fmt.Sprintf("%.2f", 100*(next-used)/elapsed)
			}
			used = next
			if today := now.UTC().Format(time.DateOnly); today != day {
				day = today
				s.prune(now)
			}
			s.mu.Lock()
			rooms := []*room{}
			for _, r := range s.rooms {
				if r.config != "" {
					rooms = append(rooms, r)
				}
			}
			s.mu.Unlock()
			mem := readRuntime()
			gc := mem.interval(prev, elapsed)
			prev = mem
			for _, r := range rooms {
				if row := r.sampleRuntime(now, elapsed, mem.heap, cpu, gc); row != nil {
					file := s.historyPath(r.code, now)
					if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
						log.Print(err)
						continue
					}
					if err := appendSample(file, row); err != nil {
						log.Print(err)
					}
				}
			}
		}
	}
}

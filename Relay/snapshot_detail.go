package main

import (
	"strconv"
	"strings"
)

// The first six fields cover every accepted VAS1 frame. Fields after these
// cover only those same-frame samples whose byte counts reconcile exactly.
const snapshotDetailColumns = ",snapshot_raw_bytes,snapshot_contact_rows,snapshot_picture_rows,snapshot_shot_rows,snapshot_object_rows,snapshot_trail_points" +
	",snapshot_detail_samples,snapshot_detail_invalid,snapshot_sample_views,snapshot_sample_raw_bytes,snapshot_sample_wire_bytes" +
	",snap_plane_raw_bytes,snap_plane_gzip_bytes,snap_masks_raw_bytes,snap_masks_gzip_bytes" +
	",snap_contacts_raw_bytes,snap_contacts_gzip_bytes,snap_pictures_raw_bytes,snap_pictures_gzip_bytes" +
	",snap_shots_raw_bytes,snap_shots_gzip_bytes,snap_objects_raw_bytes,snap_objects_gzip_bytes" +
	",snap_effects_raw_bytes,snap_effects_gzip_bytes,snap_pickups_raw_bytes,snap_pickups_gzip_bytes" +
	",snap_abilities_raw_bytes,snap_abilities_gzip_bytes,snap_sounds_raw_bytes,snap_sounds_gzip_bytes" +
	",snap_combat_raw_bytes,snap_combat_gzip_bytes,snap_literal_raw_bytes,snap_literal_gzip_bytes" +
	",snap_manifest_raw_bytes,snap_manifest_gzip_bytes" +
	",snap_contact_refs_raw_bytes,snap_contact_refs_gzip_bytes,snap_picture_refs_raw_bytes,snap_picture_refs_gzip_bytes" +
	",snap_shot_refs_raw_bytes,snap_shot_refs_gzip_bytes,snap_object_refs_raw_bytes,snap_object_refs_gzip_bytes" +
	",snap_other_raw_bytes,snap_other_gzip_bytes" +
	",snap_gas_cells,snap_fire_cells,snap_unique_effect_cells,snap_pickups,snap_ability_targets,snap_sounds,snap_shot_refs,snap_trail_refs,snap_probe_us"

const detailGroups = 18

type snapshotDetail [2*detailGroups + 9]int64

// Optional, bounded numeric telemetry from the mod. Discard a malformed header
// without rejecting the gameplay frame. Parse before entering the room lock.
func parseSnapshotDetail(header string, raw int) *snapshotDetail {
	if len(header) > 512 || !strings.HasPrefix(header, "1,") {
		return nil
	}
	var d snapshotDetail
	var total int64
	rest := header[2:]
	for i := range d {
		value, tail, more := strings.Cut(rest, ",")
		if more != (i < len(d)-1) || len(value) > 8 {
			return nil
		}
		n, err := strconv.ParseUint(value, 10, 27)
		if err != nil {
			return nil
		}
		d[i] = int64(n)
		if i < 2*detailGroups {
			if i%2 == 0 {
				total += d[i]
			} else if (d[i-1] == 0) != (d[i] == 0) || d[i] > d[i-1]+d[i-1]/10+128 {
				return nil
			}
		}
		rest = tail
	}
	if total != int64(raw) {
		return nil
	}
	return &d
}

type detailTotals struct {
	samples, invalid, views, raw, wire int64
	fields                             snapshotDetail
}

func (d *snapshotCounters) addDetail(s *snapshotInfo, size int) {
	if c := s.combat; c != nil {
		t := &d.combat
		t.frames++
		if c.delta {
			t.deltas++
		}
		t.cells += int64(len(c.grid.cells))
		t.changes += int64(c.changes)
		t.projections += int64(c.projections)
		t.points += int64(c.points)
		t.trailBytes += int64(c.trailBytes)
		t.effectBytes += int64(c.effectBytes)
	}
	d.rawBytes += s.rawBytes
	d.contacts += s.contacts
	d.pictures += s.pictures
	d.shots += s.shots
	d.objects += s.objects
	d.points += s.points
	if s.badDetail {
		d.detail.invalid++
	}
	if s.sample == nil {
		return
	}
	d.detail.samples++
	d.detail.views += int64(s.masked + s.literal)
	d.detail.raw += int64(s.rawBytes)
	d.detail.wire += int64(size)
	for i, n := range s.sample {
		d.detail.fields[i] += n
	}
}

func (d *snapshotCounters) detailValues() []any {
	if d == nil {
		d = &snapshotCounters{}
	}
	v := &d.detail
	values := []any{d.rawBytes, d.contacts, d.pictures, d.shots, d.objects, d.points,
		v.samples, v.invalid, v.views, v.raw, v.wire}
	for _, n := range v.fields {
		values = append(values, n)
	}
	t := &d.combat
	return append(values, t.frames, t.deltas, t.resync, t.cells, t.changes, t.projections, t.points, t.effectBytes, t.trailBytes, t.seeds, t.patches, t.viewerBytes)
}

type combatCounters struct {
	frames, deltas, resync, cells, changes, projections, points, effectBytes, trailBytes, seeds, patches, viewerBytes int64
}

const combatColumns = ",combat_frames,grid_deltas,grid_resyncs,grid_cells,grid_changes,grid_observations,trajectory_points,grid_raw_bytes,trajectory_raw_bytes,viewer_effect_seeds,viewer_effect_deltas,viewer_effect_raw_bytes"

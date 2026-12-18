package main

import (
	"bytes"
	"compress/zlib"
	"math/rand/v2"
	"testing"
	"time"
)

func packedPixels(b []byte) []byte {
	var buf bytes.Buffer
	z, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	z.Write(b)
	z.Close()
	return buf.Bytes()
}
func TestPrivatePreloadAndPatch(t *testing.T) {
	r := newRoom("", "")
	r.tick(1)
	r.prefs.Share = 100
	f := frameFor(1)
	f.Retain = []int{1}
	reply, status := r.exchange(f)
	require(t, status == 200 && reply["preload"] == true, "ready window should preload")
	key := join(r, "Tester")
	confirm(r, key)
	start := time.Now()
	push := func(u upload) int {
		_, code := r.handle(start, "/media", frame{Game: f.Game, Raid: f.Raid, Uploads: []upload{u}}, input{}, account{}, 0)
		return code
	}
	b := make([]byte, 408*408*4)
	random := rand.New(rand.NewPCG(4, 7))
	for i := range b {
		b[i] = byte(random.Uint32())
	}
	require(t, push(upload{ID: 1, Width: 408, Preload: true, Compressed: packedPixels(b)}) == 200, "preload")
	q := input{ID: 1, Key: key, Raid: f.Raid, Cells: []int{143, 144, 145}}
	_, code := r.readMedia(q, account{}, false)
	require(t, code == 404, "unassigned player saw cached map")
	f.Phase = "assault"
	send(t, r, f)
	_, code = r.readMedia(q, account{}, false)
	require(t, code == 404, "unpublished map exposed")
	f.Pawns[0].View = []byte(`{"x":8,"z":8,"cells":"????..???","pictures":[{"id":1}]}`)
	send(t, r, f)
	out, code := r.readMedia(q, account{}, false)
	require(t, code == 200 && len(out) == 4612 && r.interval.Used == 1, "fog filtering or preload")
	f.Retain = []int{1, 2}
	send(t, r, f)
	patch := make([]byte, len(b))
	offset := ((8*24)*408 + 9*24) * 4
	patch[offset] = 123
	b[offset] ^= 123
	u := upload{ID: 2, Parent: 1, Width: 408, FullBytes: len(packedPixels(b)), Compressed: packedPixels(patch)}
	require(t, push(u) == 200 && bytes.Equal(r.pictures[2], b), "patch mismatch")
	f.Pawns[0].View = []byte(`{"x":8,"z":8,"cells":"????..???","pictures":[{"id":2}]}`)
	f.Retain = []int{2, 3}
	send(t, r, f)
	q.ID = 2
	q.Known = []int{1, 1, 1}
	out, code = r.readMedia(q, account{}, false)
	require(t, code == 200 && len(out) == 2308 && out[0] == 144 && out[1] == 128 && out[2] == 145 && out[4] == b[offset], "mixed reuse and fresh cell")
	q.Known = nil
	out, _ = r.readMedia(q, account{}, false)
	require(t, len(out) == 4612, "legacy browser")
	u.ID = 3
	require(t, push(u) == 412 && r.pictures[3] == nil, "evicted base")
	require(t, push(upload{ID: 3, Width: 408, Compressed: packedPixels(b)}) == 200 && bytes.Equal(r.pictures[3], b), "full retry")
	require(t, r.interval.ReusedCells == 1 && r.interval.Fallbacks == 1 && r.interval.Saved > 0 && r.interval.Deltas == 1, "metrics")
	t.Logf("synthetic changed section: %d bytes full / %d delta", u.FullBytes, len(u.Compressed))
	f.Pawns[0].View = []byte(`{"x":8,"z":8,"cells":"????..???","pictures":[{"id":3}]}`)
	send(t, r, f)
	q.ID = 3
	q.Known = []int{2, 2, 2}
	out, code = r.readMedia(q, account{}, false)
	require(t, code == 200 && len(out) == 4 && out[0] == 144 && out[2] == 145 && r.interval.HashReuse == 2, "full refresh reuse or fog")
	r.end("done")
	require(t, len(r.pictures) == 0 && len(r.patches) == 0, "cache survived raid")
}

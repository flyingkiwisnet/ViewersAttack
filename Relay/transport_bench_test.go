package main

// Offline experiment only. These envelopes have no production endpoint.
// Exercise the production state patch decoder and downstream room processing.
import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type benchFrame struct {
	Frame                              frame
	Contacts, Pictures, Shots, Objects []json.RawMessage
	Refs                               [][]int
}

// Reconstruct sight locally, including the fallback used by disagreeing scans.
func restoreTiles(data []byte, f *frame) ([]byte, error) {
	if len(data) < 5 {
		return nil, errWire
	}
	w, h, side := int(binary.LittleEndian.Uint16(data)), int(binary.LittleEndian.Uint16(data[2:])), int(data[4])
	size := w * h
	if side < 1 || side > w || side > h || size > 1024*1024 || len(data) < 5+2*size {
		return nil, errWire
	}
	terrain, art := data[5:5+size], data[5+size:5+2*size]
	data = data[5+2*size:]
	maskLen := (side*side + 7) / 8
	for i := range f.Pawns {
		if len(data) < 4 {
			return nil, errWire
		}
		start := int(int32(binary.LittleEndian.Uint32(data)))
		data = data[4:]
		if start == -1 {
			continue
		}
		if start < 0 || start%w+side > w || start/w+side > h || len(data) < maskLen {
			return nil, errWire
		}
		cells := bytes.Repeat([]byte{'?'}, side*side)
		land := bytes.Clone(cells)
		for j := range cells {
			if data[j/8]&(1<<(j%8)) == 0 {
				continue
			}
			pos := start + j/side*w + j%side
			if terrain[pos] == 0 || art[pos] == 0 {
				return nil, errWire
			}
			cells[j], land[j] = terrain[pos], art[pos]
		}
		data = data[maskLen:]
		// Fixture tile codes are plain ASCII; quote them as JSON strings.
		src := f.Pawns[i].View
		dst := make([]byte, 0, len(src)+2*len(cells))
		for k, key := range []string{`"cells":`, `"landscape":`} {
			pos := bytes.Index(src, []byte(key+"null"))
			if pos < 0 {
				return nil, errWire
			}
			dst = append(dst, src[:pos+len(key)]...)
			dst = strconv.AppendQuote(dst, string([2][]byte{cells, land}[k]))
			src = src[pos+len(key)+4:]
		}
		f.Pawns[i].View = append(dst, src...)
	}
	return data, nil
}

func benchRebuild(data []byte, packed, tiles bool, f *frame) error {
	var shared benchFrame
	header := data
	if packed {
		if len(data) < 4 {
			return errWire
		}
		size := int(binary.LittleEndian.Uint32(data))
		if size > len(data)-4 {
			return errWire
		}
		header, data = data[4:4+size], data[4+size:]
	}
	if json.Unmarshal(header, &shared) != nil {
		return errWire
	}
	*f = shared.Frame
	if tiles {
		var err error
		data, err = restoreTiles(data, f)
		if err != nil {
			return err
		}
	}
	if packed {
		if shared.Refs != nil {
			return errWire
		}
		for len(data) > 0 {
			if len(data) < 2 || len(shared.Refs) >= 4*len(f.Pawns) {
				return errWire
			}
			n := int(binary.LittleEndian.Uint16(data))
			data = data[2:]
			if n > len(data)/2 {
				return errWire
			}
			values := make([]int, n)
			for j := range values {
				values[j] = int(binary.LittleEndian.Uint16(data[2*j:]))
			}
			data = data[n*2:]
			shared.Refs = append(shared.Refs, values)
		}
	}
	if len(shared.Refs) != 4*len(f.Pawns) {
		return errWire
	}
	// Only the generated compact C# schema is accepted. Recreate each original
	// scan in its original order, including viewer-specific projectile gaps.
	keys := []string{`"contacts":`, `"pictures":`, `"shots":`, `"objects":`}
	tables := [][]json.RawMessage{shared.Contacts, shared.Pictures, shared.Shots, shared.Objects}
	const cell = `"cell":`
	offsets := make([]int, len(shared.Objects))
	for j, obj := range shared.Objects {
		k := bytes.Index(obj, []byte(cell+"0,"))
		if k < 0 {
			return errWire
		}
		offsets[j] = k + len(cell)
	}
	budget := 12 << 20
	for i := range f.Pawns {
		src := f.Pawns[i].View
		dst := make([]byte, 0, len(src)+len(shared.Refs[4*i])*400+len(shared.Refs[4*i+1])*110+len(shared.Refs[4*i+2])*1100+len(shared.Refs[4*i+3])*50)
		for j, key := range keys {
			k := bytes.Index(src, []byte(key+"null"))
			if k < 0 {
				return errWire
			}
			dst = append(dst, src[:k+len(key)]...)
			src = src[k+len(key)+4:]
			dst = append(dst, '[')
			refs := shared.Refs[4*i+j]
			for n := 0; n < len(refs); n++ {
				if n > 0 {
					dst = append(dst, ',')
				}
				index := refs[n]
				if index < 0 || index >= len(tables[j]) {
					return errWire
				}
				raw := tables[j][index]
				if len(raw) > budget-len(dst) {
					return errWire
				}
				if j == 3 {
					n++
					if n >= len(refs) || refs[n] < 0 || refs[n] >= 65536 {
						return errWire
					}
					pos := offsets[index]
					dst = append(dst, raw[:pos]...)
					dst = strconv.AppendInt(dst, int64(refs[n]), 10)
					dst = append(dst, raw[pos+1:]...)
				} else {
					dst = append(dst, raw...)
				}
			}
			dst = append(dst, ']')
		}
		dst = append(dst, src...)
		budget -= len(dst)
		if budget < 0 {
			return errWire
		}
		f.Pawns[i].View = dst
	}
	return nil
}

type benchPacket struct {
	key    int32
	digest [32]byte
	data   []byte
}

func benchRead(t *testing.T, name string) []benchPacket {
	t.Helper()
	root := os.Getenv("VA_BENCH_DIR")
	if root == "" {
		t.Skip("generate C# transport fixtures first")
	}
	data, err := os.ReadFile(filepath.Join(root, name+".bin"))
	if err != nil {
		t.Fatal(err)
	}
	var out []benchPacket
	for len(data) > 0 {
		if len(data) < 40 {
			t.Fatal("truncated record")
		}
		size := int(binary.LittleEndian.Uint32(data[4:]))
		if size == 0 || size > len(data)-40 {
			t.Fatal("invalid length")
		}
		out = append(out, benchPacket{int32(binary.LittleEndian.Uint32(data)), [32]byte(data[8:40]), data[40 : 40+size]})
		data = data[40+size:]
	}
	if len(out) != 64 {
		t.Fatal("incorrect fixture size")
	}
	return out
}

func benchApply(r *room, p benchPacket, seq int, method string) int {
	raw := p.data
	if bytes.HasPrefix(raw, []byte{31, 139}) {
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return 400
		}
		raw, err = io.ReadAll(io.LimitReader(z, (12<<20)+1))
		z.Close()
		if err != nil || len(raw) > 12<<20 {
			return 400
		}
	}
	var key, delta string
	if p.key == 0 {
		key = fmt.Sprintf("%032x", seq)
	}
	if p.key > 0 {
		delta = fmt.Sprintf("%032x", p.key)
	}
	f := frame{Sequence: uint64(seq)}
	if method == "current" || method == "full" {
		if code := r.decodeFrame(raw, key, delta, &f); code != 200 {
			return code
		}
	} else {
		if delta != "" {
			base := r.anchor(delta)
			if base == nil {
				return 412
			}
			var err error
			raw, err = expandState(base.data, raw)
			if err != nil {
				return 400
			}
		}
		if benchRebuild(raw, strings.HasPrefix(method, "packed") || strings.HasPrefix(method, "tiles"), strings.HasPrefix(method, "tiles"), &f) != nil {
			return 400
		}
		f.Sequence = uint64(seq)
		if key != "" {
			f.anchor = &stateBase{key, f.Game, f.Raid, f.Sequence, bytes.Clone(raw)}
		}
	}
	_, status := r.exchange(f)
	return status
}

func checkBenchViews(t *testing.T, r *room, p benchPacket) {
	t.Helper()
	hash := sha256.New()
	for _, a := range r.game.Pawns {
		hash.Write(a.View)
	}
	if !bytes.Equal(hash.Sum(nil), p.digest[:]) {
		t.Fatal("reconstructed views differ from C# originals")
	}
}
func TestTransportFixtures(t *testing.T) {
	methods := []string{"current", "full", "shared", "packed", "shared-full", "packed-full", "tiles", "tiles-full"}
	for _, scene := range []string{"small", "spread", "approach", "combat"} {
		var reference []benchPacket
		for _, method := range methods {
			name := scene + "_" + method
			packets := benchRead(t, name)
			if reference == nil {
				reference = packets
			}
			var runs []float64
			for pass := 0; pass < 3; pass++ {
				r := newRoom("", "")
				var total time.Duration
				for i, p := range packets {
					if p.digest != reference[i].digest {
						t.Fatal("workload changed")
					}
					start := time.Now()
					status := benchApply(r, p, i+1, method)
					total += time.Since(start)
					if status != 200 {
						t.Fatalf("%s frame %d status %d", name, i, status)
					}
					checkBenchViews(t, r, p)
				}
				runs = append(runs, float64(total.Microseconds())/1000/float64(len(packets)))
			}
			slices.Sort(runs)
			t.Logf("%-22s relay %.2f ms/frame", name, runs[1])
		}
	}
}

func TestTransportPrivacy(t *testing.T) {
	root := os.Getenv("VA_BENCH_DIR")
	if root == "" {
		t.Skip("generate C# transport fixtures first")
	}
	source, err := os.ReadFile(filepath.Join(root, "private.json"))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := os.ReadFile(filepath.Join(root, "private.bin"))
	if err != nil {
		t.Fatal(err)
	}
	var want, got frame
	if json.Unmarshal(source, &want) != nil || benchRebuild(encoded, true, true, &got) != nil || len(got.Pawns) != 3 {
		t.Fatal("invalid observer test")
	}
	for i, observer := range got.Pawns {
		if observer.ID != want.Pawns[i].ID || !bytes.Equal(observer.View, want.Pawns[i].View) {
			t.Fatalf("observer %d received another observer's fields", observer.ID)
		}
	}
	for _, n := range []int{0, 3, len(encoded) / 2, len(encoded) - 1} {
		if benchRebuild(encoded[:n], true, true, &frame{}) == nil {
			t.Fatal("accepted damaged mask or table")
		}
	}
	corrupt := bytes.Clone(encoded)
	binary.LittleEndian.PutUint16(corrupt[len(corrupt)-2:], 65535)
	if benchRebuild(corrupt, true, true, &frame{}) == nil {
		t.Fatal("accepted invalid count")
	}
}

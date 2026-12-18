package viewpatch

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestChanges(t *testing.T) {
	var e Encoder
	rng := rand.New(rand.NewPCG(1, 2))
	for _, size := range []int{260, 2048, 40001, Limit - 50} {
		base := make([]byte, size)
		for i := range base {
			base[i] = byte(rng.Uint32())
		}
		next := append([]byte("🔥 Māori "), base[4:]...)
		next[size/2] ^= 31
		next = append(next, 3, 5, 8)
		patch := e.Encode(base, next)
		got, err := Apply(base, patch)
		if err != nil || !bytes.Equal(got, next) {
			t.Fatal(size, len(patch), err)
		}
		for _, m := range []int{0, 3, 4, len(patch) - 1} {
			if _, e := Apply(base, patch[:m]); e == nil {
				t.Fatal("truncated", m)
			}
		}
	}
	for _, bad := range [][]byte{{255, 255, 255, 255}, {1, 0, 0, 0, 0, 0}, {3, 0, 0, 0, 3, 128, 255, 255, 255, 255}, {1, 0, 0, 0, 2, 0, 0, 0}} {
		if _, err := Apply([]byte("test"), bad); err == nil {
			t.Fatal("bad reference")
		}
	}
}

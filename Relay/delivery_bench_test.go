package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the shipping C# encoder's output, including 25 private viewer updates.
// No disk I/O, compression, TCP or browser timing in this measurement.
func BenchmarkSnapshotDelivery(b *testing.B) {
	root := os.Getenv("VA_WIRE_DIR")
	if root == "" {
		b.Skip("set VA_WIRE_DIR and generate the C# fixtures")
	}
	for _, scene := range []string{"combat", "spread"} {
		compressed, err := os.ReadFile(filepath.Join(root, scene+".vas"))
		if err != nil {
			b.Fatal(err)
		}
		z, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			b.Fatal(err)
		}
		raw, err := io.ReadAll(z)
		z.Close()
		if err != nil {
			b.Fatal(err)
		}
		for _, views := range []bool{false, true} {
			mode := "ingest"
			if views {
				mode = "withViewers"
			}
			b.Run(scene+"/"+mode, func(b *testing.B) {
				r := newRoom("", "")
				var histories [25]viewHistory
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					f := frame{Sequence: uint64(i + 1)}
					if err := decodeSnapshot(raw, &f); err != nil {
						b.Fatal(err)
					}
					if _, status := r.exchange(f); status != 200 {
						b.Fatal(status)
					}
					if views {
						// Alternate a fresh baseline and a follow-up with unchanged fields.
						for j := range f.Pawns {
							if i%2 == 0 {
								histories[j] = viewHistory{}
							}
							out := object{"raid": f.Raid, "pawn": &f.Pawns[j]}
							histories[j].compact(out)
							if _, err := json.Marshal(out); err != nil {
								b.Fatal(err)
							}
						}
					}
				}
			})
		}
	}
}

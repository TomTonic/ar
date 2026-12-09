//go:build go1.18

package ar

import (
	"os"
	"testing"
)

// FuzzReader feeds arbitrary bytes to the reader. Invariants: no panic, Next
// terminates, and a member never yields more bytes than its header declares
// (nor any bytes if the declared size is negative).
//
// Plain `go test` runs the seeds below plus every file in
// testdata/fuzz/FuzzReader (regression inputs found by fuzzing or taken from
// bug reports); use `go test -fuzz=FuzzReader` to explore further.
func FuzzReader(f *testing.F) {
	for _, fixture := range []string{"fixtures/hello.a", "fixtures/multi_archive.a"} {
		if b, err := os.ReadFile(fixture); err == nil {
			f.Add(b)
		}
	}
	f.Add(rawArchive(rawEntry("a", "abc"), rawEntry("b", "")))
	f.Add(rawArchive(rawHeader("big", "9999999999") + "x"))
	f.Add([]byte(GLOBAL_HEADER))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		for _, mode := range readerModes {
			res := drain(data, mode.wrap(data), true, 5)
			if res.panicked != nil {
				t.Fatalf("%s: panic: %v", mode.name, res.panicked)
			}
			if res.runaway {
				t.Fatalf("%s: Next kept succeeding beyond what the input can hold", mode.name)
			}
			for _, m := range res.members {
				if int64(len(m.data)) > m.hdr.Size {
					t.Fatalf("%s: member %q returned %d bytes, header says %d",
						mode.name, m.hdr.Name, len(m.data), m.hdr.Size)
				}
			}
		}
	})
}

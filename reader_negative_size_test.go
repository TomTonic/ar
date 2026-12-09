package ar

// Regression tests for GO-2026-6905: a negative member size in the header
// used to make Reader.Read panic ("slice bounds out of range") and, for
// seekable readers, made Next seek backwards.
//
// Advisory:  https://pkg.go.dev/vuln/GO-2026-6905
// Upstream:  https://github.com/blakesmith/ar/issues/16

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"testing"
)

var negativeSizes = []string{"-1", "-2", "-9", "-10", "-1234567", "-999999999"}

// malformedArchives returns archives whose only defect is the given size
// field in the header of the member called "evil".
var malformedArchives = map[string]func(size string) []byte{
	"first member": func(size string) []byte {
		return rawArchive(rawHeader("evil", size) + "AAAA")
	},
	"first member without body": func(size string) []byte {
		return rawArchive(rawHeader("evil", size))
	},
	"after valid member": func(size string) []byte {
		return rawArchive(rawEntry("ok.txt", "hello"), rawHeader("evil", size)+"AAAA")
	},
	"followed by valid member": func(size string) []byte {
		return rawArchive(rawHeader("evil", size), rawEntry("ok.txt", "hello"))
	},
}

// Exactly the call sequence from the advisory: Next, then Read into a
// caller supplied buffer. Must be rejected by Next without panicking.
func TestNegativeSizeIsRejectedByNext(t *testing.T) {
	for archName, build := range malformedArchives {
		for _, size := range negativeSizes {
			for _, mode := range readerModes {
				t.Run(fmt.Sprintf("%s/size=%s/%s", archName, size, mode.name), func(t *testing.T) {
					data := build(size)
					rd := NewReader(mode.wrap(data))

					// skip a valid leading member, if there is one
					hdr, err := rd.Next()
					if err == nil && hdr.Name == "ok.txt" {
						hdr, err = rd.Next()
					}
					if !errors.Is(err, ErrHeader) {
						t.Fatalf("Next = %+v, %v; want ErrHeader", hdr, err)
					}
					if hdr != nil {
						t.Errorf("Next returned a header together with an error: %+v", hdr)
					}
				})
			}
		}
	}
}

// Callers that ignore the error from Next and call Read anyway (this is
// what io.Copy-style code in the wild does) must get a plain EOF.
func TestReadAfterRejectedHeaderIsEOF(t *testing.T) {
	for _, size := range negativeSizes {
		for _, mode := range readerModes {
			t.Run(fmt.Sprintf("size=%s/%s", size, mode.name), func(t *testing.T) {
				data := rawArchive(rawHeader("evil", size) + "AAAA")
				rd := NewReader(mode.wrap(data))

				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("GO-2026-6905: Reader.Read panicked: %v", r)
					}
				}()

				if _, err := rd.Next(); !errors.Is(err, ErrHeader) {
					t.Fatalf("Next error = %v, want ErrHeader", err)
				}
				buf := make([]byte, 16)
				if n, err := rd.Read(buf); n != 0 || err != io.EOF {
					t.Errorf("Read = %d, %v; want 0, io.EOF", n, err)
				}
				// io.Copy based consumption, as in the package example
				var sink bytes.Buffer
				if n, err := io.Copy(&sink, rd); n != 0 || err != nil {
					t.Errorf("io.Copy = %d, %v; want 0, nil", n, err)
				}
			})
		}
	}
}

// Defense in depth: even if the internal state were negative, Read must
// not slice with it.
func TestReadWithNegativeRemainingCountReturnsEOF(t *testing.T) {
	for _, nb := range []int64{-1, -2, -1 << 40} {
		rd := &Reader{r: bytes.NewReader([]byte("data")), nb: nb}
		if n, err := rd.Read(make([]byte, 8)); n != 0 || err != io.EOF {
			t.Errorf("nb=%d: Read = %d, %v; want 0, io.EOF", nb, n, err)
		}
	}
}

// Whatever happens to the malformed member, the reader must terminate
// (a backwards seek used to be able to loop forever) and must never hand
// out data for it.
func TestNegativeSizeTerminatesAndYieldsNoData(t *testing.T) {
	for archName, build := range malformedArchives {
		for _, size := range negativeSizes {
			for _, mode := range readerModes {
				for _, readBodies := range []bool{true, false} {
					name := fmt.Sprintf("%s/size=%s/%s/readBodies=%v", archName, size, mode.name, readBodies)
					t.Run(name, func(t *testing.T) {
						data := build(size)
						res := drain(data, mode.wrap(data), readBodies, 4096)

						if res.panicked != nil {
							t.Fatalf("reader panicked: %v", res.panicked)
						}
						if res.runaway {
							t.Fatal("reader never terminated")
						}
						if !errors.Is(res.err, ErrHeader) {
							t.Errorf("iteration ended with %v, want ErrHeader", res.err)
						}
						for _, m := range res.members {
							if m.hdr.Name == "evil" {
								t.Errorf("malformed member was returned: %+v", m.hdr)
							}
						}
					})
				}
			}
		}
	}
}

// Members that precede the malformed one are delivered intact; the error
// shows up exactly at the malformed header.
func TestNegativeSizeKeepsEarlierMembers(t *testing.T) {
	data := rawArchive(
		rawEntry("a.txt", "hello"),
		rawEntry("b.txt", ""),
		rawEntry("c.txt", "xy"),
		rawHeader("evil", "-1")+"AAAA",
	)
	for _, mode := range readerModes {
		t.Run(mode.name, func(t *testing.T) {
			res := drain(data, mode.wrap(data), true, 4096)
			if res.panicked != nil {
				t.Fatalf("reader panicked: %v", res.panicked)
			}
			want := []struct{ name, body string }{{"a.txt", "hello"}, {"b.txt", ""}, {"c.txt", "xy"}}
			if len(res.members) != len(want) {
				t.Fatalf("got %d members, want %d", len(res.members), len(want))
			}
			for i, w := range want {
				if got := res.members[i]; got.hdr.Name != w.name || string(got.data) != w.body {
					t.Errorf("member %d = %q/%q, want %q/%q", i, got.hdr.Name, got.data, w.name, w.body)
				}
			}
			if !errors.Is(res.err, ErrHeader) {
				t.Errorf("iteration ended with %v, want ErrHeader", res.err)
			}
		})
	}
}

// The check must not over-reject: zero and positive sizes next to the
// forbidden range keep working, including the boundary "-0" which parses
// to 0.
func TestNonNegativeSizesAreStillAccepted(t *testing.T) {
	for _, tc := range []struct {
		size string
		want int64
	}{{"0", 0}, {"-0", 0}, {"1", 1}, {"4", 4}} {
		t.Run(tc.size, func(t *testing.T) {
			data := rawArchive(rawHeader("m", tc.size) + "abcd")
			for _, mode := range readerModes {
				rd := NewReader(mode.wrap(data))
				hdr, err := rd.Next()
				if err != nil || hdr.Size != tc.want {
					t.Fatalf("%s: Next = %+v, %v; want size %d", mode.name, hdr, err, tc.want)
				}
			}
		})
	}
}

// ErrHeader must be a stable, comparable sentinel.
func TestErrHeaderMessage(t *testing.T) {
	if ErrHeader.Error() != "ar: invalid header" {
		t.Errorf("ErrHeader = %q", ErrHeader)
	}
}

package ar

// Tests for Writer: padding of odd sized entries, io.Copy compatibility
// (upstream issue https://github.com/blakesmith/ar/issues/4) and the
// handling of invalid headers.
//
// Before the fix Write appended a padding byte after *every* call with an
// odd length and returned len(b)+1, so
//   - io.Copy failed (the returned count exceeds len(b)), and
//   - data written in several chunks got padding bytes in the middle of the
//     entry, i.e. a corrupt archive.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func testHeader(name string, size int) *Header {
	return &Header{Name: name, ModTime: time.Unix(1361157466, 0), Uid: 501, Gid: 20, Mode: 0644, Size: int64(size)}
}

// canonical returns the archive a correct writer must produce for the
// given members, built independently of Writer.
func canonical(members ...[2]string) []byte {
	var entries []string
	for _, m := range members {
		entries = append(entries, rawEntry(m[0], m[1]))
	}
	return rawArchive(entries...)
}

// splits calls f for every way to cut body into consecutive non-empty
// chunks (2^(len-1) of them; one empty chunk list for an empty body).
func splits(body string, f func(chunks []string)) {
	if body == "" {
		f(nil)
		return
	}
	for mask := 0; mask < 1<<(len(body)-1); mask++ {
		var chunks []string
		start := 0
		for i := 0; i < len(body)-1; i++ {
			if mask&(1<<i) != 0 {
				chunks = append(chunks, body[start:i+1])
				start = i + 1
			}
		}
		f(append(chunks, body[start:]))
	}
}

func TestWriteReturnsLengthOfInput(t *testing.T) {
	for size := 0; size <= 9; size++ {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			body := strings.Repeat("x", size)
			var buf bytes.Buffer
			w := NewWriter(&buf)
			if err := w.WriteHeader(testHeader("f", size)); err != nil {
				t.Fatal(err)
			}
			n, err := w.Write([]byte(body))
			if n != size || err != nil {
				t.Errorf("Write = %d, %v; want %d, nil", n, err, size)
			}
			want := HEADER_BYTE_SIZE + size + size%2
			if buf.Len() != want {
				t.Errorf("output is %d bytes, want %d", buf.Len(), want)
			}
			if size%2 == 1 && buf.Bytes()[buf.Len()-1] != '\n' {
				t.Errorf("padding byte = %q, want newline", buf.Bytes()[buf.Len()-1])
			}
		})
	}
}

// Every possible chunking of every small body yields the canonical archive.
func TestChunkedWritesProduceCanonicalArchive(t *testing.T) {
	for size := 0; size <= 8; size++ {
		body := strings.Repeat("abcdefgh", 2)[:size]
		want := canonical([2]string{"f", body})
		count := 0
		splits(body, func(chunks []string) {
			count++
			var buf bytes.Buffer
			w := NewWriter(&buf)
			w.WriteGlobalHeader()
			w.WriteHeader(testHeader("f", size))
			for _, c := range chunks {
				if n, err := w.Write([]byte(c)); n != len(c) || err != nil {
					t.Fatalf("size %d chunks %q: Write(%q) = %d, %v", size, chunks, c, n, err)
				}
			}
			if !bytes.Equal(buf.Bytes(), want) {
				t.Fatalf("size %d chunks %q:\n got %q\nwant %q", size, chunks, buf.Bytes(), want)
			}
		})
		if size > 1 && count != 1<<(size-1) {
			t.Fatalf("splits produced %d variants for size %d", count, size)
		}
	}
}

// Empty writes are harmless at every position.
func TestEmptyWritesAreIgnored(t *testing.T) {
	for _, size := range []int{0, 1, 2, 3} {
		body := "abc"[:size]
		var buf bytes.Buffer
		w := NewWriter(&buf)
		w.WriteGlobalHeader()
		w.WriteHeader(testHeader("f", size))
		w.Write(nil)
		for i := 0; i < len(body); i++ {
			if n, err := w.Write([]byte{body[i]}); n != 1 || err != nil {
				t.Fatalf("Write = %d, %v", n, err)
			}
			w.Write([]byte{})
		}
		if want := canonical([2]string{"f", body}); !bytes.Equal(buf.Bytes(), want) {
			t.Errorf("size %d: got %q want %q", size, buf.Bytes(), want)
		}
	}
}

// chunkReader hands out at most max bytes per Read and hides WriterTo.
type chunkReader struct {
	r   io.Reader
	max int
}

func (c chunkReader) Read(p []byte) (int, error) {
	if len(p) > c.max {
		p = p[:c.max]
	}
	return c.r.Read(p)
}

// The scenario of upstream issue 4: io.Copy into the Writer.
func TestIoCopyIntoWriter(t *testing.T) {
	sources := map[string]func(string) io.Reader{
		"strings.Reader (WriterTo)": func(s string) io.Reader { return strings.NewReader(s) },
		"one byte":                  func(s string) io.Reader { return iotest.OneByteReader(strings.NewReader(s)) },
		"half":                      func(s string) io.Reader { return iotest.HalfReader(strings.NewReader(s)) },
		"chunks of 2":               func(s string) io.Reader { return chunkReader{strings.NewReader(s), 2} },
		"chunks of 3":               func(s string) io.Reader { return chunkReader{strings.NewReader(s), 3} },
		"chunks of 7":               func(s string) io.Reader { return chunkReader{strings.NewReader(s), 7} },
	}
	for name, src := range sources {
		for _, size := range []int{0, 1, 2, 3, 13, 14, 1000, 1001, 100001} {
			t.Run(fmt.Sprintf("%s/size=%d", name, size), func(t *testing.T) {
				body := strings.Repeat("0123456789", size/10+1)[:size]
				var buf bytes.Buffer
				w := NewWriter(&buf)
				w.WriteGlobalHeader()
				w.WriteHeader(testHeader("f", size))

				n, err := io.Copy(w, src(body))
				if n != int64(size) || err != nil {
					t.Fatalf("io.Copy = %d, %v; want %d, nil", n, err, size)
				}
				if want := canonical([2]string{"f", body}); !bytes.Equal(buf.Bytes(), want) {
					t.Fatalf("archive differs from canonical form (%d vs %d bytes)", buf.Len(), len(want))
				}
			})
		}
	}
}

// io.Copy of more data than announced must report ErrWriteTooLong and keep
// the archive well formed.
func TestIoCopyTooMuchData(t *testing.T) {
	for _, size := range []int{1, 2, 3} {
		var buf bytes.Buffer
		w := NewWriter(&buf)
		w.WriteGlobalHeader()
		w.WriteHeader(testHeader("f", size))

		n, err := io.Copy(w, chunkReader{strings.NewReader("0123456789"), 4})
		if err != ErrWriteTooLong || n != int64(size) {
			t.Errorf("size %d: io.Copy = %d, %v; want %d, ErrWriteTooLong", size, n, err, size)
		}
		if want := canonical([2]string{"f", "0123456789"[:size]}); !bytes.Equal(buf.Bytes(), want) {
			t.Errorf("size %d: got %q want %q", size, buf.Bytes(), want)
		}
	}
}

func TestWriteTooLongSemantics(t *testing.T) {
	for _, size := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var buf bytes.Buffer
			w := NewWriter(&buf)
			w.WriteHeader(testHeader("f", size))

			n, err := w.Write([]byte("ABCDEFG"))
			if err != ErrWriteTooLong || n != size {
				t.Errorf("Write = %d, %v; want %d, ErrWriteTooLong", n, err, size)
			}
			after := buf.Len()
			if after != HEADER_BYTE_SIZE+size+size%2 {
				t.Errorf("output %d bytes, want %d", after, HEADER_BYTE_SIZE+size+size%2)
			}
			// the entry is complete: further writes write nothing, not even padding twice
			n, err = w.Write([]byte("Z"))
			if err != ErrWriteTooLong || n != 0 || buf.Len() != after {
				t.Errorf("second Write = %d, %v, output grew by %d", n, err, buf.Len()-after)
			}
		})
	}
}

// A sequence of members, each written in odd chunks, reads back unchanged.
func TestWriterReaderRoundTripChunked(t *testing.T) {
	bodies := []string{"", "a", "bb", "ccc", strings.Repeat("d", 99), strings.Repeat("e", 100), "f"}
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteGlobalHeader()
	for i, body := range bodies {
		if err := w.WriteHeader(testHeader(fmt.Sprintf("m%d", i), len(body))); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(w, chunkReader{strings.NewReader(body), 3}); err != nil {
			t.Fatal(err)
		}
	}
	data := buf.Bytes()
	for _, mode := range readerModes {
		res := drain(data, mode.wrap(data), true, 5)
		if res.panicked != nil || res.err != io.EOF || len(res.members) != len(bodies) {
			t.Fatalf("%s: panic=%v err=%v members=%d", mode.name, res.panicked, res.err, len(res.members))
		}
		for i, body := range bodies {
			if got := res.members[i]; got.hdr.Name != fmt.Sprintf("m%d", i) || string(got.data) != body {
				t.Errorf("%s: member %d = %q/%d bytes, want %d bytes", mode.name, i, got.hdr.Name, len(got.data), len(body))
			}
		}
	}
}

// An entry that is not completed does not get padding; the next header
// starts a fresh entry and does not inherit pending padding.
func TestPaddingStateIsResetByWriteHeader(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteHeader(testHeader("a", 3))
	w.Write([]byte("xy")) // one byte short
	before := buf.Len()
	w.WriteHeader(testHeader("b", 2))
	w.Write([]byte("zz"))
	if got := buf.Len() - before; got != HEADER_BYTE_SIZE+2 {
		t.Errorf("second entry wrote %d bytes, want %d (no stale padding)", got, HEADER_BYTE_SIZE+2)
	}
}

// ---------------------------------------------------------------------------
// invalid headers / failing underlying writer
// ---------------------------------------------------------------------------

func TestWriteHeaderRejectsNegativeSize(t *testing.T) {
	for _, size := range []int64{-1, -2, -1234567, -1 << 40} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var buf bytes.Buffer
			w := NewWriter(&buf)
			hdr := testHeader("f", 0)
			hdr.Size = size

			if err := w.WriteHeader(hdr); err != ErrNegativeSize {
				t.Fatalf("WriteHeader = %v, want ErrNegativeSize", err)
			}
			if buf.Len() != 0 {
				t.Errorf("%d bytes written for a rejected header", buf.Len())
			}
			// used to panic with "slice bounds out of range [:-1]"
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Write panicked after rejected header: %v", r)
				}
			}()
			if n, err := w.Write([]byte("data")); n != 0 || err != ErrWriteTooLong {
				t.Errorf("Write = %d, %v; want 0, ErrWriteTooLong", n, err)
			}
		})
	}
}

// A rejected header also discards the state of the previous entry.
func TestRejectedHeaderResetsEntryState(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteHeader(testHeader("a", 5))
	bad := testHeader("b", 0)
	bad.Size = -1
	w.WriteHeader(bad)
	if n, err := w.Write([]byte("xyz")); n != 0 || err != ErrWriteTooLong {
		t.Errorf("Write = %d, %v; want 0, ErrWriteTooLong", n, err)
	}
}

func TestErrNegativeSizeMessage(t *testing.T) {
	if ErrNegativeSize.Error() != "ar: negative size in header" {
		t.Errorf("ErrNegativeSize = %q", ErrNegativeSize)
	}
}

// failWriter fails the call with the given (0 based) index.
type failWriter struct {
	calls, failAt int
	buf           bytes.Buffer
}

var errBoom = errors.New("boom")

func (f *failWriter) Write(p []byte) (int, error) {
	i := f.calls
	f.calls++
	if i == f.failAt {
		return 0, errBoom
	}
	return f.buf.Write(p)
}

func TestWriterPropagatesUnderlyingErrors(t *testing.T) {
	// call 0: header, call 1: data, call 2: padding byte
	t.Run("header", func(t *testing.T) {
		w := NewWriter(&failWriter{failAt: 0})
		if err := w.WriteHeader(testHeader("f", 3)); err != errBoom {
			t.Errorf("WriteHeader = %v, want errBoom", err)
		}
	})
	t.Run("global header", func(t *testing.T) {
		w := NewWriter(&failWriter{failAt: 0})
		if err := w.WriteGlobalHeader(); err != errBoom {
			t.Errorf("WriteGlobalHeader = %v, want errBoom", err)
		}
	})
	t.Run("data", func(t *testing.T) {
		fw := &failWriter{failAt: 1}
		w := NewWriter(fw)
		w.WriteHeader(testHeader("f", 3))
		if n, err := w.Write([]byte("abc")); n != 0 || err != errBoom {
			t.Errorf("Write = %d, %v; want 0, errBoom", n, err)
		}
		if fw.calls != 2 {
			t.Errorf("padding attempted after failed data write (%d calls)", fw.calls)
		}
	})
	t.Run("padding", func(t *testing.T) {
		w := NewWriter(&failWriter{failAt: 2})
		w.WriteHeader(testHeader("f", 3))
		if n, err := w.Write([]byte("abc")); n != 3 || err != errBoom {
			t.Errorf("Write = %d, %v; want 3, errBoom", n, err)
		}
	})
}

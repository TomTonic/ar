package ar

// Shared helpers for the reader/writer tests: crafting raw (possibly
// malformed) archives and driving a Reader robustly.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func pad(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}

// rawHeader builds a 60 byte member header with the size field given
// verbatim, so tests can craft values the Writer would never produce.
func rawHeader(name, size string) string {
	return pad(name, 16) +
		pad("1361157466", 12) +
		pad("501", 6) +
		pad("20", 6) +
		pad("100644", 8) +
		pad(size, 10) +
		"`\n"
}

// rawEntry builds a well-formed member: header with the true size, the body
// and the padding byte for odd sizes.
func rawEntry(name, body string) string {
	e := rawHeader(name, fmt.Sprint(len(body))) + body
	if len(body)%2 == 1 {
		e += "\n"
	}
	return e
}

func rawArchive(entries ...string) []byte {
	return []byte(GLOBAL_HEADER + strings.Join(entries, ""))
}

// readerModes covers the two code paths of Reader.skipUnread (io.Seeker vs.
// plain io.Reader) and a reader that returns data in the smallest possible
// pieces.
var readerModes = []struct {
	name string
	wrap func([]byte) io.Reader
}{
	{"seekable", func(b []byte) io.Reader { return bytes.NewReader(b) }},
	{"stream", func(b []byte) io.Reader { return struct{ io.Reader }{bytes.NewReader(b)} }},
	{"one-byte-stream", func(b []byte) io.Reader { return iotest.OneByteReader(bytes.NewReader(b)) }},
}

type member struct {
	hdr  *Header
	data []byte // nil if the body was not read
}

type drainResult struct {
	members  []member
	err      error       // error that ended the iteration (io.EOF == clean end)
	panicked interface{} // non-nil if the reader panicked
	runaway  bool        // Next kept succeeding more often than the input allows
}

// readBody reads the current member with a buffer of the given size.
func readBody(rd *Reader, bufSize int) ([]byte, error) {
	var out []byte
	buf := make([]byte, bufSize)
	for i := 0; i < 1<<20; i++ { // guard against a Read that never ends
		n, err := rd.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
	}
	return out, fmt.Errorf("Read did not terminate")
}

// drain iterates over the whole archive. It converts panics into a result
// and bounds the number of members by what the input could possibly hold
// (every member needs a 60 byte header), which catches reader loops caused
// by seeking backwards.
func drain(data []byte, r io.Reader, readBodies bool, bufSize int) (res drainResult) {
	defer func() { res.panicked = recover() }()

	maxMembers := len(data)/HEADER_BYTE_SIZE + 1
	rd := NewReader(r)
	for {
		hdr, err := rd.Next()
		if err != nil {
			res.err = err
			return
		}
		if len(res.members) >= maxMembers {
			res.runaway = true
			return
		}
		m := member{hdr: hdr}
		if readBodies {
			body, err := readBody(rd, bufSize)
			m.data = body
			if err != nil {
				res.members = append(res.members, m)
				res.err = err
				return
			}
		}
		res.members = append(res.members, m)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

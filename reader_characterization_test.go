package ar

// Characterization tests: they pin down the behaviour of the reader (and the
// Writer -> Reader round trip) for well-formed and truncated archives so that
// later changes cannot silently break normal use.

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// well-formed archives must keep working
// ---------------------------------------------------------------------------

func TestReadValidMembers(t *testing.T) {
	bodies := []struct{ name, body string }{
		{"empty.txt", ""},
		{"one.txt", "x"},
		{"two.txt", "ab"},
		{"three.txt", "abc"},
		{"hello.txt", "Hello world!\n"},
		{"zero2.txt", ""},
		{"long.txt", strings.Repeat("0123456789", 100)},
		{"last.txt", "z"},
	}
	var entries []string
	for _, b := range bodies {
		entries = append(entries, rawEntry(b.name, b.body))
	}
	data := rawArchive(entries...)

	for _, mode := range readerModes {
		for _, bufSize := range []int{1, 3, 4096} {
			for _, readBodies := range []bool{true, false} {
				name := fmt.Sprintf("%s/buf=%d/readBodies=%v", mode.name, bufSize, readBodies)
				t.Run(name, func(t *testing.T) {
					res := drain(data, mode.wrap(data), readBodies, bufSize)
					if res.panicked != nil {
						t.Fatalf("panic: %v", res.panicked)
					}
					if res.err != io.EOF {
						t.Fatalf("iteration ended with %v, want io.EOF", res.err)
					}
					if len(res.members) != len(bodies) {
						t.Fatalf("got %d members, want %d", len(res.members), len(bodies))
					}
					for i, want := range bodies {
						got := res.members[i]
						if got.hdr.Name != want.name {
							t.Errorf("member %d name = %q, want %q", i, got.hdr.Name, want.name)
						}
						if got.hdr.Size != int64(len(want.body)) {
							t.Errorf("member %d size = %d, want %d", i, got.hdr.Size, len(want.body))
						}
						if readBodies && string(got.data) != want.body {
							t.Errorf("member %d body = %q, want %q", i, got.data, want.body)
						}
					}
				})
			}
		}
	}
}

// Reading only part of a member and then calling Next must skip the rest
// (including the padding byte of odd sizes).
func TestNextSkipsPartiallyReadMember(t *testing.T) {
	data := rawArchive(
		rawEntry("a.txt", "abcdefg"), // odd size -> padding
		rawEntry("b.txt", "hijk"),
	)
	for _, mode := range readerModes {
		t.Run(mode.name, func(t *testing.T) {
			rd := NewReader(mode.wrap(data))
			if _, err := rd.Next(); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 3)
			if _, err := io.ReadFull(rd, buf); err != nil || string(buf) != "abc" {
				t.Fatalf("ReadFull = %q, %v", buf, err)
			}
			hdr, err := rd.Next()
			if err != nil {
				t.Fatal(err)
			}
			if hdr.Name != "b.txt" {
				t.Errorf("name = %q, want b.txt", hdr.Name)
			}
			body, err := readBody(rd, 64)
			if err != nil || string(body) != "hijk" {
				t.Errorf("body = %q, %v", body, err)
			}
		})
	}
}

func TestReadNeverCrossesMemberBoundary(t *testing.T) {
	data := rawArchive(rawEntry("a.txt", "abc"), rawEntry("b.txt", "defgh"))
	rd := NewReader(bytes.NewReader(data))
	if _, err := rd.Next(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	n, err := rd.Read(buf)
	if n != 3 || string(buf[:n]) != "abc" {
		t.Fatalf("first Read = %d %q (%v), want 3 \"abc\"", n, buf[:n], err)
	}
	if n, err := rd.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("Read after end of member = %d, %v, want 0, io.EOF", n, err)
	}
}

func TestReadZeroSizeMember(t *testing.T) {
	data := rawArchive(rawEntry("empty", ""), rawEntry("full", "data"))
	rd := NewReader(bytes.NewReader(data))

	hdr, err := rd.Next()
	if err != nil || hdr.Size != 0 {
		t.Fatalf("Next = %+v, %v", hdr, err)
	}
	if n, rerr := rd.Read(make([]byte, 8)); n != 0 || rerr != io.EOF {
		t.Errorf("Read of empty member = %d, %v, want 0, io.EOF", n, rerr)
	}
	if hdr, err = rd.Next(); err != nil || hdr.Name != "full" {
		t.Fatalf("Next = %+v, %v", hdr, err)
	}
}

func TestReadHeaderFields(t *testing.T) {
	data := rawArchive(
		rawHeader("name with spc", "5") + "hello\n",
	)
	rd := NewReader(bytes.NewReader(data))
	hdr, err := rd.Next()
	if err != nil {
		t.Fatal(err)
	}
	want := Header{
		Name:    "name with spc",
		ModTime: time.Unix(1361157466, 0),
		Uid:     501,
		Gid:     20,
		Mode:    0644,
		Size:    5,
	}
	if *hdr != want {
		t.Errorf("header = %+v, want %+v", *hdr, want)
	}
}

func TestEmptyArchive(t *testing.T) {
	rd := NewReader(bytes.NewReader([]byte(GLOBAL_HEADER)))
	if _, err := rd.Next(); err != io.EOF {
		t.Errorf("Next on empty archive = %v, want io.EOF", err)
	}
}

func TestTruncatedHeader(t *testing.T) {
	data := rawArchive(rawEntry("a.txt", "abcd"))
	data = append(data, rawHeader("b.txt", "4")[:30]...)

	for _, mode := range readerModes {
		t.Run(mode.name, func(t *testing.T) {
			res := drain(data, mode.wrap(data), true, 64)
			if res.panicked != nil {
				t.Fatalf("panic: %v", res.panicked)
			}
			if len(res.members) != 1 || string(res.members[0].data) != "abcd" {
				t.Errorf("members = %+v, want exactly a.txt/abcd", res.members)
			}
			if res.err != io.ErrUnexpectedEOF {
				t.Errorf("err = %v, want io.ErrUnexpectedEOF", res.err)
			}
		})
	}
}

// A header announcing more data than the archive holds (including the
// maximum a 10 digit field can express) must neither panic nor hang, and
// must only yield the bytes that are actually present.
func TestTruncatedBody(t *testing.T) {
	for _, size := range []string{"100", "9999999999"} {
		data := rawArchive(rawHeader("short", size) + "hello")
		for _, mode := range readerModes {
			t.Run(size+"/"+mode.name, func(t *testing.T) {
				res := drain(data, mode.wrap(data), true, 4096)
				if res.panicked != nil {
					t.Fatalf("panic: %v", res.panicked)
				}
				if res.runaway {
					t.Fatal("reader never terminated")
				}
				if len(res.members) != 1 || string(res.members[0].data) != "hello" {
					t.Errorf("members = %+v, want exactly short/hello", res.members)
				}
			})
		}
	}
}

// The fixtures shipped with the repository.
func TestFixturesStillParse(t *testing.T) {
	cases := []struct {
		file string
		want []string
	}{
		{"fixtures/hello.a", []string{"Hello world!\n"}},
		{"fixtures/multi_archive.a", []string{"Hello world!\n", "I love lamp.\n"}},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			data := mustReadFile(t, c.file)
			for _, mode := range readerModes {
				res := drain(data, mode.wrap(data), true, 4096)
				if res.panicked != nil || res.err != io.EOF {
					t.Fatalf("%s: panic=%v err=%v", mode.name, res.panicked, res.err)
				}
				if len(res.members) != len(c.want) {
					t.Fatalf("%s: %d members, want %d", mode.name, len(res.members), len(c.want))
				}
				for i, w := range c.want {
					if string(res.members[i].data) != w {
						t.Errorf("%s: member %d = %q, want %q", mode.name, i, res.members[i].data, w)
					}
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Writer -> Reader round trip
// ---------------------------------------------------------------------------

func TestWriterReaderRoundTrip(t *testing.T) {
	files := []struct {
		name string
		body string
		mode int64
	}{
		{"empty", "", 0644},
		{"odd", "abc", 0600},
		{"even", "abcd", 0755},
		{"bin", "\x00\x01\x02\xff\xfe", 0644},
		{"big", strings.Repeat("xyz", 1001), 0644},
	}

	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.WriteGlobalHeader(); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(1361157466, 0)
	for _, f := range files {
		hdr := &Header{Name: f.name, ModTime: mtime, Uid: 1000, Gid: 100, Mode: f.mode, Size: int64(len(f.body))}
		if err := w.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if f.body != "" {
			if _, err := w.Write([]byte(f.body)); err != nil {
				t.Fatal(err)
			}
		}
	}

	data := buf.Bytes()
	for _, mode := range readerModes {
		t.Run(mode.name, func(t *testing.T) {
			res := drain(data, mode.wrap(data), true, 7)
			if res.panicked != nil || res.err != io.EOF {
				t.Fatalf("panic=%v err=%v", res.panicked, res.err)
			}
			if len(res.members) != len(files) {
				t.Fatalf("%d members, want %d", len(res.members), len(files))
			}
			for i, f := range files {
				got := res.members[i]
				want := Header{Name: f.name, ModTime: mtime, Uid: 1000, Gid: 100, Mode: f.mode, Size: int64(len(f.body))}
				if *got.hdr != want {
					t.Errorf("%s: header = %+v, want %+v", f.name, *got.hdr, want)
				}
				if string(got.data) != f.body {
					t.Errorf("%s: body mismatch (%d bytes, want %d)", f.name, len(got.data), len(f.body))
				}
			}
		})
	}
}

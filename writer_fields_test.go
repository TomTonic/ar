package ar

// Tests for the validation of header fields in Writer.WriteHeader. The ar
// header has fixed width fields; values that do not fit used to be cut off
// silently by copy(), which produced a corrupt header (for example a size
// of 12345678901 was written as 1234567890).

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fieldCase struct {
	name string
	set  func(h *Header)
	ok   bool
}

var fieldCases = []fieldCase{
	// name: 16 bytes
	{"name 0 bytes", func(h *Header) { h.Name = "" }, true},
	{"name 16 bytes", func(h *Header) { h.Name = strings.Repeat("n", 16) }, true},
	{"name 17 bytes", func(h *Header) { h.Name = strings.Repeat("n", 17) }, false},
	{"name 8 two-byte runes = 16 bytes", func(h *Header) { h.Name = strings.Repeat("ä", 8) }, true},
	{"name 9 two-byte runes = 18 bytes", func(h *Header) { h.Name = strings.Repeat("ä", 9) }, false},

	// mtime: 12 bytes
	{"mtime 12 digits", func(h *Header) { h.ModTime = time.Unix(999999999999, 0) }, true},
	{"mtime 13 digits", func(h *Header) { h.ModTime = time.Unix(1000000000000, 0) }, false},
	{"mtime negative, 12 bytes", func(h *Header) { h.ModTime = time.Unix(-99999999999, 0) }, true},
	{"mtime negative, 13 bytes", func(h *Header) { h.ModTime = time.Unix(-999999999999, 0) }, false},
	{"mtime zero time.Time", func(h *Header) { h.ModTime = time.Time{} }, true},

	// uid / gid: 6 bytes
	{"uid 6 digits", func(h *Header) { h.Uid = 999999 }, true},
	{"uid 7 digits", func(h *Header) { h.Uid = 1000000 }, false},
	{"uid negative, 6 bytes", func(h *Header) { h.Uid = -99999 }, true},
	{"uid negative, 7 bytes", func(h *Header) { h.Uid = -999999 }, false},
	{"gid 6 digits", func(h *Header) { h.Gid = 999999 }, true},
	{"gid 7 digits", func(h *Header) { h.Gid = 1000000 }, false},
	{"gid negative, 7 bytes", func(h *Header) { h.Gid = -999999 }, false},

	// mode: "100" + octal digits in 8 bytes, i.e. at most 5 octal digits
	{"mode 0", func(h *Header) { h.Mode = 0 }, true},
	{"mode 07777", func(h *Header) { h.Mode = 07777 }, true},
	{"mode 077777 (5 digits)", func(h *Header) { h.Mode = 077777 }, true},
	{"mode 0100000 (6 digits)", func(h *Header) { h.Mode = 0100000 }, false},
	{"mode full st_mode 0100644", func(h *Header) { h.Mode = 0100644 }, false},
	{"mode negative", func(h *Header) { h.Mode = -1 }, false},

	// size: 10 digits; negative sizes have their own error
	{"size 0", func(h *Header) { h.Size = 0 }, true},
	{"size 10 digits", func(h *Header) { h.Size = 9999999999 }, true},
	{"size 11 digits", func(h *Header) { h.Size = 10000000000 }, false},
	{"size 1<<40", func(h *Header) { h.Size = 1 << 40 }, false},
}

func baseHeader() *Header {
	return &Header{Name: "f", ModTime: time.Unix(1361157466, 0), Uid: 501, Gid: 20, Mode: 0644}
}

func TestWriteHeaderFieldLimits(t *testing.T) {
	for _, tc := range fieldCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := NewWriter(&buf)
			hdr := baseHeader()
			tc.set(hdr)

			err := w.WriteHeader(hdr)
			if tc.ok {
				if err != nil {
					t.Fatalf("WriteHeader = %v, want nil", err)
				}
				if buf.Len() != HEADER_BYTE_SIZE {
					t.Errorf("wrote %d bytes, want %d", buf.Len(), HEADER_BYTE_SIZE)
				}
				return
			}
			if err != ErrFieldOverflow {
				t.Fatalf("WriteHeader = %v, want ErrFieldOverflow", err)
			}
			if buf.Len() != 0 {
				t.Errorf("%d bytes written for a rejected header", buf.Len())
			}
		})
	}
}

// Accepted headers are written without any bleed between fields: the
// Reader gets back exactly what was written.
func TestWriteHeaderAcceptedFieldsRoundTrip(t *testing.T) {
	hdr := &Header{
		Name:    strings.Repeat("n", 16),
		ModTime: time.Unix(999999999999, 0),
		Uid:     999999,
		Gid:     -99999,
		Mode:    07777,
		Size:    9999999999,
	}
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteGlobalHeader()
	if err := w.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != len(GLOBAL_HEADER)+HEADER_BYTE_SIZE {
		t.Fatalf("archive is %d bytes", buf.Len())
	}
	got, err := NewReader(&buf).Next()
	if err != nil {
		t.Fatal(err)
	}
	if *got != *hdr {
		t.Errorf("header = %+v, want %+v", *got, *hdr)
	}
}

// The fixed width of every field in the written bytes: a rejected header
// must not have been the only thing standing between us and a shifted one.
func TestWrittenHeaderHasFixedLayout(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteHeader(&Header{Name: "n", ModTime: time.Unix(1, 0), Uid: 2, Gid: 3, Mode: 04, Size: 0})
	want := pad("n", 16) + pad("1", 12) + pad("2", 6) + pad("3", 6) + pad("1004", 8) + pad("0", 10) + "`\n"
	if got := buf.String(); got != want {
		t.Errorf("header\n got %q\nwant %q", got, want)
	}
}

// A rejected header discards the state of the previous entry and the next
// valid header starts cleanly.
func TestRejectedFieldHeaderResetsStateAndRecovers(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteGlobalHeader()
	w.WriteHeader(testHeader("a", 5))

	bad := baseHeader()
	bad.Name = strings.Repeat("x", 17)
	if err := w.WriteHeader(bad); err != ErrFieldOverflow {
		t.Fatalf("WriteHeader = %v, want ErrFieldOverflow", err)
	}
	before := buf.Len()
	if n, err := w.Write([]byte("zz")); n != 0 || err != ErrWriteTooLong || buf.Len() != before {
		t.Errorf("Write after rejected header = %d, %v (output grew by %d)", n, err, buf.Len()-before)
	}

	buf.Reset()
	w.WriteGlobalHeader()
	good := baseHeader()
	good.Size = 3
	if err := w.WriteHeader(good); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if want := canonicalWithHeader(good, "abc"); !bytes.Equal(buf.Bytes(), want) {
		t.Errorf("got %q want %q", buf.Bytes(), want)
	}
}

func canonicalWithHeader(h *Header, body string) []byte {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteGlobalHeader()
	w.WriteHeader(h)
	w.Write([]byte(body))
	return buf.Bytes()
}

// A negative size keeps its dedicated error even if other fields are
// invalid as well.
func TestNegativeSizeErrorTakesPrecedence(t *testing.T) {
	h := baseHeader()
	h.Size = -1
	h.Name = strings.Repeat("x", 40)
	if err := NewWriter(&bytes.Buffer{}).WriteHeader(h); err != ErrNegativeSize {
		t.Errorf("WriteHeader = %v, want ErrNegativeSize", err)
	}
}

func TestErrFieldOverflowMessage(t *testing.T) {
	if got := ErrFieldOverflow.Error(); got != "ar: header field does not fit" {
		t.Errorf("ErrFieldOverflow = %q", got)
	}
}

// Sweep: every single field value from just below to just above its limit
// is either written completely or rejected completely, never truncated.
func TestNoTruncationSweep(t *testing.T) {
	for size := int64(9999999990); size <= 10000000010; size++ {
		var buf bytes.Buffer
		h := baseHeader()
		h.Size = size
		err := NewWriter(&buf).WriteHeader(h)
		want := fmt.Sprint(size)
		switch {
		case err == nil && !strings.Contains(buf.String(), pad(want, 10)+"`\n"):
			t.Fatalf("size %d written but header does not contain it: %q", size, buf.String())
		case err != nil && buf.Len() != 0:
			t.Fatalf("size %d rejected but %d bytes written", size, buf.Len())
		case err == nil && len(want) > 10:
			t.Fatalf("size %d accepted", size)
		case err != nil && len(want) <= 10:
			t.Fatalf("size %d rejected: %v", size, err)
		}
	}
}

package ar

// Tests for the text and decimal fields of the member header.
//
// Reader.string used to stop trimming at index 0, so a field consisting of
// spaces only (an empty name) came back as " " instead of "". That broke
// the Writer -> Reader round trip for Name == "".

import (
	"bytes"
	"testing"
	"time"
)

func TestStringField(t *testing.T) {
	rd := &Reader{}
	for _, tc := range []struct {
		name  string
		field string
		want  string
	}{
		{"blank 16", "                ", ""},
		{"blank 1", " ", ""},
		{"blank 2", "  ", ""},
		{"one char padded", "a               ", "a"},
		{"one char, field of 1", "a", "a"},
		{"full field", "0123456789abcdef", "0123456789abcdef"},
		{"inner spaces kept", "a b             ", "a b"},
		{"leading spaces kept", "  a             ", "  a"},
		{"only leading space", " a", " a"},
		{"trailing space only trimmed at the end", "a  b   ", "a  b"},
		{"empty field", "", ""},
		{"nul is not padding", "a\x00      ", "a\x00"},
		{"slash kept (GNU style names)", "hello.txt/      ", "hello.txt/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rd.string([]byte(tc.field)); got != tc.want {
				t.Errorf("string(%q) = %q, want %q", tc.field, got, tc.want)
			}
		})
	}
}

func TestNumericField(t *testing.T) {
	rd := &Reader{}
	for _, tc := range []struct {
		name  string
		field string
		want  int64
	}{
		{"blank", "            ", 0},
		{"blank 1", " ", 0},
		{"empty field", "", 0},
		{"zero", "0           ", 0},
		{"one digit", "7           ", 7},
		{"padded", "1361157466  ", 1361157466},
		{"full width", "123456789012", 123456789012},
		{"negative", "-5          ", -5},
		{"leading space is not a number", " 5          ", 0},
		{"garbage", "abc         ", 0},
		{"digits then garbage", "12x         ", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rd.numeric([]byte(tc.field)); got != tc.want {
				t.Errorf("numeric(%q) = %d, want %d", tc.field, got, tc.want)
			}
		})
	}
}

// Header with blank fields, end to end for every reader flavour. Blank
// text yields "", blank numbers yield 0, neighbours are unaffected.
func TestBlankHeaderFields(t *testing.T) {
	blank := pad("", 16) + pad("", 12) + pad("", 6) + pad("", 6) + pad("100644", 8) + pad("2", 10) + "`\n"
	data := rawArchive(rawEntry("before", "ab"), blank+"hi", rawEntry("after", "cd"))

	for _, mode := range readerModes {
		t.Run(mode.name, func(t *testing.T) {
			res := drain(data, mode.wrap(data), true, 4096)
			if res.panicked != nil || res.err.Error() != "EOF" || len(res.members) != 3 {
				t.Fatalf("panic=%v err=%v members=%d", res.panicked, res.err, len(res.members))
			}
			want := Header{Name: "", ModTime: time.Unix(0, 0), Uid: 0, Gid: 0, Mode: 0644, Size: 2}
			if got := res.members[1]; *got.hdr != want || string(got.data) != "hi" {
				t.Errorf("blank member = %+v / %q, want %+v / \"hi\"", *got.hdr, got.data, want)
			}
			if res.members[0].hdr.Name != "before" || res.members[2].hdr.Name != "after" {
				t.Errorf("neighbours: %q, %q", res.members[0].hdr.Name, res.members[2].hdr.Name)
			}
		})
	}
}

// The scenario that made the bug visible: an empty name written by the
// Writer must come back empty.
func TestEmptyNameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.WriteGlobalHeader()
	hdr := &Header{Name: "", ModTime: time.Unix(5, 0), Uid: 0, Gid: 0, Mode: 0644, Size: 0}
	if err := w.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	got, err := NewReader(&buf).Next()
	if err != nil {
		t.Fatal(err)
	}
	if *got != *hdr {
		t.Errorf("header = %+v, want %+v", *got, *hdr)
	}
}

// Names with spaces: only trailing spaces are padding and cannot be told
// apart from it (inherent to the format), everything else round trips.
func TestNameWithSpacesRoundTrip(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"my file.txt", "my file.txt"},
		{" lead", " lead"},
		{"trail ", "trail"},
		{"   ", ""},
	} {
		var buf bytes.Buffer
		w := NewWriter(&buf)
		w.WriteGlobalHeader()
		w.WriteHeader(&Header{Name: tc.name, ModTime: time.Unix(5, 0), Mode: 0644})
		got, err := NewReader(&buf).Next()
		if err != nil {
			t.Errorf("name %q: %v", tc.name, err)
			continue
		}
		if got.Name != tc.want {
			t.Errorf("name %q: got %q, want %q", tc.name, got.Name, tc.want)
		}
	}
}

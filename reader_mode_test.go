package ar

// Tests for parsing of the 8 byte mode field.
//
// Background: Reader.octal used to assume that the field always starts with
// the three characters "100" (regular file) and sliced b[3:...]. Archives
// whose mode field is shorter ("644", "0", "40755") produced a wrong Mode
// or panicked with "slice bounds out of range [3:2]" (found by fuzzing;
// see also upstream pull requests 2, 8 and 9).
//
// Header.Mode keeps its meaning: the permission bits (including setuid,
// setgid and sticky), without the file type bits.

import (
	"bytes"
	"fmt"
	"strconv"
	"testing"
	"time"
)

// rawHeaderMode is rawHeader with an explicit mode field.
func rawHeaderMode(name, size, mode string) string {
	return pad(name, 16) +
		pad("1361157466", 12) +
		pad("501", 6) +
		pad("20", 6) +
		pad(mode, 8) +
		pad(size, 10) +
		"`\n"
}

var modeCases = []struct {
	name  string
	field string // as it appears in the header (without trailing padding)
	want  int64
}{
	// the usual form written by GNU ar, dpkg-deb, this package's Writer, ...
	{"regular 644", "100644", 0644},
	{"regular 755", "100755", 0755},
	{"regular 600", "100600", 0600},
	{"regular 664", "100664", 0664},
	{"regular 666", "100666", 0666},
	{"regular 777", "100777", 0777},
	{"regular 000", "100000", 0},
	{"setuid", "104755", 04755},
	{"setgid", "102755", 02755},
	{"sticky", "101777", 01777},
	{"setuid+setgid+sticky", "107777", 07777},
	{"four digit permission part", "1004755", 04755},
	{"writer form of mode 0", "1000", 0},
	{"writer form of mode 7", "1007", 07},
	{"writer form of mode 010", "10010", 010},

	// shorter forms found in the wild (upstream PRs 2, 8, 9)
	{"permission bits only", "644", 0644},
	{"permission bits only, 755", "755", 0755},
	{"four digits", "4755", 04755},
	{"ELF .a style zero", "0", 0},
	{"double zero", "00", 0},
	{"directory", "40755", 0755},
	{"symlink", "120777", 0777},
	{"leading zeros", "000644", 0644},
	{"bare 100 is the short form", "100", 0100},

	// longer than usual: type bits and more are dropped
	{"seven digit type prefix", "1000644", 0644},
	{"all sevens", "17777777", 07777},

	// garbage is tolerated and yields 0, as it always did
	{"blank", "", 0},
	{"letters", "abcdefgh", 0},
	{"non octal digit", "100689", 0},
	{"negative", "-644", 0},
	{"embedded nul", "644\x00\x00", 0},
	{"embedded space", "10 644", 0},
}

func TestOctalMode(t *testing.T) {
	rd := &Reader{}
	for _, tc := range modeCases {
		t.Run(tc.name, func(t *testing.T) {
			field := []byte(pad(tc.field, 8))
			if got := rd.octal(field); got != tc.want {
				t.Errorf("octal(%q) = %#o, want %#o", field, got, tc.want)
			}
		})
	}
}

// Every permission value, written the way the Writer (and GNU ar) writes it,
// must decode to itself. This is exactly the set of inputs the old code
// handled correctly, so the fix cannot regress them.
func TestOctalCompatibleWithLegacyForAllPermissionBits(t *testing.T) {
	rd := &Reader{}
	for m := int64(0); m <= 07777; m++ {
		field := []byte(pad("100"+strconv.FormatInt(m, 8), 8))
		if got := rd.octal(field); got != m {
			t.Fatalf("octal(%q) = %#o, want %#o", field, got, m)
		}
	}
}

// Must never panic, whatever the 8 bytes are (single byte values, all
// positions, all lengths of trailing padding).
func TestOctalNeverPanics(t *testing.T) {
	rd := &Reader{}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("octal panicked: %v", r)
		}
	}()
	for c := 0; c < 256; c++ {
		for pos := 0; pos < 8; pos++ {
			for padLen := 0; padLen <= 8-pos; padLen++ {
				field := bytes.Repeat([]byte{' '}, 8)
				field[pos] = byte(c)
				for j := 0; j < padLen; j++ {
					field[7-j] = ' '
				}
				rd.octal(field)
			}
		}
	}
	rd.octal(make([]byte, 1)) // degenerate lengths
	rd.octal(make([]byte, 2))
	rd.octal(make([]byte, 3))
}

// End to end through Next, for every reader flavour: the mode field of one
// member must not influence the neighbouring members.
func TestReadModeEndToEnd(t *testing.T) {
	for _, tc := range modeCases {
		t.Run(tc.name, func(t *testing.T) {
			data := rawArchive(
				rawEntry("before", "ab"),
				rawHeaderMode("mine", "3", tc.field)+"xyz\n",
				rawEntry("after", "cd"),
			)
			for _, mode := range readerModes {
				res := drain(data, mode.wrap(data), true, 4096)
				if res.panicked != nil || res.err.Error() != "EOF" {
					t.Fatalf("%s: panic=%v err=%v", mode.name, res.panicked, res.err)
				}
				if len(res.members) != 3 {
					t.Fatalf("%s: %d members, want 3", mode.name, len(res.members))
				}
				got := res.members[1]
				if got.hdr.Mode != tc.want {
					t.Errorf("%s: Mode = %#o, want %#o", mode.name, got.hdr.Mode, tc.want)
				}
				if got.hdr.Name != "mine" || string(got.data) != "xyz" ||
					res.members[0].hdr.Mode != 0644 || res.members[2].hdr.Mode != 0644 ||
					string(res.members[2].data) != "cd" {
					t.Errorf("%s: neighbouring members affected: %+v", mode.name, res.members)
				}
			}
		})
	}
}

// Writer -> Reader keeps working for common permissions.
func TestModeRoundTrip(t *testing.T) {
	for _, m := range []int64{0, 0400, 0600, 0644, 0664, 0755, 0777, 01777, 02755, 04755, 06755, 07777} {
		t.Run(fmt.Sprintf("%#o", m), func(t *testing.T) {
			var buf bytes.Buffer
			w := NewWriter(&buf)
			if err := w.WriteGlobalHeader(); err != nil {
				t.Fatal(err)
			}
			hdr := &Header{Name: "f", ModTime: time.Unix(1, 0), Mode: m, Size: 2}
			if err := w.WriteHeader(hdr); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte("hi")); err != nil {
				t.Fatal(err)
			}

			got, err := NewReader(&buf).Next()
			if err != nil {
				t.Fatal(err)
			}
			if got.Mode != m {
				t.Errorf("Mode = %#o, want %#o", got.Mode, m)
			}
		})
	}
}

/*
Copyright (c) 2013 Blake Smith <blakesmith0@gmail.com>

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
*/

package ar

import (
	"errors"
	"io"
	"strconv"
	"time"
)

// ErrHeader is returned by Reader.Next if the member header is malformed,
// e.g. because it announces a negative member size (GO-2026-6905).
var ErrHeader = errors.New("ar: invalid header")

// A Reader provides sequential read access to the members of an ar archive.
//
// Call Next to advance to the next member (this also skips the unread rest
// of the current one), then Read to read the member's data. Next returns
// io.EOF at the end of the archive.
//
// Example:
//
//	reader := ar.NewReader(f)
//	for {
//		hdr, err := reader.Next()
//		if err == io.EOF {
//			break
//		}
//		if err != nil {
//			return err
//		}
//		fmt.Println(hdr.Name)
//		if _, err := io.Copy(io.Discard, reader); err != nil {
//			return err
//		}
//	}
type Reader struct {
	r   io.Reader
	nb  int64
	pad int64
}

// NewReader returns a Reader that reads the archive from r.
//
// It discards the first 8 bytes, the global ar header, without checking
// them. A truncated input shows up as an error from the first call to Next.
// If r implements io.Seeker, Next skips unread data by seeking instead of
// reading it.
func NewReader(r io.Reader) *Reader {
	_, _ = io.CopyN(io.Discard, r, 8) // global header; errors surface in Next

	return &Reader{r: r}
}

// string returns the field without its trailing padding spaces; a field that
// consists only of spaces yields the empty string.
func (rd *Reader) string(b []byte) string {
	i := len(b) - 1
	for i >= 0 && b[i] == 32 {
		i--
	}

	return string(b[0 : i+1])
}

func (rd *Reader) numeric(b []byte) int64 {
	i := len(b) - 1
	for i > 0 && b[i] == 32 {
		i--
	}

	n, _ := strconv.ParseInt(string(b[0:i+1]), 10, 64)

	return n
}

// modeMask keeps the permission bits including setuid, setgid and sticky.
const modeMask = 07777

// octal parses the mode field.
//
// The common form is "100" (regular file) followed by the permission bits,
// e.g. "100644"; that is also what Writer produces ("1000" for mode 0, which
// is why the prefix is stripped before parsing instead of parsing the whole
// field). Other archives store the full st_mode of other file types
// ("40755" directory), only the permission bits ("644") or just "0". The
// result is always the permission bits only, which is what Header.Mode has
// always contained for the usual form. Unparsable or negative values yield 0.
func (rd *Reader) octal(b []byte) int64 {
	i := len(b) - 1
	for i > 0 && b[i] == 32 {
		i--
	}

	field := b[0 : i+1]
	if len(field) > 3 && string(field[:3]) == "100" {
		field = field[3:]
	}

	n, err := strconv.ParseInt(string(field), 8, 64)
	if err != nil || n < 0 {
		return 0
	}

	return n & modeMask
}

func (rd *Reader) skipUnread() error {
	skip := rd.nb + rd.pad
	rd.nb, rd.pad = 0, 0
	if seeker, ok := rd.r.(io.Seeker); ok {
		_, err := seeker.Seek(skip, io.SeekCurrent)
		return err
	}

	_, err := io.CopyN(io.Discard, rd.r, skip)
	return err
}

func (rd *Reader) readHeader() (*Header, error) {
	headerBuf := make([]byte, HEADER_BYTE_SIZE)
	if _, err := io.ReadFull(rd.r, headerBuf); err != nil {
		return nil, err
	}

	header := new(Header)
	s := slicer(headerBuf)

	header.Name = rd.string(s.next(16))
	header.ModTime = time.Unix(rd.numeric(s.next(12)), 0)
	header.Uid = int(rd.numeric(s.next(6)))
	header.Gid = int(rd.numeric(s.next(6)))
	header.Mode = rd.octal(s.next(8))
	header.Size = rd.numeric(s.next(10))
	if header.Size < 0 {
		// A negative size would later make Read slice with a negative
		// bound (panic) and skipUnread seek backwards.
		return nil, ErrHeader
	}

	rd.nb = header.Size
	if header.Size%2 == 1 {
		rd.pad = 1
	} else {
		rd.pad = 0
	}

	return header, nil
}

// Next advances to the next member of the archive and returns its header.
//
// Unread data of the current member is skipped. It returns io.EOF at the end
// of the archive, ErrHeader if the header is malformed (for example a
// negative size) and any other error of the underlying reader, including
// io.ErrUnexpectedEOF for a truncated header. After an error the Reader
// should not be used further.
func (rd *Reader) Next() (*Header, error) {
	err := rd.skipUnread()
	if err != nil {
		return nil, err
	}

	return rd.readHeader()
}

// Read reads data from the current member, up to its size, and returns
// io.EOF once the member is exhausted. Use Next to move to the next member.
func (rd *Reader) Read(b []byte) (n int, err error) {
	if rd.nb <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > rd.nb {
		b = b[0:rd.nb]
	}
	n, err = rd.r.Read(b)
	rd.nb -= int64(n)

	return
}

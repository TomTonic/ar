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
	"io/ioutil"
	"os"
	"strconv"
	"time"
)

// ErrHeader is returned by Reader.Next if the member header is malformed,
// e.g. because it announces a negative member size (GO-2026-6905).
var ErrHeader = errors.New("ar: invalid header")

// Provides read access to an ar archive.
// Call next to skip files
// 
// Example:
//	reader := NewReader(f)
//	var buf bytes.Buffer
//	for {
//		_, err := reader.Next()
//		if err == io.EOF {
//			break
//		}
//		if err != nil {
//			t.Errorf(err.Error())
//		}
//		io.Copy(&buf, reader)
//	}

type Reader struct {
	r io.Reader
	nb int64
	pad int64
}

// Copies read data to r. Strips the global ar header.
func NewReader(r io.Reader) *Reader {
	io.CopyN(ioutil.Discard, r, 8) // Discard global header

	return &Reader{r: r}
}

// string returns the field without its trailing padding spaces; a field that
// consists only of spaces yields the empty string.
func (rd *Reader) string(b []byte) string {
	i := len(b)-1
	for i >= 0 && b[i] == 32 {
		i--
	}

	return string(b[0:i+1])
}

func (rd *Reader) numeric(b []byte) int64 {
	i := len(b)-1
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
	i := len(b)-1
	for i > 0 && b[i] == 32 {
		i--
	}

	field := b[0:i+1]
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
		_, err := seeker.Seek(skip, os.SEEK_CUR)
		return err
	}

	_, err := io.CopyN(ioutil.Discard, rd.r, skip)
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

	rd.nb = int64(header.Size)
	if header.Size%2 == 1 {
		rd.pad = 1
	} else {
		rd.pad = 0
	}

	return header, nil
}

// Call Next() to skip to the next file in the archive file.
// Returns a Header which contains the metadata about the 
// file in the archive.
func (rd *Reader) Next() (*Header, error) {
	err := rd.skipUnread()
	if err != nil {
		return nil, err
	}
	
	return rd.readHeader()
}

// Read data from the current entry in the archive.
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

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
)

var (
	ErrWriteTooLong    = errors.New("ar: write too long")

	// ErrNegativeSize is returned by WriteHeader for a header with a
	// negative Size.
	ErrNegativeSize = errors.New("ar: negative size in header")

	// ErrFieldOverflow is returned by WriteHeader if a header field does
	// not fit into its fixed width field of the ar format (name 16 bytes,
	// mtime 12, uid and gid 6, mode 8 including the "100" prefix, size 10
	// digits) or the mode is negative. Such values used to be truncated
	// silently, which produced a corrupt header.
	ErrFieldOverflow = errors.New("ar: header field does not fit")
)

// Writer provides sequential writing of an ar archive.
// An ar archive is sequence of header file pairs
// Call WriteHeader to begin writing a new file, then call Write to supply the file's data
//
// Example:
// archive := ar.NewWriter(writer)
// archive.WriteGlobalHeader()
// header := new(ar.Header)
// header.Size = 15 // bytes
// if err := archive.WriteHeader(header); err != nil {
// 	return err
// }
// io.Copy(archive, data)
type Writer struct {
	w io.Writer
	nb int64 // number of unwritten bytes for the current file entry
	pad int64 // 1 if the current entry has an odd size and still needs its padding byte
}

// Create a new ar writer that writes to w
func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

func (aw *Writer) numeric(b []byte, x int64) {
	s := strconv.FormatInt(x, 10)
	for len(s) < len(b) {
		s = s + " "
	}
	copy(b, []byte(s))
}

func (aw *Writer) octal(b []byte, x int64) {
	s := "100" + strconv.FormatInt(x, 8)
	for len(s) < len(b) {
		s = s + " "
	}
	copy(b, []byte(s))
}

func (aw *Writer) string(b []byte, str string) {
	s := str
	for len(s) < len(b) {
		s = s + " "
	}
	copy(b, []byte(s))
}

// Writes to the current entry in the ar archive
// Returns ErrWriteTooLong if more than header.Size
// bytes are written after a call to WriteHeader
//
// The returned count only covers bytes of b. The padding byte that aligns
// entries of odd size to an even offset is written once, together with the
// last byte of the entry, so the data may be written in any number of
// chunks and io.Copy works.
func (aw *Writer) Write(b []byte) (n int, err error) {
	if int64(len(b)) > aw.nb {
		b = b[0:aw.nb]
		err = ErrWriteTooLong
	}
	n, werr := aw.w.Write(b)
	aw.nb -= int64(n)
	if werr != nil {
		return n, werr
	}

	if aw.nb == 0 && aw.pad != 0 { // entry complete, align to an even byte
		aw.pad = 0
		if _, perr := aw.w.Write([]byte{'\n'}); perr != nil {
			return n, perr
		}
	}

	return n, err
}

func (aw *Writer) WriteGlobalHeader() error {
	_, err := aw.w.Write([]byte(GLOBAL_HEADER))
	return err
}

// fitsDecimal reports whether x written in decimal fits in width bytes.
func fitsDecimal(x int64, width int) bool {
	return len(strconv.FormatInt(x, 10)) <= width
}

func validateHeader(hdr *Header) error {
	// the mode is written as "100" + octal digits into 8 bytes
	modeOK := hdr.Mode >= 0 && len(strconv.FormatInt(hdr.Mode, 8)) <= 5

	if len(hdr.Name) > 16 ||
		!fitsDecimal(hdr.ModTime.Unix(), 12) ||
		!fitsDecimal(int64(hdr.Uid), 6) ||
		!fitsDecimal(int64(hdr.Gid), 6) ||
		!modeOK ||
		!fitsDecimal(hdr.Size, 10) {
		return ErrFieldOverflow
	}
	return nil
}

// Writes the header to the underlying writer and prepares
// to receive the file payload
//
// Returns ErrNegativeSize if hdr.Size is negative and ErrFieldOverflow if
// another field does not fit its fixed width; nothing is written then.
func (aw *Writer) WriteHeader(hdr *Header) error {
	aw.nb, aw.pad = 0, 0
	if hdr.Size < 0 {
		return ErrNegativeSize
	}
	if err := validateHeader(hdr); err != nil {
		return err
	}
	aw.nb = int64(hdr.Size)
	aw.pad = int64(hdr.Size % 2)
	header := make([]byte, HEADER_BYTE_SIZE)
	s := slicer(header)

	aw.string(s.next(16), hdr.Name)
	aw.numeric(s.next(12), hdr.ModTime.Unix())
	aw.numeric(s.next(6), int64(hdr.Uid))
	aw.numeric(s.next(6), int64(hdr.Gid))
	aw.octal(s.next(8), hdr.Mode)
	aw.numeric(s.next(10), hdr.Size)
	aw.string(s.next(2), "`\n")

	_, err := aw.w.Write(header)

	return err
}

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

// Package ar reads and writes ar (Unix archive) files in the common format,
// as used for example by Debian packages (.deb) and static libraries (.a).
//
// The API follows the style of archive/tar: a Reader iterates over the
// members of an archive with Next and reads each member's data with Read; a
// Writer writes a header with WriteHeader and the member's data with Write.
//
// This is a maintained fork of github.com/blakesmith/ar that keeps the
// upstream module path, so it can be used as a drop-in replacement.
package ar

import (
	"time"
)

// Constants of the ar format. The upper case names are part of the public
// API of the upstream module and are kept for compatibility.
const (
	// HEADER_BYTE_SIZE is the size in bytes of a member header.
	HEADER_BYTE_SIZE = 60 //nolint:revive // exported name kept for API compatibility
	// GLOBAL_HEADER is the magic string at the start of every ar archive.
	GLOBAL_HEADER = "!<arch>\n" //nolint:revive // exported name kept for API compatibility
)

// Header describes a single member of an ar archive.
//
// Mode holds the permission bits (including setuid, setgid and sticky) but
// not the file type bits, e.g. 0644 for a regular file with "100644" in the
// archive.
type Header struct {
	Name    string    // member name, at most 16 bytes
	ModTime time.Time // modification time, second resolution
	Uid     int       //nolint:revive // exported name kept for API compatibility
	Gid     int
	Mode    int64
	Size    int64 // size of the member's data in bytes, without padding
}

type slicer []byte

func (sp *slicer) next(n int) (b []byte) {
	s := *sp
	b, *sp = s[0:n], s[n:]
	return
}

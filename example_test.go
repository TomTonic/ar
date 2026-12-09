package ar_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/blakesmith/ar"
)

// ExampleWriter shows how to create an archive: write the global header
// once, then a header and the data for every member.
//
// A member of odd size is padded to an even offset automatically, so the
// data may be written in any number of chunks or with io.Copy.
func ExampleWriter() {
	var buf bytes.Buffer
	archive := ar.NewWriter(&buf)
	if err := archive.WriteGlobalHeader(); err != nil {
		fmt.Println("error:", err)
		return
	}

	data := []byte("Hello world!\n")
	hdr := &ar.Header{
		Name:    "hello.txt",
		ModTime: time.Unix(1361157466, 0),
		Mode:    0644,
		Size:    int64(len(data)),
	}
	if err := archive.WriteHeader(hdr); err != nil {
		fmt.Println("error:", err)
		return
	}
	if _, err := io.Copy(archive, bytes.NewReader(data)); err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Printf("%d bytes, starts with %q\n", buf.Len(), buf.String()[:8])
	// Output:
	// 82 bytes, starts with "!<arch>\n"
}

// ExampleReader shows how to list an archive and read its members.
//
// Next returns io.EOF after the last member; unread data of a member is
// skipped automatically.
func ExampleReader() {
	var buf bytes.Buffer
	archive := ar.NewWriter(&buf)
	_ = archive.WriteGlobalHeader()
	for _, f := range []struct{ name, body string }{
		{"hello.txt", "Hello world!\n"},
		{"lamp.txt", "I love lamp.\n"},
	} {
		_ = archive.WriteHeader(&ar.Header{Name: f.name, Mode: 0644, Size: int64(len(f.body))})
		_, _ = archive.Write([]byte(f.body))
	}

	reader := ar.NewReader(&buf)
	for {
		hdr, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Println("error:", err)
			return
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			fmt.Println("error:", err)
			return
		}
		fmt.Printf("%s (%d bytes, mode %o): %q\n", hdr.Name, hdr.Size, hdr.Mode, data)
	}
	// Output:
	// hello.txt (13 bytes, mode 644): "Hello world!\n"
	// lamp.txt (13 bytes, mode 644): "I love lamp.\n"
}

// ExampleErrHeader shows how a malformed archive is reported: a header that
// announces a negative size (GO-2026-6905) makes Next fail with ErrHeader
// instead of crashing a later Read.
func ExampleErrHeader() {
	malformed := "!<arch>\n" +
		"evil            1361157466  501   20    100644  -1        `\n" +
		"data"

	reader := ar.NewReader(bytes.NewReader([]byte(malformed)))
	_, err := reader.Next()
	fmt.Println(errors.Is(err, ar.ErrHeader), err)
	// Output:
	// true ar: invalid header
}

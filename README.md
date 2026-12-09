# ar

[![Linter](https://github.com/TomTonic/ar/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/TomTonic/ar/actions/workflows/ci.yml)
[![Tests](https://github.com/TomTonic/ar/actions/workflows/coverage.yml/badge.svg?branch=master)](https://github.com/TomTonic/ar/actions/workflows/coverage.yml)

A simple Go library for reading and writing
[ar](http://en.wikipedia.org/wiki/Ar_(Unix)) archives in the common format
(Debian `.deb` packages, static libraries). It is influenced heavily in style
and interface by the Go [archive/tar](http://golang.org/pkg/archive/tar/)
package.

This is a **maintained fork** of
[blakesmith/ar](https://github.com/blakesmith/ar). The upstream project has
not seen a commit since 2019 and has an unfixed vulnerability,
[GO-2026-6905](https://pkg.go.dev/vuln/GO-2026-6905) (panic on a negative
member size). The fork keeps the upstream module path and API, so it works as
a drop-in replacement.

## Using the fork

The module path is still `github.com/blakesmith/ar`. Programs that depend on
it, directly or through another module (for example
[syft](https://github.com/anchore/syft)), switch to the fork with a `replace`
directive in their `go.mod`; no import has to change:

```
replace github.com/blakesmith/ar => github.com/TomTonic/ar <version>
```

Use a released version from the repository's tags, then run `go mod tidy`.
`govulncheck` no longer reports GO-2026-6905 for a build that uses the fork.

## Usage

Reading:

```go
reader := ar.NewReader(f)
for {
	hdr, err := reader.Next()
	if err == io.EOF {
		break
	}
	if err != nil {
		return err
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	fmt.Println(hdr.Name, len(data))
}
```

Writing:

```go
archive := ar.NewWriter(w)
if err := archive.WriteGlobalHeader(); err != nil {
	return err
}
hdr := &ar.Header{Name: "hello.txt", ModTime: time.Now(), Mode: 0644, Size: int64(len(data))}
if err := archive.WriteHeader(hdr); err != nil {
	return err
}
_, err := io.Copy(archive, bytes.NewReader(data))
```

Runnable versions are in [example_test.go](example_test.go).

## What is different from upstream

Fixed:

- **GO-2026-6905:** `Reader.Next` rejects a negative member size with the new
  `ErrHeader`; `Reader.Read` no longer panics (upstream issue
  [16](https://github.com/blakesmith/ar/issues/16)).
- The mode field is parsed robustly: no panic on short fields, and forms such
  as `644`, `0` or `40755` are understood (upstream pull requests
  [2](https://github.com/blakesmith/ar/pull/2),
  [8](https://github.com/blakesmith/ar/pull/8),
  [9](https://github.com/blakesmith/ar/pull/9)).
- A header field consisting only of spaces is read as an empty string.
- `Writer` writes the padding byte of odd-sized members exactly once, so
  `io.Copy` and chunked writes work and no longer produce corrupt archives
  (upstream issue [4](https://github.com/blakesmith/ar/issues/4)).
- `Writer.WriteHeader` returns `ErrNegativeSize` / `ErrFieldOverflow` instead
  of silently truncating values that do not fit a header field.

Behavior changes to be aware of:

- `Writer.Write` returns `len(b)` for odd-sized members (it used to return
  `len(b)+1`).
- `Writer.WriteHeader` can now return an error for over-long names and
  oversized numbers that used to be cut off silently.
- New exported errors: `ErrHeader`, `ErrNegativeSize`, `ErrFieldOverflow`.

Limitations (unchanged): member names are limited to 16 bytes, the GNU/BSD
long-name extensions and symbol tables are not interpreted, and names are
returned exactly as stored (GNU `ar` appends a `/`).

## Development

```bash
go test ./... -race    # tests, incl. the seeds of the fuzz test
golangci-lint run      # linter, configuration in .golangci.yml
go test -run xxx -fuzz=FuzzReader -fuzztime=60s .   # fuzzing
```

The code must keep working with Go 1.18 and must not use anything beyond the
standard library. See [AGENTS.md](AGENTS.md) for the project rules, including
the compatibility rules of a drop-in replacement.

## Author

Written by Blake Smith <blakesmith0@gmail.com>. Maintained by
[TomTonic](https://github.com/TomTonic).

Licensed under the MIT license.

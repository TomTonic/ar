# AI Agent Guidelines

## Project Overview

`ar` is a small Go library for reading and writing
[ar](https://en.wikipedia.org/wiki/Ar_(Unix)) archives (as used by Debian
`.deb` packages and static libraries), styled after `archive/tar`.
Originally forked from `blakesmith/ar`, which is no longer maintained
(see upstream issue 17); this fork fixes its bugs and security issues
(GO-2026-6905 among them) and is actively maintained as a drop-in
replacement. All source code is in Go. The package has no dependencies
outside the standard library.

## Compatibility Rules (drop-in replacement)

Consumers such as `syft` import `github.com/blakesmith/ar` and are redirected
to this fork with a `replace` directive. Breaking them defeats the purpose of
the fork.

- **The module path stays `github.com/blakesmith/ar`.** Do not rename it.
- **Do not rename or remove exported identifiers**, even if they violate Go
  naming conventions (`HEADER_BYTE_SIZE`, `GLOBAL_HEADER`, `Header.Uid`).
  They carry a `//nolint:revive` with the reason.
- `Header.Mode` holds the permission bits only (e.g. `0644`), never the file
  type bits. The Writer and the Reader must keep round-tripping.
- New behavior is added as new identifiers or as stricter validation of
  malformed input. Any change of behavior for *valid* archives must be called
  out in the commit message and the PR description.
- **Go 1.26 is the minimum** (`go` directive in `go.mod`, tested in CI). Use
  modern Go (`min`/`max`, `for range <int>`, `any`, `bytes.CutPrefix`,
  `errors.Is`, ...), but nothing newer than the declared minimum. `go fix
  ./...` shows outdated idioms. Do not add dependencies.
- The Reader and the Writer must **never panic** on any input. Malformed
  archives are reported as errors (`ErrHeader`, `ErrNegativeSize`,
  `ErrFieldOverflow`, `io.ErrUnexpectedEOF`).

## Build & Test Commands

```bash
go build ./...          # Build
go test ./...           # Run tests
go test ./... -race     # Run tests with race detector
go test ./... -cover    # Run tests with coverage
golangci-lint run       # Run linter (uses .golangci.yml)
go test -run xxx -fuzz=FuzzReader -fuzztime=60s .   # Fuzz the reader
```

`go test` also runs the seeds of `FuzzReader` and every file in
`testdata/fuzz/FuzzReader/`; add a regression input there for every
malformed archive that ever caused a bug (the file name should name the
issue).

## Code Style

- Follow standard Go conventions (`gofmt`, `go vet`).
- Use `golangci-lint` with the project's `.golangci.yml` configuration.
- Keep functions focused and under 60 lines where practical.
- Prefer returning errors over panicking.
- Use Go's standard error wrapping: `fmt.Errorf("context: %w", err)`.
- Do not use `panic()` in library code.

### Function and Method Documentation

Every exported function, method, type and variable must have a godoc comment
that starts with its name. Write it like a good JavaDoc entry but with more
emphasis on **context and usage guidance** than a pure specification:

1. **First sentence**: A concise summary of what it does, starting with the
   name (Go convention).
2. **Parameters**: Document each parameter — its type, valid ranges, and what
   it controls.
3. **Return values**: What is returned on success and on error, including
   which sentinel errors callers can test with `errors.Is`.
4. **Usage context**: When and why a caller would use it. Mention typical call
   sites, related functions, or common patterns.
5. **Example** (optional but encouraged): A short inline example or a testable
   `Example*` function (see `example_test.go`).

Unexported helpers do not require full documentation, but a one-line comment
explaining *why* the helper exists is expected.

## Testing Requirements

- All new functionality must include tests; fix bugs test-first: write the
  test, watch it fail, then fix.
- Use table-driven tests where appropriate.
- Maintain at least 95% test coverage (CI enforces it; the suite is at 100%).
- Run `go test ./... -race` before submitting changes.
- Every function that parses external input needs fuzz coverage.
- Tests run against all reader flavours in `readerModes`
  (`testutil_test.go`): seekable, plain stream and one-byte-at-a-time. The
  seekable and the stream path of `Reader.skipUnread` differ.
- Shared helpers live in `testutil_test.go`: `rawHeader`/`rawEntry`/
  `rawArchive` build archives byte by byte (also malformed ones), `drain`
  iterates an archive without panicking or looping forever.
- Check that new tests really test something: temporarily break the
  production code (a "mutation", for example remove a bounds check) and
  confirm a test fails.

### Test Documentation

New and changed test functions must have a doc comment that reads
**outside-in**. Structure the comment in this order:

1. **User perspective**: What does the tested code achieve for the end user,
   described in the user's own terminology? Avoid implementation jargon.
2. **Context**: Which module, package, or feature area does the tested code
   belong to? How does it fit into the larger system?
3. **Concrete expectation**: What specific behavior is this test verifying?

Example:

```go
// TestIoCopyIntoWriter verifies that callers can stream a file into an
// archive member with io.Copy, whatever chunk size the source delivers.
//
// This test covers Writer.Write, in particular the padding of members of
// odd size.
//
// It copies bodies of many sizes from sources with different read sizes and
// asserts that io.Copy reports no error and the archive equals the
// canonical byte sequence.
func TestIoCopyIntoWriter(t *testing.T) { ... }
```

For table-driven tests, document the overall test function with the
outside-in structure and give each sub-test case a descriptive name that
reads as an assertion (e.g. `"returns ErrHeader for a negative size"`).

## Commit Messages and Pull Requests

- Use imperative mood ("Add feature", not "Added feature").
- Limit subject line to 72 characters; separate subject from body with a
  blank line; explain *what* and *why* in the body.
- Prefix dependency updates with `deps-upd:`.
- One logical change per branch and pull request; the target branch is
  `master`.
- When a change comes from or relates to an upstream issue or pull request,
  link it with its full URL (`https://github.com/blakesmith/ar/issues/16`),
  never as a bare `#16` (which would point to this repository).

## Dependencies

- The package has no dependencies; keep it that way.
- GitHub Actions are pinned by commit SHA and updated via Renovate (see
  `renovate.json`).

## Security

- Archives are untrusted input. Validate all values read from a header before
  using them as lengths, offsets or indexes (the cause of GO-2026-6905 was a
  negative size).
- Never commit secrets, credentials, or API keys.
- The `gosec` linter is enabled — do not disable it for non-test code.

## CI/CD

- All pushes and PRs are checked by: golangci-lint, `go mod tidy` check,
  `go test -race` on Go 1.26 and the current Go, a coverage threshold and
  CodeQL.
- The fuzz workflow runs on demand (`workflow_dispatch`).
- Workflow files live in `.github/workflows/`.

## File Organization

- The whole library is one flat package: `common.go` (types, constants),
  `reader.go`, `writer.go`.
- Test files live next to the code they test (`foo_test.go` next to `foo.go`).
- Test fixtures (`fixtures/`) and fuzz regression inputs
  (`testdata/fuzz/`) are checked in.

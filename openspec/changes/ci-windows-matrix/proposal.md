# Proposal: ci-windows-matrix

## Why

The v0.6.0–v0.6.2 Windows acceptance found defects that Linux-only CI could not
see: a Windows-only `pg_ctl` stdio hang, a fresh-database `/v1/ready` gap, and a
non-ASCII runtime-path failure. The repository CI matrix is Ubuntu-only, so a
Windows compile or unit-test regression lands on `main` without a signal.

A native Windows job is the cheapest continuous guard. It is a **compile and
unit gate**, not a replacement for the real-asset acceptance: a green Windows
job still does not prove that a published `keel.exe` starts, extracts its runtime
or answers `/v1/ready` (see the `distribution` requirement "Windows release
runtime verification").

## What Changes

- Add a `test-windows` job on `windows-latest` running `gofmt`, `go vet ./...`,
  `go test -p 1 ./...` and `go build ./...`.
- The job has no PostgreSQL service: GitHub's Windows runners do not support the
  Linux service container, so `KEEL_TEST_DSN` integration tests skip. Linux
  keeps the authoritative `-race` + PostgreSQL + size/catalog gates.
- Exclude Unix-only developer/acceptance harnesses from Windows builds with
  `//go:build !windows`: `cmd/chaos`, `cmd/e2e`, `cmd/r1diff`,
  `cmd/mcpappload`. They depend on `SIGKILL`, process groups and `/tmp` and are
  not shipping commands.
- Pin text files to LF with `.gitattributes`. A Windows checkout otherwise
  converts Go sources to CRLF, which makes `gofmt -l` flag every file before any
  formatting check can run.
- Fix the real Windows defects the new job exposed:
  - `internal/layerfs`: the deduplicated CAS object was fsynced through a
    read-only handle; Windows `FlushFileBuffers` returns access denied. Open it
    read-write for the durability barrier.
  - `internal/configfile`: Windows has no directory fsync; skip that barrier
    (the rename remains the durable boundary).
  - `internal/gateway`: Windows pipes return `os.ErrNoDeadline` from
    `SetWriteDeadline`; fall back to the existing close-based watchdog instead
    of failing the stdio connection.
- Exclude Unix-only signal/sidecar tests from Windows (`internal/producte2e`
  process E2E; the harnessext sidecar/creation/tool-wire/permission tests).
  Move the two platform-neutral test helpers (`testKeelVersion`, `contains`)
  into an untagged test file so the remaining harnessext tests still compile.
- No Linux behavior change; the Windows fixes are platform guards/fallbacks.

## Impact

- CI: `.github/workflows/ci.yml`.
- Build tags/tests: the four harness commands, `internal/producte2e`,
  `internal/harnessext`, `internal/bashbridge`.
- Product Windows fixes: `internal/layerfs/store.go`,
  `internal/configfile/loader.go`, `internal/gateway/stdio.go`.
- Repository: `.gitattributes` (LF checkout policy).
- Windows release acceptance remains a separate real-machine gate; this change
  only prevents compile/unit regressions from reaching `main` silently.

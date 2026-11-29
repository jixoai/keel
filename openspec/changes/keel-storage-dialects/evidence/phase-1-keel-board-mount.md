# Phase 1 Keel board mount evidence

Generated from the real command output below on branch
`feat/board-storage-adapter` (base `b68a2523`) in `/tmp/keel-board-mount` on
2026-11-29. This evidence covers the **Keel board mount** portion only; it does
not claim core Keel SQLite session/event/checkpoint storage.

- board module: `github.com/jixoai/keel-board v0.2.0`
  (commit `7813e4da67234920fb710f60fec76b5221513d7a`, tag `v0.2.0`)
- go: `go1.27.4 darwin/arm64`
- PostgreSQL: `18.7 (Homebrew)`, test DSN
  `postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable`
- SQLite driver: `modernc.org/sqlite v1.63.0` (pure Go, linked only with
  `-tags keel_board_sqlite`)

## Module bump

```text
$ go get github.com/jixoai/keel-board@v0.2.0
exit=0
$ go list -m -f '{{.Path}} {{.Version}}' github.com/jixoai/keel-board
github.com/jixoai/keel-board v0.2.0
exit=0
$ go mod tidy
exit=0
```

`go.mod` pins `github.com/jixoai/keel-board v0.2.0`; `go.sum` records the
module zip and the transitive `modernc.org/{sqlite,libc,mathutil,memory}`
entries. The default build does not import `sqliteadapter`, so the driver is
not linked without the build tag.

## Build and static checks

| Command | Exit | Observed |
| --- | --- | --- |
| `gofmt -l internal/boardintegration internal/architecture internal/boardplugin internal/pluginstore cmd/keel` | 0 | no output |
| `go build ./...` | 0 | no output |
| `go build -tags keel_board_sqlite ./...` | 0 | no output |
| `go vet ./internal/boardintegration ./cmd/keel ./internal/architecture ./internal/pluginstore` | 0 | no output |
| `go vet -tags keel_board_sqlite ./internal/boardintegration ./cmd/keel` | 0 | no output |

## PostgreSQL regression (unchanged suite through the new interfaces)

```text
$ KEEL_TEST_DSN='postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable' \
    go test -count=1 ./internal/boardintegration ./cmd/keel ./internal/architecture ./internal/pluginstore
ok  github.com/jixoai/keel/internal/boardintegration  40.475s
ok  github.com/jixoai/keel/cmd/keel                    24.117s
ok  github.com/jixoai/keel/internal/architecture        9.594s
ok  github.com/jixoai/keel/internal/pluginstore         0.452s
exit=0
```

The same suite with the SQLite variant compiled in:

```text
$ KEEL_TEST_DSN='postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable' \
    go test -tags keel_board_sqlite -count=1 ./internal/boardintegration ./cmd/keel
ok  github.com/jixoai/keel/internal/boardintegration  27.716s
ok  github.com/jixoai/keel/cmd/keel                    14.822s
exit=0

$ KEEL_TEST_DSN='...' go test -race -tags keel_board_sqlite -count=1 ./internal/boardintegration
ok  github.com/jixoai/keel/internal/boardintegration  28.271s
exit=0
```

`TestBoardSurfaceDefaultsToPostgres` pins the default: an `Options{DSN: ...}`
still opens PostgreSQL under the cluster profile. `TestBoardBackendEnv` pins
`KEEL_BOARD_BACKEND/PROFILE/SQLITE_PATH` parsing and refusal of mixed
PostgreSQL/SQLite settings; `TestBoardDefaultOffIgnoresBackendEnv` proves a
disabled deployment never validates a backend it does not mount.

## SQLite board mount

```text
$ KEEL_TEST_DSN='...' go test -tags keel_board_sqlite -count=1 \
    -run 'TestSQLiteBoardStorageMountAndRestart|TestSQLiteClusterProfileRefusedWithCapability|TestSQLiteBoardMountServesTaskAndRestarts' \
    -v ./internal/boardintegration
=== RUN   TestSQLiteBoardStorageMountAndRestart
--- PASS: TestSQLiteBoardStorageMountAndRestart (0.02s)
=== RUN   TestSQLiteClusterProfileRefusedWithCapability
--- PASS: TestSQLiteClusterProfileRefusedWithCapability (0.00s)
=== RUN   TestSQLiteBoardMountServesTaskAndRestarts
--- PASS: TestSQLiteBoardMountServesTaskAndRestarts (0.19s)
PASS
ok  github.com/jixoai/keel/internal/boardintegration  0.464s
exit=0
```

What the tests prove:

- `TestSQLiteBoardStorageMountAndRestart` (no PostgreSQL): opens the board log,
  sync, audit and automation stores from one SQLite file through the Keel
  factory; asserts the file is `0600`; writes a message/task through the board
  log; reads it back; proves tenant B sees nothing; writes/reads a sync entry
  and an audit row; reopens the same file and re-reads the task and rows.
- `TestSQLiteClusterProfileRefusedWithCapability`: cluster + SQLite fails with
  `errors.Is(err, storage.ErrUnsupported)` naming `cross_process_leases`, and
  no database file is created. `TestNewRefusesSQLiteClusterBeforeFile` covers
  the same through `New` (and the default build's build-tag refusal), also with
  no file. `TestDefaultBuildRefusesSQLiteBeforeFile` pins the un-tagged build:
  selecting SQLite fails with `ErrUnsupported`, names `keel_board_sqlite`, and
  creates no file.
- `TestSQLiteBoardMountServesTaskAndRestarts` (Keel identity on PostgreSQL):
  mounts the full `Surface` at `Backend=sqlite`, `Profile=single`; creates a
  channel and a task over HTTP; reads it; proves another tenant's read is 404;
  deletes the channel owner relation, closes the Surface, reopens the same file,
  waits for the SQLite reconciler to restore the relation from the board log,
  and re-reads the task over HTTP.

## Binary-size gate

Default PostgreSQL build (SQLite adapter not linked):

```text
$ scripts/binary-size.sh --base b68a2523 --budget-kb 4096
== binary-size gate ==
base:    b68a2523 (b68a25238346e37778dbe4dffa5c046c6631c16b)
budget:  4096 KiB per binary and target
targets: linux/amd64 linux/arm64
bins:    ./cmd/keel ./cmd/runtime
keel        linux/amd64      base=40239264 current=40272032 delta=+32768 bytes (+32 KiB)
keel        linux/arm64      base=36372640 current=36372640 delta=+0 bytes (+0 KiB)
runtime     linux/amd64      base=20836512 current=20840608 delta=+4096 bytes (+4 KiB)
runtime     linux/arm64      base=19267744 current=19267744 delta=+0 bytes (+0 KiB)
binary-size: OK
exit=0
```

SQLite variant size, measured with
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '-s -w'`:

| Build | Size |
| --- | --- |
| default `./cmd/keel` | 39,328 KiB |
| `-tags keel_board_sqlite` `./cmd/keel` | 43,492 KiB |
| delta | +4,164 KiB |

That delta is why the SQLite adapter is a build-tag variant: it would exceed
the 4096 KiB default budget if linked into every Keel binary. `cmd/runtime`
does not import the board mount and is unchanged.

CI (`.github/workflows/ci.yml`) now has a tagged step:
`go test -race -tags keel_board_sqlite -p 1 ./internal/boardintegration ./cmd/keel`
with the same PostgreSQL service DSN, so the SQLite mount and its PG regression
run on every change.

## OpenSpec validation

```text
$ openspec validate keel-storage-dialects --strict
Change 'keel-storage-dialects' is valid
exit=0
```

## Scope and remaining gaps

- Board-only: Keel identity, sessions/events, `pluginstore`,
  `superagentstore`, sync-entry configuration and the PG RLS checks remain
  PostgreSQL. A full `keel serve --store sqlite` smoke (no PostgreSQL) is
  **not** claimed; it remains Phase 2 (tasks 3.1-3.6).
- SQLite has no RLS. Isolation rests on the board adapter's explicit
  `tenant_id` predicates; the Keel mount reads each tenant through the adapter
  instead of a cross-tenant pgx query.
- SQLite is single-process. The cluster profile refuses it before file
  creation; two `--profile single` processes on one file remain unsupported.
- The default binary refuses `KEEL_BOARD_BACKEND=sqlite` with a typed
  `ErrUnsupported` until rebuilt with `-tags keel_board_sqlite`. This is a
  packaging choice for the 4096 KiB gate, not a runtime fallback.
- The tagged `cmd/keel` build is ~4.1 MiB larger than the default; distribution
  of that lite variant is still a Phase 2 decision.

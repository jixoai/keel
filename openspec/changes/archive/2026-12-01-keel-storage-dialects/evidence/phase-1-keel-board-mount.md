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

## P1 review follow-up (explicit board source, no host-DSN inheritance)

- `resolveStorageOptions` no longer maps `Backend=""` to PostgreSQL. An empty
  backend is inferred only from `postgres://`/`postgresql://`, a recognized
  libpq/pgx/pgxpool keyword DSN, `sqlite:`/`file:`/a path-safe path, or
  `SQLitePath`; no board source returns the typed `ErrNotConfigured`. Unknown
  backends/schemes return `ErrInvalidStorageConfig`; two sources or a
  backend/source contradiction return `ErrMixedStorageSources`; all before open.
- Scheme-derived SQLite paths carry `sqlitePathFromScheme`, so backend-omitted
  `sqlite:/tmp/a=b.db` and `sqlite:/tmp/a b.db` (and `file:`) are accepted like
  explicit `Backend=sqlite`; plain-path characters are still rejected. Scheme
  paths with NUL, empty or an existing directory target are refused before open.
- The board mount requires a board-specific source. `cmd/keel` no longer falls
  back to `KEEL_DSN`; the wiring function ignores the host DSN and the test
  calls `newBoardWiringWithOptions` directly with a non-empty value.
  `TestBoardEnabledWithOnlyKeelDSNIsDisabled` proves disabled;
  `TestBoardStorageConfigFromEnv` pins the mapper and typed env errors.
  README/RUNBOOK/spec state the same.
- Libpq keyword DSNs (`host=/var/run/postgresql dbname=keel`) are recognized as
  PostgreSQL, including pgx/pgxpool keys (`pool_max_conns`, `pool_min_conns`,
  `pool_max_conn_lifetime`, `pool_max_conn_idle_time`,
  `pool_max_conn_lifetime_jitter`, `pool_health_check_period`,
  `statement_cache_capacity`, `description_cache_capacity`). An arbitrary
  `a=b.db` is not PostgreSQL. Plain SQLite paths containing
  `=`/whitespace/`?`/`#` are rejected; `sqlite:`/`file:` preserve `=`/whitespace
  but still reject `?`/`#`. `TestResolveStorageOptions` and
  `TestBoardSurfaceAcceptsKeywordDSN` cover both.
- SQLite open errors redact the configured path and its `filepath.Clean`/`Abs`
  forms; `openError` also redacts libpq keyword `password=` values, including
  quoted/uppercase/`=`-containing values. Tests:
  `TestOpenErrorRedactsSecrets`, `TestSQLiteOpenErrorRedactsPath` (`./` and
  `../` included).
- Whole-millisecond busy timeouts are required (`1500us` fails, `2ms` passes).
  The default-build refusal is a typed `ErrSQLiteNotCompiled` (not a capability
  claim); the tagged cluster refusal remains `ErrUnsupported:
  cross_process_leases`.
- RLS uses the effective `Surface.DSN()` (Options-injected DSN respected), not
  a second environment read. `TestBoardServeOptions...` asserts it.
- Architecture guard widened: `packageGraphWithTests` uses
  `go list -deps -test` and merges `TestImports`/`XTestImports`.
  `TestSuperagentDoesNotImportBoardAdaptersOrDrivers` forbids the board
  `pgadapter`/`sqliteadapter` packages and `modernc.org/sqlite` by prefix,
  including test deps; domain `board/store`/`storage` types stay allowed because
  the board service contract carries them.
- RUNBOOK documents SQLite backup/checkpoint (`.backup`/`VACUUM INTO`, cold copy
  of db+wal+shm, 0700/0600) and points at board v0.2.0 `docs/SQLITE.md`; README
  states attachments and sync-entry/credential config remain Keel PostgreSQL.
- Optional P2s: scheme target validation (NUL/empty/directory), typed env errors
  with message assertions, `SQLitePath` URL rejection, and the owner-reconciler
  startup scan signal that removes the deletion/re-grant test race.

## PostgreSQL regression (unchanged suite through the new interfaces)

```text
$ KEEL_TEST_DSN='postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable' \
    go test -count=1 ./internal/boardintegration ./cmd/keel ./internal/architecture ./internal/pluginstore
ok  github.com/jixoai/keel/internal/boardintegration  33.583s
ok  github.com/jixoai/keel/cmd/keel                    17.385s
ok  github.com/jixoai/keel/internal/architecture        7.921s
ok  github.com/jixoai/keel/internal/pluginstore         0.103s
exit=0
```

The same suite with the SQLite variant compiled in:

```text
$ KEEL_TEST_DSN='postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable' \
    go test -tags keel_board_sqlite -count=1 ./internal/boardintegration ./cmd/keel
ok  github.com/jixoai/keel/internal/boardintegration  38.672s
ok  github.com/jixoai/keel/cmd/keel                    21.480s
exit=0

$ KEEL_TEST_DSN='...' go test -race -tags keel_board_sqlite -count=1 \
    ./internal/boardintegration ./cmd/keel ./internal/architecture
ok  github.com/jixoai/keel/internal/boardintegration  61.003s
ok  github.com/jixoai/keel/cmd/keel                    89.867s
ok  github.com/jixoai/keel/internal/architecture       16.479s
exit=0
```

`TestBoardSurfaceInfersPostgresFromDSN` pins existing PG behavior: an
`Options{DSN: postgres://…}` infers PostgreSQL under the cluster profile; there
is no empty-backend default. `TestBoardSurfaceAcceptsKeywordDSN` opens the real
surface from a keyword DSN. `TestBoardStorageConfigFromEnv` pins the board-only
env sources and typed env errors; `TestBoardEnabledWithOnlyKeelDSNIsDisabled`
proves a non-empty keel DSN is not a board source;
`TestBoardDefaultOffIgnoresBackendEnv` proves a disabled mount never opens
PostgreSQL.

## SQLite board mount

```text
$ KEEL_TEST_DSN='...' go test -tags keel_board_sqlite -count=1 \
    -run 'TestSQLiteBoardStorageMountAndRestart|TestSQLiteBoardStorageSchemeDSNs|TestSQLiteClusterProfileRefusedWithCapability|TestSQLiteBoardMountServesTaskAndRestarts|TestSQLiteOpenErrorRedactsPath' \
    -v ./internal/boardintegration
=== RUN   TestSQLiteBoardStorageMountAndRestart
--- PASS: TestSQLiteBoardStorageMountAndRestart (0.02s)
=== RUN   TestSQLiteBoardStorageSchemeDSNs
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/sqlite:board.db (0.01s)
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/sqlite:a=b.db (0.01s)
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/sqlite:a b.db (0.01s)
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/file:board.db (0.01s)
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/file:a=b.db (0.01s)
    --- PASS: TestSQLiteBoardStorageSchemeDSNs/file:a b.db (0.01s)
=== RUN   TestSQLiteOpenErrorRedactsPath
--- PASS: TestSQLiteOpenErrorRedactsPath (0.00s)
=== RUN   TestSQLiteClusterProfileRefusedWithCapability
--- PASS: TestSQLiteClusterProfileRefusedWithCapability (0.00s)
=== RUN   TestSQLiteBoardMountServesTaskAndRestarts
--- PASS: TestSQLiteBoardMountServesTaskAndRestarts (0.25s)
PASS
ok  github.com/jixoai/keel/internal/boardintegration  0.596s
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
  selecting SQLite fails with `ErrSQLiteNotCompiled`, names
  `keel_board_sqlite`, and creates no file.
- `TestSQLiteBoardMountServesTaskAndRestarts` (Keel identity on PostgreSQL):
  mounts the full `Surface` at `Profile=single` with an inferred `sqlite:` DSN
  (`Backend` empty); creates a
  channel and a task over HTTP, plus a task in a child channel that has no
  `channel.created` (implicit owner); reads both; proves another tenant's read
  is 404; deletes both owner relations, closes the Surface, reopens the same
  file, waits for the SQLite reconciler to restore both from the board log, and
  re-reads both tasks over HTTP.

## Binary-size gate

Default PostgreSQL build (SQLite adapter not linked):

```text
$ scripts/binary-size.sh --base b68a2523 --budget-kb 4096
== binary-size gate ==
base:    b68a2523 (b68a25238346e37778dbe4dffa5c046c6631c16b)
budget:  4096 KiB per binary and target
targets: linux/amd64 linux/arm64
bins:    ./cmd/keel ./cmd/runtime
keel        linux/amd64      base=40239264 current=40288416 delta=+49152 bytes (+48 KiB)
keel        linux/arm64      base=36372640 current=36503712 delta=+131072 bytes (+128 KiB)
runtime     linux/amd64      base=20836512 current=20840608 delta=+4096 bytes (+4 KiB)
runtime     linux/arm64      base=19267744 current=19267744 delta=+0 bytes (+0 KiB)
binary-size: OK
exit=0
```

SQLite variant size, measured with
`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '-s -w'`:

| Build | Size |
| --- | --- |
| default `./cmd/keel` | 39,344 KiB |
| `-tags keel_board_sqlite` `./cmd/keel` | 43,508 KiB |
| delta | +4,164 KiB |

That delta is why the SQLite adapter is a build-tag variant: it would exceed
the 4096 KiB default budget if linked into every Keel binary. `cmd/runtime`
does not import the board mount and is unchanged.

CI (`.github/workflows/ci.yml`) now has a tagged build
(`go build -tags keel_board_sqlite ./...`) and a tagged test step
`go test -race -tags keel_board_sqlite -p 1 ./internal/boardintegration ./cmd/keel ./internal/architecture`
with the same PostgreSQL service DSN, so the SQLite mount, its PG regression and
the architecture guard run on every change.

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
  `ErrSQLiteNotCompiled` until rebuilt with `-tags keel_board_sqlite`. This is a
  packaging choice for the 4096 KiB gate, not a runtime fallback.
- The tagged `cmd/keel` build is ~4.1 MiB larger than the default; distribution
  of that lite variant is still a Phase 2 decision.

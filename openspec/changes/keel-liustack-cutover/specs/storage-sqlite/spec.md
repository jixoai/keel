# storage-sqlite

## ADDED Requirements

### Requirement: The production binary links exactly one SQLite engine

Every build of Keel MUST link `github.com/liustack/sqlite` and MUST NOT link
`modernc.org/sqlite`, directly or as an indirect module requirement. The
cutover is a single-driver replacement: no second driver, no runtime selection,
no build tag and no compatibility shim may remain. Both drivers register the
process-global `sqlite` driver name, so any residual dependency that imports
modernc makes the binary panic at init (`sql: Register called twice for driver
sqlite`); the absence must therefore be provable from the module graph.

The absence is scoped to the **production** surface: the module graph, the
imports reachable from `./...`, and the built binary. The proof is
`rg 'modernc' go.mod go.sum` printing nothing and `go list -m all | grep -i
modernc` printing nothing after `go mod tidy`. The text `modernc` MAY remain
outside that surface, and does, in four intentional places that record history
or assert the removal:

- `openspec/changes/archive/**` — archived spike benches and results;
- `docs/SQLITE-BENCHMARKS.md` — the pre-cutover baseline row (dated);
- `openspec/changes/keel-sqlite-parity-hardening/**` — the 2026-12-03 decision
  that kept modernc, kept as the historical record;
- negative-assertion test comments and this change's parity test, which name
  the old driver to say what it did and that it is gone.

A dependency that still imports modernc, including any future
`github.com/jixoai/keel-board` release, is a blocking condition, not a
tolerated indirect requirement.

#### Scenario: module graph has one engine

- **WHEN** the change is applied and `go mod tidy` has run
- **THEN** `go.mod` requires `github.com/liustack/sqlite v0.6.1`
- **AND** `rg 'modernc' go.mod go.sum` prints nothing
- **AND** `go list -m all | grep -i modernc` prints nothing
- **AND** `go build ./...` and `CGO_ENABLED=0 go build ./cmd/keel` succeed
- **AND** the built binary contains no `modernc.org/sqlite` symbol

### Requirement: Tenant authorization is a per-connector policy on the new engine

Every pool the SQLite adapter opens MUST be its own connector with an explicit
execution policy, because the new engine has no process-wide connection hook.
The tenant runtime pool MUST install the tenant guard authorizer, `LimitAttached
= 0` and defensive mode; the migration, control, WAL-checkpoint and watch pools
MUST deny `ATTACH`/`DETACH`. Statements the driver issues itself (transaction
control and its own version probes) MUST be allowed through the engine's
documented driver-needed list rather than by widening the policy.

Every production SQLite opener MUST install its own policy, because the engine
has no process-wide connection hook. The complete production inventory is:

| Opener | Policy |
|---|---|
| `sqliteadapter` tenant runtime pool | tenant guard + `LimitAttached=0` + defensive |
| `sqliteadapter` migration / control / WAL-checkpoint / watch pools | attach-deny + `LimitAttached=0` |
| `pluginstorage` namespace pools | attach-deny + `LimitAttached=0` |
| `storagemount` snapshot (`VACUUM INTO`) | intentionally unguarded: the statement needs ATTACH; it opens one read-only connection, runs the snapshot and closes |
| `keel-board v0.2.1` `sqliteadapter/db` | **unguarded** — see the residual gap below |

A namespace pool MUST deny `ATTACH` **and** `DETACH` with SQLite's own
authorizer denial (`SQLITE_AUTH`, code 23). The denial MUST be pinned by a test
that asserts the result code — never only that "an error occurred" — and it
MUST distinguish the cases by what a bare connector does with the same
statement:

- `ATTACH DATABASE` (literal path) and `ATTACH DATABASE ?` (bound path)
  succeed on a bare connector; the guarded pool returns `AUTH` (23).
- `VACUUM INTO` succeeds on a bare connector; the guarded pool returns `AUTH`
  (23) for the ATTACH it performs.
- `DETACH DATABASE` on a name that was never attached does **not** succeed on a
  bare connector: it is `ERROR` (1, "no such database"). The contrast is the
  code, not success — the guarded pool returns `AUTH` (23) because the
  authorizer runs before SQLite's name check.

The suite MUST also open a connector with `LimitAttached=0` and **no**
authorizer and assert that its `ATTACH` fails with `ERROR` (1, "too many
attached databases"), so the proof that 23 can only come from the authorizer
lives in the suite rather than only in a report.

A deliberate exception MUST be listed above; an unlisted unguarded opener is a
spec violation.

**Residual gap (documented, not silently tolerated):** `keel-board v0.2.1`
builds its own connector with `sqlite.NewConnector(dsn)` and exposes the raw
`*sql.DB` through `db.DB.SQL()`. It offers no option to inject a connector or
authorizer, and Keel does not call `SQL()`. Board SQL never uses `ATTACH`,
`DETACH` or `VACUUM INTO` (verified: no such statement exists in the module's
non-test Go files), and the board owns a fixed set of files whose paths are
operator configuration. The gap is therefore "board SQL is not attach-denied by
an engine-level policy", not "Keel SQL can reach another file". Closing it
requires an upstream keel-board option (an injectable connector or
`db.Options.Authorizer`); until that lands this change records the gap here
rather than claiming that every opener is guarded.

#### Scenario: tenant guard attack matrix

- **WHEN** the tenant runtime pool runs `UPDATE tenant_meta`, `DROP TRIGGER`,
  `DROP TABLE tenant_meta`, `PRAGMA writable_schema=ON`,
  `PRAGMA recursive_triggers=0`, `CREATE TEMP TABLE` or `ATTACH`
- **THEN** every statement fails without changing the file identity or the
  guard triggers

#### Scenario: control pool cannot attach

- **WHEN** the migration or control pool runs `ATTACH`
- **THEN** the statement is denied
- **AND** the snapshot opener (`internal/storagemount`) still reaches its
  destination through its own unguarded connector

#### Scenario: namespace pool cannot attach, detach or snapshot

- **WHEN** a `pluginstorage` namespace pool runs `ATTACH DATABASE` (literal path),
  `ATTACH DATABASE` (bound path), `VACUUM INTO`, or `DETACH DATABASE`
- **THEN** every statement fails with SQLite's `SQLITE_AUTH` result code (23):
  `not authorized` for ATTACH/DETACH and `authorization denied` for the ATTACH
  that `VACUUM INTO` performs
- **AND** a bare connector completes the literal and bound ATTACH, reads a row
  through the attached schema, detaches it and completes `VACUUM INTO`, proving
  those statements are valid and only the policy refused them
- **AND** a bare `DETACH` of a never-attached name returns SQLite's `ERROR`
  (code 1, "no such database") — it never succeeds — while the guarded pool's
  `DETACH` of the same name returns `SQLITE_AUTH` (23), so the authorizer is
  shown to run before SQLite's name check
- **AND** a connector with `LimitAttached=0` and no authorizer fails the same
  literal ATTACH with `ERROR` (1, "too many attached databases"), so the 23
  observed on the namespace pool can only be the authorizer's denial

### Requirement: Conflict classification prefers the extended result code

The adapter MUST classify `CONSTRAINT_UNIQUE`, `CONSTRAINT_PRIMARYKEY` and
`CONSTRAINT_FOREIGNKEY` as conflicts, `BUSY`/`LOCKED` as transient, `IOERR` as a
sync failure and `CONSTRAINT_CHECK`/`CONSTRAINT_NOTNULL` as invalid input. The
new engine's `Code()` returns the primary code, so every classifier MUST read
the explicit extended-code accessor when the driver exposes one and may fall
back to `Code()` only for test fakes.

#### Scenario: unique violation

- **WHEN** an INSERT violates a UNIQUE constraint
- **THEN** the adapter and the plugin-storage classifier both map it to
  `storage.ErrConflict`
- **AND** a CHECK or NOT NULL violation is reported as invalid input

### Requirement: The placeholder parity test runs on the shipped engine

`internal/store/sqlite_placeholder_parity_test.go` MUST use
`github.com/liustack/sqlite` as the driver under test and MUST keep both
spellings distinct, because the difference is the property under test:

- `$N` is a named parameter: SQLite assigns indices by first appearance, so
  `SELECT $2, $1` binds the first argument to `$2`;
- `?N` is the positional parameter with index N, so `SELECT ?2, ?1` maps index 2
  before index 1.

The shipped `?N` form MUST reproduce the pre-cutover modernc results for every
shape, and the test MUST keep the 17 statement shapes and 2 error cases. Any
`$N` control literal MUST carry the `sqlplaceholder:allow` marker the static
gate honours.

#### Scenario: binding rule is pinned, not assumed

- **WHEN** the parity suite runs
- **THEN** `SELECT $2,$1` returns the arguments in supply order and
  `SELECT ?2,?1` returns them reversed
- **AND** every shipped `?N` shape returns the recorded modernc result
- **AND** a statement bound with more arguments than it declares fails in both
  spellings

### Requirement: The static placeholder gate discovers the shipped engine

The architecture gate MUST discover SQLite-executing files by the engine it
actually links. Its execution needle MUST name `github.com/liustack/sqlite`; the
`sql.Open("sqlite"`, `sql.OpenDB(` and `sqlite.Driver` needles remain. The
discovery-completeness, mixed-dialect and fragment rules MUST NOT be weakened:
a newly discovered file either converts its `$N` to `?N` or records a
`sqlplaceholder:allow` reason.

#### Scenario: a new SQLite file is still scanned

- **WHEN** a new Go file under `internal/` imports `github.com/liustack/sqlite`
  or opens a SQLite handle and contains an unmarked `$N`
- **THEN** `go test ./internal/architecture` fails naming the file and line

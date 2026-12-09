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

The proof is part of the change: `rg 'modernc' go.mod go.sum` MUST be empty and
`go list -m all | grep -i modernc` MUST be empty after `go mod tidy`. A
dependency that still imports modernc, including `github.com/jixoai/keel-board`,
is a blocking condition, not a tolerated indirect requirement.

#### Scenario: module graph has one engine

- **WHEN** the change is applied and `go mod tidy` has run
- **THEN** `go.mod` requires `github.com/liustack/sqlite v0.6.1`
- **AND** `rg 'modernc' go.mod go.sum` prints nothing
- **AND** `go list -m all | grep -i modernc` prints nothing
- **AND** `go build ./...` and `CGO_ENABLED=0 go build ./cmd/keel` succeed

### Requirement: Tenant authorization is a per-connector policy on the new engine

Every pool the SQLite adapter opens MUST be its own connector with an explicit
execution policy, because the new engine has no process-wide connection hook.
The tenant runtime pool MUST install the tenant guard authorizer, `LimitAttached
= 0` and defensive mode; the migration, control, WAL-checkpoint and watch pools
MUST deny `ATTACH`/`DETACH`. Statements the driver issues itself (transaction
control and its own version probes) MUST be allowed through the engine's
documented driver-needed list rather than by widening the policy.

A Keel SQLite opener outside this package MUST open its own connector and carry
its own rules; none of them executes tenant-store SQL.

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

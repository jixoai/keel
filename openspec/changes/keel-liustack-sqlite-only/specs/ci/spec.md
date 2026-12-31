# ci delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Windows compile and unit gate

Every push to `main` and every pull request MUST run a native Windows amd64 job that executes `gofmt`, `go vet`, `go test` and `go build`. The shipped commands MUST build on Windows. SQLite is the only engine (issue #749): the job MUST NOT require a PostgreSQL service, `KEEL_TEST_DSN` or the removed `pgtest` tag; store-backed tests run on their own temporary SQLite files. Unix-only developer harnesses MAY be excluded by build tags.

#### Scenario: push and pull request
- **WHEN** a commit is pushed to `main` or a pull request is opened or updated
- **THEN** the Windows job runs and fails the change on a gofmt, vet, test or build error

#### Scenario: no PostgreSQL service
- **WHEN** the Windows job runs
- **THEN** it starts no database service and sets no DSN
- **AND** the unit and store-backed tests run on their temporary SQLite files

#### Scenario: shipping commands build
- **WHEN** the Unix-only chaos/e2e/r1diff/mcpappload harnesses are excluded
- **THEN** `cmd/keel` and `cmd/runtime` still build on Windows amd64

### Requirement: Core kernel is SQLite-only in shipped builds

The shipped commands MUST build and test with `github.com/liustack/sqlite` as the only storage engine and with no PostgreSQL code or dependency. A CI/architecture gate MUST fail when any production Go source under `cmd/` or `internal/` constructs a removed PostgreSQL kernel/placement/board/plugin store, references a PostgreSQL backend constant, imports `github.com/jackc/pgx` or `github.com/jackc/puddle` (in production or test code), or reintroduces a removed PG definition file. The gate MUST also assert `storageengine.Builtins()` advertises only `sqlite` and rejects `engine = "postgres"`. Windows compile must continue to build `cmd/keel` and `cmd/runtime`.

#### Scenario: no production PG kernel reference
- **WHEN** a change references `kernel.NewPG`/`PGOption`/`placement.NewPGStore`/`KindPostgres`/`BackendPostgres` in any production file
- **THEN** the architecture gate fails

#### Scenario: no pgx import anywhere
- **WHEN** any Go file under `cmd/` or `internal/` imports `github.com/jackc/pgx*` or `github.com/jackc/puddle*`
- **THEN** the architecture gate fails

#### Scenario: windows build
- **WHEN** the Windows gate runs
- **THEN** both `cmd/keel` and `cmd/runtime` build without a PostgreSQL service

# ci

## ADDED Requirements

### Requirement: Core kernel is SQLite-only in shipped builds

The shipped commands MUST build and test with `github.com/liustack/sqlite` as
the only kernel backend. A CI/architecture gate MUST fail when production Go
sources under `cmd/keel` or `cmd/runtime` reference the legacy PostgreSQL kernel
constructor or when `internal/kernel`, `internal/placement`,
`internal/placement/wiring`, `cmd/keel` or `cmd/runtime` directly import
`github.com/jackc/pgx` in production code. Windows compile must continue to
build `cmd/keel` and `cmd/runtime`.

#### Scenario: no production PG kernel reference
- **WHEN** a change references `kernel.NewPG`/`PGOption`/`placement.NewPGStore`
  in non-test production boot code
- **THEN** the architecture gate fails

#### Scenario: windows build
- **WHEN** the Windows gate runs
- **THEN** both `cmd/keel` and `cmd/runtime` build without PostgreSQL service

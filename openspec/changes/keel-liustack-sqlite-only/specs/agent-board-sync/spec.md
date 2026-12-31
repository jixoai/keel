# agent-board-sync delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Storage access is dialect-neutral

keel-board domain, server and sync layers MUST depend on storage interfaces, not concrete database drivers. The SQLite adapter MUST implement those interfaces; unsupported capabilities MUST be explicit. A `pgx` driver is no longer present in the module graph (issue #749).

#### Scenario: PG adapter conformance
- **WHEN** the storage conformance suite runs against the SQLite adapter (the only adapter; the former PostgreSQL adapter was removed)
- **THEN** append log, lease, sync entry and audit behavior pass without concrete driver types leaking into callers

#### Scenario: adapter capabilities are explicit
- **WHEN** a storage adapter declares its capabilities
- **THEN** every capability it does not declare is refused with a typed `storage.ErrUnsupported` rather than silently downgraded, and the conformance suite checks the declaration it was given

#### Scenario: domain packages stay driver-free
- **WHEN** `go list -deps` runs for store, syncstore, audit, automation, server, sync or log
- **THEN** no `github.com/jackc/pgx` package appears in the module graph

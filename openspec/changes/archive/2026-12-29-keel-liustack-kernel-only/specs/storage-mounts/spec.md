# storage-mounts

## ADDED Requirements

### Requirement: PostgreSQL cannot be the core mount

`storage.core_mount` MUST name a declared mount whose `engine` is `sqlite`. A
postgres mount MUST be refused as core by the config validator and by
`storagemount.Open`/`StoreConfig` with a typed error, before any file, schema or
connection is created. A `postgres` mount MAY still be bound to `board`,
`superagent` or plugin data namespaces as an external mount provider, and
`namespaces.{board,superagent}` overrides keep working.

#### Scenario: postgres core rejected
- **WHEN** a project document sets `core_mount` to a postgres mount
- **THEN** `keel serve`/`keel start`/`keel daemon` fail with a typed config error
  naming `storage.core_mount`
- **AND** no PostgreSQL connection or schema is created and no SQLite file is
  opened

#### Scenario: postgres board mount still works
- **WHEN** core is a SQLite mount and `board` is bound to an external postgres
  mount
- **THEN** the board namespace uses that mount's PostgreSQL provider
- **AND** core remains on SQLite

## MODIFIED Requirements

### Requirement: Mounts expose isolated core, board and superagent namespaces

A mount MUST provide `core`, `board` and `superagent` namespaces. SQLite mounts MUST map
them to the control file, the tenant directory, a board file and a superagent file derived
from the control path. PostgreSQL mounts MUST map only `board` and `superagent` to derived
schemas (and `namespaces` overrides); they MUST NOT provide the `core` namespace because
`storage.core_mount` is SQLite-only. Explicit `namespaces` overrides MAY be used to adopt
existing locations. Plugin data namespaces are opened by the owning module's storage
provider and follow that module's mount; there is no separate `plugins` binding in v1. Two
scopes in one mount MUST NOT resolve to the same file or schema, and two mounts MUST NOT
resolve to the same `(engine, canonical location, schema)`. Each namespace MUST own its
migration ledger and MUST fail closed on a missing, foreign or newer ledger.

#### Scenario: SQLite layout

- **WHEN** a SQLite mount uses `/data/keel.db`
- **THEN** core uses that file, tenants use `/data/keel.db.tenants`, board uses
  `/data/keel.board.db`, and superagent uses `/data/keel.superagent.db`
- **AND** a cross-namespace transaction is not attempted

#### Scenario: namespace collision

- **WHEN** a `namespaces` override maps both board and superagent to the same SQLite file or
  PostgreSQL schema
- **THEN** validation fails before opening either namespace

#### Scenario: plugin data follows its owner

- **WHEN** a superagent storage plugin declares a data namespace
- **THEN** it is opened under the superagent mount's namespace provider
- **AND** the plugin cannot choose an unrelated mount or the core tenant file

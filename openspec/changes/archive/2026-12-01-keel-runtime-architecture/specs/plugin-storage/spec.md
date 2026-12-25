# plugin-storage Specification

## Purpose

Defines the static storage-plugin boundary: each product namespace opens its own database or schema, owns its migrations and capabilities, and never receives the host catalog handle.

## ADDED Requirements

### Requirement: Storage is a static plugin capability

`storage` MUST be a statically linked plugin capability with at least SQLite and
PostgreSQL implementations. The selected implementation MUST be chosen by the
layered config, not by a DSN scheme fallback or a runtime code load. An unknown
or unavailable storage implementation MUST fail startup.

#### Scenario: unknown storage plugin
- **WHEN** config selects a storage implementation that is not compiled in
- **THEN** startup fails with a typed unavailable-capability error
- **AND** no store or listener is opened

### Requirement: Storage plugs open independent namespaces

The storage plugin MUST open named namespaces (`core`, `board`, `superagent`, or
an explicitly declared plugin namespace). Each namespace MUST have its own
schema, migrations and file/schema identity. A namespace handle MUST NOT be used
to read or write another namespace's tables.

#### Scenario: core opens only core
- **WHEN** the core runtime starts
- **THEN** it opens the core namespace (catalog/registry plus tenant files)
- **AND** it does not open or migrate board/superagent tables

#### Scenario: board opens its own
- **WHEN** the board module is enabled
- **THEN** board opens its namespace through the storage plugin
- **AND** it does not receive the core catalog or a tenant-file handle

### Requirement: Plugin business rows never live in the host catalog

The core catalog/registry MUST contain only tenant routing, runtime and handoff
facts. Board and superagent business rows MUST live in their own namespaces.
The host MUST NOT expose `ControlDB()` (or an equivalent primary-handle escape
hatch) as a plugin storage API.

#### Scenario: superagent storage
- **WHEN** the superagent module is assembled
- **THEN** its domain tables are opened from its own namespace
- **AND** no `superagent_*` table is read or written through the core catalog

### Requirement: No transaction spans namespaces

A transaction MUST belong to exactly one namespace. Code MUST NOT commit a
board row and a core row atomically. Cross-plugin work MUST go through the
plugin service interface; a failed cross-plugin operation MUST be reported as a
partial/unknown outcome rather than a distributed transaction.

#### Scenario: cross-namespace atomicity
- **WHEN** code tries to begin one transaction over board and core handles
- **THEN** the attempt is rejected by construction
- **AND** each namespace can commit independently

### Requirement: Storage adapters are in-process

Storage adapters MUST run in the kernel/daemon process and be invoked directly,
not over a per-query RPC. A process-isolated plugin that needs durable storage
MUST own its namespace and open it directly through the storage plugin; the
kernel MUST NOT proxy its SQL.

#### Scenario: process plugin storage
- **WHEN** a plugin runs as a separate process and declares a storage namespace
- **THEN** it opens that namespace itself
- **AND** kernel queries are not forwarded as per-row RPC

### Requirement: Capabilities and migrations are per namespace

Each namespace MUST report its own capabilities and own its migration ledger.
A module requiring a missing capability MUST fail startup. SQLite namespaces
MUST report durable/migrations true, cross-process leases and listen/notify
false; PostgreSQL namespaces MAY report the full set. There MUST be no silent
backend or capability fallback.

#### Scenario: capability mismatch
- **WHEN** a namespace requiring cross-process leases is opened on SQLite
- **THEN** startup fails with `ErrUnsupported`
- **AND** no lease is simulated by polling
# plugin-storage delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Storage is a static plugin capability

`storage` MUST be a statically linked plugin capability with the SQLite implementation (issue #749 removed the PostgreSQL implementation). The selected implementation MUST be chosen by the layered config, not by a DSN scheme fallback or a runtime code load. An unknown or unavailable storage implementation MUST fail startup.

#### Scenario: unknown storage plugin
- **WHEN** config selects a storage implementation that is not compiled in
- **THEN** startup fails with a typed unavailable-capability error
- **AND** no store or listener is opened

### Requirement: Capabilities and migrations are per namespace

Each namespace MUST report its own capabilities and own its migration ledger. A module requiring a missing capability MUST fail startup. SQLite namespaces MUST report durable/migrations true, cross-process leases and listen/notify false. There MUST be no silent backend or capability fallback.

#### Scenario: capability mismatch
- **WHEN** a namespace requiring cross-process leases is opened on SQLite
- **THEN** startup fails with `ErrUnsupported`
- **AND** no lease is simulated by polling

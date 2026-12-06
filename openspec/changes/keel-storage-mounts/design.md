# Design: keel-storage-mounts

## Context

See `proposal.md` for motivation. Current constraints that shape the design:

- `store.Open` opens exactly one adapter (`postgres|sqlite`) and `store.Store` is a core-domain
  monolith. Board/superagent/plugin storage are separate adapters with their own backend,
  DSN/path and migration ledgers.
- Cross-table transactions (event append, checkpoint save), global run claim/lease scans and
  identity/auth lookups assume one core store. Splitting tenants across stores would make
  those operations cross-mount and is therefore out of scope.
- PostgreSQL RLS gives database-enforced tenant isolation. SQLite uses one file per tenant,
  `tenant_meta`, guard triggers and a per-file `BEGIN IMMEDIATE` transaction.
- The release currently builds three variants and embeds/downloads a PostgreSQL runtime.

## Goals / Non-Goals

**Goals**

- One product binary with SQLite always compiled and embedded; no PostgreSQL server binary.
- Multiple named mounts of different engines can be configured and opened together.
- A data domain (`core`, `board`, `superagent`, `plugins`) resolves to exactly one mount.
- Operators can list engines/mounts, probe health and change non-core bindings; changes are
  auditable and clearly marked restart-required.
- SQLite is a first-class default: the desktop/offline path needs no network and no PG process.

**Non-Goals**

- Tenant sharding across mounts, cross-mount transactions, or a distributed run queue.
- Runtime mount CRUD from the UI; mount definitions are infrastructure config.
- Hot rebinding of a running module.
- Cross-engine data migration or schema translation.
- Moving CAS/blob bytes into a mount; mounts cover database namespaces only.
- Dynamic/plugin-provided engines.

## Decisions

### D1. Engine → Mount → Binding, not a global backend switch

- **Engine** is a compiled-in factory with a descriptor (kind, display name, version,
  capabilities, settings fields). v1: `sqlite`, `postgres`.
- **Mount** is a named configured instance. Name is unique per project config and validated
  `^[a-z][a-z0-9-]{0,31}$`. It owns a location and exposes up to four namespaces.
- **Binding** maps a scope to a mount. `core` is fixed to `storage.core_mount`; the other scopes
  default to core and may be rebound via CLI/UI.
- Alternative considered: one globally selected backend (today’s model). Rejected because it
  cannot express “local SQLite for core, external PG for board” or list multiple storage
  modules.
- Alternative considered: mount per tenant. Rejected for v1 because global run claim/lease,
  cross-table transactions and identity scans assume one core store; a half-implemented
  sharding layer would be worse than an explicit non-goal. The schema keeps the mount
  dimension open for a later change.

### D2. Mount definitions are config-only; bindings live in the core store

- `[[storage.mounts]]` in layered TOML is the only source of mount definitions. This keeps
  infrastructure reproducible and avoids storing DSNs in a database.
- Bindings are product state and live in the core store (`storage_bindings`), so CLI/UI can
  change them without rewriting TOML. The first boot inserts defaults (all scopes → core).
- `storage_meta` stores `core_mount` and `core_identity` (hash of SQLite control path or
  PG DSN+schema). If the configured core mount name/identity changes, startup fails instead of
  silently opening an empty database.
- Alternative considered: runtime-managed mount registry with encrypted DSNs. Rejected for v1:
  double source of truth, secret rotation/loss complexity, and the current requirement is
  “configure multiple mounts, list/select”, not “mount from the UI”.

### D3. Namespaces are derived from the mount location, with explicit overrides

- SQLite: control file `path`; tenants `<path>.tenants`; board `<base>/<stem>.board.db`;
  superagent `<base>/<stem>.superagent.db`; plugins `<base>/<stem>.plugins/<id>.db`.
- PostgreSQL: core `schema` (default `public`); board `<schema>_board`; superagent
  `<schema>_superagent`; plugins `<schema>_plugin_<id>`.
- `namespaces` overrides allow adopting an existing board/superagent schema or file without a
  data move.
- Each namespace owns its migration ledger. A missing/foreign/newer ledger fails closed.
- Alternative considered: one file/schema per mount for all domains. Rejected because it
  couples board/superagent migrations to core and loses the existing isolation.

### D4. `store.Store` stays a per-mount core handle

- `store.Open` remains the core adapter constructor; engines call it with an explicit
  `Backend` and `MountName`.
- `storagemount.Manager` caches one core `*store.Store` per mount that has the core namespace
  opened, and opens board/superagent/plugin namespaces through the existing
  `boardintegration`/`pluginstorage` constructors using the mount layout.
- `internal/handoff`, `internal/kernel`, `internal/placement` keep using the core store;
  they do not learn about mounts.
- Alternative considered: turn `Store` into a router over mounts. Rejected: it would require
  duplicating or rewriting hundreds of methods and would obscure which store a transaction
  belongs to.

### D5. SQLite is always compiled; PostgreSQL client stays

- Remove the `sqlite`, `keel_board_sqlite` and `keel_lite` build tags. modernc is linked in
  every build; `go build ./cmd/keel` is the release build.
- Keep pgx for the `postgres` engine. Remove only the embedded/downloaded PostgreSQL server
  binary and its runtime commands.
- v1 keeps modernc as the driver: it already satisfies the authorizer, WAL, fail-closed and
  error-code conformance suite. A `ncruces/go-sqlite3` bake-off is allowed behind the same
  adapter; it must pass full conformance and improve p95 by ≥25% to replace modernc.
  `liustack` is rejected because it binds `$N` by appearance order (113 out-of-order literals
  in store SQL); no SQL-rewrite compatibility layer.

### D6. Bindings are restart-required

- The API/CLI writes the binding and returns `restart_required=true`. The running process
  keeps its opened namespaces; the UI shows a banner. This is honest and avoids a half-open
  module graph.
- Alternative considered: hot reopen. Rejected for v1 because board/superagent wiring owns
  background workers and in-flight requests; a clean restart is the only provably consistent
  transition.

### D7. UI reads the same server model; no client-side storage logic

- `Settings › Storage` renders engines, mounts, health and bindings from
  `/v1/storage/*`. Engine settings are described by the server descriptor, not hard-coded
  client forms.
- Mount creation is a TOML snippet + copy; the UI does not write config.
- SSE (`/v1/storage/events`) pushes health and binding changes so the page does not poll.

## Risks / Trade-offs

- [Core mount misconfiguration prevents startup] → validate before opening; typed errors name
  the mount/key; `core_identity` prevents silently opening a fresh DB.
- [SQLite is single-process for leases] → capability is reported false; docs say use one serve
  process per SQLite mount; PostgreSQL mount provides cross-process leases.
- [Binding changes need a restart] → explicit `restart_required` and UI banner; no silent
  partial switch.
- [Namespace overrides can point two domains at the same schema/file] → validate uniqueness
  within a mount; refuse collisions before opening.
- [Removing a mount from config while it is still bound] → startup fails with “mount X is
  bound but not configured”; operator must rebind or restore the mount.
- [Old installs cannot update in place] → release notes and installer errors state that
  `keel-full`/`keel-lite` installs must be reinstalled; no compatibility shim.
- [SQLite parity work expands] → gate on the capability decision table; every remaining
  `accepted-501` is either implemented or explicitly retained with a reason.

## Migration Plan

1. Land engine/mount skeleton and config; old storage keys are rejected with a copy-paste
   example.
2. Switch `keel start`/`install`/release to the single SQLite binary; remove PG runtime.
3. Move board/superagent/plugins to bindings; default all to core so a one-mount deployment
   behaves like today.
4. Add SQLite parity and benchmarks; then UI/API/CLI.
5. Rewrite docs/specs and cut a release candidate. No automatic data migration.

Rollback: each slice is a normal revert; data compatibility is append-only per engine. The
release is a breaking version; rolling back after the new binary has written a newer schema
requires restoring a backup, not running an older binary against the new schema.

## Open Questions

None that change the specs or task breakdown. The SQLite driver choice is a gated
implementation decision (D5), not a product decision.

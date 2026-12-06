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
- A data domain (`core`, `board`, `superagent`) resolves to exactly one mount. Plugin data
  namespaces follow the mount of their owning module (board/superagent) or core; `plugins`
  is not a separate binding in v1.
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
- A separate `plugins` binding; plugin data follows the owning module's mount.
- `cmd/runtime` / Docker moving to the mount model; it stays a PostgreSQL-only container
  runtime.

## Decisions

### D1. Engine → Mount → Binding, not a global backend switch

- **Engine** is a compiled-in factory with a descriptor (kind, display name, version,
  capabilities, settings fields). v1: `sqlite`, `postgres`.
- **Mount** is a named configured instance. Name is unique per project config and validated
  `^[a-z][a-z0-9-]{0,31}$`. It owns a location and exposes up to three namespaces
  (`core`, `board`, `superagent`); plugin data follows its owning module's mount.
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
  change them without rewriting TOML. The first boot inserts defaults (core/board/superagent →
  core). A single global `bindings_revision` in `storage_meta` is the compare-and-swap value.
- `storage_meta` also stores a random `deployment_id`. A library-external anchor
  (`storage-identity.json`, default `<project>/.keel/` or `$KEEL_HOME/` for `keel start`)
  records the same UUID, the core mount name and a non-secret canonical location hash.
  Startup refuses when the anchor and the core database disagree, or when an anchor exists
  but the core database is empty. This catches the one case an in-database identity cannot:
  pointing core at a fresh empty database. `keel storage reset-core` is the explicit,
  backed-up reset path; there is no silent re-init.
- Alternative considered: runtime-managed mount registry with encrypted DSNs. Rejected for v1:
  double source of truth, secret rotation/loss complexity, and the current requirement is
  “configure multiple mounts, list/select”, not “mount from the UI”.

### D3. Namespaces are derived from the mount location, with explicit overrides

- SQLite: control file `path`; tenants `<path>.tenants`; board `<base>/<stem>.board.db`;
  superagent `<base>/<stem>.superagent.db`. Plugin data namespaces are opened by
  `pluginstorage` under the owning module's mount; they are not a separate binding.
- PostgreSQL: core `schema` (default `public`); board `<schema>_board`; superagent
  `<schema>_superagent`; plugin schemas are owned by the module's `pluginstorage` namespace.
- `namespaces` overrides allow adopting an existing board/superagent schema or file without a
  data move. There is no `plugins` override in v1.
- Each namespace owns its migration ledger. A missing/foreign/newer ledger fails closed.
- Two mounts MUST NOT resolve to the same `(engine, canonical location, schema)`; this is
  checked across the whole config, not just within one mount.
- Alternative considered: one file/schema per mount for all domains. Rejected because it
  couples board/superagent migrations to core and loses the existing isolation.

### D4. `store.Store` stays a per-mount core handle

- `store.Open` remains the core adapter constructor; engines call it with an explicit
  `Backend` and `MountName`.
- `storagemount.Manager` owns exactly one core `*store.Store` (the core mount). It opens
  board/superagent namespaces through the existing `boardintegration`/`pluginstorage`
  constructors using the bound mount's layout. A non-core mount used only by board never
  gets a `store.Store`; it only gets the namespace it was bound for.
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

### D6. Bindings are restart-required and do not move data

- The API/CLI writes the binding and returns `restart_required=true`. The running process
  keeps its opened namespaces; the UI shows a banner. This is honest and avoids a half-open
  module graph.
- A rebind changes which namespace future opens use; it does not copy, move or delete the old
  namespace. The UI MUST say this before saving and MUST warn when the target namespace is
  empty. The old data remains on disk for rollback.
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
  the mount/key; the out-of-band `storage-identity.json` anchor + in-database random
  `deployment_id` prevents silently opening a fresh DB; `keel storage reset-core` is the only
  explicit reset path.
- [SQLite is single-process for leases] → capability is reported false; docs say use one serve
  process per SQLite mount; PostgreSQL mount provides cross-process leases.
- [Binding changes need a restart] → explicit `restart_required` and UI banner; no silent
  partial switch. A rebind never copies data; the UI warns when the target is empty and keeps
  the old namespace on disk.
- [Namespace overrides can point two domains at the same schema/file] → validate uniqueness
  within a mount and across mounts for `(engine, canonical location, schema)`; refuse
  collisions before opening.
- [Probe has side effects] → probes are read-only (stat/DSN parse/TCP ping); they MUST NOT
  create or migrate an unbound namespace.
- [Removing a mount from config while it is still bound] → startup fails with “mount X is
  bound but not configured”; a stale binding for a disabled module is ignored with a warning.
- [Old installs cannot update in place] → release notes and the new installer detect
  `keel-full`/`keel-lite`/legacy PG directories and tell the operator to reinstall; no
  compatibility shim.
- [SQLite parity work expands] → gate on the capability decision table; every remaining
  `accepted-501` is either implemented or explicitly retained with a reason. Land parity
  before making SQLite the default in `keel start`/release.

## Migration Plan

1. Land engine/mount skeleton and config behind an internal adapter: new `Storage` options
   are mapped onto the existing runtime fields so every intermediate commit builds and tests.
   Old user-facing storage keys are rejected with a copy-paste example.
2. Move core serve/admin/start to the mount manager; board/superagent keep their current
   wiring until the binding slice, then move and delete the old fields.
3. Close SQLite parity gaps and land benchmarks **before** switching the desktop default.
4. Switch `keel start`/`install`/release to the single SQLite binary; remove PG runtime.
5. Rewrite docs/specs and cut a release candidate.

Data mapping (documented in `docs/STORAGE-MOUNTS.md`): old SQLite control/tenants are adopted
by pointing `path` at the control file; old board/superagent SQLite files or PG schemas are
adopted with `namespaces` overrides; an old `$KEEL_HOME/dev-pg` directory is detected and the
operator is told to use an external PostgreSQL mount or start fresh. A backup of control,
tenant, board and superagent files MUST be taken and a restore exercised before the first new
binary runs.

Rollback: each slice is a normal revert; data compatibility is append-only per engine. The
release is a breaking version; rolling back after the new binary has written a newer schema
requires restoring a backup, not running an older binary against the new schema.

## Open Questions

None that change the specs or task breakdown. The SQLite driver choice is a gated
implementation decision (D5), not a product decision.

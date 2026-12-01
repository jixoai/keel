# Proposal: keel-plugin-runtime

## Why

Keel already has the static plugin contract (`pluginregistry`), a supervised
process host (`pluginhost`), and per-call idempotency (`IdempotencyStore`,
`ErrOutcomeUnknown`, `Resolve`). What it does not have is the product path that
turns `[[plugins]]` configuration into a running assembly, or a durable
host-side task record for mutating plugin actions. Today `cmd/keel` constructs
neither `pluginregistry` nor `pluginhost`, so no product action can reach a
static process plugin.

`keel-storage-dialects` 4.1 requires that every mutating plugin action is a DB
task with state, lease, idempotency and explicit unknown-outcome semantics. A
task table without a dispatcher and reclaimer would be an unused claim; the
dispatcher belongs with the assembly that actually runs process plugins. This
change owns both, and 4.1 is transferred here rather than checked in the
storage change.

## What Changes

### 1. Static process plugin assembly

- Add an explicit `[[plugins]]` configuration block: plugin ID, absolute
  executable path, version, declared capabilities, arguments, environment and
  data namespace. No PATH lookup and no runtime code loading; a shared library
  is refused with `pluginregistry.ErrRuntimeCodeLoading`.
- Build one registry from configuration at startup, refusing duplicate IDs or
  duplicate capability providers before any process starts.
- Start configured process plugins through `pluginhost.Supervisor` in
  `keel serve`, expose readiness/health, and drain them on shutdown.
- Keep process plugins alive across a kernel-only restart where the platform
  supports descriptor/handoff semantics; otherwise use the documented bounded
  rebind path.

### 2. Durable plugin action tasks

- Every mutating action routed to a static plugin (in-process or process) is a durable task:
  `pending → running (leased) → succeeded | failed | unknown`.
- Enqueue is idempotent by `(tenant, plugin, method, idempotency_key)`;
  duplicate enqueue returns the existing task.
- The dispatcher claims with a bounded lease, renews while executing, and
  records the plugin's stored result. A crashed kernel or expired lease moves
  the task to `unknown`; `Resolve(method, key)` settles it, never silently
  retries a non-idempotent action.
- A startup reclaimer recovers expired leases and reports unknown outcomes.
- External services (MCP pools, BU/CU, SSE fan-out) keep only ephemeral
  connection state and never write Keel's primary DB.

### 3. Storage and API surface

- One schema migration per dialect for the task table; both PostgreSQL and
  SQLite are first-class, and a missing capability is a typed refusal, not a
  silent in-memory fallback.
- A narrow API for enqueue/status/resolve, owner-gated and tenant-scoped.
- The action payload and result are bounded JSON; secrets are never persisted
  in task rows.

## Capabilities

### New Capabilities

- `plugin-runtime`: static process plugin assembly, configuration, lifecycle
  and restart survival.
- `plugin-action-tasks`: durable task state machine, leases, idempotency and
  unknown-outcome resolution.

### Modified Capabilities

None. The existing storage, plugin metadata and project-root contracts are
unchanged.

## Impact

- `internal/pluginregistry`, `internal/pluginhost`, new `internal/pluginaction`
- `cmd/keel`: config loading, serve assembly, shutdown/drain, API wiring
- `internal/store` + `sqliteadapter` + `pgadapter`: task table and migrations
- `internal/deploymentconfig`, `keel.toml` schema
- `docs/PLUGINS.md`, `docs/SQLITE.md`, `docs/RUNBOOK.md`
- Tests: PG and SQLite, crash/restart, concurrent claim, Windows compile

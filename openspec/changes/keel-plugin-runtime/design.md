# Design: keel-plugin-runtime

## 1. Assembly

`[[plugins]]` is compiled-in configuration, not discovery:

```toml
[[plugins]]
id = "com.example.search"
version = "1.4.0"
executable = "/opt/keel/plugins/search"
capabilities = ["search.query", "search.index"]
args = ["--mode", "serve"]
data_namespace = "com.example.search"
env = { LOG_LEVEL = "info" }
```

- The executable MUST be an absolute path; PATH lookup is refused. The config
  loader resolves relative paths against the config file directory only when
  they are explicitly written as relative, then freezes the absolute path.
- A shared library / bundle suffix is refused with
  `pluginregistry.ErrRuntimeCodeLoading`. There is no `plugin.Open`, no
  downloaded code and no runtime loader.
- The registry is built once at startup. Duplicate IDs and duplicate
  `(capability, implementation)` pairs fail closed before any child starts.
- The daemon owns `pluginhost.Supervisor` (start, lock, restart policy, Stop).
  The kernel process uses a dial-only `pluginhost.Session`; on a kernel-only
  restart the child keeps listening and the new kernel re-dials. `Detach` is
  used when ownership moves. This is the existing `pluginhost` contract, not a
  new lifecycle.
- Readiness is the handshake plus the supervisor's running state. A plugin that
  fails its handshake is not routable and its declared capabilities are not
  registered in the product graph.
- Shutdown drains in-flight dispatches for a bounded period, then `Stop`s the
  process. A kernel-only restart closes sessions without stopping children.

## 2. Task model

Table `plugin_action_tasks` (tenant schema, both dialects):

| Column | Notes |
|---|---|
| `id` | UUIDv7, primary key |
| `tenant_id` | tenant scope, never cross-tenant |
| `plugin_id`, `method` | routing identity |
| `idempotency_key` | host-generated per logical action |
| `payload` | bounded JSON (256 KiB max) |
| `state` | `pending`, `running`, `succeeded`, `failed`, `unknown` |
| `attempts` | claim count |
| `lease_owner`, `lease_expires_at` | one active dispatcher |
| `result`, `error_code`, `error_message` | settled outcome |
| `created_at`, `updated_at`, `settled_at` | audit |

- Unique `(tenant_id, plugin_id, method, idempotency_key)`. Re-enqueue returns
  the existing row, including a settled outcome.
- The payload fingerprint is stored (SHA-256); reusing a key with a different
  payload is `ErrIdempotencyConflict`, matching `pluginhost`.
- Claim: `pending` → `running` only if `lease_expires_at` is null or past.
  PostgreSQL uses `FOR UPDATE SKIP LOCKED`; SQLite uses `BEGIN IMMEDIATE` under
  the existing per-file write coordinator. A lost race returns no task, never a
  second owner.
- Renewal extends the lease while the call is in flight. A dispatcher that
  cannot renew stops treating the task as owned.
- Settle: `running` → `succeeded`/`failed` with the stored result or typed
  error. A late settle from a stale lease is refused.
- Lease expiry or kernel restart: `running` → `unknown` (never directly back to
  `pending`). The startup reclaimer performs this transition and records the
  previous owner for audit.
- `unknown` is settled by `Resolve(plugin, method, key)`:
  - plugin has a stored outcome → `succeeded`/`failed`;
  - plugin has no record and the action is declared retry-safe → `pending`;
  - otherwise → `failed` with `outcome_unknown`. A non-idempotent action is
    never silently retried.

## 3. Dispatch path

1. Host validates the caller, tenant and payload; computes the idempotency key
   from the logical action (or accepts an explicit key).
2. `Enqueue` persists the task and returns its ID. Enqueue never performs
   plugin I/O.
3. The dispatcher claims a task, dials the plugin session, and calls
   `Client.Call` with the task ID as the plugin idempotency key.
4. Success/failure settles the row. `ErrOutcomeUnknown` moves the row to
   `unknown`; the caller may `Resolve` immediately or leave it for the
   reclaimer/operator.
5. A task is never executed by an HTTP handler inline. Handlers expose
   enqueue/status/resolve; the worker owns execution.

External services (MCP connection pool, BU/CU bridges, SSE hub) keep only
ephemeral connection state in memory. They may enqueue tasks, but they never
write session/event/task tables directly.

## 4. Storage and API

- `internal/pluginaction` defines the task domain, store interface and
  dispatcher. PostgreSQL and SQLite adapters implement the same interface.
- SQLite stores the table in the tenant file, so tenant isolation matches the
  rest of the tenant schema. Control-level plugin inventory stays in the
  control DB; action tasks are tenant data.
- API: `POST /v1/plugins/{id}/actions` (enqueue), `GET
  /v1/plugin-actions/{task}` (status), `POST /v1/plugin-actions/{task}/resolve`.
  Owner-gated; tenant from the request identity, never from the body.
- Errors are typed: `ErrUnknownPlugin`, `ErrCapabilityNotDeclared`,
  `ErrIdempotencyConflict`, `ErrNotOwned`, `ErrOutcomeUnknown`,
  `ErrPayloadTooLarge`.
- A SQLite build without a required capability (for example cross-process
  leases) fails with `ErrUnsupported` before enqueue; it never falls back to a
  process-local queue.

## 5. Restart and recovery

- Daemon restart: supervisor reattaches or restarts children; kernel restart:
  dial-only sessions re-handshake; durable task rows are untouched.
- Kernel crash with a task `running`: on next start the reclaimer marks it
  `unknown`. The plugin's durable idempotency store is the source of truth for
  whether the action happened; `Resolve` settles it.
- A task stuck `pending` beyond its retry budget is failed with
  `attempts_exhausted`; it is never dropped silently.
- Shutdown order: stop accepting new enqueues, drain dispatches, detach/stop
  children, close DB. The drain timeout is bounded and reported.

## 6. Boundaries

- Static only: no dynamic code loading, no plugin marketplace install at
  runtime, no downloaded executables. Distribution may copy files, but a new
  executable requires a kernel rebuild/restart.
- The task table is not a general workflow engine: no cron, no fan-out DAG, no
  arbitrary shell. It is the durable envelope for one mutating plugin call.
- Windows real-machine verification remains with the Owner; this change keeps
  Windows compiling and uses the documented loopback/TCP transport.
- This change owns `keel-storage-dialects` 4.1. That task is checked as
  "transferred", not implemented there.

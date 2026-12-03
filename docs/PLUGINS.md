# Static process plugins and durable actions

Keel assembles process plugins only from explicit `[[plugins]]` configuration.
There is no discovery, no PATH lookup, no `plugin.Open`, no downloaded code and
no runtime loader: adding or replacing a plugin binary requires a configuration
change and a kernel restart. A shared library (`.so`, `.dylib`, `.dll`,
`.bundle`, `.sl`, `.o`, `.a`, `.wasm`) is refused with
`pluginregistry.ErrRuntimeCodeLoading`.

## Configuration

```toml
[[plugins]]
id = "com.example.search"
version = "1.4.0"
executable = "/opt/keel/plugins/search"   # absolute, or relative to this file
capabilities = ["search.query", "search.index"]
args = ["--mode", "serve"]
data_namespace = "com.example.search"
env = { LOG_LEVEL = "info" }
enabled = true                             # default true
# runtime = "process"                      # optional; inferred from executable
```

- `id`, `version`, `executable` and `capabilities` are required for a process
  plugin. `version` must be strict semver; the handshake must report it exactly.
- A relative `executable` is resolved against the file that declared it and then
  frozen as an absolute path. A missing, non-absolute, non-executable,
  group/world-writable or shared-library path fails startup before any child is
  spawned.
- `data_namespace` is passed to the child as `KEEL_PLUGIN_DATA_NAMESPACE`
  (default: the plugin id). The plugin owns the mapping to its own storage.
- `env` is appended to the supervisor's allowlisted environment. It cannot
  override the `KEEL_PLUGIN_*` handshake variables.
- Unknown TOML keys are rejected by the strict decoder.
- Duplicate ids, duplicate `(capability, implementation)` providers and a
  relative/missing executable fail the assembly before any child starts.

The stable runtime directory (socket, token, lock, `plugin.log`) is
`KEEL_PLUGIN_STATE_DIR`, else `$KEEL_HOME/plugin-state`, else
`~/.keel/plugin-state`, else `<project>/.keel/plugin-state`. Every base is
scoped by `<tenant-id>/<project-home-hash>`: a daemon with several projects
never shares a socket/token/lock directory, and `keel daemon` refuses two
projects that resolve to one scope. It must survive a kernel restart; the next
kernel re-dials the live child from it. The `KEEL_PLUGIN_*` environment
namespace is reserved for the supervisor handshake and is refused in `env`.

## Lifecycle and readiness

`keel serve` starts each enabled process plugin through a daemon-owned
`pluginhost.Supervisor` (start, ownership lock, restart policy, Stop). The
serving kernel talks to the child through a separate dial-only
`pluginhost.Session`, so:

- a kernel-only restart closes sessions and re-dials the same child; the child
  PID is unchanged;
- a full daemon shutdown drains in-flight action dispatches, closes sessions,
  then `Stop`s the child within the bounded shutdown timeout;
- a plugin whose handshake fails (id, version, capabilities, PID) is never
  routable and is reported `ready=false` with `last_error`;
- a plugin that dies is restarted according to the supervisor policy; while it
  is stopped/restarting its capabilities are declaration only.

`GET /v1/plugins` (and the compiled-in snapshot) carries a `static` array with
`id`, `version`, `state`, `ready`, `pid`, `restarts`, `capabilities`,
`last_error`. Only `ready=true` means the child completed the handshake.

## Durable action tasks

Every mutating action routed to a static plugin is a durable tenant task:

```
pending → running (leased) → succeeded | failed | unknown
```

Enqueue is idempotent by `(tenant_id, plugin_id, method, idempotency_key)`.
A duplicate with the same canonical payload and fingerprint returns the existing
task (including a settled outcome). Reusing the key with a different payload is
`ErrIdempotencyConflict`; the existing row is unchanged. The payload is bounded
JSON (256 KiB) and the task row carries only the payload, its SHA-256 and the
result — callers must not put credentials in an action payload; this path has no
secret-resolution step.

The dispatcher claims one task with a bounded lease, renews it while the plugin
call is in flight, and settles the row. PostgreSQL claims with `FOR UPDATE SKIP
LOCKED`; SQLite claims under `BEGIN IMMEDIATE` on the tenant file. A second
dispatcher receives no task. A settle/renew from a stale or expired lease is
refused.

### Unknown outcomes

`pluginhost` returns `ErrOutcomeUnknown` when a request was sent but its
completion cannot be established (disconnect, timeout, plugin crash). That task
enters `unknown`; it is never retried automatically.

Startup recovery marks every `running` row `unknown` (a restarted kernel has no
live dispatcher, so a lease inside its 30s window is not a live owner) and
records the previous owner. A periodic pass then expires dead leases found
after startup. The serving graph assumes **one dispatcher per tenant**: a
second live kernel on the same tenant must not run the action dispatcher, or
its startup pass would treat the first kernel's live rows as stale. `POST /v1/plugin-actions/{task}/resolve` then consults the
plugin's own durable idempotency record (keyed by the task id the dispatcher
used):

| Plugin record | `retry_safe` | Result |
|---|---|---|
| stored success | any | `succeeded` with the stored result |
| stored known failure | any | `failed` (`plugin_error`) |
| no record | true, attempts < budget | `pending` (dispatcher may retry) |
| no record | true, attempts ≥ budget | `failed` (`attempts_exhausted`) |
| no record | false | `failed` (`outcome_unknown`) |

A non-idempotent action is therefore never silently re-executed. A task that
cannot be resolved because the plugin is still unreachable stays `unknown` and
is reported as deferred by the reclaimer.

## API

Permission-gated with `plugin.invoke` for the two writes and `plugin.read`
for the status read (the `plugin.invoke` key is the high-risk owner-level
authority; there is no separate account-owner relation on this tenant-global
surface). The tenant is the request identity, never the body:

```text
POST /v1/plugins/{id}/actions
  {"method":"search.index","capability":"search.index",
   "payload":{...},"idempotencyKey":"...","retrySafe":true}
  → 202 created / 200 idempotent replay

GET  /v1/plugin-actions/{task}          → task state/result
POST /v1/plugin-actions/{task}/resolve  → 200 settled / 202 still unknown
```

Typed errors: unknown plugin or task → 404, capability not declared / invalid
task → 400, payload too large → 413, idempotency conflict or non-resolvable
state → 409, plugin unavailable → 503. A deployment with no static process
plugin leaves the routes at 503 and reports `plugins.actions=false` /
`plugins.static=false` in `GET /v1/capabilities`.

## Storage matrix

| Contract | PostgreSQL | SQLite |
|---|---|---|
| registry/assembly | yes | yes |
| process supervisor + dial-only session | yes | yes |
| `plugin_action_tasks` | `schema.sql`, RLS policy | tenant schema v15 |
| single-winner claim | `FOR UPDATE SKIP LOCKED` | one `BEGIN IMMEDIATE` tenant-file transaction |
| durable leases | yes | yes (writer lock is cross-process) |
| missing backend/capability | typed `ErrUnsupported`, no in-memory fallback | typed `ErrUnsupported`, no in-memory fallback |

External services (MCP connection pools, BU/CU bridges, the SSE fan-out hub)
keep only ephemeral in-memory connection state. A mutating operation from one of
them enqueues an action; it never writes session/event/task rows and never calls
the plugin itself. The dispatcher performs the call.

## Verification

```bash
go build ./...
go build -tags sqlite ./...
go test ./internal/pluginassembly ./internal/pluginaction/... ./internal/store ./internal/store/sqliteadapter ./internal/harnessapi ./cmd/keel
go test -tags sqlite ./internal/pluginaction/... ./internal/store
go test -race ./internal/pluginassembly ./internal/pluginaction
```

`KEEL_TEST_DSN` enables the PostgreSQL store parity test; SQLite runs always.

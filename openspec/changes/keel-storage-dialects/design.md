# Design: keel-storage-dialects

## 1. Problem

`internal/store` is a PostgreSQL package: 81 files, ~20k lines and 279 methods
on `*Store`; 34 files import `pgx`, 66 sites compare `pgx.ErrNoRows`, and
several exported methods take `pgx.Tx`, `pgx.Row` or `*pgxpool.Conn`. Other
packages (`placement`, `kernel.PG`, `superagentstore`, `pluginstore/pg`,
`fileplugin`, `handoff`, `boardintegration`) also accept `*pgxpool.Pool`.
Selecting SQLite therefore cannot be a driver swap; it needs a real contract
and a phased migration.

Board already has a domain storage boundary (`storage.Capabilities` plus
`store`/`syncstore`/`audit`/`automation`/`log` interfaces) and a PostgreSQL
adapter. Superagent already consumes the board service rather than its tables.
The missing part is SQLite plus the same contract discipline in the Keel core.

## 2. Architecture

### 2.1 Two layers, not one

1. **Core low-level contract** (`internal/store/storage` or an internal
   `driver` package):
   - `DB`: `Query`, `QueryRow`, `Exec`, `Begin`, `Acquire`, `Ping`, `Close`,
     `Capabilities`.
   - `Tx`: the same query/exec surface plus `Commit`/`Rollback`.
   - `Conn`: a checked-out connection that can `Begin` and be released.
   - `Rows`/`Row`: `Next`/`Scan`/`Err`/`Close` and `Scan`.
   - `Result`: `RowsAffected`.
   - `ErrNotFound`, `ErrConflict`, `ErrTransient`, `ErrUnsupported` as the only
     errors callers inspect.
   The existing `Store` keeps its public method surface and uses these
   interfaces internally. Its SQL remains one place per method, but every
   query passes through the adapter's dialect hook.

2. **Domain storage interfaces** (board): the existing
   `store`/`syncstore`/`audit`/`automation`/`log` interfaces stay the board
   contract. The board plugin selects an adapter; superagent consumes the
   board service. The core low-level contract is not imported by board;
   board's adapter may use it internally if the two modules share a package,
   or keep its own thin SQL layer.

### 2.2 Dialect hook

Each adapter supplies:
- `Prepare(sql string) string`: placeholder rewrite (SQLite accepts `$n`
  positionally by number, so placeholders may pass through), type-cast removal,
  function translation and unsupported-clause rejection.
- `Classify(error) error`: map driver errors to the normalized taxonomy.
- `Migrate(ctx, DB) error`: adapter-owned schema.
- `Capabilities()`.

SQLite translation is deliberately explicit:
- `$n` placeholders pass through; `::jsonb`/`::json`/`::uuid` casts are removed;
  JSON stays TEXT.
- `now()` is a UDF returning Unix microseconds; time columns are INTEGER Unix
  microseconds (`_time_integer_format=unix_micro`, `_inttotime=1`) so ordering
  and round-trips match. A `now()` returning `time.Time` is not acceptable.
- `= ANY($n)` expands to an `IN` list (or `json_each`); array arguments are
  expanded by the adapter.
- `FOR UPDATE`/`FOR SHARE` and `SKIP LOCKED` are stripped only where the
  surrounding transaction is serialized; the capability gate owns the
  cross-process guarantee. They are rejected where the caller's semantics
  require row locking.
- `GREATEST`/`LEAST`, `starts_with`, `strpos`, `left` and similar PG functions
  are registered as small SQLite UDFs or rewritten.
- PostgreSQL JSON operators `@>`, `@?` and `?` are not portable; the affected
  queries use `json_each`/`json_type` or a projection table. `?` in particular
  is also the SQLite parameter marker, so it must never reach the driver
  untranslated.
- PostgreSQL advisory locks are replaced by a process/file lock for schema
  migration and are not advertised as cross-process leases.
- Any construct without a safe translation is rejected with a typed error and
  a failing conformance test, never silently accepted.

Verified on modernc.org/sqlite 1.63.0 / SQLite 3.54.1: UPSERT, `RETURNING`
(including UPDATE/DELETE), `INSERT…SELECT…ON CONFLICT`, row values, `FILTER`
and `row_number` work; `$n` binds by number; the JSON `?` operator does not.

### 2.3 Transactions and concurrency

- PostgreSQL keeps pgx transactions and RLS pools.
- SQLite uses `database/sql` with WAL for readers; every write transaction
  begins with `BEGIN IMMEDIATE`, so SQLite's writer lock serializes writers.
  `busy_timeout` bounds the wait and surfaces as `ErrTransient`.
- A SQLite deployment is single-process by default; `CrossProcessLeases=false`
  unless a tested lease implementation is added.

### 2.4 Tenancy

- PostgreSQL keeps RLS (`FORCE ROW LEVEL SECURITY`, non-owner role) as the
  second line of defence.
- SQLite has no RLS. Every supported SQLite query path includes an explicit
  `tenant_id` predicate derived from the store scope, and the conformance suite
  proves cross-tenant reads return no rows and cross-tenant writes affect zero
  rows. An operation that cannot prove the predicate is refused in SQLite.
- `tenancy-quotas` remains the spec for the isolation guarantee; the SQLite
  adapter records that its enforcement is application-level.

### 2.4.1 SQLite file layout and readiness (owner constraint, 2026-11-29)

- SQLite is multi-file by design: one control database (tenants/auth/catalog)
  plus one database per tenant/cell. It is not one global file and not one file
  per session. A tenant's session/event/checkpoint/task/plugin-task rows share
  that tenant file, so every supported transaction is atomic; no transaction
  spans files.
- Only the control database (and any already-active tenant database) is opened
  at boot. Tenant files open lazily through a bounded, reference-counted LRU
  that closes idle handles and never evicts a handle in use. Tenant handles are
  bounded to 1–2 connections and ~2 MiB page cache per connection.
- `schema_migrations` stores the version and SHA-256 checksum of each embedded
  migration; a missing/edited ledger or a newer/foreign schema is refused.
  `synchronous=OFF` is refused because it would falsify `Durable=true`.
- Readiness is the kernel-only target: control database open + schema version
  + HTTP listen. It must not block on MCP/skill/plugin discovery, tenant files
  or sidecars; those reconnect asynchronously.
- Durable plugin actions are database tasks (state/lease/idempotency/
  unknown-outcome) in the tenant file. External services hold only ephemeral
  state and never write the primary SQLite file. The first slice does not
  implement plugin execution, but the layout does not assume one shared file.

### 2.4.2 Runs, queue and leases on SQLite (tenant-local)

- The run row lives in the tenant file (`runs`), next to the session, event and
  task rows it must be atomic with. Times are INTEGER Unix microseconds; UUIDs
  are TEXT; `tenant_id` leads the primary key and every index. The schema
  mirrors PostgreSQL's run columns used by `internal/store/runs.go`,
  `resume.go`, `ready.go` and `supervision.go`: status, lease_until,
  owner/owner_epoch, attempts, cursor_seq, pending_input, last_error,
  created_at/updated_at, plus the placement FIFO key `queue_seq`.
- `maxAttempts` is not a column. PostgreSQL passes it per `FinishRun` call and
  never persists it; storing it would create a second, stale budget. `attempts`
  is the durable count and `expectedAttempts` fences a stale/zombie attempt.
- Every claim/lease transition (`ClaimRun`, `RenewLease`, `FinishRun`,
  `FinishRunAfter`, `RequeueRun`, `CancelQueuedRun`, `ParkRun`) is one
  `BEGIN IMMEDIATE` transaction on one tenant file. SQLite's writer lock
  serializes the authoritative predicate re-check and the update, so the
  implementation does not emulate `FOR UPDATE SKIP LOCKED` with an unsafe
  read-then-write.
- PostgreSQL's `ClaimRun`, `CountPendingRuns` and `ListSupervisorRuns` are
  global operator readers with no tenant predicate. SQLite has one file per
  tenant, so those three are explicit global scans: the control catalog names
  the initialized tenant files, each file is read separately, and no
  transaction spans files. Claim fairness is preserved by taking each file's
  oldest claimable row and merging by `(updated_at, tenant_id, session_id)`;
  the candidate read is only a hint and the claim re-verifies status/lease
  inside the write transaction. The lists are merged per file with a LIMIT and
  then sorted/truncated, which preserves the global top-N and keyset
  pagination.
- `CountPendingRuns` sums each initialized tenant file. A missing initialized
  tenant file is refused (data loss), not treated as an empty queue.
- Still `ErrUnsupported` in SQLite: the kernel's fenced lease authority on the
  session row, placement admission/promotion (the code that assigns
  `queue_seq` and enforces group fairness/slots), the supervisor's event-JSON
  counters (`ResumeAttemptCount`, `AutoResumeCount`, `EscalationCount`,
  `LatestSelection`), and blobs/task_events. A lite deployment can use the
  store run queue, but the full kernel/supervisor recovery loop is not claimed
  until those slices land.

### 2.5 Board and superagent

- Board plugin: `storage.Capabilities` is the only dialect knowledge. A
  `sqliteadapter` implements the existing board interfaces; `cmd/board` and
  the Keel board mount select `postgres` or `sqlite` explicitly and call
  `Capabilities.Require` for what they need.
- Superagent: unchanged dependency direction — it resolves the board service
  capability and never imports a board database package.
- Neither plugin silently falls back to memory.

## 3. Operating model (agreed with the owner)

- **No dynamic plugins.** Every plugin is static: compiled in or a fixed,
  supervised sidecar. There is no install/uninstall/hot-load path, so the plugin
  schema set is known at build time.
- **The kernel process is restartable.** Target SLO: kernel-only restart
  ≤1s with the database, gateway/SSE holder and sidecars staying up. Readiness
  means control DB open + HTTP listening; plugin discovery, MCP connections,
  skill scans and sidecar health checks run after readiness and never block it.
- **Durable work is a DB row.** A plugin action is a durable task with a state
  machine (`pending/leased/running/succeeded/failed/unknown/cancelled`), an
  idempotency key, lease owner/expiry and result/error. Kernel restart leaves
  the tasks in the DB; a new kernel reclaims expired leases. Backpressure is a
  bounded pending-task quota per tenant/plugin, not an unbounded queue count.
- **External services own only ephemeral state.** MCP's connection pool,
  browser/CU handles and SSE connections are rebuildable. The canonical task
  and result records live in the kernel DB. External services MUST NOT write
  the primary SQLite file; they receive tasks and return results through a
  stateless protocol, and the kernel persists them. This preserves SQLite's
  single-writer rule and avoids cross-process transactions.
- **Side effects are explicit.** Every mutating action carries an idempotency
  key. A process death after dispatch is reported as `ACTION_OUTCOME_UNKNOWN`
  and is never blindly replayed. The same rule applies to BU/CU, MCP and any
  future sidecar.
- **SQLite is multi-file, partitioned, not one global file.** Use a control DB
  (tenants/auth/catalog) plus one DB per tenant (or per cell for larger lite
  deployments); session/event/task/plugin-task rows for a tenant share that
  file so transactions stay atomic. Do NOT partition per session. Cross-file
  transactions are forbidden; cross-tenant admin reads use the control DB or a
  bounded fan-out. Blob bytes remain CAS files, not SQLite rows.
- **Boot is lazy.** Only the control DB and currently active tenant DBs are
  opened at startup; idle tenant files are closed by an LRU. A 1s restart budget
  includes DB open/version check and HTTP listen, not sidecar/MCP setup.

## 4. Phases and acceptance

### Phase 0 — Contract extraction (PG only, no behavior change)

- Add the low-level `DB/Tx/Rows/Row/Result` contract and a PostgreSQL adapter
  wrapping `pgxpool`.
- Refactor `internal/store` to use the contract; replace `*pgxpool.Pool` in
  `Store` fields, `pgx.ErrNoRows` comparisons and exported `pgx.Tx`/`pgx.Row`
  signatures where the contract can carry them.
- Keep `Pool()` only as a temporary PostgreSQL escape hatch with an explicit
  capability check; list and migrate its external callers in Phase 2.
- Acceptance: all existing PostgreSQL tests pass unchanged, including real-PG
  `cmd/keel`, `internal/harnessapi`, `internal/boardintegration`, placement and
  toolauth suites. No SQLite claim yet.

### Phase 1 — Board SQLite adapter

- Implement `sqliteadapter` in `keel-board`, migrations, WAL/busy/foreign keys,
  adapter-owned schema, capability reporting.
- Run `conformance.RunStorage` against memory, PostgreSQL and SQLite; add
  cross-tenant and concurrent-writer tests.
- `cmd/board` and the Keel board mount select the adapter explicitly; required
  capabilities are gated.
- Acceptance: board domain/sync/audit/automation tests pass on SQLite; PG
  suite stays green; a board-only SQLite smoke starts, writes, restarts.
- Keel mount scope: board-only. Keel identity/session/plugin-platform storage
  stays PostgreSQL. The SQLite adapter is linked with
  `-tags keel_board_sqlite`; the default PG binary does not grow past the
  4096 KiB gate. Core SQLite runtime claims remain Phase 2.

### Phase 2 — Core SQLite minimal runtime

- Add a SQLite schema for the tables needed by tenant, session, event,
  checkpoint, run, blob and task paths.
- Implement those `Store` methods on the SQLite adapter; every method either
  works with tenant predicates or returns `ErrUnsupported`.
- **Do not assume the full `cmd/runtime` graph is "minimal": it links 155
  distinct Store methods.** Define a narrower `keel-lite` service graph that
  omits MCP/harnessext/auth surfaces initially, then grow it; otherwise Phase 2
  silently expands into all of Phase 3.
- Replace the remaining external `*pgxpool.Pool` callers with contract ports or
  SQLite-capable implementations (placement, kernel PG log, superagentstore,
  pluginstore, fileplugin, handoff, boardintegration) in dependency order.
- Acceptance: a real `keel serve --store sqlite` (lite profile) starts without
  PostgreSQL, creates a session, appends events, writes/reads a board task,
  restarts, and passes cross-tenant tests. Record RSS; no "full parity" claim.
- Build the SQLite driver into a separate lite artifact/build tag: modernc adds
  about 4.64 MiB, which exceeds the existing 4 MiB binary-size gate. Do not
  raise the PG budget.

### Phase 3 — Feature parity and cleanup

- Auth/accounts/grants/quota/plugins/skills/MCP/superagent/board integration on
  SQLite, each with capability gates.
- Remove the PostgreSQL escape hatch from the public store API; callers use the
  contract only.
- Final gates: PG regression, SQLite conformance, Windows/macOS/Linux builds,
  memory evidence, docs/RUNBOOK, OpenSpec archive.

## 5. First PR-sized slice

Phase 0 only: the contract plus the PostgreSQL adapter. It is a mechanical
refactor with no user-visible behavior change and a clear green/red signal (the
entire existing PG suite). It also creates the compile-time boundary that makes
the SQLite work reviewable instead of a 20k-line rewrite in one commit.

## 6. Risks

- **Scale**: 279 methods and external pgx callers. The contract must be
  introduced incrementally; a big-bang SQLite rewrite is not acceptable.
- **Semantic gaps**: SQLite has no RLS, row locks, advisory locks or
  listen/notify. Capabilities must be truthful; unsupported assemblies fail
  closed. A single-process profile is the honest default.
- **SQL translation**: PG-specific SQL in core paths needs per-query review.
  The conformance suite must run the same domain scenarios on both backends,
  not just schema checks.
- **Data migration**: there is no implicit PG→SQLite migration. A deployment
  chooses its backend at initialization; crossing backends is an explicit
  export/import tool, not a silent path.
- **Board/module boundary**: board and Keel are separate Go modules. A shared
  contract package must not create an import cycle; board may keep its own
  domain interfaces and reuse only the low-level driver if that is cleaner.
- **Performance**: SQLite single-writer and WAL checkpointing differ from PG;
  the lightweight profile must document limits and measure memory/latency.

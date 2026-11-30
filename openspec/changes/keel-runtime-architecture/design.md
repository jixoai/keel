# Design: keel-runtime-architecture

## 1. Config layers

Keel reads TOML from three layers:

```
~/.keel/config.toml        global daemon defaults + project discovery
<project>/keel.toml        committed project definition
<project>/keel.local.toml  uncommitted local overlay
```

Precedence is fixed:

```
global < project < local
```

Merge rules are deliberately simple and predictable:

- Tables (`[server]`, `[storage]`, `[modules.board]`) deep-merge.
- Scalars override.
- Arrays replace wholesale. There is no implicit append or keyed list merge.
  A `[[plugins]]` or `hooks = [...]` value in `keel.local.toml` replaces the
  project's list entirely. If a deployment needs more than one value, it uses
  several named fields/tables; append is never inferred.
- A value set in a lower layer survives unless a higher layer sets the same key.
- Every file is decoded strictly (unknown fields, wrong types, bad enum values
  fail). Validation runs on the merged document, not on a half-merged
  intermediate.

Path values keep their origin: a path written in `keel.local.toml` resolves
against that file's directory, not against the project file or the process CWD.
Paths in `~/.keel/config.toml` resolve against `~/.keel/`. Relative paths may
contain `..` and may point at sibling directories; a project author is not
sandboxed to the project directory.

### 1.1 Project roots

A project file may combine several directories:

```toml
# <repo>/keel.toml
version = 1

[project]
name = "billing"
roots = [".", "../shared-skills", "../shared-plugins"]
```

`roots` is an array, so a local overlay that sets it replaces the whole list.
Each root is resolved against the project file's directory. The first root is
the project home; the others are read roots used for skills, plugin data and
file discovery. A project can therefore be a git repo containing a
`keel.toml` that references sibling checkouts without committing local paths.

### 1.2 No bootstrap step

`keel serve --project <root>` and `keel daemon` never have to create a
`keel.toml`. If a project directory has no `keel.toml`, the project inherits the
global configuration. A local overlay only needs the keys it changes. It MAY
omit `version` (inheriting the project/global version); if present it must
match. Because arrays replace, a local list must repeat the full desired list.

### 1.3 Secrets

Secret values never appear in any layer. A secret-bearing field names an
environment variable (`dsn_env`, `token_env`, ...). The merged document is
validated through the process environment; a missing/empty referenced variable
is a startup error. `keel.local.toml` is for machine-specific non-secret paths
and toggles; secrets stay in the environment/`.env.team`/`.env.personal`.

## 2. Daemon and project runtimes

`keel daemon` reads the global config and starts one runtime per declared
project:

```toml
# ~/.keel/config.toml
version = 1

[daemon]
log_dir = "/var/log/keel"
restart = "on-failure"

[[projects]]
root = "/srv/keel/billing"      # contains keel.toml (optional)
isolate = false

[[projects]]
root = "/srv/keel/analytics"
isolate = true
```

- Project discovery is explicit `[[projects]]`; the daemon does not scan the
  filesystem.
- `isolate = false` (default): the project runtime is a goroutine in the daemon
  process. It has its own config/store/listener/module graph; projects do not
  share stores or mutable module state.
- `isolate = true`: the daemon launches a supervised child process running the
  same runtime for that project. A crash, panic or memory blow-up is contained
  to that child. The daemon restarts it according to `restart`.
- `keel serve --project <root>` is the single-project mode used by containers,
  tests and isolated children. It reads the same layered config.
- The daemon owns the project listener and lifecycle: bind, readiness, drain,
  restart and shutdown. A project runtime never binds a second time on restart.
- One project failure does not stop other projects. Readiness is per project.

### 2.1 Isolation boundary

In-process projects are cheap but share a failure domain (panic, GC pressure,
fd exhaustion). `isolate = true` is the escape hatch for untrusted or heavy
projects. The default is in-process because the owner wants lightweight
multi-project hosting; isolation is a deliberate per-project choice, not the
default deployment.

## 3. Storage is a plugin

`storage` is a static plugin capability. SQLite and PostgreSQL are
implementations. A storage plugin opens **namespaces**; each namespace has its
own schema, migrations and file/schema name:

```
core        registry/catalog + tenant files (sessions, events, identity, ...)
board       board's own database/file
superagent  superagent's own database/file
```

Rules:

- The host catalog is only a registry: tenant ids, database routing, runtime
  and handoff facts. Plugin business rows never live there.
- Each namespace is opened by its owner. Board opens its namespace, superagent
  opens its namespace; core does not hand them `ControlDB()` or a tenant file.
- No transaction spans namespaces. Cross-plugin work goes through the plugin's
  service interface, never shared rows.
- SQLite: one file per namespace (`core.db` plus per-tenant core files,
  `board.db`, `superagent.db`), each with an adapter-owned migration ledger.
- PostgreSQL: one schema (or database) per namespace; there is no cross-schema
  transaction guarantee.
- A storage adapter is in-process. It is static-linked and selected by config,
  not invoked over RPC per query. A process-isolated plugin that needs storage
  owns its namespace and opens it directly.
- Capabilities are per namespace: SQLite reports `CrossProcessLeases=false`,
  `ListenNotify=false`; PostgreSQL reports the full set. An enabled module that
  requires a missing capability fails startup.

The core's existing `Store.ControlDB()` escape hatch is not a plugin storage
API. It is removed from plugin wiring; plugin stores are constructed from their
own storage plugin handle.

## 4. SQLite tenant guard

SQLite has no RLS. The guard is database-enforced and file-bound: the single
row in `main.tenant_meta` pins the file's tenant, and every tenant-owned table
carries `BEFORE INSERT`, `BEFORE UPDATE` and `BEFORE DELETE` triggers against
that row.

- `tenant_meta` is the authority, not a transaction variable. There is no scope
  table a callback could rewrite. The trigger body is:
  ```sql
  SELECT RAISE(ABORT, 'keel: tenant guard: row tenant differs from tenant_meta')
  WHERE NEW.tenant_id IS NULL
     OR NEW.tenant_id IS NOT (SELECT tenant_id FROM main.tenant_meta WHERE id = 1);
  ```
  UPDATE checks both `NEW` and `OLD` (so a row cannot be moved between
  tenants); DELETE checks `OLD`. `main.tenant_meta` is qualified, so a temp
  table cannot shadow the authority. A missing/empty `tenant_meta` makes the
  subquery NULL and every non-NULL row tenant aborts: fail closed.
- `tenant_meta` is immutable after the pin. Three triggers reject INSERT when a
  row already exists (which also blocks `INSERT OR REPLACE` before its delete),
  UPDATE and DELETE. `recursive_triggers=1` is set on every connection, so
  `INSERT OR REPLACE` / `UPDATE OR REPLACE` fire the DELETE triggers of the rows
  they replace instead of silently removing another tenant's row.
- The runtime connection is a guarded driver mode. Its per-connection
  authorizer denies main-schema DDL (tables, triggers, views, virtual tables
  and explicitly named indexes), INSERT/UPDATE/DELETE on `tenant_meta`,
  `PRAGMA writable_schema` and ATTACH/DETACH. A callback cannot drop or replace
  a guard trigger or rewrite the identity. A separate privileged connection
  exists only during `Open`/`Migrate`; it may DDL and pin the identity and is
  never handed to callers. Automatic indexes chosen by the query planner are
  allowed.
- Identity is verified before any migration DDL/DML. An existing Keel tenant
  file whose `tenant_meta` differs from the requested tenant is refused
  without running the pending migrations; the same is true of an initialized
  file with no pin unless the catalog says it is uninitialized. A fresh file is
  pinned as soon as the v1 schema creates `tenant_meta`. The adapter receives
  both the tenant id and the catalog's initialized/uninitialized fact.
- Triggers are installed dynamically, never as a versioned migration. On every
  open the guard triggers are dropped and recreated (so a replaced permissive
  body is repaired) and every current table with a `tenant_id` column is
  covered. During a migration, missing triggers are created right after a
  statement that can create or alter a table, so a same-migration backfill into
  the new table is guarded. The legacy writable `keel_scope` table is dropped.
- A table with a nullable `tenant_id` cannot be guarded and fails closed at
  open with a typed error. A virtual table that declares `tenant_id` cannot
  carry BEFORE triggers and also fails closed with a typed error; virtual
  tables without `tenant_id` are not tenant-owned data and are skipped.
- `TenantScoped`/`TenantTransaction` still run one transaction on exactly one
  file (atomic multi-statement writes, writer serialization and a pinned
  connection), but tenant identity no longer depends on transaction state.
  `BeginTenant` re-asserts the file identity on that connection. A raw callback
  cannot write another tenant's row or alter the authority.
- Catalog/registry tables are not tenant-guarded; they are operator/routing
  data and live in the core catalog, not a tenant file.
- The trigger cost is measured in the acceptance test; no "trusted callback"
  exception is claimed.

## 5. Static plugins, processes and hot restart

### 5.1 Development and distribution

- Plugins are static: their code is compiled into the kernel or into a
  process-plugin binary. There is no runtime code loading.
- Adding/removing a static plugin requires a kernel rebuild/restart.
- Distribution (Magpie-like registry, versions, signatures, install/upgrade) is
  separate: it ships kernel builds and process-plugin artifacts; it never loads
  code into a running kernel.

### 5.2 Runtime modes

A plugin declares `runtime = "inproc" | "process"`.

- `inproc`: plugin runs in the kernel/daemon process; it restarts with the
  kernel.
- `process`: the daemon supervises a separate OS process. The kernel connects
  over a narrow local protocol (Unix socket on Unix, named pipe/loopback on
  Windows). The process owns its state and survives a kernel restart; the new
  kernel reconnects and re-handshakes id/version/capabilities.
- Plugin actions are durable tasks with idempotency and explicit unknown
  outcome. In-memory plugin state is never the source of truth.

### 5.3 Kernel-only restart

- The daemon owns the project listener. On a kernel restart it starts the new
  kernel, lets the old one drain in-flight work, and hands over the listener
  (FD passing on Unix; `SO_REUSEPORT` or a bounded listener handoff where FD
  passing is unavailable).
- SSE clients reconnect with `Last-Event-ID`; the event log is durable.
- Runs resume from durable run rows; no run is lost because the kernel process
  restarted.
- Process plugins keep running across the kernel restart; the new kernel
  reconnects. In-process plugins restart with the kernel and must recover from
  durable state.
- Acceptance: a kernel-only restart of an idle project is ≤1s and an
  in-flight/SSE test loses no event. Cross-platform caveats are recorded per
  OS.

## 6. Lite profile

The full lite graph is:

```
daemon / serve
  project runtime
    core storage namespace (catalog + tenant files)
      kernel, placement, identity
    board storage namespace (own file)
    superagent storage namespace (own file)
    static module graph selected by keel.toml
    optional MCP client (not part of the lite acceptance claim)
```

A project with SQLite needs no PostgreSQL process or DSN. Modules that are
disabled are not assembled and open no storage. An enabled module whose storage
namespace or static implementation is unavailable fails startup; there is no
PostgreSQL fallback.

## 7. Schema and migration order

Schema edits are serialized. The core tenant ledger advances append-only:

1. current: tenant v9 (kernel run integration), catalog v2 (handoff audit)
2. placement: tenant v10
3. identity: tenant v11
4. durable bash jobs: tenant v12 (`bash_jobs` for the lite shell
   timeout/background path)
5. tenant config: catalog v3 (`tenants.config`/`config_revision` for the
   SQLite board tenant switch and settings)
6. tenant guard: no ledger version of its own. `tenant_meta` exists from v1;
   the guard triggers and the identity immutability triggers are installed and
   refreshed dynamically on every open (and during a migration right after a
   table-creating statement), so future placement/identity/bash tables are
   covered without a versioned guard migration.

Board and superagent keep independent ledgers in their own namespaces; they
are not versions of the core tenant schema. Plugin migrations are owned by the
plugin, not the core adapter.

## 8. Failure and readiness

- Each config layer is strict; merge and validation complete before any store
  or listener is opened.
- Daemon readiness is per project. A failed project does not make another
  project unready.
- An enabled module whose storage namespace or plugin implementation is absent
  fails that project's startup. A disabled module is never reported ready and
  opens no storage.
- A process plugin that cannot handshake within its startup budget fails the
  project that requires it; an optional plugin can be reported unavailable
  without blocking core readiness.
- MCP/skill discovery never blocks readiness.

## 9. Explicit boundaries

- No dynamic plugin code loading.
- No cross-namespace transactions.
- No SQLite RLS claim; the tenant_meta trigger/authorizer guard is the
  enforcement.
- One process per SQLite file set; a second process opening the same files is
  unsupported.
- Windows listener handoff is a bounded/reconnectable path, not identical to
  Unix FD passing.
- MCP extraction into a process plugin is a follow-up; this change does not
  claim it.

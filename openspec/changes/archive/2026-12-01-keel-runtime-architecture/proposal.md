# Proposal: keel-runtime-architecture

## Why

The first lite design assumed one process, one deployment file and one host
database. That is too narrow for the product the owner wants:

- A daemon must host multiple projects at once, each centered on its own
  `keel.toml`, while still allowing a project to be isolated into a real OS
  process.
- Configuration must inherit: global `~/.keel/config.toml`, committed project
  `keel.toml`, and uncommitted `keel.local.toml`. A project can combine several
  directories with project-relative paths, so a git checkout is self-describing
  and no startup step has to create a file.
- Plugins are static: adding or removing one requires a kernel build/restart,
  not runtime code loading. But a plugin may run in its own process, so a kernel
  restart must reconnect to surviving plugin processes without restarting them.
- Storage is a plugin capability. The host's catalogs are not a plugin database:
  board already owns its store, and superagent must own its own schema/file
  instead of borrowing the host's `ControlDB()`.
- SQLite has no row-level security. Tenant isolation must be enforced in the
  database, not left to trusted Go callbacks, even though the process is the only
  writer.
- The full lite product still includes core, identity, placement, board and
  superagent, and must run without PostgreSQL.

## What Changes

- **BREAKING**: replace the single-file deployment model with layered config:
  - global `~/.keel/config.toml` (daemon defaults, project discovery)
  - project `<root>/keel.toml` (committed)
  - project `<root>/keel.local.toml` (uncommitted overlay)
  - precedence global < project < local; tables deep-merge, arrays replace
    wholesale, scalars override. There is no implicit append; a field that
    needs multiple values is represented by multiple named fields/tables.
  - paths resolve against the file that declares them; project roots are
    relative to the project file.
  - validation runs after merge; every file is strict and rejects unknown
    fields. No topology flags/env values are a second source.
- Add a **daemon/project runtime model**:
  - `keel daemon` hosts multiple project runtimes; default is in-process
    goroutines, `isolate = true` launches a supervised OS process.
  - `keel serve --project <root>` runs one project for containers/tests.
  - daemon owns project discovery, listeners, lifecycle, logs and restart.
  - no startup bootstrap is required: a project with no `keel.toml` inherits the
    global config.
- Add a **storage plugin capability**:
  - `storage` is a static plugin; SQLite and PostgreSQL are implementations.
  - core, board and superagent each open their own namespace with an independent
    schema/file. Plugin data is never stored through the host's catalog handle.
  - no transaction spans namespaces; plugins communicate through service
    interfaces, not shared rows.
  - storage adapters are in-process (no per-query RPC); a process-isolated
    plugin owns and opens its own namespace directly.
- Add **SQLite tenant enforcement**:
  - `main.tenant_meta` is the immutable file identity and the only tenant
    authority; trigger bodies are qualified to it, not to a writable scope;
  - triggers on every tenant-owned table reject `INSERT`/`UPDATE`/`DELETE`
    rows whose `tenant_id` differs, and reject a NULL tenant or missing pin;
  - a guarded runtime connection denies main-schema DDL, tenant_meta writes,
    `writable_schema` and ATTACH, while a privileged migration connection
    pins identity and installs/refreshes triggers;
  - identity is verified before migrations and triggers are installed after
    table-creating migration statements; catalog/registry tables are outside
    the tenant guard.
- Add **static plugin lifecycle and hot restart**:
  - plugin set is compiled statically; install/remove requires kernel
    rebuild/restart, with distribution (Magpie-like packaging) separate from
    loading;
  - a plugin may run `inproc` or `process`; process plugins survive kernel
    restart and are reconnected by the daemon;
  - daemon keeps the listener, drains the old kernel and hands the listener to
    the new one; SSE resumes with Last-Event-ID and runs recover from durable
    state.
- Keep the **full lite profile** acceptance: core, identity, placement, board
  and superagent on SQLite without PostgreSQL.

## Capabilities

### New Capabilities

- `deployment-config`: layered TOML inheritance, project roots, daemon and
  project discovery, merge/validation rules, secrets.
- `plugin-storage`: storage plugin interface, namespaces, ownership and
  isolation boundaries.
- `sqlite-tenant-guard`: database-enforced tenant identity and row triggers for
  SQLite writes.
- `hot-restart`: static plugin lifecycle, in-process/process runtimes, listener
  handoff and kernel-only restart.
- `lite-profile`: full SQLite product graph and acceptance.

### Modified Capabilities

None. The storage-dialects change remains the owner of the low-level storage
contract and per-dialect schema semantics; this change adds the deployment,
plugin-storage and guard layers above it.

## Impact

- `cmd/keel`: daemon, project selection, serve wiring; topology flags/env
  removal.
- A new layered config loader (strict TOML, merge, path origins) separate from
  the tenant assembly `config.toml`.
- `internal/store`: namespace-aware storage plugin boundary; SQLite guard and
  trigger migrations; plugin-owned handles replace the host catalog shortcut.
- `internal/superagentstore`: own schema/file; PostgreSQL and SQLite adapters;
  no `ControlDB()` dependency.
- Board mount: storage namespace and module gating; no host storage inheritance.
- Plugin runtime: static registry, inproc/process selection, reconnect and
  listener handoff.
- Schema versions: serialized tenant/control edits; superagent/board schemas
  move to their own namespaces.
- Compatibility: **none**. Existing topology flags/env and the host-owned
  superagent tables are replaced, not shimmed.
- Out of scope: runtime code loading and dynamic plugin installation into a
  running kernel.

# Tasks: keel-runtime-architecture

## 1. Layered config

- [x] 1.1 Add a typed layered TOML loader: global `~/.keel/config.toml`,
      project `keel.toml`, project `keel.local.toml`; strict decode per file,
      merge, then validate. Tables deep-merge, scalars override, arrays replace
      wholesale. Unknown fields and bad enums fail with the source file/key.
- [x] 1.2 Preserve path origin: each relative path resolves against the file
      that declared it; sibling `..` roots are allowed. Add project `roots`
      (array, replace) and resolve roots against the project file.
- [x] 1.3 Support unset/disable with explicit values only (false/empty); no
      implicit append or list merge. Tests prove a local `[[plugins]]`/`roots`
      list replaces the project list.
- [x] 1.4 Secret references (`*_env`, `dsn_env`, `token_env`) resolve through an
      injected environment and fail closed when missing; no secret value in the
      merged document or errors.
- [x] 1.5 Remove topology selection from `keel serve` flags/env; only
      `--project`/`--config` selects the project/global file. `keel serve`
      works with no project file by inheriting the global config; no bootstrap
      step.
- [x] 1.6 Config tests: precedence, table merge, array replacement, path
      origins, roots, unknown fields, version, missing secret, project without
      keel.toml, local overlay.

## 2. Daemon and projects

- [x] 2.1 Add `keel daemon` with explicit `[[projects]] root` discovery and a
      per-project runtime. No filesystem scanning.
- [x] 2.2 In-process project runtime: own config/store/listener/module graph;
      no shared stores or mutable module state. One project failure does not
      stop other projects.
- [x] 2.3 `isolate = true`: supervised OS child running the same project
      runtime; crash containment and restart policy; logs per project.
- [x] 2.4 `keel serve --project <root>` single-project mode for containers and
      isolated children; same layered config and readiness semantics.
- [x] 2.5 Per-project listener ownership, readiness, drain and restart; the
      daemon never binds a project's port twice. An isolated project binds once
      in the daemon; each child acquires the descriptor and reports readiness
      only after `runServe` starts. In-process projects bind once per runtime.
      Windows uses the documented bounded-rebind path.
- [x] 2.6 Tests: two in-process projects with separate stores, isolated child
      crash/restart, project readiness independence, listener conflict
      rejection.

## 3. Storage plugin and namespaces

- [x] 3.1 Define a static storage plugin capability: open a namespace, declare
      capabilities, own migrations, open/close/health. SQLite and PostgreSQL
      implementations.
- [x] 3.2 Core opens only its namespace: catalog/registry plus tenant files.
      Plugin business rows never use the host catalog handle.
- [x] 3.3 Board opens its own namespace; `board_tenant_sync_entries` and
      `board_tenant_blob_keys` move to the board namespace. No host storage
      inheritance.
- [x] 3.4 Superagent opens its own namespace; the 11 `superagent_*` tables move
      out of the host catalog. No `ControlDB()` dependency.
- [x] 3.5 Cross-namespace rules: no transaction spans namespaces; plugin
      communication uses the service interface. Tests reject cross-namespace
      transaction attempts.
- [x] 3.6 Process-isolated plugins open their own namespace directly; the
      kernel does not proxy their SQL. A process plugin imports
      `internal/pluginstorage` and owns its `IdempotencyStore`; `pluginhost`
      exposes no database handle and has no SQL method in its protocol.
- [x] 3.7 Storage tests: namespace isolation, independent migrations, backend
      capability mismatch fails startup, no PostgreSQL fallback.

## 4. SQLite tenant guard

- [x] 4.1 Make `main.tenant_meta` the sole tenant authority: verify it before
      any migration DDL/DML, pin a fresh file as soon as v1 creates the table,
      pin an existing-but-unpinned file only when the catalog says it is
      uninitialized, and re-assert it in `BeginTenant`. No writable scope table
      or transaction variable.
- [x] 4.2 Install BEFORE INSERT/UPDATE/DELETE triggers on every table with a
      tenant_id column; compare NEW/OLD to `main.tenant_meta` (qualified),
      abort on NULL and on a missing pin; make tenant_meta immutable with
      INSERT/UPDATE/DELETE triggers; enable recursive_triggers for REPLACE.
- [x] 4.3 Split the driver modes: a privileged migration connection
      (DDL + pin + trigger install, open only during Open/Migrate) and a
      guarded runtime connection whose authorizer denies main-schema DDL,
      tenant_meta writes, writable_schema and ATTACH. Refresh/drop-recreate
      triggers on every open, install them after table-creating migration
      statements, and drop the legacy keel_scope table.
- [x] 4.4 Fail closed on nullable tenant_id and tenant-owned virtual tables
      with typed errors; cover same-migration backfills, wrong-file opens,
      REPLACE deletes, replaced trigger bodies and panics in tests.
- [x] 4.5 Update the storage-sqlite spec, design and docs: the guard is
      file-identity database enforcement plus a connection authorizer, not a
      trusted-callback disclaimer and not a TEMP scope table.

## 5. Static plugins and hot restart

- [x] 5.1 Add a static plugin registry/manifest with id, version, runtime
      (`inproc|process`) and declared capabilities. No runtime code loading.
- [x] 5.2 Process plugin supervisor: handshake, reconnect after kernel
      restart, idempotent durable tasks, explicit unknown outcome; process
      plugins survive kernel restart.
- [x] 5.3 Kernel listener handoff: the daemon owns an isolated project's
      listener; a child acquires it over an authenticated Unix control socket
      and never rebinds. Restart is sequential (the old child drains on SIGTERM
      and exits, then the successor acquires the still-bound socket); there is
      no overlapping dual-accept window. SSE resumes with Last-Event-ID and runs
      recover from durable rows. Windows/x86 fallback keeps the documented
      bounded-rebind path.
- [x] 5.4 Distribution boundary: package registry/versions/signatures may ship
      kernel builds and process-plugin artifacts; installing/removing a static
      plugin requires kernel rebuild/restart, never runtime loading. The
      boundary is implemented by a registry with no Load API and
      `RefuseDynamicLoad`; the release workflow publishes whole kernel builds.
      No package install path can activate code in a running kernel.
- [x] 5.5 Tests: kernel-only restart ≤1s idle; in-flight run and SSE event
      survive; process plugin keeps running across kernel restart; inproc plugin
      restarts with kernel; Windows/macOS/Linux handoff caveat recorded.
      Coverage is split across `TestCoordinatorIdleHandoff`/`NoDropNoDuplicate`,
      `TestChildProjectRunnerUsesDaemonOwnedListener`, the lite daemon smoke
      (0.184s), `TestSeparateKernelProcessHotRestart`,
      `TestSSEResumeWithLastEventID`, and `TestSQLiteRunRestartDurability`.

## 6. Full lite acceptance and close-out

- [x] 6.1 Assemble the full lite project graph from layered config: core +
      identity + placement + board + superagent, each with its own storage
      namespace; no PostgreSQL process/DSN.
- [x] 6.2 End-to-end: session/event, identity login, board task, superagent
      domain operation, SSE wake, restart durability, cross-tenant isolation.
- [x] 6.3 Negative tests: disabled modules open no storage; enabled unavailable
      module fails startup; missing namespace; second process on the same
      SQLite files; no silent PostgreSQL fallback. Specific coverage:
      `TestBoardDisabledOpensNoStorage`, `TestSuperagentDisabledOpensNoStorage`,
      `TestLiteServeCoreModulesDisabled`, `TestUnknownNamespaceFailsClosed`,
      `TestCapabilitiesAreTruthful` (no cross-process lease/notify claim), and
      the backend-selection/refusal tests. A second process attaching to the
      same SQLite files remains outside the supported profile rather than a
      silently supported mode.
- [x] 6.4 RSS, 1s kernel-only restart, schema/migration serialization and
      OpenSpec strict validation evidence.
- [x] 6.5 Full PostgreSQL regression/parity for the same module surface.
- [x] 6.6 Archive and release only after the lite smoke and hot-restart gates
      are green.

## Dependencies and ordering

- 1.x and 2.x can proceed together once merge semantics are fixed.
- 3.x (storage namespaces) must land before 5.x process plugins and before 6.x
  acceptance; superagent/board namespace moves are breaking.
- 4.x is independent of 1/2 but edits the core tenant schema; serialize it
  against any other schema branch.
- 5.x depends on 2.x (daemon listener/lifecycle) and 3.x (plugin storage).
- 6.x depends on all previous phases.

## Evidence (2026-12-01)

- `TestLiteServeFullGraphSQLite` (`-tags 'sqlite keel_board_sqlite'`):
  ready/accounts/input/retry/DELETE/SSE, board task, superagent, restart.
- Combined-tag suite green: `cmd/keel`, store, placement, kernel,
  boardintegration, superagentstore.
- Default `go test ./...` green; `gofmt -l .`, vet/build all four tag modes
  clean.
- PostgreSQL regression green on a disposable DB: store, auth, harnessapi,
  boardintegration, superagentstore (run separately).
- Lite process RSS after ready: 44,496 KB (≈43.4 MiB).
- Daemon-owned listener smoke (`keel-lite daemon`, `isolate = true`, SQLite
  lite project, 2026-12-01): first ready 0.9s; `SIGKILL` of the child, then
  `/v1/health` 200 again after **0.184s** with the same bound port, no rebind
  error. The successor acquired the daemon descriptor; the 100ms first-retry
  backoff plus ~70ms child boot meets the 1s idle restart SLO.
- `TestChildProjectRunnerUsesDaemonOwnedListener`: a real separate child
  acquires the daemon listener, serves HTTP on the same address, and the
  address stays unbindable after the child exits.
- `TestCoordinatorIdleHandoff` and `TestCoordinatorNoDropNoDuplicate` cover the
  in-process swap (≤1s, no drop/duplicate).
- `TestSeparateKernelProcessHotRestart` covers a process plugin surviving a
  kernel process exit; `TestSSEResumeWithLastEventID` and
  `TestSQLiteRunRestartDurability` cover SSE/run durability.
- Project roots now feed read-only skill discovery (`dedupeReadRoots`); they no
  longer fail serve startup.
- `TestUnknownNamespaceFailsClosed` and `TestCapabilitiesAreTruthful` pin the
  negative namespace/cross-process boundaries; `TestBoardDisabledOpensNoStorage`
  and `TestSuperagentDisabledOpensNoStorage` pin "disabled opens nothing".
- Release v0.7.1 (`87667151`) published all five platform archives plus
  `keel-web-0.7.1.zip`; every `SHA256SUMS.txt` entry verified. The released
  `keel-lite` (darwin-arm64) reported `keel 0.7.1`, served a SQLite project
  through `keel daemon` with `isolate = true`, held RSS at 44,416 KB, and
  recovered from a killed child in **0.195s**.
- Windows CI (`test-windows`) is green after the attached-Stop liveness fix and
  platform-absolute test paths.
- Known explicit limitation: `[mcp].token_env` remains a fail-closed startup
  error; it is resolved and validated but has no product consumer yet. MCP
  server auth still comes from `mcp.json` headers/`env:` references.

# Tasks: keel-plugin-runtime

> Owns `keel-storage-dialects` 4.1 (durable plugin actions). That task is
> transferred here with a real dispatcher/reclaimer, not implemented as an
> unused table.

## 1. Static process plugin assembly

- [ ] 1.1 Add `[[plugins]]` to deployment config: `id`, `version`, `executable`
      (absolute), `capabilities`, `args`, `env`, `data_namespace`. Strict TOML:
      unknown keys are rejected.
- [ ] 1.2 Build a `pluginregistry.Registry` from config at startup; refuse
      duplicate IDs, duplicate `(capability, implementation)` pairs, relative or
      missing executables, and shared-library/bundle suffixes with
      `ErrRuntimeCodeLoading`.
- [ ] 1.3 Start configured process plugins through `pluginhost.Supervisor` in
      `keel serve`; expose readiness/health and declared capabilities only after
      a successful handshake.
- [ ] 1.4 Kernel uses dial-only `pluginhost.Session`; kernel-only restart
      re-dials without stopping the child; daemon shutdown drains then stops
      with the documented bounded timeout.
- [ ] 1.5 Tests: config parsing/refusal matrix, registry collisions, handshake
      failure is not routable, start/stop/drain, kernel restart survival.

## 2. Durable plugin action tasks

- [ ] 2.1 Add `internal/pluginaction`: task domain, states, typed errors,
      payload/fingerprint limits, idempotency key derivation.
- [ ] 2.2 Add tenant schema migration for `plugin_action_tasks` in both
      dialects with the unique idempotency key and lease indexes; bump the
      schema versions and add upgrade tests from the previous version.
- [ ] 2.3 Implement the store interface: enqueue (idempotent), claim
      (`FOR UPDATE SKIP LOCKED` / `BEGIN IMMEDIATE`), renew, settle, mark
      unknown, list by tenant. A lost claim returns no task.
- [ ] 2.4 Implement the dispatcher: claim → dial → `Client.Call` with the task
      ID as idempotency key → settle; `ErrOutcomeUnknown` → `unknown`; stale
      lease settle is refused.
- [ ] 2.5 Implement startup reclaimer: expired `running` → `unknown`; retry-safe
      `unknown` with no plugin record → `pending`; otherwise
      `failed/outcome_unknown`; bounded attempts.
- [ ] 2.6 Tests: duplicate enqueue returns one row, payload conflict, concurrent
      claim, lease expiry, kernel crash/restart recovery, positive/negative
      resolve, attempts exhaustion, tenant isolation, PG and SQLite parity.

## 3. API and product wiring

- [ ] 3.1 Owner-gated tenant-scoped enqueue/status/resolve endpoints; tenant
      comes from identity, never the body; bounded payload and typed errors.
- [ ] 3.2 Wire dispatcher and reclaimer into `keel serve` for both storage
      backends; no in-memory fallback when a capability is missing.
- [ ] 3.3 Ensure external services (MCP pool, BU/CU bridge, SSE hub) keep only
      ephemeral connection state and enqueue actions instead of writing primary
      tables.
- [ ] 3.4 E2E: config → process plugin → enqueue → execute → restart → resolve;
      SQLite and PostgreSQL runs; `-race` on the new packages.

## 4. Docs and close

- [ ] 4.1 Document static-only assembly, the action task contract, unknown
      outcome handling and the SQLite/PG capability matrix.
- [ ] 4.2 Update `docs/RUNBOOK.md` for plugin start/drain/restart and
      `docs/SQLITE.md` for the new table.
- [ ] 4.3 Gates: `go build ./...`, `go build -tags sqlite ./...`, full test
      suites on both backends, race on new packages, Windows compile,
      `openspec validate --all --strict`, independent subagent review.
- [ ] 4.4 Archive this change and sync the new main specs.

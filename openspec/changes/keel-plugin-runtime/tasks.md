# Tasks: keel-plugin-runtime

> Owns `keel-storage-dialects` 4.1 (durable plugin actions). That task is
> transferred here with a real dispatcher/reclaimer, not implemented as an
> unused table.

## 1. Static process plugin assembly

- [x] 1.1 Add `[[plugins]]` to deployment config: `id`, `version`, `executable`
      (absolute), `capabilities`, `args`, `env`, `data_namespace`. Strict TOML:
      unknown keys are rejected.
- [x] 1.2 Build a `pluginregistry.Registry` from config at startup; refuse
      duplicate IDs, duplicate `(capability, implementation)` pairs, relative or
      missing executables, and shared-library/bundle suffixes with
      `ErrRuntimeCodeLoading`.
- [x] 1.3 Start configured process plugins through `pluginhost.Supervisor` in
      `keel serve`; expose readiness/health and declared capabilities only after
      a successful handshake.
- [x] 1.4 Kernel uses dial-only `pluginhost.Session`; kernel-only restart
      re-dials without stopping the child; daemon shutdown drains then stops
      with the documented bounded timeout.
- [x] 1.5 Tests: config parsing/refusal matrix, registry collisions, handshake
      failure is not routable, start/stop/drain, kernel restart survival.

## 2. Durable plugin action tasks

- [x] 2.1 Add `internal/pluginaction`: task domain, states, typed errors,
      payload/fingerprint limits, idempotency key derivation.
- [x] 2.2 Add tenant schema migration for `plugin_action_tasks` in both
      dialects with the unique idempotency key and lease indexes; bump the
      schema versions and add upgrade tests from the previous version.
- [x] 2.3 Implement the store interface: enqueue (idempotent), claim
      (`FOR UPDATE SKIP LOCKED` / `BEGIN IMMEDIATE`), renew, settle, mark
      unknown, list by tenant. A lost claim returns no task.
- [x] 2.4 Implement the dispatcher: claim → dial → `Client.Call` with the task
      ID as idempotency key → settle; `ErrOutcomeUnknown` → `unknown`; stale
      lease settle is refused.
- [x] 2.5 Implement startup reclaimer: expired `running` → `unknown`; retry-safe
      `unknown` with no plugin record → `pending`; otherwise
      `failed/outcome_unknown`; bounded attempts.
- [x] 2.6 Tests: duplicate enqueue returns one row, payload conflict, concurrent
      claim, lease expiry, kernel crash/restart recovery, positive/negative
      resolve, attempts exhaustion, tenant isolation, PG and SQLite parity.

## 3. API and product wiring

- [x] 3.1 Owner-gated tenant-scoped enqueue/status/resolve endpoints; tenant
      comes from identity, never the body; bounded payload and typed errors.
- [x] 3.2 Wire dispatcher and reclaimer into `keel serve` for both storage
      backends; no in-memory fallback when a capability is missing.
- [x] 3.3 Ensure external services (MCP pool, BU/CU bridge, SSE hub) keep only
      ephemeral connection state and enqueue actions instead of writing primary
      tables.
- [x] 3.4 E2E: config → process plugin → enqueue → execute → restart → resolve;
      SQLite and PostgreSQL runs; `-race` on the new packages.

## 4. Docs and close

- [x] 4.1 Document static-only assembly, the action task contract, unknown
      outcome handling and the SQLite/PG capability matrix.
- [x] 4.2 Update `docs/RUNBOOK.md` for plugin start/drain/restart and
      `docs/SQLITE.md` for the new table.
- [ ] 4.3 Gates: `go build ./...`, `go build -tags sqlite ./...`, full test
      suites on both backends, race on new packages, Windows compile,
      `openspec validate --all --strict`, independent subagent review.
- [ ] 4.4 Archive this change and sync the new main specs.

## Verification (2026-12-03)

Commands run on `feat/plugin-runtime` (base `936af35f`); all exit 0:

- `gofmt -w` on every changed Go file.
- `go build ./...` and `go build -tags sqlite ./...`.
- `go vet ./...` and `go vet -tags sqlite ./...` (affected packages at minimum).
- `go test ./... -count=1` (default build) and `go test -tags sqlite ./... -count=1`.
- `go test -race ./internal/pluginassembly ./internal/pluginaction/...` and the
  same with `-tags sqlite`.
- `GOOS=windows GOARCH=amd64 go build ./internal/pluginassembly
  ./internal/pluginaction/... ./internal/store ./cmd/keel` and the same with
  `-tags sqlite`.
- `openspec validate keel-plugin-runtime --strict`.
- PostgreSQL store parity (`internal/store/plugin_actions_test.go`) requires
  `KEEL_TEST_DSN`; without it the test skips. SQLite parity and the serve E2E
  (`cmd/keel/serve_plugin_actions_sqlite_test.go`) always run.
- `openspec validate --all --strict` reports one pre-existing unrelated failure
  (`owner-bot` spec placeholder Purpose), not this change.

Remaining close-out: 4.3's independent subagent review and 4.4's archive are the
orchestrator's steps; this implementation session cannot act as its own
independent reviewer.

### Review round 1 (commit aaddbabb) fixes

The independent review raised one P0 and five P1s; all were implemented on this
branch:

- P0 PostgreSQL claim: the `UPDATE ... FROM candidate RETURNING` projection now
  uses `t.`-qualified columns (an unqualified `id` was ambiguous, SQLSTATE
  42702). Real PostgreSQL 18.7 run:
  `KEEL_TEST_DSN=postgres://…/keel_plugin_action_test go test ./internal/store
  -run TestPGPluginActionTasks -count=1 -v` → PASS (0.24s), disposable cluster
  stopped and removed afterwards.
- P1 fast restart: `Reclaimer.ReclaimStartup` moves every `running` row to
  `unknown` at kernel start (even inside the lease), then the periodic pass
  expires dead leases. Tests: `TestStartupRecoveryRecoversLiveLease`,
  `TestSQLitePluginActionStartupRecoveryLiveLease`, PG recovery assertion.
- P1 shutdown drain: `Dispatcher.Drain(ctx)` stops claiming, waits for the
  in-flight call/settle, and cancels only after the deadline. Tests:
  `TestDispatcherDrainWaitsForInflightSettle`,
  `TestDispatcherDrainCancelsAfterDeadline`.
- P1 global state: `pluginStateDir` is scoped by `<tenant>/<project-home-hash>`;
  `daemon.preflight` rejects two projects with the same scope. Tests:
  `TestPluginStateDirScopesByTenantAndProject`,
  `TestDaemonPreflightRejectsSharedPluginStateScope`.
- P1 payload canonicalization: `json.Decoder.UseNumber` plus trailing-data
  rejection keeps integers above 2^53 exact. Tests:
  `TestCanonicalPayloadKeepsLargeIntegersExact`.

High-value P2s addressed: resolve transport errors are 503 (wrapped as
`ErrPluginUnavailable`), failed `Stop` kills the retained PID, `KEEL_PLUGIN_*`
env overrides are refused, SQLite enqueue defaults an empty state to `pending`,
the reclaimer pages past one batch (250-task test), and a direct-import
architecture guard pins the MCP/realtime ephemeral boundary. The API docs now
describe the actual `plugin.invoke`/`plugin.read` permission gate instead of
claiming an account-owner relation.

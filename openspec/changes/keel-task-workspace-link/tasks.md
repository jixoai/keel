# Tasks: keel-task-workspace-link (planning only)

Issue #551 / fde2e-void#50. This change is **planning only**: it records the
policy, API and slices; it implements no product code and does not merge.
Unchecked boxes are future implementation slices, not claims of this PR.

## 0. Planning and documentation (this change)

- [x] 0.1 Read `jixoai/keel#551` body/comments and `jixoai/fde2e-void#50` comments;
  verified baseline `origin/main` @ `82616bbc` in an isolated worktree
  `/private/tmp/keel-task-workspace-plan`, branch `docs/task-workspace-link-plan`.
- [x] 0.2 Re-read `keel` AGENTS rules, OpenSpec conventions, `keel-board v0.2.1`
  protocol/server, board integration, sessions, device/sandbox store/grants,
  sandbox definition/rules/runner/service, bashbridge/layerworkspace, fileplugin,
  accessgate matrix, access keys, `keel-bash-modules` slice 3, `keel-sandbox`
  design, `GBASH-CONTRACT.md`.
- [x] 0.3 Wrote `proposal.md` (options A/B/C, recommended A), `design.md`
  (verified facts, workspace semantics, policy/invariants, orchestration,
  idempotency/convergence, readback, cleanup, board linkage, slice-3 interaction,
  open decisions) and `specs/task-workspace/spec.md`, `specs/sandbox/spec.md`,
  `specs/agent-board/spec.md` deltas.
- [x] 0.4 Ran `openspec validate keel-task-workspace-link --strict` and
  `git diff --check`; committed only OpenSpec files with marker
  `🤖jixoai/keel@wedge1⌨️` and `🤖 wedge1` trailer.
- [x] 0.5 Pushed the branch and opened PR #555 against `main`
  (`https://github.com/jixoai/keel/pull/555`; `Refs #528 #551`, planning-only,
  no merge); recorded the PR URL and final head in the handoff.

## 1. Slice 1 — workspace kind and guarded profile (blocked on keel-bash-modules 4.0a-4.4 unless co-landed)

- [ ] 1.1 Add `sandbox.KindWorkspace = "workspace"` and mount validation
  (`internal/sandbox/definition.go`): exactly one host mount at `/host`,
  `readOnly:false` allowed only for this kind; `/`, `/workspace`, `/bin`,
  `/usr/bin`, `/tmp` remain reserved; no alias, no mapped `executable`, no
  ENV-driven workspace redirection. Keep `readOnly must be true` refusal for
  host/root/existing virtual definitions (existing tests unchanged except added
  workspace cases). `/workspace` remains the ephemeral scratch for every kind;
  the workspace kind never occupies it.
- [ ] 1.2 Deployment gate `KEEL_SANDBOX_WORKSPACES_ENABLED=1` (exact spelling to
  be fixed with Owner) wired beside `KEEL_SANDBOX_HOST_ROOTS` (`cmd/keel/serve.go`
  sandbox catalog options); without it, workspace create/run answers
  `sandbox_host_workspace_disabled`; `GET /v1/sandboxes` `policy.writableDevices`
  reflects the gate.
- [ ] 1.3 Reuse the catalog's canonical path checks (`ResolveDeviceRoot`,
  `checkRootAllowed`, forbidden roots) and single-file bind rule (regular file ->
  canonical parent + allow one `/host/<basename>`, default deny; record
  `selectedFile` for readback). Reject any path that overlaps forbidden roots,
  is `/`, or escapes roots; revalidate at run time.
- [ ] 1.4 Rules evaluator (`internal/sandbox/rules.go`): workspace `/host` mount
  accepts write-class actions only after deny/guardian/allow plus files.default;
  writes outside mount or into a read-only mount remain
  `outside_sandbox_mounts` / `read_only_mount`; reject guard paths outside
  `/host`. Explicitly gate the `scratchRoots` shortcut (`/workspace`, `/tmp`) so
  it never covers `/host`; keep scratch ephemeral so deny/allow rules cannot be
  bypassed. Add a typed code for guard refusal
  (`denial_workspace_write_denied`) where needed.
- [ ] 1.5 Host FS adapter: implement a keel-owned read-write mount constructor in
  `internal/bashbridge` (root-confined `gbfs.ReadWrite` + `SymlinkDeny`, same
  wrapper boundary as `HostMount`; Windows/js return `ErrHostUnsupported`) and
  mount it at `/host` only for workspace definitions; `/workspace` scratch
  remains for every sandbox kind. No new gbash imports outside
  `internal/bashbridge`.
- [ ] 1.6 GBASH contract amendment: `docs/GBASH-CONTRACT.md` §4.2/R2 records the
  single operator-opt-in read-write workspace carve-out, immutable-root guarantee,
  symlink denial, no mapped host executable, no network, and explicit "not a
  hardened OS sandbox" caveat; update `docs/RUNBOOK.md` deployment knobs.
- [ ] 1.7 Profile binding and address-run hooks: consume `keel-bash-modules` slice-3
  profile storage/evaluator (`PUT profile`, `Service.Run` over address,
  `POST /v1/device-sandboxes/{address}/runs`) and accept the `workspace` kind there;
  no second profile table or evaluator. If slice 3 is not yet in main, this slice
  lands its 4.0a-4.4 prerequisites together, not a fork.
- [ ] 1.8 Tests: create/validation/escape/symlink-swap/root-overlap; workspace
  write allowed under `/host` and denied outside/guard/read-only; scratch
  `/workspace` never reaches host and cannot bypass deny/allow; non-workspace
  default stays read-only; Windows cross-compile typed unsupported; single-file
  allow-list and `selectedFile`; run-time revalidation; catalog gate off/on;
  bashbridge policy tests. Evidence: `internal/sandbox/workspace_test.go`,
  `internal/bashbridge/workspace_host_test.go`, golden audit denials (mount point
  only, no host path).
- [ ] 1.9 Model-facing sandbox text: update `internal/toolsurface/sandbox.go`
  and `cmd/keel/sandbox_tool.go` help/tests to state that `/workspace` is the
  Bot's ephemeral scratch, `/host` is the sandbox host mount, and only
  `kind:"workspace"` may make that single `/host` mount read-write. No text may
  imply a sandbox mounts the layerfs workspace.
- [ ] 1.10 Workspace run lease: in the slice-3 address-based `Service.Run` path,
  acquire `workspace_run_leases` before opening `/host`, renew or size the TTL
  to cover the maximum run timeout, and release on every exit. Tests cover
  acquire/release, crash expiry and cleanup deferral; the in-process gate is not
  a cleanup signal.

## 2. Slice 2 — durable request/association store (PG + SQLite parity)

- [ ] 2.1 PostgreSQL `internal/store/schema.sql`: `task_workspaces`,
  `task_workspace_requests` and `workspace_run_leases` per design §6
  (tenant_id first; `workspace_selected_file`; task_workspaces uses FK-free
  logical sandbox/task IDs; workspace_run_leases FKs the sandbox; partial unique
  non-cleaned sandbox/session; indexes by channel/task/state).
  Add all to `rlsTenantTables` (`internal/store/rls.go`). Add
  `devices.kind ('ssh'|'local')`, nullable `ssh_address` for local rows, and a
  partial unique index; keep the status check and no-probe claim.
- [ ] 2.2 SQLite tenant migration `tenantSchemaV32` in
  `internal/store/sqliteadapter/schema.go` mirroring columns, indexes and
  constraints, including the devices kind/address migration; add tables to
  `requiredTables`; parity/scope tests in
  `internal/store/sqliteadapter/schema_v32_test.go`.
- [ ] 2.3 Store methods in `internal/store/task_workspaces.go` on the
  `projectRead/projectWrite` dialect seam: `ReserveTaskWorkspaceRequest`,
  `GetTaskWorkspaceRequest(ForUpdate)`, `MarkTaskWorkspaceRequest`,
  `FinalizeTaskWorkspace` (association upsert + request ready + mandatory audit
  record in one transaction), `GetTaskWorkspace`, `ListTaskWorkspacesByTasks`,
  `ListTaskWorkspacesForCleanup`, `ClaimTaskWorkspaceCleaning`,
  `FinishTaskWorkspaceCleaning` (the exact ordered delete + tombstone + audit
  transaction in design §6), and request recovery queries for stale
  `reserved/provisioning/board` rows. Add workspace lease methods
  `Acquire/Renew/ReleaseWorkspaceRunLease`. No cross-store writes.
- [ ] 2.4 Device dependency extension: `device_dependencies.go` /
  `DeleteDevice` cascade must account for `task_workspaces` rows on the device;
  either mark associations cleaned in the plan/cascade or add a blocking
  dependency token; update `DeviceDependencies` wire/CLI parsers and plan hash.
- [ ] 2.5 Delete/usage guards: `DeleteSandbox` MUST refuse a live non-cleaned
  task-workspace association and MUST ignore `cleaned` associations;
  `FinishTaskWorkspaceCleaning` may bypass the guard only for its own
  `cleaning` association. Bot/session deletion leaves association state
  reporting the missing runtime honestly.
- [ ] 2.6 Tests: PG + SQLite store round trip, idempotent finalize,
  mandatory audit, unique conflicts, cross-tenant isolation/RLS,
  claim-cleaning concurrency, cleanup ordering with the guard bypass, lease
  acquire/renew/expire, device removal plan/cascade/hash, schema-release
  upgrade. Evidence: `internal/store/task_workspaces_{pg,sqlite}_test.go`,
  `internal/store/workspace_run_leases_test.go`,
  `internal/store/device_dependencies_test.go` updates.
- [ ] 2.7 Local host device model: add `devices.kind` and nullable local
  `ssh_address` through the store/API/CLI (`internal/store/devices.go`,
  `internal/harnessapi/devices.go`, device commands), with `kind:"local"`,
  `device://local`, no probe claim and one row per tenant. If Owner rejects the
  migration, switch D3 to caller-named devices and drop this task.
- [ ] 2.8 Tests for local device: create/provision/readback, duplicate local id,
  no SSH probe attempted, device dependency/plan hash, SQLite+PG parity, and
  refusal when local kind is disabled or D3 chose caller-named devices.

## 3. Slice 3 — board task-workspace linkage and orchestration service

- [ ] 3.1 `internal/boardintegration/task_workspaces.go`:
  - `CreateWorkspaceTask(ctx, request)` over `Surface.Board()` using one
    `Board.Update` with `Idempotency{Key, Digest}`: determines the channel (default
    `tasks/<tx.NextID(offset)>` in the transaction, or caller-supplied validated
    channel), emits `channel.created` (only when new) + `message.posted` +
    `task.created` (+ `actor.seen` when needed), returns `taskId`/`channel` and
    `replayed`. Reuses board protocol validation and authorizer bootstrap rules;
    no second ACL. After commit records channel owner via existing
    `ChannelOwners` (or relies on its reconciler from `channel.created`); never
    invents a keel owner on a pre-existing unreadable channel.
  - `WorkspaceViews(ctx, caller, taskIDs)` read lookup for augmentation and
    cleanup state reads (`Board.Read` only; no raw board SQL).
  - `internal/boardintegration/augment.go`: add `workspace` field to task JSON
    only for visible `ready` associations under the read gate, including
    `selectedFile?` and never `hostPath`; keep SSE, non-JSON and error bodies
    untouched; existing `archived`/`moves` output unchanged when no workspace
    exists.
- [ ] 3.2 `internal/taskworkspace` service (`service.go`, `orchestrate.go`,
  `cleaner.go`): composite permission gate (design §5.4), OwnerBot resolution
  (`store.OwnerBotID`, live, non-decision), host path validation via sandbox
  catalog, deterministic ids, request reservation + digest, step-by-step
  convergence (session via `CreateOwnedSession`; sandbox row `CreateSandbox`
  under reserved local device; workspace profile via slice-3 profile writer with
  `/host` mount and `selectedFile`; `AddBotSandbox` grant; `AddSessionSandbox`
  selection; board create; finalize), typed error mapping (§5.5), mandatory
  audit rows. Interface seams so tests inject real store/board/SQLite fixtures.
- [ ] 3.3 Local host device anchor (decision D3): provision `device://local`
  once per tenant when workspace gate is enabled (local-kind device row + root
  Sandbox owned by OwnerBot; nullable local address; no probe claim; device
  removal dependency updated). This consumes the 2.7 migration; if D3 chooses
  caller-named device, require `deviceId`/`device://...` and skip
  auto-provisioning.
- [ ] 3.4 `internal/harnessapi/task_workspaces.go`:
  - `POST /v1/task-workspaces` (required `Idempotency-Key`, strict JSON body,
    returns 201 new / 200 replay with `{taskId, channel, sessionId, sandboxId,
    workspace, state, replayed}`; error mapping §5.5, including cleaned replay
    versus `task_workspace_cleaned`).
  - `GET /v1/task-workspaces/{taskId}` (readback with `hostPath`/`selectedFile`
    only for creator or `sandbox.manage`; 404 invisible/missing).
  - `Config` seams + `cmd/keel/serve.go` wiring (board surface availability,
    task-workspace service, cleaner lifecycle, capability flags).
  - `internal/accessgate/matrix.go` rows: POST `ModeKey sandbox.manage`; GET
    `ModeKey sandbox.read`; endpoint catalog entries in
    `internal/harnessapi/identity.go`; check `sessionMetadataRoutes` classification
    for the POST (it creates a session but does not append user content — classify
    explicitly per session-freeze gate rules if required).
- [ ] 3.5 Tests: idempotent create response/replay/different-digest; cleaned
  replay 200 vs different-key 409; deterministic ids; partial-step crash
  injection at each boundary then retry converges; board disabled 404/503;
  board channel default `tasks/<id>` and explicit channel; board replay;
  permission matrix (sandbox.manage, board.write/manage, session.write,
  bot.invoke, OwnerBot missing/archived); invisible GET 404; augmentation for
  ready only and `selectedFile`/no `hostPath`; no SSE rewrite. Evidence: golden
  JSON transcripts + PG/SQLite tests.

## 4. Slice 4 — lifecycle cleanup and reconciler

- [ ] 4.1 `internal/taskworkspace/cleaner.go`: startup + periodic worker
  (multi-replica atomic claim via store states), terminal-state decision
  `completed`/`canceled` -> `cleaning`; then call the single
  `FinishTaskWorkspaceCleaning` transaction that deletes profile, selection,
  provisioning grant and sandbox in that order, marks the tombstone `cleaned`
  with audit, and rolls back to `cleaning` on any failure. Check
  `workspace_run_leases` and defer while unexpired; do not use
  `sandbox_in_use`/`sandboxGate` as a run-active claim. Leave host folder, board
  history, session ledger and session row untouched. `failed` stays bound while
  board reopen is legal (decision D5).
- [ ] 4.2 Board state read path for cleanup uses `Surface.Board()` snapshot /
  task lookup; no poll storm (bounded batch, interval config). Manual/forced
  cleanup hook for an association (e.g. internal method or `DELETE
  /v1/task-workspaces/{taskId}` only if Owner requires; not assumed here).
- [ ] 4.3 Cleanup audit (`task_workspace.cleaned` with ids, result, retry count;
  no host path) written in the same transaction as the tombstone, plus failure
  warning logs.
- [ ] 4.4 Tests: complete/cancel trigger cleanup; reopen of failed keeps binding;
  unexpired run lease defers cleanup then succeeds after expiry/release; expired
  crashed lease is ignored; host folder checksum unchanged; PG + SQLite;
  concurrent cleaner claims; generic delete refuses live association and ignores
  cleaned; crash between state transition and cleanup transaction retries;
  tombstone/audit atomicity. Evidence: before/after row snapshots + host checksum.
- [ ] 4.5 Stale request recovery: the cleaner scans `task_workspace_requests` in
  `reserved`, `provisioning` and `board`; for each it re-reads board idempotency,
  finalizes when all steps exist, otherwise cleans partial rows or marks
  `failed` with `last_error`. Tests inject a crash at each request state and
  assert no request is reported ready without a durable association.

## 5. Slice 5 — CLI, docs and end-to-end verification

- [ ] 5.1 CLI (if useful; operator thin client): `keel task workspace create
  --workspace <path> --text <text> [--channel <path>] [--deny-path ...]
  [--json]` and `keel task workspace show <taskId> [--json]` over the HTTP routes
  with client-generated `Idempotency-Key`; no direct store access; `--json` envelope
  and exit codes follow `keel-bash-modules` contract. Agent-shell (`keel` in gbash)
  verbs only after the board read seam/conformance gate in that change allows;
  otherwise operator HTTP only.
- [ ] 5.2 Docs: `site/docs/core/agentapi.md` and `site/docs/zh/core/agentapi.md`
  (routes, request/response, `/host` vs `/workspace`, `selectedFile`, codes,
  workspace semantics), `docs/RUNBOOK.md` (deployment gate, host roots,
  workspace lifecycle, backup/no-delete guarantee), `docs/GBASH-CONTRACT.md`
  amendment; update model-facing sandbox text and line citations via
  `node site/scripts/check-citations.mjs` and parity checks.
- [ ] 5.3 End-to-end acceptance (real server, SQLite + PG): bind host folder ->
  POST returns ids -> board task JSON has a `ready` `workspace` augmentation
  (no `hostPath`) -> `sandbox run --session <session>` reads/writes `/host`
  within guard and is denied outside/scratch/deny path -> record whether the
  calling Void user can actually access the OwnerBot session; if not, stop and
  record the D2 gap instead of claiming the human flow works -> task complete
  cleans runtime binding while host file content persists -> same-key retry is
  `200 cleaned`, a different key reusing the cleaned channel is `409
  task_workspace_cleaned`. Evidence: command transcripts, golden JSON, report
  under `openspec/changes/keel-task-workspace-link/evidence/` (only when slices
  land).
- [ ] 5.4 Gates: `gofmt -l .` empty, `go vet ./...`, `go test -race -p 1` touched
  packages, `go test ./cmd/keel -run 'TaskWorkspace|Sandbox|Board' -count=1`,
  `openspec validate keel-task-workspace-link --strict` after implementation,
  no orphan processes/daemons left by tests (explicit cleanup evidence).
- [ ] 5.5 Record the first-release acceptance limit in the API docs and handoff:
  this change promises the API/board binding plus `/host` execution through the
  OwnerBot session sandbox, not direct layerfs Bash/file-tool binding; if the
  calling user cannot reach that session, the Owner/Void flow is explicitly
  incomplete.

## 6. Cross-change and release notes

- [ ] 6.1 Coordinate with `keel-bash-modules` slice 3 (profile schema/evaluator/
  run/CLI) and `keel-work-ia` device-sandbox spec (`device_current_immutable`
  remains absent; local device anchor is an explicit new fact). Keep
  `keel-sandbox`'s `/workspace` separation intact: a workspace kind mounts
  `/host`, never `/workspace`; update model-facing sandbox text and tests. No
  change to `keel-board v0.2.1`.
- [ ] 6.2 No new permission key unless D4 chooses one; if `sandbox.grant` lands
  from slice 3, reconcile the provisioning-grant authority sentence in design §5.4
  and the spec before implementation.

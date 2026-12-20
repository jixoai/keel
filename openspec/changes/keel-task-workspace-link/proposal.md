# Proposal: keel-task-workspace-link

> **Planning only.** Refs `jixoai/keel#551` and `jixoai/fde2e-void#50`.
> Baseline: `origin/main` @ `82616bbc` (2026-12-21). This change adds no product
> code, changes no board module, does not merge, and does not promise UI work.

## Why

Void's task panel starts a task from a bound host file/folder and opens
`KeelChatView` + `KeelBoardView` for that task. Issue #551 and the reply in
`fde2e-void#50` record the Owner semantics:

- the bind is a **read-write workspace** where the Bot works, not merely a
  read-only host mount;
- one idempotent orchestration call creates/selects the workspace sandbox,
  grants it to the OwnerBot, creates an OwnerBot session, selects the sandbox,
  creates the dedicated channel and its root task, and returns
  `{taskId, channel, sessionId, sandboxId, workspace}`;
- a task can be queried back for its workspace; a dedicated board is a channel
  filtered view and does not block the BoardView work.

Main has no path for that flow today:

- Board tasks carry no session/sandbox/workspace field; the mount-layer
  augmentation adds only `archived` and `moves`
  (`internal/boardintegration/augment.go:243-257`). Board task IDs are assigned
  by the board log (`server/tasks.go:584` in `keel-board@v0.2.1`), channel paths
  are immutable (`protocol/validate.go:86-90`), and the module has no
  rename/move-channel route.
- Session, grant and selection are separate calls
  (`internal/httpapi/server.go:421-453`; `internal/harnessapi/bot_session_sandboxes.go:116,217`);
  there is no task→session/sandbox truth and no cleanup hook.
- Host mounts are read-only (`internal/sandbox/definition.go:581`), writes to
  host mounts are denied (`internal/sandbox/rules.go:38-46`), and the HTTP
  device-sandbox create body has no profile/rule fields
  (`internal/harnessapi/device_sandboxes.go:264-272`). Profile binding and
  address-based `Run` exist only as unchecked tasks in
  `openspec/changes/keel-bash-modules/tasks.md:314-388`.
- Board and Keel storage cannot share a transaction across the module boundary
  (`internal/boardintegration/channel_owners.go:82-88`), so any orchestration
  must be convergent rather than ACID.
- No production consumer mounts `session_sandboxes` into the session Bash/file
  tools; the session Bash workspace is layerfs
  (`cmd/keel/serve.go:860,885`, `internal/bashbridge/layerworkspace.go:187`),
  and file tools read/write the layerfs manifest.
- `docs/GBASH-CONTRACT.md:368-371,583` forbids direct read-write host backends
  outside short-lived temp roots; a writable workspace needs an explicit
  carve-out and contract amendment.

## Options

| Option | Shape | Verdict |
|---|---|---|
| **A. Extend sandbox profile + task-workspace orchestration API** | New `workspace` sandbox kind/profile (one guarded read-write host folder under `KEEL_SANDBOX_HOST_ROOTS`), `POST /v1/task-workspaces`, `GET /v1/task-workspaces/{taskId}`, `task_workspaces` association table, board task `workspace` augmentation, lifecycle cleanup. | **Recommended.** One durable truth, one authorization/audit point, retry-safe, reusable slice-3 profile/run, no board module change. Cost: cross-store convergence and a narrow Bash contract carve-out. |
| B. Minimal board task fields/labels | Add `sessionId`/`sandboxId`/`workspace` fields or labels to board task create/update; Void calls sandbox→grant→session→select→channel→task itself. | Rejected. Still needs the writable-sandbox policy; multi-step partial failures leave orphan rows; labels are mutable/non-authoritative and `board.*` is reserved; no single readback truth. |
| C. Host-level composition | Void composes existing Keel APIs locally and stores the mapping. | Rejected. No persistent cross-surface truth, no atomic recovery or cleanup, no task→workspace readback; cannot bind a host folder because mounts are read-only; duplicates policy per host. |

## What Changes

Option A (recommended) adds:

- A `workspace` sandbox profile kind: exactly one canonical host directory
  under `KEEL_SANDBOX_HOST_ROOTS`, exposed as the sandbox's `/host` mount,
  writable only for this kind, with a deny-over-allow write guard, path/symlink
  containment and no mapped host executables or file aliases. `/workspace`
  remains the sandbox's ephemeral scratch and is never the bound host folder.
  Read-only default for all other sandbox kinds stays unchanged.
- Add an idempotent, tenant-scoped Keel orchestration endpoint and durable
  `task_workspaces` association (PG + SQLite, RLS): one call produces the
  OwnerBot session, workspace sandbox, grant, session selection, dedicated
  channel `tasks/<taskId>` and root task; it returns the required identifiers
  and `workspace`.
- Add `GET /v1/task-workspaces/{taskId}` and a keel-owned board task `workspace`
  augmentation (no board schema change, SSE untouched).
- Add asynchronous cleanup on irreversible terminal board task states
  (`completed`, `canceled`): remove only runtime bindings/sandbox configuration;
  never touch the host folder, board history or session ledger. A `failed` task
  keeps its binding while board reopen remains legal (design D5).
- Define error/refusal codes, audit rows and security invariants; keep the set
  of open Owner-level decisions small and explicit (design §11).

No new permission key: the composite gate uses existing `sandbox.manage`,
`board.write`/`board.manage`, `session.write` and target-Bot `bot.invoke`.

## Non-goals

- No change to `github.com/jixoai/keel-board v0.2.1`, its schema or its SSE
  frames.
- No UI/chat panel work; Void owns the dialog and layout.
- No replacement of the session's layerfs `/workspace` or the `read`/`write`/
  `edit` manifest model in the first implementation (see design §3 and open
  decision D2).
- No host folder deletion, copying, snapshotting or backup on task close/cancel.
- No new permission key, no new board label convention, no channel rename/move.

## Capabilities

### New Capabilities

- `task-workspace`: the task-workspace orchestration, durable association,
  permissions/audit, readback/augmentation and lifecycle cleanup contract.

### Modified Capabilities

- `sandbox`: the `workspace` kind, guarded read-write host workspace and
  operator-only profile carve-out.
- `agent-board`: keel-owned task `workspace` augmentation and its permission
  projection.

## Impact

- Store/schema: `internal/store/schema.sql`, `internal/store/task_workspaces.go`,
  `internal/store/rls.go`, `internal/store/sqliteadapter/schema.go` (next tenant
  schema version after 31; currently expected v32).
- Sandbox runtime/profile: `internal/sandbox/{definition,rules,runner,service,errors}.go`,
  `internal/bashbridge/{sandbox,runner-host-workspace}.go`,
  `internal/toolsurface/sandbox.go`, `cmd/keel/sandbox_tool.go`,
  `docs/GBASH-CONTRACT.md`.
- Board linkage: `internal/boardintegration/{task_workspaces,augment,surface}.go`.
- API/service: `internal/taskworkspace/*`, `internal/harnessapi/task_workspaces.go`,
  `internal/harnessapi/api.go`, `internal/accessgate/matrix.go`,
  `internal/harnessapi/identity.go`, `cmd/keel/serve.go`.
- Device/store: `internal/store/{devices,task_workspaces,workspace_run_leases}.go`,
  `internal/harnessapi/devices.go`, `cmd/keel/device*.go` (local-kind migration).
- Docs: `site/docs/core/agentapi.md` + `site/docs/zh/core/agentapi.md`,
  `docs/RUNBOOK.md`, `docs/GBASH-CONTRACT.md` (no OpenAPI artifact exists).
- Tests/evidence: list in `tasks.md`; evidence collected only when slices land.

## Open Owner/Void decisions

Recommended defaults, detailed in `design.md` §11:

1. **Channel naming**: exact `tasks/<taskId>` via a single board-log write
   (recommended, board module unchanged) vs `tasks/<workspaceId>` via two-step
   board HTTP. Task ID is unknown before the root task exists, so exact naming
   requires the board-log seam.
2. **Bot access surface**: bound folder exposed through the workspace sandbox
   run surface (recommended first) vs replacing the OwnerBot session's layerfs
   `/workspace` and file tools directly (separate session-workspace carve-out).
3. **Host device parent**: reserved local host device `device://local`
   (recommended; needs the `devices.kind`/nullable-address migration in D3) vs
   caller-named existing device.
4. **Workspace exposure/write posture**: canonical host path visible only to
   the creator or a `sandbox.manage` caller; default allow writes inside the
   bound root with optional deny/allow guard. Alternative: deny-by-default
   writes with explicit allow paths, no host path in responses, or a new
   workspace permission key.
5. **Cleanup timing**: clean only on irreversible `completed`/`canceled` while
   `failed` keeps its binding for board reopen; the alternative is immediate
   cleanup of `failed`, which forces a fresh request on reopen.

## Refs

- `https://github.com/jixoai/keel/issues/551`
- `https://github.com/jixoai/fde2e-void/issues/50`
- `openspec/changes/keel-bash-modules/tasks.md` slice 3 (profile binding/run)
- `openspec/changes/keel-sandbox/design.md` (§2 workspace/sandbox boundary,
  §4 readOnly decision), `openspec/changes/keel-work-ia/specs/device-sandbox/spec.md`

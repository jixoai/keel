# Design: keel-task-workspace-link (planning only)

> Refs `jixoai/keel#551`, `jixoai/fde2e-void#50`. Baseline `origin/main` @
> `82616bbc` (2026-12-21). No production code is changed by this change.

## 1. Verified baseline and constraints

- **Board** is external `github.com/jixoai/keel-board v0.2.1` (`go.mod:10`),
  mounted beside `httpapi` at `/v1/board` and `/v1/board/`
  (`cmd/keel/serve.go:1958-1959`). `POST /v1/board/channels {path}`
  (`server/messages.go:106`) and `POST /v1/board/tasks {channel,text,labels,
  needs,for,claim,lease,token}` (`server/tasks.go:329`, `protocol/types.go:320`)
  have no session/sandbox/workspace fields. Task root IDs are assigned from the
  board head inside the write (`server/tasks.go:584`); channel paths are
  immutable (`protocol/validate.go:86-90`); there is no rename/move/delete
  channel route. Keel's response augmentation only adds `archived` and `moves`
  (`internal/boardintegration/augment.go:243-257`). Channel ownership is a
  keel-side relation written after create and repaired by `ChannelOwners.Run`
  (`channel_owners.go:92-137,284,591`); board and keel cannot share a
  transaction across the module boundary.
- **Board task IDs are opaque refs** (`protocol/types.go:146,195`) and the
  idempotency key is `id` or `Idempotency-Key` with a write-place digest
  (`server/tasks.go:343-357`, `server/idem.go:15,125`).
- **Session/sandbox are separate calls**: `POST /v1/sessions {sessionId?,botId?}`
  (`internal/httpapi/server.go:421-453`) requires `bot.invoke` on the Bot and writes
  Bot/Account/created-by owner tuple (`cmd/keel/session_owner.go:23-74`;
  `internal/store/session_ownership.go:54-128`); the session is private to the
  Bot's Account. Device-sandbox rows are `POST /v1/device-sandboxes
  {deviceId,address,parentAddress,ownerBotId,access}`
  (`internal/harnessapi/device_sandboxes.go:264-272`); addresses are
  `device://<device>` roots and `sandbox://<device>/<name>` children
  (`internal/store/sandboxes.go:324-338`). Grants and selection are
  `POST /v1/bots/{id}/sandboxes` and `POST /v1/sessions/{id}/sandboxes`
  (`bot_session_sandboxes.go:116,217`; `sandbox_grants.go:294,541`); selection
  requires the session Bot's effective access. `showDeviceSandbox` emits
  `profile:null` today (`device_sandboxes.go:253`) because the durable
  profile binding is still unchecked in `keel-bash-modules` tasks 4.0a-4.6
  (`tasks.md:314-388`).
- **Sandbox runtime is read-only for host content**: `validateMounts` refuses a
  mount with `readOnly:false` (`internal/sandbox/definition.go:581`);
  `/workspace`, `/`, `/bin`, `/usr/bin`, `/tmp` are reserved
  (`definition.go:206`); writes outside `/workspace` and `/tmp` or into a host
  mount are denied (`internal/sandbox/rules.go:12,38-46`). Host paths must be
  canonical absolute directories inside `KEEL_SANDBOX_HOST_ROOTS`, outside
  forbidden roots (CAS, keel home, ephemeral layerfs), and the root cannot be
  `/` (`definition.go:602-670`; `cmd/keel/sandbox_tool.go:269,317`). The HTTP
  device-sandbox create body has no rules/profile fields yet
  (`device_sandboxes.go:264-272`). `Service.Run` still requires definition
  ownership (`internal/sandbox/service.go:338-347`).
- **Session Bash workspace is layerfs**, mounted at `/workspace`
  (`cmd/keel/serve.go:860,885`; `internal/bashbridge/layerworkspace.go:30,187`);
  file tools read/write the layerfs manifest (`internal/fileplugin/service.go`),
  and no production code reads `session_sandboxes` to choose the Bash workspace.
  The model `sandbox` tool is a separate definition surface
  (`cmd/keel/sandbox_tool.go`; `internal/toolsurface/sandbox.go`).
- **Writable host backend**: gbash `fs.ReadWrite` exists and uses `os.Root` /
  canonical-root containment plus `SymlinkDeny` policy; Windows/js return
  unsupported (`gbash/fs/readwrite_posix.go`, `readwrite_windows.go`,
  `readwrite_js.go`). Keel only uses it for short-lived temp workspaces
  (`internal/bashbridge/workspace.go:66-95`) and `docs/GBASH-CONTRACT.md:368-371`
  forbids direct host read-write backends outside short-lived temp roots; R2
  (`:583`) states gbash is not a hardened sandbox.
- **Schema**: tenant schema is PostgreSQL + SQLite parity, currently SQLite
  tenant schema version 31 (`internal/store/sqliteadapter/schema.go:92,125`);
  `sandboxes`, `project_sandboxes`, `bot_sandboxes`, `session_sandboxes` are in
  `rlsTenantTables` (`internal/store/rls.go:161-164`) and `schema.sql:2217-2330`.
  Device removal plans enumerate child sandboxes and association rows
  (`device_dependencies.go:175,256`; `sandboxes.go:806`).

## 2. Goals and non-goals

**Goals**

1. Bind one host directory (or one host file via a guarded parent root) as a
   read-write **workspace sandbox** under the deployment's host-root policy.
2. Provision it with an OwnerBot session, grant, selection, dedicated channel and
   root task in one idempotent call, and read the association back.
3. Keep read-only default for every non-workspace sandbox; no arbitrary host root.
4. Clean runtime bindings on terminal task states without touching the host folder,
   board history or session ledger.
5. Reuse `keel-bash-modules` slice 3's profile binding and address-based run; no
   second profile store or evaluator.

**Non-goals**

- No board module change, no board schema/event change, no SSE rewrite.
- No UI work (`KeelHarnessBoardView` is #550).
- No host folder copy, snapshot, deletion, sync or backup.
- No new permission key, no new board label convention.
- No full session Bash/file-tool rebinding in this change without decision D2
  (see §11); the sandbox/run surface is the first executable surface.

## 3. Semantics: which "workspace"

Three planes stay distinct:

| Plane | Owner / truth | Mutability | This change |
|---|---|---|---|
| Session layerfs `/workspace` | Keel layerfs + manifest; event-sourced | per-session, captured | unchanged for unbound sessions |
| Sandbox device `/host` | host mount, read-only | read-only | unchanged |
| **Workspace sandbox** | bound host folder, Keel profile + association | read-write inside bound root under guard | **new `workspace` kind** |

The workspace sandbox's bound host directory is exposed at the sandbox's
`/workspace` (not `/host`): the carve-out replaces the per-run throwaway `/workspace`
only for `kind:"workspace"` sessions, while `/bin`, `/usr/bin`, `/tmp` remain
memory layout mounts and other host content is unreachable. The workspace kind
allows exactly one writable mount, forbids mapped host executables and file
aliases, and rejects more than one mount. The session layerfs plane is not
mounted into a sandbox run.

## 4. Workspace sandbox policy and security invariants

- **Deployment gate**: host roots remain `KEEL_SANDBOX_HOST_ROOTS`. Workspace
  kinds additionally require an explicit operator opt-in
  `KEEL_SANDBOX_WORKSPACES_ENABLED=1`; absent or false returns
  `sandbox_host_workspace_disabled` (403/422). Read-only host sandboxes continue
  to work when only `KEEL_SANDBOX_HOST_ROOTS` is set. (Name is a proposal;
  see decision D4/slice 1.)
- **Root validation** at create and every run/open: absolute, existing, not a
  filesystem root, symlink-canonicalized with `EvalSymlinks`, inside one configured
  `HostRoots` entry, outside every `ForbiddenRoots` entry, and not the canonical
  root of a configured host root if that would overlap a forbidden root. The
  catalog's existing `ResolveDeviceRoot`/`checkRootAllowed` path is reused; a
  path swapped for a symlink after create refuses the run before opening the host FS.
- **Single-file bind**: if the selected path is a regular file, the stored root
  is its canonical parent directory; the profile is `files.default=deny` with an
  allow rule for the one sandbox path `/workspace/<basename>`; reads/writes outside
  that file are denied. Directory bind uses `files.default=allow` unless
  `allowPaths` is supplied (then default deny).
- **Write guard**: for a write-class action on the workspace mount, evaluate
  rules as `deny > guardian > allow`, then `files.default`; paths outside the
  mount or concatenating `..`/escaped symlinks are denied before the host
  backend sees them. Optional `denyPaths` and `allowPaths` are stored on the
  bound profile; deny always wins. A write to a read-only mount keeps
  `read_only_mount`; a non-workspace kind can never set `readOnly:false`.
- **Confinement**: use gbash's root-confined `fs.ReadWrite` (os.Root) with
  `SymlinkDeny`, backed by a keel policy hook implementing the guard. This is
  **not** an OS syscall sandbox; no host executable mapping is allowed for a
  workspace kind, no network is enabled, and the GBASH contract gets an explicit
  carve-out + R2 caveat (`docs/GBASH-CONTRACT.md` amendment) rather than a silent
  exception.
- **Unsupported platforms**: Windows/js return typed `sandbox_unsupported`
  (existing host-device contract) and workspace creation/run refuses before write.
- **Permissions**: creating/binding a writable workspace needs `sandbox.manage`
  at tenant scope; running needs `sandbox.run` plus effective `write` access and
  explicit session selection (`keel-bash-modules` 4.4); reading stays
  `sandbox.read` + row visibility. No arbitrary root may be chosen by a
  lower-scope caller; path validation runs before any row is written.
- **Audit**: every create/refusal/cleanup writes `auth_events` with tenant, actor,
  task/channel/session/sandbox ids, result and code. Tenant-visible audit rows
  carry a canonical-path SHA-256 fingerprint and mount point, never the absolute
  host path; sandbox audit follows the existing "mount point, not host path" rule.
- **Capabilities**: `GET /v1/sandboxes` `policy.writableDevices` becomes true
  only when the workspace kind is enabled; otherwise it remains false.

## 5. Orchestration API

### 5.1 `POST /v1/task-workspaces`

Request headers: `Idempotency-Key` required, 1-200 chars, same storable/prefix
rules as board client IDs (`sync:`/`schedule:`/`watch:` refused). Body (unknown
fields rejected):

```json
{
  "text": "task root text (1..10000 chars, required)",
  "workspace": {
    "hostPath": "/absolute/host/folder-or-file",
    "denyPaths": ["/workspace/build/**"],
    "allowPaths": []
  }
}
```

`denyPaths`/`allowPaths` are optional sandbox-path prefixes inside `/workspace`;
empty `allowPaths` keeps `files.default=allow`. The Bot is the tenant OwnerBot
(`store.OwnerBotID`), and the session is OwnerBot-owned; the caller is recorded as
`created_by_account_id`. A channel is optional (`channel`); when omitted the
channel is `tasks/<taskId>` (the exact derived shape), computed in the same board
write as the root task.

Success response (`201` new, `200` replay/resumed; `replayed` boolean):

```json
{
  "taskId": "123",
  "channel": "tasks/123",
  "sessionId": "…",
  "sandboxId": "sandbox://local/taskws-…",
  "workspace": {
    "hostPath": "/absolute/host/folder",
    "mountPath": "/workspace",
    "mode": "read-write",
    "state": "ready"
  },
  "state": "ready",
  "replayed": false
}
```

`taskId` is always the board root ref string. `workspace` is the object Void
receives; `hostPath` is returned to the creating caller (who supplied it) and to
`GET` only under §5.3. After cleanup the association stays with `state:"cleaned"`;
a replay returns the original ids with the current state and `replayed:true`.

### 5.2 Idempotency and convergence (no cross-store ACID)

Board and Keel stores cannot share a transaction. The orchestrator therefore
uses a durable request row and deterministic IDs:

1. `POST` validates auth, body, host path, deployment gates and computes a digest
   of `(tenant, caller account, text, channel-or-default, canonical hostPath,
   guard lists)`. It reserves `task_workspace_requests(tenant_id,
   idempotency_key, digest)` in one store transaction. Same key + same digest
   resumes; same key + different digest returns `409 task_workspace_idempotency_conflict`.
2. The request row stores stable `session_id` (UUIDv5 of tenant + key), planned
   `sandbox_id` (`sandbox://<hostDevice>/taskws-<hash>`), and state
   `reserved -> provisioning -> board -> ready | failed`. No ids are regenerated
   on retry.
3. Steps are individually idempotent: `CreateOwnedSession` (same ownership is
   idempotent; a conflicting owner is `409 task_workspace_conflict`), sandbox
   row/profile create (existing identical row converges; conflicting row is
   `task_workspace_conflict`), bot grant upsert, session selection insert, then
   one board log write with idempotency key `task-workspace:<key>` and digest
   `tenant|channel|text|workspace-id`. The board write emits `channel.created`
   (when new), `message.posted` and `task.created` in one transaction, assigns
   the root task id, and records the task id on replay.
4. After the board write commits, the store inserts `task_workspaces` and marks
   the request `ready` in one transaction (with the audit row). A crash before
   this point leaves a retryable request row; a retry reads the board replay
   result and finishes. A staler-than-TTL `provisioning` request without a board
   task is cleaned or failed by the reconciler, never silently reported ready.

No host content is copied or snapshotted. Partial progress is repaired by retry
or the reconciler, not hidden.

### 5.3 Read-back

`GET /v1/task-workspaces/{taskId}` returns the association and current state:
`{tenant? omitted, taskId, channel, sessionId, sandboxId, workspace:{hostPath,
mountPath,mode,state}, state, createdAt, updatedAt, cleanedAt?}`. Missing or
invisible is `404 task_workspace_not_found` (no existence leak). Visibility:
the creator account, or a caller holding `sandbox.manage` at tenant scope, and
must still pass the gate (`sandbox.read`). The host path is omitted if only the
gate key was held.

Board task JSON gets a `workspace` augmentation (keel-owned, no board schema
change): `{sandboxId, sessionId, channel, mountPath, mode, state}` for a ready
task when the caller can read the task workspace; otherwise the field is
omitted. `GET` is the only response that carries `hostPath`. Augmentation
queries `task_workspaces` by the page's task ids and never rewrites SSE frames.
The board authorizer still decides channel visibility and `moves`.

### 5.4 Permission gate and audit

- Route matrix: `POST /v1/task-workspaces` → `ModeKey sandbox.manage`;
  `GET /v1/task-workspaces/{taskId}` → `ModeKey sandbox.read`.
- Handler re-checks all composite capabilities before the first side effect:
  `sandbox.manage` tenant scope; `session.write` held (`POST /v1/sessions` gate);
  board write ability (`board.write` or `board.manage` at held scope, with the
  same channel-create bootstrap as board channel creation); `bot.invoke` on the
  OwnerBot resource; host workspace deployment gates; existing row/device
  existence. A denial writes a `permission.denied`/`task_workspace.refused` audit
  row and creates nothing.
- No new permission key. If `keel-bash-modules` task 4.0 adds `sandbox.grant`,
  orchestration's internal provisioning grant is covered by `sandbox.manage`
  (provisioning, not a standalone grant); this is an explicit coordination note,
  not a new key.
- Finalization/cleanup writes the association state change and `auth_events` row
  (`task_workspace.created`, `task_workspace.cleaned`) in the same store
  transaction, so success cannot be unaudited.

### 5.5 Error and refusal codes

| Code | Status | Meaning |
|---|---|---|
| `task_workspace_invalid` | 400 | malformed body, path, guard list or text |
| `task_workspace_idempotency_required` | 400 | missing/empty `Idempotency-Key` |
| `task_workspace_idempotency_conflict` | 409 | same key, different digest |
| `sandbox_host_workspace_disabled` | 403 | `KEEL_SANDBOX_WORKSPACES_ENABLED` not on |
| `sandbox_host_root_denied` | 422 | host path outside roots / forbidden / root / unresolvable |
| `workspace_host_path_denied` | 422 | single-file guard or guard list denies |
| `owner_bot_unavailable` | 409 | OwnerBot missing/archived/decision model |
| `forbidden` | 403 | composite permission denial (flat accessgate shape) |
| `board_disabled` / `task_workspace_board_unavailable` | 409/503 | board module disabled or unreadable |
| `task_workspace_conflict` | 409 | session/sandbox/channel/task already bound differently |
| `sandbox_not_authorized` | 403 | existing selection/grant refusal during provisioning |
| `sandbox_unsupported` | 422/501 | platform without host read-write support |
| `task_workspace_not_found` | 404 | missing/invisible readback |
| `task_workspace_cleaned` | 409 | create against a cleaned association/request |
| `task_workspace_cleanup_failed` | 500/503 | cleanup refused/retryable (not reported cleaned) |

## 6. Durable association and lifecycle

PostgreSQL `schema.sql` and SQLite `tenantSchemaV32` (next after 31) add:

- `task_workspaces(tenant_id, task_id, channel, session_id, sandbox_id,
  workspace_host_path, workspace_mount, workspace_mode, state, created_by_account_id,
  owner_bot_id, created_at, updated_at, cleaned_at, last_error)` with PK
  `(tenant_id, task_id)`, unique `(tenant_id, channel)`, partial unique
  `(tenant_id, sandbox_id)` and `(tenant_id, session_id)` for non-cleaned rows,
  and RLS tenant isolation. `task_id` is text (board refs are opaque).
- `task_workspace_requests(tenant_id, idempotency_key, digest, state, session_id,
  sandbox_id, channel, task_id, response_json, created_at, updated_at,
  last_error)` with PK `(tenant_id, idempotency_key)` and RLS.

Lifecycle states: `reserved`, `provisioning`, `board`, `ready`, `cleaning`,
`cleaned`, `failed`. Cleanup runs asynchronously in `taskworkspace.Cleaner`
(startup + periodic, multi-replica safe): it reads ready/failed associations,
reads the board task state through the board surface's in-process API (never
raw board SQL), and for `completed` or `canceled` (irreversible terminal states)
moves `ready -> cleaning` atomically, removes `session_sandboxes` selection and
the `bot_sandboxes` provisioning grant, then deletes the workspace sandbox row
via the same store constraints; an active sandbox run (`sandbox_in_use`/active
gate) is retried later rather than interrupting host writes. It never deletes
the host folder, board channel/task/history, session ledger, or session row.
The association remains as a cleaned tombstone. `failed` is retained because
the board allows `reopen` (`server/tasks.go:1301-1310`); if a task is reopened,
the binding stays valid. Explicit cleanup of a failed/abandoned task may use the
same cleaner only after it is terminal (open decision D5).

## 7. Board linkage

- `internal/boardintegration/task_workspaces.go` adds an internal
  `CreateWorkspaceTask` write and `WorkspaceViews` read over `Surface.Board()`
  (the documented board write seam, `surface.go:585`) and the existing
  `Authorizer`/`ChannelOwners` (no second ACL). It uses the board log's
  idempotency + single update to emit channel/task events and derives
  `tasks/<taskId>` in the transaction; caller permission uses the same
  `board.write`/`board.manage` rule as channel creation. After commit it writes
  the caller's `board_channel` owner relation (or relies on the existing
  `ChannelOwners` scan to repair a crash window from `channel.created`).
- `augment.go` adds `workspace` to task/message JSON only for callers who pass
  the task-workspace read gate; `GET /v1/task-workspaces/{taskId}` remains the
  authoritative readback including `hostPath`. SSE, error bodies and non-JSON
  responses stay untouched.
- Board module `v0.2.1` is not patched; no board schema/event changes.

## 8. Interaction with `keel-bash-modules` slice 3

- Slice 3 introduces durable profile binding keyed `(tenant_id, sandbox_id)`,
  the single evaluator, `PUT profile`, `Service.Run` over an address,
  `POST /v1/device-sandboxes/{address}/runs`, and address-based model sandbox
  refs (`tasks.md:314-388`). This change **consumes** that profile storage and
  evaluator: workspace creation writes a profile of `kind:"workspace"` through
  the same writer, and `sandbox run` over the workspace address uses the same
  selection (`session_sandboxes`) and effective-access checks. No second
  evaluator, no duplicate `sandbox_profiles` table.
- Task-workspace slice 2 is blocked until slice 3 tasks 4.0a-4.4 land (or are
  implemented together as one profile schema slice); workspace kind adds a new
  allowed kind/mount exception to the shared validator, not a fork.
- `session_sandboxes` selection created here is the explicit row slice 3's
  `Service.Run --session` requires; no implicit selection.
- Task-workspace creation's internal OwnerBot grant uses `sandbox.manage` as
  noted in §5.4; if slice 3 adds `sandbox.grant`, that key governs standalone
  grant/revoke commands, not this provisioning composite.

## 9. Slices, files, tests, acceptance and evidence

Tasks are detailed in `tasks.md`. Acceptance gates per slice: focused tests plus
PG and SQLite parity for store; `go test -race -p 1` on touched packages; no new
handler without accessgate matrix + endpoint catalog coverage; `git diff --check`;
OpenSpec strict validation; docs en/zh parity. Evidence only when a slice lands:
golden request/response transcripts, retry/crash convergence logs, refusal
transcripts by code, path/symlink/host-root security tests, PG/SQLite scope
matrix, board augmentation before/after JSON, cleanup before/after row snapshots
and host folder checksum proving non-destruction.

## 10. Non-goals and risks

- **gbash is not a hardened sandbox** (`docs/GBASH-CONTRACT.md:583`): the guard is
  a policy layer over a root-confined FS, not OS-level containment. Mapped host
  executables are forbidden for workspace kinds; deployments needing hostile
  tenant isolation should add OS/container isolation separately. This is the
  main security risk and needs explicit Owner acceptance.
- **Cross-store convergence**: a crash between board commit and association
  finalization is repaired by retry/reconciler; no claim of a shared transaction.
- **Mutable host folder**: external edits are not in the event log; association
  records path/hash, not file bytes. Board/session history stays intact after
  cleanup; reopening a cleaned binding needs a new request/key.
- **Local host device**: workspace sandbox needs a device anchor; see D3.
- **OwnerBot visibility**: orchestration uses `bot.invoke` on OwnerBot and
  creates a Bot-owned session private to OwnerBot's Account; callers who are not
  super-admins/local-admin need the normal session access/sharing model. Sharing
  OwnerBot with tenant admins is out of scope and must not be silently invented.

## 11. Open Owner-level decisions

1. **Channel naming / board ID timing**: recommended `tasks/<taskId>` implemented
   by an internal board-log write (exact, one atomic board event batch, board
   module unchanged). Alternative: `tasks/<workspaceId>` via two-step public board
   HTTP calls (no board integration seam, but the channel does not equal task ID
   and a crash can leave a created channel without a task). Confirm Void accepts
   `tasks/<taskId>` and "no channel reuse".
2. **Execution binding surface**: recommended first release exposes the bound
   folder through the workspace sandbox's `/workspace` and `sandbox run`/sandbox
   tool (with slice 3), not by replacing the OwnerBot session's layerfs Bash/file
   tools. Full session-tool binding (Bash and read/write/edit directly on the host
   folder, changing manifest/capture semantics) is a separate higher-risk change
   for an explicit Owner decision.
3. **Host device anchor**: recommended reserved local host device `device://local`
   (auto-provisioned when host roots + workspace opt-in are configured; device
   `kind:"local"` vs SSH; no probe claim) vs requiring callers to pass an existing
   device ID. Workspace sandbox rows remain normal device-bound sandboxes.
4. **Workspace policy exposure**: recommended tenant-scoped `sandbox.manage`
   for writable workspace creation (high-risk but no new key), guard lists
   optional with `files.default=allow` inside root, and `hostPath` visible only to
   creator/`sandbox.manage`; alternatives are deny-by-default writes or a new
   `workspace` permission key, both larger product decisions.
5. **Cleanup timing**: recommended cleanup only on irreversible `completed` and
   `canceled`; `failed` retains the binding while `reopen` exists. If Owner wants
   `failed` to clean immediately, reopening a failed task must create a fresh
   workspace request (and Void must accept that).

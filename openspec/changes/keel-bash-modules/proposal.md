# Proposal: keel-bash-modules

> Owner direction 2026-12-15: sandbox, project and board are three orthogonal modules that
> embed into each other and MUST be usable from `bash`/agent tooling. Refs
> `jixoai/keel#228`, `jixoai/keel#159`. Baseline `origin/main` @ `0734cc58`.
>
> **Design only.** This change adds no product behavior. A/B/C review is required and is
> not claimed here. No spec delta is written yet; the delta lands with slice 1a so the
> contract is frozen before code.

**Why zero deltas.** This change intentionally declares `skip_specs: true`. It freezes a
contract and changes no behavior; writing `ADDED Requirements` now would make
unimplemented behavior look shipped. The first behavior slice (1a) MUST carry the
`bash-modules` delta and the modified `tool-surface`/`sandbox`/`work-navigation`/
`agent-board`/`identity-access` deltas; tasks 0.4 is the gate. `openspec validate
--strict` accepts this docs-only exemption, and the proposal's contract is reviewable
without pretending it is a spec.

## Why

The three modules already exist, but at three different maturity levels and with three
different caller models:

- **Sandbox** has a device-bound CLI (`keel sandbox list|create|delete|grant|revoke`,
  `cmd/keel/sandbox.go:68`) over `/v1/device-sandboxes`, and separately a model-facing
  `sandbox` tool over a process-local capability model (`internal/sandbox/definition.go:118`,
  `internal/toolsurface/sandbox.go:16`). The two objects share a name and nothing else.
- **Project** has a CRUD CLI (`cmd/keel/project.go:33`) over `/v1/projects`, but no
  `show`, no association reads, no sandbox grant commands, and no board composition.
- **Board** has a rich HTTP surface (`internal/boardintegration/surface.go:390`,
  mounted at `cmd/keel/serve.go:1846`) and zero CLI/agent surface: `keel board` does not
  exist (`cmd/keel/main.go:50`), and no board tool is in the model surface
  (`internal/toolsurface/surface.go:24`).
- An agent's `bash` runs in a virtual gbash shell with no host binaries and no network
  (`internal/bashbridge/sandbox.go:20`), so it cannot invoke `keel` today; the command
  injection seam exists but is used only for `jobs/ps/nohup`
  (`internal/bashbridge/commands.go:18`, `cmd/keel/serve.go:868`).

If the three module lanes proceed independently, each will invent a command grammar, an
error shape and a permission mapping. This proposal freezes one contract first: one
command grammar, one envelope, one permission decision, one approval path.

## What Changes

### 1. One command grammar, two hosts, no new engine

The operator surface is three sibling verbs, exactly like the existing `keel device`:

```
keel sandbox ...
keel project ...
keel board ...
```

There is deliberately **no `keel bash` wrapper**. The shell is already the dispatcher;
a wrapper would add a fourth vocabulary without adding a capability.

Two hosts execute the same dispatcher; not every verb is registered on every host yet:

| Host | Caller | Transport | Implementation |
| --- | --- | --- | --- |
| Operator CLI | account login or Bot key | HTTP to a running `keel serve` | thin client, same as `cmd/keel/cli_client.go:1` |
| Agent `bash` | the Session's principal | in-process function call | one injected `keel` command in the gbash command view |

Both hosts call one dispatcher package (`internal/modulecli`, new) whose table is closed:
`{sandbox, project, board} × {verb}`. There is no plugin registry, no command discovery,
no generic "module engine". An unknown verb is a usage error (exit 2), not a dynamic
lookup. The operator host registers all three modules; the agent host registers the
sandbox and project subset until the board module exposes an in-process read API (§7).

The operator CLI MUST stay a thin client: it never opens the database, never re-implements
a rule, and never gains a second transport. The board HTTP surface remains the only board
API; `keel board` is a client of it. The agent host calls the same services in-process
because gbash has no network and no host `keel` binary; it is a host adapter, not a second
implementation.

### 2. Output and exit contract

Every command accepts `--json`. The contract is:

- **Success**: exactly one JSON document on stdout, newline-terminated, no logs or
  progress. Lists are `{"<plural>": [...], "cursor": "..."?, "truncated": bool?}`; a
  single resource is `{"<singular>": {...}}`; a mutation adds only the facts that apply
  (`created`, `updated`, `removed`).
- **Failure with `--json`**: stdout is empty; exactly one error document on stderr:
  `{"error":{"code":"...","message":"...","hint":"...","requiredKey":"...","reason":"...","scope":"...","fields":[...],"retryable":false}}`.
  Only the fields the server actually supplied are present: the accessgate carries
  `requiredKey`/`reason`/`scope` (`internal/accessgate/guard.go:206`), the board carries
  `code`/`message`/`hint` (`keel-board@v0.2.1/protocol/errors.go:167`), and a handler error
  carries `code`/`message`. The CLI MUST NOT rewrite one layer's code into another's:
  `forbidden` stays `forbidden`, `message_not_found` stays `message_not_found`, and
  `permission_denied` is only the model-tool code (`internal/toolauth/authorizer.go:85`).
- **Human mode**: tabwriter tables for lists, key/value lines for `show`, raw command
  stdout for `sandbox run`. Errors stay on stderr as `keel: <message>` plus
  `  required permission: <key>`.
- **Selectors for composition**: list commands also accept `--ids` (one id per line) and
  `--addresses` (one sandbox address per line). They are mutually exclusive with `--json`;
  they exist so an agent shell can pipe without requiring `jq`, which is not a gbash
  command.
- **Exit codes**:

| Code | Meaning |
| --- | --- |
| 0 | success |
| 1 | refused or failed (the error document names the code) |
| 2 | usage or argument error, before any request |
| 3 | pending human/owner approval (`--no-wait` on a write, or `guardian_pending`) |
| 125 | sandbox could not start (internal error; `sandbox run` only) |
| 126 | sandbox refused to execute (permission, policy, guardian denial, quota; `sandbox run` only) |
| 127 | command is not in the sandbox's command view (`sandbox run` only) |

`keel sandbox run` propagates a completed command's exit code 0–124. A child exit in
125–127 is reported as `exitCode` in the result document but the process exit uses the keel
meaning; scripts that need the exact child code read the JSON. Exit 3 is only keel's
"pending" signal on a `--no-wait` write/run; an executed child that exits 3 carries
`executed:true` and `exitCode:3` in the JSON, so the two cases stay distinguishable.
Every other command uses only 0/1/2/3.

### 3. Sandbox surface

The target is one addressable object, `sandbox://<device>/<name>` (device root
`device://<device>`), with one policy profile. Today the address row and the policy
definition are separate (`internal/store/sandboxes.go:89` versus
`internal/sandbox/definition.go:118`); this proposal makes the address the only sandbox
reference and attaches the runtime profile to it. The old definition-name reference is
retired before `keel-sandbox` is archived (alpha zero-compat).

| Command | Slice | HTTP route | Permission | Idempotency | Output |
| --- | --- | --- | --- | --- | --- |
| `keel sandbox list [--device <d>] [--parent <addr>] [--json\|--addresses]` | 1a | `GET /v1/device-sandboxes?device=<d>&parent=<addr>` (new `parent` query filter) | `sandbox.read` + row visibility | read | table / `{"sandboxes":[...]}` |
| `keel sandbox show <address> [--json]` | 1a | `GET /v1/device-sandboxes/{address}` (new) | `sandbox.read` + `read` grant | read | key/value / `{"sandbox":{...}}` |
| `keel sandbox create --parent <addr> --name <n> --owner <bot> [--access ...] [--allow-path ...] [--deny-path ...] [--allow-command ...] [--deny-command ...]` | 3 | `POST /v1/device-sandboxes` (body extension: `allowPaths`/`denyPaths`/`allowCommands`/`denyCommands`; today the body has only device/address/parent/owner/access, `internal/harnessapi/device_sandboxes.go:96`) | `sandbox.manage` | not idempotent: duplicate address is `409 sandbox_exists` | `{"sandbox":{...},"created":true}` |
| `keel sandbox update <address> [--owner] [--access] [--allow-path ...] ... [--consent <decisionId>] [--request-id]` | 4 | `PATCH /v1/device-sandboxes/{address}` (new) | `sandbox.manage` + owner | state-idempotent; a loosening needs consent | `{"sandbox":{...},"updated":true}` |
| `keel sandbox delete <address> [--consent <decisionId>] [--request-id]` | 4 | `DELETE /v1/device-sandboxes/{address}` | `sandbox.manage` + owner | repeat is `404 sandbox_not_found` | `{"sandboxId":"...","removed":true}` |
| `keel sandbox grant <address> --bot <botId> [--access read[,write][,delete]] [--request-id]` | 3 | `POST /v1/bots/{botId}/sandboxes` | `sandbox.grant` (new key) | upsert; `created:false` on repeat | `{"sandboxId","botId","access","created"}` |
| `keel sandbox revoke <address> --bot <botId> [--request-id]` | 3 | `DELETE /v1/bots/{botId}/sandboxes/{address}` | `sandbox.grant` | repeat is 404 | `{"sandboxId","botId","removed":true}` |
| `keel sandbox profile set <address> --kind virtual\|host [--host-root <point>=<path>] ... [--quota <json>] [--guardian-timeout-ms N]` | 3 | `PUT /v1/device-sandboxes/{address}/profile` (new) | `sandbox.manage` + owner | state-idempotent | `{"profile":{...}}` |
| `keel sandbox run <address> (-c <script> \| -- <argv...>) [--session <id>] [--timeout <ms>] [--no-wait] [--json]` | 3 | `POST /v1/device-sandboxes/{address}/runs` (new) | `sandbox.run` + `write` grant (+ session selection) | never idempotent; `--request-id` is audit only | raw stdout / `{"run":{...}}` |
| `keel session sandbox list <session> [--json]` | 1a | `GET /v1/sessions/{id}/sandboxes` | `sandbox.read` | read | table / `{"sandboxes":[...]}` |
| `keel session sandbox set <session> <address...> [--json]` | 3 | `GET` + `POST`/`DELETE /v1/sessions/{id}/sandboxes` (reconcile; no bulk route yet) | `sandbox.manage` (the implemented matrix; `design/work-ia/DESIGN.md:633` says `session.write`, a key decision tracked below) | adds upsert, removes 404 on repeat; the CLI reports the applied add/remove diff | `{"sessionId","selected":[...],"added":[...],"removed":[...]}` |

The `list --parent` filter is server-side (`parent_address = ?`), not a post-read client
filter: a truncated page must not hide matching children. `show` is the only way to read
one address. With `sandbox.read` held, a missing or invisible address is
`404 sandbox_not_found`; without the key, the accessgate answers `403 forbidden` before the
handler.

The `show` document never publishes an absolute host path or an ENV value (the same rule
as `internal/sandbox/service.go:109`). It publishes mount points, rule counts and modes,
command names, ENV **keys**, quota, the address row, and the caller's effective access.
Every address placed in a path segment is `url.PathEscape`d; the server's one-segment
wildcard decodes it back to the address (the existing convention in
`cmd/keel/sandbox.go:14`):

```json
{"sandbox":{
  "sandboxId":"sandbox://local/support",
  "deviceId":"local",
  "parentAddress":"device://local",
  "ownerBotId":"owner",
  "access":"read,write",
  "allowPaths":["/srv/support"],"denyPaths":[],
  "allowCommands":["ls","cat"],"denyCommands":[],
  "profile":{"kind":"virtual","mountPoints":["/srv/support"],"fileDefault":"deny",
             "fileRules":1,"commandDefault":"deny","commands":["ls","cat"],
             "envKeys":["LANG"],"quota":{...},"guardianTimeoutMs":5000,"revision":3},
  "grants":{"projects":[{"projectId":"...","access":"read"}],
            "bots":[{"botId":"...","access":"read,write"}],
            "sessions":[{"sessionId":"..."}]},
  "effectiveAccess":"read,write",
  "createdAt":"...","updatedAt":"..."}}
```

`sandbox run` resolves the caller in this order, and fails closed at the first miss:

1. the address row exists in the tenant (`store.GetSandbox`);
2. the caller has a Bot principal: a Bot key, or `--session <id>` whose Bot is the
   principal (a human account login without either is
   `sandbox_bot_principal_required`);
3. `sandbox.run` is granted;
4. the Bot's effective access on the address includes `write`, using the existing union
   of project grant, Bot grant and device-root owner (`internal/store/sandbox_grants.go:436`);
5. with `--session`, the address is in that Session's explicit `session_sandboxes` set
   (`internal/store/sandbox_grants.go:361`); an empty set is `sandbox_not_selected`, never
   "all effective grants";
6. the address has a bound profile; unbound is `sandbox_not_provisioned` (no implicit
   default);
7. the profile's rules are the only execution policy; the address row's allow/deny lists
   are compiled into that profile at write time and are not evaluated a second time.

The selection in step 5 has no bash writer today. `keel session` exposes only
pin/unpin/pins/reorder (`cmd/keel/session_pin.go:30`), while the store and HTTP routes for
`session_sandboxes` exist (`internal/harnessapi/bot_session_sandboxes.go:76`). Slice 1a
adds the read (`keel session sandbox list`), and slice 3 adds the reconcile writer
(`keel session sandbox set`). Until both exist, a Session cannot be given a runnable
address from bash, so `sandbox run --session` is not usable end to end. The writer is a
client-side reconcile over the per-address routes (no bulk route exists): it is not atomic,
and a partial failure returns the applied add/remove diff plus the failing address. The
implemented route gate is `sandbox.manage`; the design says `session.write`
(`design/work-ia/DESIGN.md:633`). The bash surface follows the implemented matrix until the
key decision is made; the mismatch is listed in the gaps, not silently renamed.

A run result carries: `sandbox`, `exitCode`, bounded `stdout`/`stderr`, `truncated`,
`timedOut`, `durationMs`, `denials`, and `requestId`. The command's stdout is the only
thing on stdout in human mode; denials and the summary go to stderr. json mode carries the
bounded capture and `truncated:true` when the profile's `maxOutputBytes` was hit; it never
pretends to carry the complete output. A future `--output <path>` writes the full bounded
stream into the workspace and returns `{path,size,sha256}`.

### 4. Project surface

| Command | Slice | Route | Permission | Idempotency |
| --- | --- | --- | --- | --- |
| `keel project list [--include-archived]` | 1a | `GET /v1/projects` | `project.read` | read |
| `keel project show <id> [--json]` | 1a | `GET /v1/projects/{id}?include=members,sessions,sandboxes,board` (query extension) | `project.read` | read |
| `keel project member list <id>` | 1a | `GET /v1/projects/{id}/members` | `project.read` | read |
| `keel project session list <id>` | 1a | `GET /v1/projects/{id}/sessions` | `project.read` | read |
| `keel project tasks <id> [--state] [--limit] [--after] [--json\|--ids]` | 2 | `GET /v1/board/channels?prefix=<prefix>&limit=1` (exact) and `?prefix=<prefix>/&limit=1` (child) for readability, then board `GET /v1/board/tasks?channel=<prefix>/` | `project.read` + `board.read`; the stored prefix is sent with a trailing `/` so the board selects the subtree | read |
| `keel project create ...` | 5 | `POST /v1/projects` | `project.manage`; a source Session also needs `session.read` | not idempotent: new UUID each call |
| `keel project update <id> ...` | 5 | `PATCH /v1/projects/{id}` | `project.manage` | state-idempotent (only set fields change) |
| `keel project archive\|restore <id>` | 5 | `POST .../archive\|restore` | `project.manage` | state-idempotent |
| `keel project delete <id>` | 5 | `DELETE /v1/projects/{id}` | `project.manage` | repeat is 404 |
| `keel project member add\|remove <id> <bot>` | 5 | existing | `project.manage` | add upserts; remove 404 on repeat |
| `keel project session add\|remove <id> <session> [--add-member]` | 5 | existing | `project.manage` + `session.read` | add upserts; remove 404 on repeat |
| `keel project sandbox add\|remove <id> <address> [--access ...]` | 3 | existing `/v1/projects/{id}/sandboxes` | `project.manage` + `sandbox.grant` | add upserts; remove 404 on repeat |
| `keel project board set <id> --channel-prefix <path>` | 2 | `PUT /v1/projects/{id}/board` (new) | `project.manage` + `board.manage` | upsert; one mapping per project |
| `keel project board remove <id>` | 2 | `DELETE /v1/projects/{id}/board` (new) | `project.manage` | idempotent: `removed:false` when absent |

`project show` returns one document so a shell does not race four reads:

```json
{"project":{...},"members":[...],"sessions":[...],
 "sandboxes":[{"sandboxId":"...","access":"read"}],
 "board":{"enabled":true,"mapped":true,"channelPrefix":"acme",
          "channelExists":null,"channelStatus":"unknown"}}
```

`channelExists` is a boolean only for a caller that holds `board.manage` (the only role
that can verify a channel without a content relation); otherwise it is `null` and
`channelStatus` is `unknown`. When the board module is disabled, `channelExists` stays
`null` and `channelStatus` is `board_disabled`; no board call is made. When no mapping is
stored, `mapped:false`, `channelPrefix:""`, `channelExists:null`, and `channelStatus` is
`unmapped`. `project show` never asserts existence from a filtered list.

`keel project tasks` resolves the mapping first. No mapping is a valid state: exit 0,
`{"tasks":[],"mapped":false}`. Board disabled is `board_disabled` (exit 1). It reads
`GET /v1/board/me` once to require `can.board.read`; without that key it returns
`403 forbidden` with `requiredKey:"board.read"`, because the board's own list filter would
otherwise turn a missing grant into an empty page that looks like "no tasks". Readability
is probed with two exact queries, not a `limit=1` boundary guess: first
`GET /v1/board/channels?prefix=<prefix>&limit=1` (the route filters to readable channels,
`keel-board@v0.2.1/server/messages.go:35`); if the returned path is exactly
`<prefix>`, the project's own channel is readable. Otherwise
`GET /v1/board/channels?prefix=<prefix>/&limit=1`; a non-empty page is a readable child
(`acme/x`), and `acme-b` cannot match because the probe prefix ends in `/`. Both empty is
`board_channel_unavailable` (exit 1, with a `hint` that the channel may be missing or
unreadable); the command does not claim which, and never silently repairs or recreates the
mapping. On a readable channel it calls `GET /v1/board/tasks?channel=<prefix>/` so the
trailing slash selects the subtree.

### 5. Board surface

The board CLI is a **pass-through subset**, not a mirror of all forty board routes. It
covers the reads and task-loop writes an agent needs; sync, attachments, source joins,
audit and projection admin stay web/HTTP-only in this change.

| Command | Slice | Route | Permission | Idempotency |
| --- | --- | --- | --- | --- |
| `keel board status [--json]` | 1a | `GET /v1/board` + `GET /v1/board/me`; `GET /v1/board/sync/status` only when `can.board.manage` | authenticated; `/me` reports `can.board` (status is metadata, not channel content); `board.manage` for the sync half | read |
| `keel board channels [--json]` | 1a | `GET /v1/board/channels` | `board.read`; the board filters to channels the caller can read | read |
| `keel board tasks [--channel <path>] [--state open\|all\|<state>] [--label k=v] [--owner] [--for] [--by] [--needs <id>] [--limit] [--after] [--json\|--ids]` | 1a | `GET /v1/board/tasks` | `board.read`; rows are filtered to readable channels (an unreadable filter yields an empty page, not a 403) | read |
| `keel board task <id> [--json]` | 1a | `GET /v1/board/messages/{id}` | `board.read`; an unknown id OR an unreadable channel returns `404 message_not_found` (the board's no-relation-leak answer) | read |
| `keel board messages --channel <path> [--after] [--limit] [--json]` | 1a | `GET /v1/board/messages` | `board.read` + viewer relation on the channel or an ancestor; an unknown child under a readable ancestor is `200` with `messages:[]`; with no readable ancestor it is the board's `404 not_found`; a key refusal with a relation held is `403 forbidden` | read |
| `keel board post --channel <path> --text <text> [--id <idempotencyKey>]` | 5 | `POST /v1/board/messages` | `board.write` + editor | idempotent by `id`; the CLI generates one when omitted and prints it |
| `keel board task create --channel <path> --text <text> [--claim] [--needs ...] [--label ...] [--id <key>]` | 5 | `POST /v1/board/tasks` | `board.write` + editor | idempotent by `id` |
| `keel board task claim\|renew\|release\|complete\|fail\|block\|unblock\|reopen\|assign\|needs\|cancel <id> ...` | 5 | `POST /v1/board/tasks/{id}/<verb>` | `board.write` + editor | the board's lease/epoch semantics pass through unchanged |
| `keel board batch --file <json> [--id <batchKey>]` | 5 | `POST /v1/board/tasks/batch` | `board.write` + editor | idempotent by the batch request `id` (`CreateTasksRequest.id`, `keel-board@v0.2.1/server/batch.go:191`), not by each task; a retry with the same id and digest replays the landed roots. A task's `key` is a needs reference, not an idempotency key. |
| `keel board channel create <path>` | 5 | `POST /v1/board/channels` | `board.manage` at tenant, or `board.write` for a channel that does not exist yet | the board's idempotent create (`created:false` when it exists) |

`--channel` is passed through unchanged: a bare path is exact, and a trailing `/` selects
the subtree (`keel-board@v0.2.1/protocol/validate.go:95`). `keel board tasks --channel
acme/` is the subtree form; `keel project tasks` always appends the slash for its stored
prefix. The CLI does not guess.

`keel board status` reports only facts its routes carry. `GET /v1/board` supplies
`version` and `syncConfigured`; `GET /v1/board/me` supplies `can.board` and a channel map
capped at 500 (`internal/boardintegration/me.go:119`). `syncEnabled` is in neither: it is
added by the sync augmentation to sync responses
(`internal/boardintegration/augment.go:488`). When `can.board.manage` is true and
`syncConfigured` is true, status calls `GET /v1/board/sync/status` (a `board.manage` route
that is exempt from the sync-off gate) for `syncEnabled` and sync lag; without that role it
reports `syncEnabled:null` and `syncStatus:"not_authorized"`; when `syncConfigured` is
false, `syncStatus` is `"not_configured"`. Status does not report a
board head or a channel count: the head is the `cursor` returned by `keel board tasks`, and
`/me.channels` is capped, so `keel board channels` is the list authority.

Board list routes do not 403 on a missing `board.read` grant: they filter to channels the
caller can read, so a keyless caller sees an empty page. The CLI does not add a key
pre-check (that would relabel the board's own answer); `keel board status` surfaces
`can.board` so the empty page is explainable. `keel board task` never returns 403: an
unknown id or an unreadable channel is `404 message_not_found`, and a readable ancestor
does not make an unknown thread id a 200 (the thread handler resolves the root and
rejects). `keel board messages` is the channel-list route: an unknown child under a
readable ancestor is `200` with `messages:[]`, no readable ancestor is `404 not_found`, and
`403 forbidden` appears only when the key is absent but a relation is held. `keel project
tasks` is the exception: it is a composition, so it checks `/me.can.board.read` once and
names `board.read` instead of relying on the list filter.

```json
{"board":{"enabled":true,"version":"...","syncConfigured":true,
          "can":{"read":true,"write":false,"manage":false},
          "syncEnabled":null,"syncStatus":"not_authorized"}}
```

Task JSON is the board's own `protocol.ThreadSummary`, wrapped as
`{"tasks":[...],"cursor":"<ref>"}`; the CLI adds no second schema. Human tables use
`ID STATE CHANNEL OWNER TITLE`. A board error keeps its existing
`{"error":{"code","message","hint"}}` body (`keel-board@v0.2.1/protocol/errors.go:167`);
the CLI normalizes it into the envelope in section 2 and exits 1. In particular,
`keel board task` does not turn the board's `404 message_not_found` into a keel 403.

### 6. How the three modules embed

The embedding rules are references, never ownership. No module writes another module's
rows, and no generic composition engine is introduced.

**Project ↔ Sandbox (already implemented).** `project_sandboxes` is an authorization
group for member Bots. Effective access is the union of project grants, Bot extra grants
and device-root ownership (`internal/store/sandbox_grants.go:436`). A project never owns a
Sandbox, never stores a mount, and never derives `bot_sandboxes` or `session_sandboxes`
rows (`internal/store/sandboxes.go:729`). Removing a project grant leaves the Sandbox and
the other grants intact.

**Project ↔ Board (new reference).** Keel stores no board row. A project records one
channel prefix in a new `project_channels(tenant_id, project_id, channel_prefix,
created_at, updated_at)` row, unique by project and by `(tenant_id, channel_prefix)`. The
stored prefix is normalized to a lower-case channel path without a leading `#` or trailing
`/`; `*`, `..` and empty segments are refused. `project tasks` appends the trailing `/`
when it calls the board (`channel=acme/`), because `ValidateChannelOrSubtree` reads a
trailing slash as "this channel and its subtree"
(`keel-board@v0.2.1/protocol/validate.go:95`); without it the board query is exact
(`acme` only). So a project mapped to `acme` sees `acme`, `acme/support` and `acme/billing`.
The board stays the source of truth for channel existence; `project board set` verifies the
channel exists with `board.manage` before it writes the mapping, and `project tasks`
reports a stale or unreadable mapping instead of recreating it. Archiving or deleting a
project deletes only `project_channels`; the board channel is untouched
(`internal/store/projects.go:608` already keeps sessions and sandboxes out of the delete).

**Sandbox run context.** A run is:

```
RunContext = {
  tenant, caller (account/bot), session?,
  address (sandbox row), profile (rules), effectiveAccess (read/write/delete)
}
```

The address row is identity and authorization; the profile is execution policy. The
session, when present, contributes its explicit `session_sandboxes` selection and the
decision surface for approvals. Without a session, a guardian rule is not silently
bypassed: it is `guardian_unavailable` (the current nil-Guardian default,
`internal/sandbox/guardian.go:43`).

**What bash can compose.** These are documented pipe patterns, not a new operator:

```sh
# Project -> board tasks -> one thread
keel project tasks "$P" --ids | while read -r id; do keel board task "$id" --json; done

# Board tasks -> sandbox: run one command per open task
keel board tasks --channel acme --state open --ids |
  while read -r id; do keel sandbox run sandbox://local/runner -c "echo $id"; done

# Discover addresses a project grants, then show each
keel project show "$P" --json | grep -o '"sandboxId":"[^"]*"' | cut -d'"' -f4 |
  while read -r addr; do keel sandbox show "$addr"; done
```

In agent `bash`, the same commands exist through the injected `keel` command. `--ids` and
`--addresses` exist because the gbash command view does not guarantee `jq`. The model is
not asked to build an object graph; it pipes strings.

### 7. Agent tooling

**One injected command.** The session's gbash command view gains a reserved `keel`
command. It dispatches the same `internal/modulecli` tree in-process, with the Session's
principal from `agentcore.ToolRunScopeFromContext` and the same access bridge as the model
tools. It has no network, no host filesystem access and no second permission engine.

**Authority is checked per subcommand, not by the command view.** The command view (which
names the session may execute) is a UX/refusal-order filter, never the authority. Every
`keel` subcommand re-checks its key and resource through the same authorizer used by the
HTTP route and the model tool. A model holding `shell.exec` but not `sandbox.run` gets the
accessgate vocabulary `forbidden` from `keel sandbox run`, while the structured `sandbox`
tool would answer `permission_denied`; both deny, and each keeps its own layer's code.
`bash` is not a privilege escalation path.

**Model tools.** The existing aggregate `sandbox` tool stays; its `sandbox` argument
becomes the address, not a definition name. No `project` or `board` aggregate tool is
added in slice 1: the injected `keel` command is the single bash-facing surface, and a
structured tool later would be a thin adapter over the same dispatcher, not a second API.
The `sandbox` tool's `create/update/delete` remain model-callable but cannot supply an
approval token (`cmd/keel/sandbox_tool.go:57`); a loosening or protected delete fails
closed and names the operator surface. A future `sandbox decide` action is the owning
Bot's decision entry, not a general approval tool.

**Board verbs are not in the agent shell yet.** Slice 1b registers the sandbox and project
read verbs in the injected `keel` command; it does not register `board`. The board server's
list semantics live in unexported helpers (`keel-board@v0.2.1/server/tasks.go:1629`), and a
second implementation in `internal/modulecli` would drift from the HTTP path. Board reads
enter the agent shell only with an exported board read API, or with a conformance test that
runs the in-process and HTTP paths over the same fixtures. Until then, an agent that needs
board data uses the operator CLI/API, not `keel board` inside `bash`.

**Output bounds.** The shell's own `MaxStdoutBytes` and the profile's
`maxOutputBytes` bound `keel` output. List commands enforce a hard `--limit` cap; there is
no unbounded JSON path. A command that would exceed the bound is `truncated:true` in JSON
and a non-zero exit in human mode, never a silent partial list.

### 8. Permissions, approvals and guardians

**Permission keys.** No new key is invented except `sandbox.grant`, which the work-IA
design already names (`design/work-ia/DESIGN.md:438`, `:630`) but the code does not
(`internal/access/keys.go:148`). The existing keys keep their meanings:

| Action | Key | Resource check |
| --- | --- | --- |
| sandbox list/show | `sandbox.read` | row visibility: `sandbox.manage`, owner, Bot grant, project grant, or session selection |
| sandbox create/update/delete/profile | `sandbox.manage` | owner for update/delete |
| sandbox grant/revoke | `sandbox.grant` (new) | owner or `sandbox.manage`; target Bot exists |
| sandbox run | `sandbox.run` | effective access includes `write`; with `--session`, explicit selection |
| project list/show/tasks | `project.read` | tenant |
| project writes | `project.manage` | tenant; session links also `session.read` |
| project sandbox add/remove | `project.manage` + `sandbox.grant` | tenant |
| project board set/remove | `project.manage` + `board.manage` | tenant + channel exists |
| board reads | `board.read`; list routes filter to readable channels; single-thread routes also need the channel viewer relation | channel viewer relation for `task`/`messages`; none for a filtered list |
| board writes | `board.write` | channel editor relation |
| board channel admin | `board.manage` | tenant/all; core channel create also accepts `board.write` for a not-yet-existing path |

**Row visibility is part of the gate.** `GET /v1/device-sandboxes` currently returns every
Sandbox in the tenant to any holder of `sandbox.read` (`internal/harnessapi/device_sandboxes.go:66`),
and `ListSandboxes` has no caller filter (`internal/store/sandboxes.go:493`). The bash
surface MUST NOT inherit that. A list returns only rows the caller can see under the rule
above; `show` of an invisible address is `404 sandbox_not_found` and does not reveal
whether the row exists. A `sandbox.manage` holder that also holds
`sandbox.read` sees the tenant's rows because they administer them; the two keys remain
independent.

**Denial vocabulary is layered; the layers are never conflated.** The bash surface
preserves the code the owning layer produced:

- **HTTP route / accessgate** (operator CLI, and the in-process command when it calls the
  same service): `403` with the flat body
  `{"error":"forbidden","code":"forbidden","reason":"...","requiredKey":"...","scope":"..."}`
  (`internal/accessgate/guard.go:206`). A key/relation refusal is `forbidden`, never
  `permission_denied`.
- **Board**: the board's own `403 forbidden` or `404 not_found`/`404 message_not_found`,
  with the nested body `{"error":{"code","message","hint"}}`
  (`keel-board@v0.2.1/protocol/errors.go:167`,
  `internal/boardintegration/authorizer.go:491`). `keel board task` on an unknown id or
  an unreadable channel is `404 message_not_found`
  (`keel-board@v0.2.1/server/messages.go:540`); the CLI does not relabel it.
- **Model tool**: `permission_denied` with `requiredKey`/`reason`
  (`internal/toolauth/authorizer.go:85`). That code belongs to the model tool path, not to
  an HTTP route or a bash subcommand's accessgate refusal.
- **Module domain refusals** keep their own typed codes (`sandbox_not_owner`,
  `sandbox_not_authorized`, `sandbox_not_approved`, `board_disabled`, ...).

`show` of an invisible sandbox is `404 sandbox_not_found` (the handler's visibility
answer), not a 403 that confirms the row exists.

**Loosening approvals** reuse `sandbox.Approver` and `harnessext.DecisionBroker`. A
`keel sandbox update` or `delete` that removes/weakens a guard or deny rule, adds a mount,
or exposes an alias returns `sandbox_not_approved` with `decisionId` and `consentRequired:true`;
with `--no-wait` it exits 3. After a decision is answered, the same command with
`--consent <decisionId>` and the same `--request-id` applies it. The decision id is the
consent handle; the CLI never mints one, and the model-facing tool never forwards one
(`cmd/keel/sandbox_tool.go:57`). The `Approver` adapter verifies that the decision is
answered, bound to the caller/address/change, and not stale.

**Guardians** reuse the same broker with kind `sandbox.guardian`. A run that hits a
guardian rule opens a decision for the sandbox owner (or the owner Bot's account) and
waits up to `guardianTimeoutMs`; timeout is a denial. With `--no-wait`, the run returns
`guardian_pending` and exits 3; the decision id is printed. The run's own model cannot
answer it. A run without `--session` cannot reach a decision surface and is
`guardian_unavailable`, matching today's nil-Guardian behavior; it never auto-approves.

**The decision primitive is session-scoped today** (`internal/harnessext/decisions.go:181`:
`OpenDecisionRequest.SessionID`). That is why the contract requires `--session` for any
flow that can ask. Extending it to a tenant/operator scope is a prerequisite for
session-less operator approval, tracked as a separate task; this proposal does not invent
a second decision store.

### 9. Compatibility and anti-duplication

- **Alpha zero-compat.** The following are retired in one release, no aliases:
  `keel sandbox grant --project` and `keel sandbox revoke --project`
  (`cmd/keel/sandbox.go:247`) move to `keel project sandbox add|remove`;
  `keel sandbox create --address`/`--parent` (`cmd/keel/sandbox.go:171`) becomes
  `--parent`/`--name`; the model `sandbox` tool's definition-name reference becomes the
  address. The `keel-sandbox` change is not archived yet, so its tool contract can be
  amended before it is frozen.
- **One board API.** Board reads/writes stay on `/v1/board/*`
  (`internal/boardintegration/surface.go:390`). The CLI adds no board SQL, no board store,
  no alternate event stream.
- **One permission engine.** Every bash path calls `access.Authorizer` through
  `accesswire.Bridge` or `toolauth`; no module gets a private key check.
- **One decision/approval primitive.** `harnessext.DecisionBroker` remains the only
  durable question/answer store. `sandbox.Approver` and `Guardian` are adapters, not a
  second approval system.
- **No new schema in slice 1a.** `project_channels` arrives with slice 2. The sandbox
  profile binding and durable profiles arrive with slice 3; until then `sandbox run` is
  not exposed (read-only commands have nothing to bind).
- **No generic engine.** The only shared code is the closed command table, the envelope,
  the exit mapping and the permission decision. There is no hook system, no module plugin
  interface, and no cross-module transaction.

## Capabilities

### New Capabilities

- `bash-modules`: the closed `sandbox|project|board` command grammar, the envelope and
  exit contract, the two hosts, the injected `keel` command, and the composition rules.

### Modified Capabilities

- `tool-surface`: the `sandbox` tool's reference becomes the address; the bash tool's
  session command view gains the `keel` command. The eleven builtin tool names are
  unchanged.
- `sandbox`: the address row is the identity, the profile is its execution policy; run
  resolves effective access and session selection instead of owner-only.
- `work-navigation`: project→board is a channel prefix mapping; `project show/tasks` and
  the project sandbox/board CLI commands are the project module's bash surface.
- `agent-board`: a board CLI pass-through subset and its permission mapping; no board
  schema or event change.
- `identity-access`: one new key `sandbox.grant`; the project/bot/session sandbox
  association routes gain its check.

## Impact

- New `internal/modulecli` (dispatcher, envelope, exit mapping, command table).
- `cmd/keel`: `sandbox.go`, `project.go`, new `board_cli.go` (the existing `board.go` is
  mount wiring), `main.go` (board verb and auth flags), shared CLI error/envelope
  plumbing in `cli_client.go`.
- `internal/harnessapi`: `device_sandboxes.go` (get one, profile, runs), `projects.go`
  (`?include=` read projection, board mapping routes), `sandboxes.go` (visibility), plus
  accessgate matrix rows.
- `internal/store`: `project_channels` + queries, profile binding, run/audit facts; the
  existing sandbox and grant stores are reused.
- `internal/sandbox`: address/profile resolution, Run over effective access and session
  selection, Approver/Guardian adapters.
- `internal/bashbridge` / `internal/jobqueue`: per-session extra command injection; the
  `keel` command closure.
- `internal/boardintegration`: no schema change and **no in-process board read seam in
  slice 1**. The board server's list filters (`channelMatches`, `stateMatches`, label/
  owner matching) are unexported (`keel-board@v0.2.1/server/tasks.go:1629`), so rebuilding
  them in `internal/modulecli` would create a second query semantics. Agent-shell board
  reads land only after the module exposes an exported list/thread API, or after a
  conformance suite pins the in-process path to the same fixtures as the HTTP path. Until
  then the injected `keel` command does not register board verbs.
- `internal/access` / `internal/accessgate` / `internal/toolsurface`: `sandbox.grant`,
  route rows, tool permission map if a sandbox decision action lands.
- No web change in this proposal. No site documentation change until the spec delta.

## First slice (recommended)

**Slice 1a: read-only operator CLI.** No schema, no writes, no agent injection.

- `internal/modulecli`: command table + envelope + exit mapping, unit-tested with fake
  handlers. No services.
- `keel sandbox list`, `keel sandbox show` (add `GET /v1/device-sandboxes/{address}` and
  the server-side `parent` list filter).
- `keel project list`, `keel project show` (`?include=members,sessions,sandboxes,board`),
  `keel project member list`, `keel project session list`.
- `keel session sandbox list` (the read half of the run selection).
- `keel board status`, `keel board channels`, `keel board tasks`, `keel board task`,
  `keel board messages`.
- `cmd/keel/main.go` gains `board` in both switch statements and the auth-flag extraction.
- Every command supports `--json`, `--ids`/`--addresses`, human tables, and the exit
  contract.
- Tests: golden JSON, stable human tables, exit 0/1/2, accessgate `forbidden` with
  `requiredKey`, board disabled `board_disabled`, sandbox not visible
  `404 sandbox_not_found`, board task `404 message_not_found`, project show partial
  sections. Evidence is command transcripts and golden fixtures; no UI screenshots because
  no UI changes.

Slice 1b (next) adds the injected `keel` command with the sandbox and project read verbs
inside the agent shell, with per-subcommand permission tests; board verbs stay
operator-CLI-only until an exported in-process board read API exists. Slice 2 adds
`project_channels` and `project tasks`; slice 3 adds profile binding and `sandbox run`;
slice 4 adds approvals and guardians; slice 5 adds the write commands.

## Top risks / gaps

1. **Two sandbox objects, no binding.** `internal/sandbox/definition.go:118` is a
   name-keyed, process-local definition; `internal/store/sandboxes.go:89` is an
   address-keyed row with its own allow/deny lists. `Service.Run` accepts only the
   definition owner (`internal/sandbox/service.go:346`), so project/Bot/Session grants do
   not authorize execution. Nothing can honestly run `sandbox://...` until the address
   row and the profile are one object.
2. **Guardian/approval plumbing is not wired and is session-bound.** The service is built
   with no Guardian and no Approver (`cmd/keel/serve.go:1263`); a nil Guardian denies every
   guardian request (`internal/sandbox/guardian.go:43`), and every loosening is refused
   (`internal/sandbox/service.go:407`). The decision primitive requires a Session ID
   (`internal/harnessext/decisions.go:181`), so a session-less operator CLI cannot ask.
3. **Project↔Board has no reference and Board has no bash surface.**
   `internal/store/projects.go:4` says Project is never a Board parent; the design records
   only a channel prefix (`design/work-ia/DESIGN.md:549`), but no `project_channels` table
   exists. There is no `keel board` verb (`cmd/keel/main.go:50`) and no board tool
   (`internal/toolsurface/surface.go:24`), so "board from bash" is currently web/HTTP only.

Secondary gaps tracked in tasks: `sandbox.grant` is absent (`internal/access/keys.go:148`);
the device-sandbox list has no per-row visibility (`internal/harnessapi/device_sandboxes.go:66`);
the CLI only returns exit 1 and has no JSON error mode (`cmd/keel/cli_client.go:379`);
the agent shell cannot invoke `keel` (`internal/bashbridge/sandbox.go:20`,
`internal/jobqueue/manager.go:428`); `keel project` lacks `show/restore/delete/sandbox`
even though the routes exist (`internal/harnessapi/projects.go:103`); `keel session` has no
`sandbox set|list` writer/reader (`cmd/keel/session_pin.go:30`) while `sandbox run` requires
an explicit `session_sandboxes` row (`internal/store/sandbox_grants.go:361`); and the
`sandbox.manage` vs `session.write` gate for that writer is undecided (design
`design/work-ia/DESIGN.md:633` vs matrix `internal/accessgate/matrix.go:248`).

## Open decisions

1. **One prefix per project or a table of prefixes?** This proposal freezes one
   `project_channels` row per project for slice 2. Multiple prefixes are a later migration,
   not a reason to build a generic mapping engine now.
2. **Does `sandbox.manage` see every sandbox?** This proposal says yes for administration,
   but run still needs `write` access and a Bot principal. If the Owner wants manage to be
   blind, the visibility rule flips to owner/grant only.
3. **Session-less operator approval.** Extending `DecisionBroker` to a tenant/operator
   scope is the honest fix; until then `--session` is mandatory for approval flows. This is
   a decision for the approval slice, not a shim in the CLI.

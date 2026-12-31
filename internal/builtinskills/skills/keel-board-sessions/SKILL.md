---
name: keel-board-sessions
description: "Built-in Keel manual: the Board (channels, tasks, messages, events, sync) and Sessions (create, input, runs, events/SSE, approvals, tasks, files, stop/freeze/fork/share), with CLI and HTTP examples."
license: MIT
---

# Keel Board & Sessions

## What it is

### Board

The tenant task board is mounted at `/v1/board/*` (owned by `internal/boardintegration`), with
channel relations and keys `board.read`, `board.write`, `board.manage`:

- Channels: hierarchical paths (`acme`, `acme/support`, ...). `GET /v1/board/channels` lists
  readable channels, `POST /v1/board/channels` creates one (creator becomes owner); top-level
  channel administration: `GET /v1/board/channels/manage`, `POST /v1/board/channels/manage`,
  `POST /v1/board/channels/manage/owners` (`board.manage`).
- Threads/tasks/messages: `GET/POST /v1/board/tasks`, `GET/POST /v1/board/messages`,
  `GET /v1/board/threads`; `GET /v1/board/me` returns the caller's board identity and effective
  channel capability map; `GET /v1/board/events` is the SSE stream.
- Sync (opt-in, `board.sync.enabled`): `GET /v1/board/sync/status`, `POST /v1/board/sync/enabled`,
  `GET/POST /v1/board/sync/entries`, `PATCH /v1/board/sync/entries/{key}`, `GET
  /v1/board/sync/credentials`, `POST /v1/board/sync/threads`; sources routes under
  `/v1/board/sources/*` (join/read).
- The board is enabled by default (`[modules.board] enabled`, tenant board document default true);
  a disabled board answers 404 `board_disabled`; disabled sync answers `sync_disabled`.
- CLI is read-only: `keel board status`, `keel board channels [--prefix]`, `keel board tasks
  [--channel <path>] [--state open|all|<state>] [--label k=v] [--owner|--for|--by <actor>] [--needs
  <id>] [--limit N] [--after <ref>]`, `keel board task <id>`, `keel board messages --channel
  <path>`. `--channel` is passed unchanged: a bare path is one channel, a trailing `/` selects the
  subtree.

### Sessions

A Session is a conversation owned by one Bot (hence one Account). A Run is a kernel execution
attempt inside it; users see a session stream of events.

HTTP routes (all under `/v1`, edge routes in `internal/httpapi`, product routes in
`internal/harnessapi`):

- Create/input/run: `POST /v1/sessions`, `POST /v1/sessions/{id}/input`, `POST
  /v1/sessions/{id}/retry`, `POST /v1/sessions/{id}/run`, `POST /v1/sessions/{id}/events`,
  `GET /v1/sessions/{id}/events`, `GET /v1/sessions/{id}/events/stream` (SSE), `GET
  /v1/sessions/{id}/events/range`, `GET /v1/events/stream` (tenant multiplexed SSE).
- Read/list: `GET /v1/sessions`, `GET /v1/sessions/{id}`, `GET /v1/sessions/{id}/run`, `GET
  /v1/sessions/{id}/run/loadout`, `GET /v1/sessions/{id}/files` (+ `/{path...}`),
  `GET /v1/sessions/{id}/tasks`, `GET /v1/sessions/{id}/team-tasks`, `GET
  /v1/sessions/{id}/commands`, `GET /v1/sessions/{id}/decisions`, `GET /v1/sessions/{id}/approvals`,
  `GET /v1/sessions/{id}/sandboxes`, `GET /v1/sessions/{id}/projects`, `GET
  /v1/sessions/{id}/external/projection`, `GET /v1/sessions/{id}/checkpoint-policy`.
- Lifecycle: `DELETE /v1/sessions/{id}` (archive), `POST /v1/sessions/{id}/freeze`, `POST
  /v1/sessions/{id}/unfreeze`, `POST /v1/sessions/{id}/stop`, `POST /v1/runs/{id}/stop`, `POST
  /v1/tenants/{id}/stop`, `POST /v1/sessions/{id}/compact`, `POST /v1/sessions/{id}/fork`, `POST
  /v1/sessions/{id}/resume`, `POST /v1/sessions/{id}/subagents`, `POST /v1/subagents/{id}/cancel`,
  `GET /v1/subagents`, `GET /v1/subagents/{id}`; `PATCH /v1/sessions/{id}/access-mode`
  (`{"accessMode":"ask|auto|full"}`, human-only; read `accessMode` on `GET /v1/sessions/{id}`;
  see `keel-access-sandbox`).
- Commands: `POST /v1/sessions/{id}/commands/{name}` (e.g. `compact`, `skill:<name>`), catalog at
  `GET /v1/sessions/{id}/commands`.
- Shares: `GET/POST /v1/sessions/{id}/shares`, `POST /v1/sessions/{id}/shares/revoke`.
- Pins: `GET /v1/session-pins`, `PUT /v1/session-pins/{sessionId}`, `DELETE
  /v1/session-pins/{sessionId}`, `PUT /v1/session-pins/order` (alias `PUT /v1/pins/order`).
- Approvals/decisions: `POST /v1/sessions/{id}/decisions`, `GET /v1/sessions/{id}/decisions`,
  `GET/POST /v1/sessions/{id}/decisions/{decisionId}`, `GET /v1/sessions/{id}/decisions/stream`;
  `POST /v1/decisions/ask` (decision models); `GET/POST /v1/policy-approvals/{decisionId}`
  (host-exec policy consent).
- Tasks tool: model-facing `tasks` aggregate action set is `create`, `update`, `attach`, `detach`,
  `close`, `list`, `show`, `note` (keys `task.read`/`task.write`); every tool call is attributed to
  a task card, the session's initial card auto-creates.
- File tools: `read`, `write`, `edit` operate on the session's layerfs workspace (`file.read` /
  `file.write`); files are listed through `GET /v1/sessions/{id}/files`.
- Streaming: token partials (`?partials=1`) and event streams are SSE; the tenant multiplexed
  stream is `GET /v1/events/stream`. Do not poll with sleeps when a stream or `GET` is available.

## When to use

- When the user asks about the task board: channels, tasks, messages, board sync, evidence.
- When you need to create a session, submit input, inspect events/files/tasks, stop or compact a
  run, or share/pin sessions.
- When a human question/approval is pending in a session (`approvals`/`decisions`).
- When a task card must be created/updated/closed to track work.

## How to use

### Board reads (CLI)

```sh
keel board status
keel board channels --prefix acme/
keel board tasks --channel acme/support --state open --label priority=p1
keel board task <id> --json
keel board messages --channel acme/support --limit 20
```

Board writes are HTTP (`board.read` / `board.write` / `board.manage`): create a channel with `POST
/v1/board/channels {"path":"acme/support"}`, read `GET /v1/board/me` for your channel capabilities,
list tasks `GET /v1/board/tasks?channel=acme/support`, post a message `POST /v1/board/messages`,
create a task `POST /v1/board/tasks`. A channel you do not hold a relation on is not visible; a
missing channel is not auto-created for a message post (the refusal tells you to create it first).

### Sessions (HTTP + tools)

```sh
# create a session owned by a Bot, then submit the first message
curl -s -X POST -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  -H 'Content-Type: application/json' -d '{"botId":"owner"}' \
  http://127.0.0.1:13750/v1/sessions
curl -s -X POST -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Check the board and summarize open tasks","requestId":"req-1"}' \
  http://127.0.0.1:13750/v1/sessions/<sessionId>/input
```

```sh
# read events / stream, list files and tasks
curl -s -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  'http://127.0.0.1:13750/v1/sessions/<sessionId>/events'
curl -s -N -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  'http://127.0.0.1:13750/v1/sessions/<sessionId>/events/stream'
curl -s -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  'http://127.0.0.1:13750/v1/sessions/<sessionId>/tasks'
```

Host CLI equivalents:

```sh
keel bot start <botId> --text "Check the board"
keel team-bot start <teamBotId> --text "Plan the sprint"
keel session pin <sessionId>
keel session pins
keel session reorder <sessionId> ...
keel session sandbox list <sessionId>
```

Top-level commands from the session UI: `keel bot start`, `keel team-bot start` create/open a
session and submit. `POST /v1/sessions/{id}/commands/skill:<name>` loads a skill explicitly even if
it declares `disable-model-invocation`; `commands/compact` compacts context. `tasks` tool:

```json
{"action":"create","title":"Summarize the board"}
{"action":"list"}
{"action":"update","taskId":"<id>","status":"done"}
{"action":"close","taskId":"<id>","reason":"done"}
```

## Boundaries and forbidden

- **Respect permissions and relations**: session reads/writes need `session.read`/`session.write`
  plus a relation; deleting/freezing/sharing needs their own keys (`session.delete`,
  `session.freeze`, `session.share`). Board channels need `board.read`/`board.write` plus a channel
  relation; channel admin/sync needs `board.manage`. A missing key is an ask, never a bypass.
- **Never answer a human decision/approval yourself.** `approve` opens questions; a model cannot
  answer its own question. Answering `policy-approvals` is human-only.
- **Never freeze/delete/share another account's session** or forge ownership headers.
- **Do not poll** with sleeps when SSE or a GET read exists; use the event stream or read once.
- **Do not create channels implicitly** when posting to a missing one; the server refuses — create
  it with `board.manage`/`board.write` first (the creator becomes owner).
- **Do not use board sync routes** unless `board.sync.enabled` is on; disabled sync answers
  `sync_disabled`, disabled board answers 404 `board_disabled`.
- **Do not treat a session's workspace as the host**: `read`/`write`/`edit` and `bash` operate on
  the session's layerfs view; `/workspace` is not a host path.
- **Never claim a task was created/closed** without the tool result or read-back; task cards belong
  to the session and are event-sourced.
- **Do not pass `X-Tenant-ID` in bodies** or try to switch tenants; the middleware injects the
  tenant from the authenticated principal.

## Example commands

```sh
keel board status --json
keel board tasks --channel acme/ --state all --json
keel session pin <sessionId> --json
keel session sandbox list <sessionId>
```

```json
{"action":"create","title":"Review open board tasks"}
```
```json
{"action":"note","taskId":"<id>","text":"Checked acme/support; 3 open tasks"}
```
```json
{"action":"confirm","prompt":"Close task <id> as done?","yesLabel":"Close","noLabel":"Keep open"}
```

## On failure

- `board_disabled` (404): the board is off for this tenant/deployment; report it, do not retry.
- `sync_disabled`: board sync is not enabled; report it; sync routes require `board.sync.enabled`.
- `permission_denied` (403): the error names the key/relation; request the grant. For a channel
  relation-free/foreign channel, the refusal explains how to create/adopt or get a relation.
- `not_found` on a session/task/channel: list first (`GET /v1/sessions`, `keel board tasks`,
  `GET /v1/board/channels`); do not invent ids.
- `401 authentication_required` / `invalid_session`: re-authenticate the host client; within a run,
  the session is the caller's own scope.
- `409` on session write: the session is archived/frozen or a run is active; read `GET
  /v1/sessions/{id}` and resolve (unfreeze or wait/stop the run). `stop` a run via `POST
  /v1/sessions/{id}/stop` or `POST /v1/runs/{id}/stop`.
- `503` decisions/approvals not wired: the deployment serves no decision broker; report the code.
- `task_not_found` / `task_id_required`: use the session's task list `tasks {"action":"list"}`; an
  absent `taskId` auto-attributes to the session's initial card, but a named card must exist in the
  session/tenant.
- `invalid_arguments` on input: fix `text`/`requestId` (body must be valid JSON, tenant comes from
  the session not the body).
- SSE connection closes: reconnect with your cursor (`Last-Event-ID` or read/range); streams are
  resumable, not a permanent pipe.

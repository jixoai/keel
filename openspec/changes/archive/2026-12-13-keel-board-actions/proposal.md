# Proposal: keel-board-actions

## Why

Issue #187 (T0, Owner feedback from #178): the task panel could not complete its
basic management actions. Reproduced against a real isolated `keel serve`:

- **New task 400.** The NewTask sheet always passes its default 900s lease to
  `KeelHttp.boardCreateTask`; the request builder serialized `lease` even when
  `claim` was false, and keel-board rejects that as
  `400 {"error":{"code":"invalid_request","message":"lease: `lease` goes with `claim`"}}`.
  No ordinary new task could be created from the UI.
- **Sync exception.** A fresh tenant has `board.sync.enabled=false`; every sync
  route answers `404 {"error":"the board sync is disabled for this tenant","code":"sync_disabled"}`.
  The client classified the bare 404 as `not_found`, so the panel rendered
  "任务不存在，或你没有访问这个频道" instead of naming the switch.
- **Automation no-op.** The board accepts `POST /v1/board/schedules` and
  `POST /v1/board/watchers` (verified 201), but the client had no create methods
  and the empty state said automation was declared only by deployment config.
  With no watcher/schedule rows there was nothing to toggle.
- **No Channel concept.** The backend has `POST /v1/board/channels` and the
  `channel_owners` relation, but the UI only exposed a filter dropdown and a
  one-time create sheet. There was no channel list, active-channel switch, or
  rename/archive/owner management.

## What Changes

- **Task create contract.** `KeelHttp.boardCreateTask` sends `lease` only with
  `claim: true`; the default lease stays a UI value and never becomes a 400.
- **Sync state honesty.** `sync_disabled` is classified as its own configuration
  state; the sync page renders "同步未启用" with the switch name and no retry
  loop, while real failures keep the existing error/retry face.
- **Automation write path.** Add `boardWatcherCreate` / `boardScheduleCreate`
  (post action with bounded text; hourly/daily/weekly schedules) and create
  sheets behind `board.manage`, including a usable empty state. Toggles remain
  the same routes.
- **Channel administration.** Add keel-owned `GET/POST /v1/board/channels/manage`
  and `POST /v1/board/channels/manage/owners` behind `board.manage`:
  - list channels with display name, archive mark and owners; the public
    `GET /v1/board/channels` is enriched with displayName/archived for every
    viewer, while the management list keeps owners;
  - rename = display alias (the board path stays immutable per spec);
  - archive/unarchive = keel-side metadata; the board log and content stay;
  - add/remove owner relations through the existing `channel_owners` tuples,
    refusing to remove the last owner.
  The UI adds a header channel switcher, a management sheet with the five states,
  rename and owner sheets, and shows the active channel in the header.
- **Storage.** One additive table `board_channel_meta` (PG schema + SQLite tenant
  schema v22 + RLS list) keyed by `(tenant_id, channel)`; no second channel or
  ACL model.

Out of scope: changing the board module's immutable path model, moving messages
between channels, or inventing a new automation action type.

## Impact

- Spec: `agent-board` (new task request contract, sync disabled face, automation
  management, channel administration, five states).
- Code: `web/src/data/{http,board,board-wire,fixture-board}.ts`,
  `web/src/screens/board/{page,queue,automation,sync,state,harness}.tsx`,
  `internal/boardintegration/{channel_admin,channel_owners,surface}.go`,
  `internal/store/{board_channel_meta,sqlite_board_channel_meta,schema.sql,rls}.go`,
  `internal/store/sqliteadapter/schema.go`, `cmd/keel/serve_lite_board_actions_e2e_test.go`.
- Tests/evidence: board data tests, board TUI tests, lite HTTP acceptance,
  before/after screenshots + HTML report.

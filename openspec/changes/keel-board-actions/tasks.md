# Tasks: keel-board-actions

## 1. Reproduction and root cause (issue #187)

- [x] 1.1 Isolated `keel serve` (KEEL_HOME under /tmp, port 13680) with a fresh
      SQLite project; capture the exact UI-shaped POST body and 400 body.
- [x] 1.2 Capture the sync panel's endpoint and `404 sync_disabled` body; map the
      client failure classification.
- [x] 1.3 Capture the automation empty state and prove the create routes accept
      real writes while the client has no create path.

## 2. Fixes

- [x] 2.1 `web/src/data/http.ts`: `lease` only when `claim` is true; add channel
      admin, watcher-create and schedule-create client methods and parsers.
- [x] 2.2 `web/src/data/board.ts`: `sync_disabled` failure kind/phase; channel
      admin five-state store; active-channel helpers; automation create actions.
- [x] 2.3 `web/src/screens/board/sync.tsx`: explicit "同步未启用" face.
- [x] 2.4 `web/src/screens/board/automation.tsx`: create watcher/schedule sheets,
      usable empty state, tests ids.
- [x] 2.5 `web/src/screens/board/page.tsx`: header channel switcher; channel
      management/rename/owners sheets; capability gate `board.manage`.
- [x] 2.6 Backend: `board_channel_meta` store (PG + SQLite v22 + RLS), channel
      administration routes, owner add/remove, last-owner guard.
- [x] 2.7 OpenSpec change and `openspec validate --strict`.

## 3. Tests

- [x] 3.1 Go lite HTTP acceptance: task create (fixed UI body), old lease/claim
      400, schedule/watcher create, watcher disable, channel create/list/rename/
      archive/owner guard, sync disabled + enabled status.
- [x] 3.2 Web data tests: lease serialization, sync_disabled classification and
      panel phase, channel admin load/switch/rename/archive/owner, automation
      create.
- [x] 3.3 Board TUI tests: channel management five states + actions, sync
      disabled face, automation create entry.

## 4. Evidence

- [x] 4.1 Before/after screenshots via a generated web-target test and HTML
      report under `openspec/changes/keel-board-actions/evidence/`.
- [x] 4.2 `kit-size-lint`, `kit-icon-lint`, `nsh check`, board data/TUI tests.

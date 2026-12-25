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

## 5. Review fixes (PR #196)

- [x] 5.1 P1-A: enrich the public `GET /v1/board/channels` with displayName/
      archived, preload manager metadata on board entry (route effect, reactive
      to late whoami), and filter archived/use aliases for every viewer without
      opening 管理频道; manager and reader TUI first-load regressions.
- [x] 5.2 P1-B: `setActiveChannel` updates `setBoardSearch`, so the URL carries
      `?channel=`; data-layer assertion. **Superseded by 5.8** — the in-memory
      assertion did not cover NSH's overlay history step.
- [x] 5.3 P2.1: v21→v22 SQLite migration test with existing account/bot/session/
      event rows, `PRAGMA user_version=22`, table usability, ledger checksum.
- [x] 5.4 P2.2/P2.3: evidence script restarts the server, re-reads
      `GET /v1/board/channels/manage` into `after-recycle.txt`, performs real
      rename/archive/add-remove-owner mutations, and captures 390-wide sheets.
- [x] 5.5 P2.4/P2.5: non-owner account coverage (server + web) and a visible
      rename error in the sheet.
- [x] 5.6 P2.7: PR body notes the project-wide gap that CI does not run web
      tests; no CI change in this PR.
- [x] 5.7 P3: SQLite `updated_at` default parity, RLS comment, footer gate,
      icon token; inheritance and last-owner race filed as #203/#204.
- [x] 5.8 P1-B second pass: address writes go through `UrlScheme.setUrl` (not
      raw host `pushState`); a sheet switch queues its channel and runs after
      the sheet close, so NSH's `history.go` cannot pop it. Real-browser test
      `scripts/board-channel-url.e2e.mjs` records pushes/gos/popstate, asserts
      the final URL after close, reloads `/board?channel=work%2Fproduction`,
      and proves archived channels are absent from every new-choice selector
      while a path-addressed archived channel stays readable.
- [x] 5.9 P3 second pass: public-list enrichment decodes with
      `json.Decoder.UseNumber` (uint64 `lastIndex` precision test); evidence
      script browser paths are discovered from the home directory with env
      overrides; opening 管理频道 reuses the preloaded admin list.
- [x] 5.10 Residual P2 (final review): every new-task entry point normalizes
      `newTaskChannel` to the active channel when selectable, else the first
      selectable channel, else ""; a previous sheet value never outranks the
      active channel, and `valid` requires a selectable path. The create-channel
      flow keeps its explicit path via `rememberChannel`. Tests: data
      normalization/gate cases, TUI empty-state fallback/valid flows, and the
      real-browser header-default (previous work, active work/production →
      制作部) and stale-archive (previous tmp3, archived, active work → 工作台;
      task lands in work) probes.

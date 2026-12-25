# Tasks: keel-embeddable-board-view

Issue #550 (Void coordination in jixoai/fde2e-void#50). Planning recorded the
contract, runtime seam, transport/whoami bootstrap, surface split, slices and
evidence; implementation lands in independent slices B0–B4 (B0 merged in its
own PR; B1–B4 pending). Each slice PR merges only after its gates pass and an
independent review gives MERGE.

## 0. Planning (this change)

- [x] 0.1 Read jixoai/keel#550 (issue body + 2026-12-20 comment) and
  jixoai/fde2e-void#50 (Void's confirmed props: `view?(queue|task)`,
  `taskId?`, `channel?`, `data.transport {baseUrl, fetch}`, `layout/theme/
  density/readOnly`, `visibility`, `slots`, `onOpenTask(taskId)`/`onBack()`/
  `onNavigate`; queue+task read-only canvas only; same-engine Chat+Board
  supported with independent `chatViewRuntime`/`boardViewRuntime` and
  transports; one same-kind view per engine; `readOnly` default true;
  `onOpenTask`/`onBack` aliases).
- [x] 0.2 Created isolated worktree `/private/tmp/keel-embed-board-plan` on
  branch `docs/embeddable-board-view-plan`; rebased onto `origin/main`
  `82616bbc` (`sg-v1.8.1` bump; only `web/App.tsx` +9 among cited files), main
  checkout untouched.
- [x] 0.3 Re-verified key facts on `origin/main` `82616bbc` with file:line
  citations: `web/src/embed/{chat-view.tsx,contract.ts,runtime.ts}`,
  `docs/EMBEDDING-CHAT-VIEW.md`, `openspec/specs/embeddable-chat-view/
  spec.md`, `web/src/data/store.ts` (`installChatTransport` 3523-3577,
  `loadIdentity` 1460-1488, `installUnauthorized` 1689-1714, `boardApi`
  3830, `setBoardTransport` 3799), `web/src/data/permissions.ts` (`can` 84,
  `permissionsLoaded` 39, `resetPermissions` 50), `web/src/data/http.ts`
  (`KeelHttp` 1223/1253, `whoami` 1499, `boardMe` 3264, `boardTasks` 3360,
  `boardStream` 3828, 401 handler 1381-1391, stream 401 3858-3863),
  `web/src/data/board-wire.ts` (`BoardApi` 375, `BoardStreamOptions` 513),
  `web/src/data/board.ts` (`boardStore` 3074, `setTransport` 1430,
  `setActiveChannel` 2268, lifecycle), `web/src/data/route.ts:23`,
  `web/src/screens/board/{page,queue,task,state,permission}.tsx` (real gates
  `page.tsx:1278-1315`, deny faces `1434-1489`, `GonePage` 403-432,
  `queue.tsx` seven store sites, `task.tsx` unused store import,
  `common.tsx:1065`), `web/src/screens/books/common.tsx:64,77,87-99,264,
  291-297,371,379,611,986,997,1065-1075`, `web/App.tsx:584,796,812-816`,
  test counts `board.tui.test.tsx` 45 / `board.web.test.tsx` 15 /
  `board.i18n.test.tsx` 5, `scripts/web-tests-shards.json:31-32`.
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md` and
  `specs/embeddable-board-view/spec.md` with contract, runtime seam (channel,
  slots, measured width), transport/whoami bootstrap, `BoardPage` adapter +
  `BoardSurface` (app `BoardView` vocabulary) split, `store.*` → runtime
  mapping, keymap/dialog/escape ownership, read-only vs writes, same-engine
  Chat+Board rules, common-helper mobile seam, B0–B4 slices, tests/evidence
  and out-of-scope.
- [x] 0.5 Ran strict OpenSpec validation and `git diff --check` (evidence:
  `openspec validate keel-embeddable-board-view --strict` valid; diff check
  clean).
- [x] 0.6 Committed only the OpenSpec files with title marker
  `🤖jixoai/keel@wedge1⌨️`, trailer `🤖 wedge1`, pushed
  `docs/embeddable-board-view-plan` (PR #553); not merged.
- [x] 0.7 Independent review NO-MERGE fixes on the same branch: P1-1
  missing-`board.read` face rewritten to the real `DeniedGate` chain
  (`BoardPermission` only on server 403 after `board.read` holds); P1-2 all
  route writes mapped (`PagePermission.onBack`, deny-face backs, `GonePage`
  app-only exception) with `common.tsx` in the file list; P1-3 `BoardSurface`
  takes `view: BoardView("queue"|"sync"|"automation")` + `taskId` with embed
  `view="task"` → queue+taskId mapping; P1-4 runtime adds `channel()`,
  `slot()`, `projectFilter()`, `measuresView()`, measured-width
  setter/signal; P2s: no-transport phase `"idle"` face + `uninstallBoardTransport`
  clearing phase/error/generation, board 401 board-local (no
  `installUnauthorized`), project filter gated by runtime, common-helper
  `mobile?` seam, `BoardViewEscape` app-only with embed Escape → back
  precedence, `resetBoardUi()` on mount/unmount + structural write-dialog
  guard, test/evidence matrix expanded (density/theme/slots/layout/initial
  query/visibility/onQueryChange/writable/whoami-error/task-missing/
  no-transport/board-401), citation/count fixes (App 796/812-816, 45/15/5
  tests, shards 31-32, `store.ts:1475`, tracked exemption definitions),
  open confirmations reduced to one optional `slots.empty` question.
- [x] 0.8 Re-ran `openspec validate keel-embeddable-board-view --strict` and
  `git diff --check`; pushed the fix commit to the same branch/PR.

## B0. Contract, runtime seam, transport/permission bootstrap

> **Slice B0 status (PR opened, not merged):** B0.1–B0.5 implemented in
> `web/src/embed/{board-contract.ts,board-runtime.ts,board-runtime.test.ts}`
> and `web/src/data/{store.ts,board.ts,http.ts,board-transport.test.ts}`; B1–B4
> remain unchecked. The `board.ts` seam adds an explicit-detach option
> (`setTransport(null, { detach: true })`, cleared by `reset()`) so the embed's
> uninstall never falls back to `store.boardApi()`, and an `openToken` fence so
> a stale `open()` cannot commit after reset/transport replacement. The
> dedicated board `KeelHttp` opts out of the app's ambient session bearer
> (`ambientToken: false`). `slots.empty` replaces only the default zero-row
> queue empty face per design §8/§13; the `task-missing` face stays reserved
> for B3. Gates: `nsh check` clean; new headless tests 22/22; `board.tui`
> 45/45, `board.i18n` 5/5, `chat-view` + `runtime` + `collaboration` 20/20,
> board data suites 82/82; `web-tests-shards --check` clean;
> `ui-doctrine-lint` 0 fresh (baseline 587); kit/solid-glass/
> sg-no-style-override self-tests clean; `git diff --check` clean; OpenSpec
> strict valid; citations 1508 OK.

- [x] B0.1 Add `web/src/embed/board-contract.ts`: `BoardViewFace`,
  `BoardViewLayout`, `BoardViewTheme`, `BoardViewDensity`,
  `BoardViewTransport`, `BoardViewDataOptions`, `BoardViewVisibility`,
  `BoardViewNavigationIntent`, `BoardViewSlots`,
  `KeelHarnessBoardViewProps` per design §2 (aliases
  `onOpenTask`/`onBack`, `readOnly` default true, `channel` pin,
  `initialQuery` ignoring `project`).
- [x] B0.2 Add `web/src/embed/board-runtime.ts`: `BoardViewRuntime`,
  `createBoardViewRuntime`, `setBoardViewRuntime`, `boardViewRuntime`, the
  measured-width signal/setter (`boardViewSetMeasuredWidth`,
  `boardViewResetMeasuredWidth`) and all `boardView*` readers (readOnly,
  visibility, slot, density, layout, channel, projectFilter, measuresView,
  width, mobile, twoPane, compact, openTask, back, navigate, queryChange,
  workspace) with app defaults; document one BoardView per NSH engine and the
  separate `chatViewRuntime` slot.
- [x] B0.3 Add `store.installBoardTransport({ baseUrl?, fetch? })` and
  `store.uninstallBoardTransport()` in `web/src/data/store.ts`: dedicated
  `KeelHttp` via `boardStore.setTransport(http)` (never `store.http`/
  `store.client`, never ChatView generations/epoch, never
  `installUnauthorized`/`onUnauthorized`/`setSessionEpoch`/`setSignInStart`),
  `boardTransportPhase` (`idle|loading|ready|error`)/error signal +
  generation token, whoami through the dedicated client →
  `this.identity.set(me)` + `setEffectivePermissions(me.permissions,
  me.isSuperAdmin)`, fail-closed `resetPermissions()` on whoami error, no
  fallback to `store.boardApi()`/host origin; uninstall clears
  phase/error/generation, `stopLive/closeThread/reset`,
  `setTransport(null, { detach: true })`. ``ambientToken: false`` on the
  dedicated client; `boardStore` `openToken` fence drops stale `open()` reads;
  detach flag clears on `reset()` and only an installed transport detaches.
- [x] B0.4 Add `web/src/embed/board-runtime.test.ts` and
  `web/src/data/board-transport.test.ts`: defaults (readOnly true; header/
  filters true; newTask/channelAdmin/sync/automation false), alias callback
  behavior + throwing handler swallow, layout readers (auto/compact/wide,
  measured-width fallback), `channel` precedence, `slot` accessor,
  `projectFilter`, injected origin hits for whoami and board reads/stream,
  permissions applied, whoami 401/5xx fail-closed, stale generation dropped
  (whoami and in-flight `open()`), ambient bearer opt-out, Chats transport
  untouched, board 401 leaves `store.auth`/identity unchanged and never calls
  `installUnauthorized`, uninstall/detach clears everything and is not sticky,
  no `store.boardApi()` fallback, `queryChange` notification only, no route
  writes.
- [x] B0.5 Gates: `cd web && nsh check`; focused headless tests; existing
  `chat-view`/`board` suites untouched; `git diff --check`.

## B1. BoardSurface extraction, BoardPage adapter, minimal embed component

> **Slice B1 status (PR opened, not merged):** B1.1–B1.7 implemented in
> `web/src/screens/board/{surface.tsx,runtime.ts,page.tsx,permission.tsx}`,
> `web/src/screens/books/common.tsx`, `web/src/embed/board-view.tsx`, the embed
> smoke harness/test (`board-view.smoke.harness.tsx`,
> `board-view.smoke.tui.test.tsx`) and the headless effect test
> (`board-view.store.test.tsx`, declared in `scripts/web-tests-shards.json`
> shards b/c). Gates: `nsh check` clean; `board.tui.test.tsx` 45/45;
> `board.i18n.test.tsx` 5/5; `board.web.test.tsx` 14/15 (the one failure —
> “390 claimed 任务…折叠以下” — reproduces unchanged on pristine `origin/main`
> `8d1056988`, pre-existing and not caused by B1); embed smoke 5/5; headless
> store test 7/7; related suites 89/89; `web-tests-shards --check` clean;
> `ui-doctrine-lint` 0 fresh; kit/solid-glass/sg-no-style-override clean;
> citations 1508 OK; parity OK; OpenSpec strict valid; `git diff --check` clean.
> Residuals: `BoardSurface` mounts the `BoardMessageView`-less missing-task face
> in `board-view.tsx`; B2 queue decoupling/B3 prop surface remain pending.

- [x] B1.1 Add `web/src/screens/board/surface.tsx` exporting `BoardSurface
  ({view: BoardView, taskId})` (`BoardView` = `"queue"|"sync"|"automation"`):
  move `BoardContent` composition (header, tabs, notices, phase gates,
  `DeniedGate`/`MigrationPage`/`NotFoundPage`/`DisabledPage`/
  `QuietBoardPermission`, queue/task, `TaskDialogs`, management faces, sheets,
  keymaps) out of `page.tsx`; props-only view/taskId; runtime reads for
  width/layout/readOnly/visibility/slots/navigation; root `testID="board-page"`
  with `onLayout` measure when `boardViewMeasuresView()`; focusable root;
  `resetBoardUi()` on mount and unmount; workspace exits/deny-face backs via
  `boardViewWorkspace()`.
- [x] B1.2 Add `web/src/screens/board/runtime.ts`:
  `createAppBoardViewRuntime` (readOnly false, all visibility true,
  projectFilter true, `width=windowSize().width`, mobile 767, twoPane 1180,
  intents → `store.openBoardTask/closeBoardTask/openChapter/openBoard`,
  `queryChange` → `store.setBoardSearch` only when serialized search differs)
  and the app-default reader mapping.
- [x] B1.3 Reduce `web/src/screens/board/page.tsx` to the route adapter:
  keep exports `BoardPage`/`GonePage`, route effect (`boardStore.open/setQuery/
  openThread/closeThread/resumeLive/loadSync/loadAutomation`), Project filter
  effect, app runtime install/cleanup, `boardViewResetMeasuredWidth`; render
  `<BoardSurface view={store.routeBoardView()} taskId={store.routeObjectId()}
  />`; `GonePage` stays app-only with its `store.openBoard`/
  `openChapter` calls.
- [x] B1.4 Add `web/src/screens/books/common.tsx` seams:
  `PagePermission({ mobile?, onBack? })` (default back keeps
  `store.openChapter("workspace")`) and `mobile?` props on `touchStyle`,
  `touchSquare`, `fieldHeight`, `fieldHeightProp`, `SheetHead`,
  `SectionLabel`, `PageEmpty`, `PageError`, `PageLoading`; update
  `web/src/screens/board/permission.tsx` `BoardPermission` to pass
  `onBack={() => boardViewWorkspace()}` and `mobile`.
- [x] B1.5 Add `web/src/embed/board-view.tsx` `KeelHarnessBoardView`:
  runtime set/clear + measured-width reset, theme `setColorScheme`, transport
  install/uninstall effect, bootstrap gate (`board-view-no-transport`,
  `board-view-loading`, `board-view-error` + retry; ready renders
  `BoardSurface view="queue" taskId`), prop-driven boardStore effects
  (`reset` + `open` + query apply + `resumeLive`; task thread open/close;
  prop-change diffs; cleanup `stopLive`/`closeThread`/`resetBoardUi`),
  missing-task designed face.
- [x] B1.6 Tests: app board TUI/web/i18n suites pass unchanged; embed smoke
  renders queue-only with injected transport; headless boardStore effect test
  (open/query/channel/task/unmount) with fake dedicated client.
- [x] B1.7 Gates: `nsh check`; `board.tui.test.tsx` (45),
  `board.web.test.tsx` (15, web target), `board.i18n.test.tsx` (5);
  `node scripts/web-tests-shards.mjs --check`.

## B2. Queue store decoupling and query/navigation runtime

> **Slice B2 status (PR opened, not merged):** B2.1–B2.5 implemented in
> `web/src/screens/board/{queue.tsx,surface.tsx,state.ts,runtime.ts,sync.tsx,automation.tsx}`,
> `web/src/data/board.ts`, the new `web/src/screens/board/runtime.test.ts`
> (registered in `scripts/web-tests-shards.json`, a 68/b 67/c 70 = 205 files)
> and the embed tests `board-view.store.test.tsx` / `board-view.smoke.tui.test.tsx`
> / `board-view.smoke.harness.tsx`; `board.test.ts` setActiveChannel now
> asserts the data layer leaves `store.routeSearch()` untouched. Gates: `cd web
> && nsh check` clean; `board.tui.test.tsx` 45/45 (`--target tui`),
> `board.i18n.test.tsx` 5/5, `board.web.test.tsx` 14/15 (pre-existing
> “390 claimed 任务折叠以下” clip, unchanged on base), `board.test.ts` 44/44,
> `board-runtime.test.ts` + `board-transport.test.ts` + `board-view.store.test.tsx`
> 31/31 (incl. 2 new embed cases), embed smoke 6/6, `runtime.test.ts` +
> `filter-close` 9/9; `grep -n "store\."` on `queue.tsx`/`surface.tsx`/`task.tsx`/`sync.tsx`/
> `automation.tsx` returns nothing (`task.tsx`'s unused store import is B3.1);
> `work-navigation.test.tsx` 12/12 (`--target tui`; the Work→Board Project
> link regression fixed: `resetBoardUi()` no longer clears the shared query
> notice, so an untouched URL-applied search is never re-notified as a
> change); `web-tests-shards --check` clean; `ui-doctrine-lint` 0 fresh
> (baseline 587); solid-glass/kit-disposition/sg-no-style-override self-tests
> clean; citations 1508 OK; OpenSpec strict valid; `git diff --check` clean.

- [x] B2.1 `web/src/screens/board/queue.tsx`: `applyBoardQuery` enforces
  `boardViewChannel()` in the merged patch and calls only
  `boardStore.setQuery` + `boardViewQueryChange(boardSearchOf(next))`;
  filters-close restore uses `boardViewQueryChange`; workspace exits call
  `boardViewNavigate({kind:"workspace"})` (or `boardViewWorkspace`); channel
  switcher hidden when pinned; Project control/chip/note/back gated by
  `boardViewProjectFilter()`; `BoardViewEscape` uses runtime view/navigate
  (app-only).
- [x] B2.2 `web/src/data/board.ts`: `setActiveChannel` stops calling
  `store.setBoardSearch` (state + load + stream only) and `updateChannel`
  archive auto-clear stops writing the URL.
- [x] B2.3 `web/src/screens/board/surface.tsx`: observe `boardStore.query()`
  and notify `boardViewQueryChange` when serialized search changed (app
  runtime writes URL guarded; embed no-op/`onQueryChange`); pass runtime
  open/back/workspace/view intents to queue/task/sheets; remove remaining
  `store.*` from shared board screens; `sync.tsx`/`automation.tsx` runtime
  navigation.
- [x] B2.4 Tests: `web/src/screens/board/runtime.test.ts` (app mapping,
  guarded URL write, no-op when unchanged); move/substitute the
  `store.routeSearch()` assertion in `board.test.ts` (setActiveChannel test)
  to the adapter/runtime test; add embed "no route writes" and pinned-channel
  tests (clear-all/reset keep channel; `initialQuery.channel` loses); existing
  board filter/escape/project TUI tests pass.
- [x] B2.5 Gates: `nsh check`; focused tests; `grep -n "store\\." ` on
  `queue.tsx`/`surface.tsx`/`task.tsx`/`sync.tsx`/`automation.tsx` shows no
  direct store nav calls (only unreachable `workNavigation` app code gated by
  `boardViewProjectFilter()` in `queue.tsx`).

## B3. Task, keymaps, dialogs, read-only/visibility/layout/theme/density/slots

> **Slice B3 status (PR open, not merged):** B3.1–B3.6 implemented on branch
> `feat/550-b3-task-keymaps` (base `origin/main` `540a38210` after #633/#634/#637; carries #637's wasm-bindgen 0.2.131 CLI pin and `nsh-web-tests` ps3 cache identity).
> Files: `web/src/screens/board/{task.tsx,queue.tsx,surface.tsx,sync.tsx,automation.tsx}`, `web/src/screens/board/board.tui.test.tsx`, `web/src/embed/{board-view.tsx,board-view.smoke.harness.tsx,board-view.smoke.tui.test.tsx}`, the new `web/src/screens/board/board-embed.web.test.tsx` (shards: 210 files a=69 b=69 c=72), `scripts/web-tests-shards.json`, `.github/workflows/ci.yml` (web-extras step `board embed clipping gate (extras)` runs `nsh test --target web src/screens/board/board-embed.web.test.tsx` — the TUI shard returns early on `browserTarget`), `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/tasks.md`.
> Gates: `nsh check` clean; `board.tui.test.tsx` 49/49; embed matrix 28/28; `board.i18n` 5/5; `board.web.test.tsx` 15/15; embed web clipping 3/3 (`--target web`, now also a CI step); board data/transport/store/runtime/embed headless 82/82 (9+12+7+44+10); `chat-view` + `runtime` + `collaboration` + `board.i18n` 25/25; `web-tests-shards --check` 210 clean (a=69, b=69, c=72); `ui-doctrine-lint` 0 new; `solid-glass-imports` clean; citations 1508 OK; `git diff --check` clean.
>
> **B3.2 keyScope decision:** the focused-surface guard kept full app key parity (TUI j/k, Escape, `/`, `[`/`]`, `mod+enter` (send path), task keys at 390/1280/1440), so the alternative `keyScope` runtime flag was not needed. The guard is `boardSurfaceFocused` (root `onFocusIn`/`onFocusOut`), focus on mount and on view/taskId route enter; the queue hint row is the terminal focus entry. Keys bind/unbind with focus: queue keys (j/k/down/up/home/end/enter/[/]/1–5//) and surface keys (shift+/, escape, task move keys, task Escape) are removed when focus leaves, so a newer binding never consumes a sibling ChatView's keys. Task view binds Enter/arrows with `forFocus` while the root itself holds focus, so the sibling chat approval card's Enter only answers while focus is in the chat. Escape precedence: open dialog (its own scope owns it; the surface task keys unbind while a board dialog is open, and `BoardViewEscape` unbinds on the queue AND while `boardDialog()` is set, so on a management view the first Escape closes the dialog and stays on the view, the second navigates to the queue) → new-channel/new-task/filter sheet → task `boardViewBack()` → app management `view:queue` → queue no-op. `BoardViewEscape` binds only while the view is sync/automation and no board dialog is open.
>
> **B3.2 mod+enter evidence:** the composer binds `mod+enter` in `task.tsx` (unchanged from base `3424c2c81`); the TUI host's synthetic keyboard does not deliver `mod+enter` into a focused textarea (same result on base: draft stays, no reply posted). App parity test covers the same reply path through the composer's send action and records this in the test comment; real-host `mod+enter` remains a native-host check (B4/docs).
>
> **B3.3 common-helper `mobile?` coverage row (`web/src/screens/books/common.tsx`):**
> | helper | `mobile?` accepted | board callsites pass `boardViewMobile()` |
> |---|---|---|
> | `touchStyle` | yes (argument) | all callsites in board/{queue,surface,task,sync,automation}.tsx |
> | `touchSquare` | yes (argument) | no board callsite |
> | `fieldHeight` | yes (argument) | no board callsite |
> | `fieldHeightProp` | yes (argument) | no board callsite |
> | `SheetHead` | yes (prop) | `surface.tsx` BoardHeader |
> | `SectionLabel` | yes (prop) | `task.tsx` (3 callsites) |
> | `PageEmpty` | yes (prop) | `queue.tsx` (6), `surface.tsx` (2), `sync.tsx` (2), `automation.tsx` (1) |
> | `PageError` | yes (prop) | `surface.tsx`, `task.tsx`, `sync.tsx`, `automation.tsx` |
> | `PageLoading` | yes (prop) | `task.tsx`, `embed/board-view.tsx` |
> | `PagePermission` | yes (prop) + `onBack` | `permission.tsx` (`BoardPermission`) |
> | `PageUnavailable` | no (no `mobile` param; board callsites: `NotFoundPage`/`DisabledPage` in `surface.tsx` pass `touchStyle(boardViewMobile())` on their buttons; `GonePage` lives in the untouched app-only `page.tsx` and still calls `touchStyle()` — outside the embed surface, residual row) |
> | `PaperBody` | not imported by any board file (app-only, unchanged) |
>
> **Residual:** `PageUnavailable` (used by `NotFoundPage`/`DisabledPage` in `surface.tsx`) has no `mobile?` prop; its board buttons pass `touchStyle(boardViewMobile())` explicitly. A narrow embed pane on the not-found/disabled face therefore keeps pointer sizing for the internal button padding; the button's own `touchStyle` matches the runtime. `GonePage` is the retired `/superagent` app-only page in `page.tsx` (untouched by this slice) and still calls `touchStyle()`; the embed surface never renders it.


- [x] B3.1 `web/src/screens/board/task.tsx`: remove unused `store` import
  (`task.tsx:75`); readOnly hides reply composer (`Composer`), `TaskActions`
  and `BoardTaskCard` write affordances; `twoPane()` reads
  `boardViewTwoPane()`; write actions gated also by `!boardViewReadOnly()`;
  `TaskDialogs` structurally renders write kinds only when
  `!boardViewReadOnly()`; `ShortcutHelp` hides write rows when readOnly.
- [x] B3.2 Move page keymaps (`page.tsx:1242-1272`) into `BoardSurface`:
  `shift+/`, `escape` precedence (dialog untouched → sheet closes → task
  `boardViewBack()` → app management `boardViewNavigate({kind:"view",view:
  "queue"})` — with an open board dialog on a management view the dialog's
  own Escape closes first and the view stays — → queue no-op), and
  `bindTaskKeys` with runtime callbacks;
  `BoardViewEscape` rendered only when runtime visibility enables
  sync/automation (app); queue key bindings behind a focused-surface guard
  (focusable root, focus on mount/route enter, hint row focus entry); verify
  app key parity (TUI j/k, escape, `/`, `[`/`]`, `mod+enter`, task keys at
  390/1280/1440) or record the alternative `keyScope` runtime flag decision
  in tasks evidence.
- [x] B3.3 `BoardSurface` visibility gates: hide management faces
  (`sync`/`automation`/channel admin/create/new-task) in embed runtime
  regardless of visibility; hide `HealthBadge`/management tabs; apply
  `visibility.header`/`filters`; render `slots.header`/`slots.footer` and
  `slots.empty` (default zero-row queue branch only); apply
  `boardViewMobile()`/`boardViewDensity()`/layout to page/task/queue spacing;
  embed root width measurement via `onLayout` (fallback window width);
  per-helper `mobile?` coverage evidence row for `common.tsx`.
- [x] B3.4 `web/src/embed/board-view.tsx`: final props (`view`, `taskId`,
  `channel` pin hiding switcher, `initialQuery`, `layout`, `theme`,
  `density`, `readOnly`, `visibility`, `slots`, `onOpenTask`/`onBack`/
  `onNavigate`/`onQueryChange`); emit only intents; no route reads; map
  `view="task"` → `BoardSurface view="queue" taskId`.
- [x] B3.5 Tests: TUI matrix (queue, task, task-missing, channel-pinned,
  initial-query applied-once, read-only hides writes + zero write fetches +
  write dialog guard after readOnly transition, writable action through
  injected transport, empty/slots, error, board-401, permission-server-403,
  missing-board-read, whoami-error, no-transport, loading, no-nav, nav,
  visibility, theme, density, layout narrow-pane, onQueryChange, chat+board
  dual mount + key isolation + transport separation, escape precedence);
  app key/layout parity; web-target board clipping test.
- [x] B3.6 Gates: `nsh check`; board TUI/web/i18n suites; chat view suites;
  `git diff --check`.

## B4. Harness, evidence, documentation

> **Slice B4 status (PR open, not merged):** B4.1–B4.5 implemented on branch
> `feat/550-b4-harness-evidence` (base `origin/main` `1da22c15e`, after B3 #636).
> Files: `web/src/embed/board-view.harness.tsx` (new §11.1 harness; scenarios
> incl. `loading-gate`, `slots-filtered`, `no-nav-task`, `nav-task`,
> `nav-workspace`; `?appearance=` static theme), the top-level evidence entry
> `web/board-view-harness.tsx` (beside `web/nsh.json`, same pattern as
> `web/BoardStates.tsx`, so the static package reads the app manifest),
> `web/src/embed/board-view.tui.test.tsx` (23 TUI cases),
> `scripts/web-tests-shards.json` (auto-assigned -> a; 211 files a=70 b=69
> c=72), `docs/EMBEDDING-BOARD-VIEW.md` (new), `docs/EMBEDDING-CHAT-VIEW.md`
> (cross-reference + same-engine/permissions caveat), and
> `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/evidence/2026-12-25-board-view/`
> (`capture.mjs`, `report.json`, `report.html`, `coverage.json`, 134 shots).
> **No-handler workspace CTA:** the TUI `no-nav-workspace` case (permission
> face's back press is a no-op with no handlers) and the headless no-handler
> navigation coverage in `web/src/embed/board-runtime.test.ts` (`openTask`,
> `back`, `navigate`, `workspace` all no-ops) both cover design §11.1's
> `no-nav` workspace CTA row.
> **B4.2 store test:** `web/src/embed/board-view.store.test.tsx` already exists
> from B1 (9 cases: open/query/channel/task/unmount, initialQuery applied once,
> channel pin, face mapping, reset UI on unmount, whoami fail-closed, pinned
> channel clear-all, out-of-band query notification); tasks.md's
> `board-view.store.test.ts` name was not duplicated as a second file.
> **Evidence:** before = visual baseline `origin/main` `82616bbc`, after =
> code commit (product build + harness entry build); 390×844/1280×900/1440×900
> × light/dark; 24 app parity pairs (48 cells: 24 before + 24 after) + 86
> embed cells = 134 captures, 160 assertions, 0 failed, UNCOVERED=0,
> `sourceDirtyAtCapture=[]`; cleanup verified (browser closed, ports
> 13790–13792 released);
> `node scripts/s3-evidence-template.mjs --check --base 1da22c15e --head HEAD
> --coverage coverage.json --dir <evidence>` PASS.
> **Gates:** `nsh check` clean; `board-view.tui.test.tsx` 23/23; embed smoke
> 28/28; headless `board-view.store.test.tsx` 9/9 + `board-runtime.test.ts` +
> `board-transport.test.ts` 31/31; focused TUI set (embed + board.tui +
> store/runtime/transport) 131/131; web target (`board.web.test.tsx` +
> `board-embed.web.test.tsx`) 18/18; `web-tests-shards --check` clean (211);
> `ui-doctrine-lint` 0 new (baseline 585); citations 1508 OK;
> `git diff --check` clean; `openspec validate keel-embeddable-board-view
> --strict` valid.

- [x] B4.1 Add `web/src/embed/board-view.harness.tsx` (scenarios per design
  §11.1; launch params + `?scenario=` static mode; injected fetch/baseUrl
  answers whoami + `/v1/board/*`; event log text rows; chat+board dual mode;
  390/1280/1440 and 600px-pane-in-1440-window).
- [x] B4.2 Add `web/src/embed/board-view.tui.test.tsx` and
  `web/src/embed/board-view.store.test.ts`; update
  `scripts/web-tests-shards.json` for the new test files (auto-placement rule
  or `--generate`). (`board-view.store.test.tsx` from B1 covers the store
  effects; no duplicate `.ts` file added — see slice status.)
- [x] B4.3 Add `docs/EMBEDDING-BOARD-VIEW.md` (import, props, transport/auth
  incl. whoami bootstrap, board-local 401 and shared-engine permission caveat,
  navigation events, read-only/writes, slices, same-engine Chat+Board
  + one-view-per-kind, limits and host verification); cross-reference from
  `docs/EMBEDDING-CHAT-VIEW.md`.
- [x] B4.4 Add script-generated evidence
  `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/evidence/<date>-board-view/
  capture.mjs` producing `report.json`, `report.html`, `shots/`: before =
  `origin/main` `82616bbc`, after = implementation commit; 390×844, 1280×900,
  1440×900 × light/dark; `/board` queue/task/sync/automation app parity +
  embed queue/task/task-missing/channel-pinned/read-only/writable/empty/error/
  board-401/permission-server-403/missing-board-read/whoami-error/
  no-transport + chat+board dual column + 600px pane in 1440 window;
  before/after per changed file or one of the three tracked exemption types
  (`web/scripts/work-ia-evidence.mjs:448-473`); `UNCOVERED=0`; cleanup
  verified.
- [x] B4.5 Final gates: `cd web && nsh check`; full affected TUI suite;
  `nsh test --target web src/screens/board/board.web.test.tsx` (+ embed web
  suite); `node scripts/web-tests-shards.mjs --check`;
  `node web/kit/gen-registry.mjs --check` if kit manifests touched;
  `git diff --check`; strict openspec validate when change is archived.

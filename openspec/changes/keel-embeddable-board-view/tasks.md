# Tasks: keel-embeddable-board-view

Issue #550 (Void coordination in jixoai/fde2e-void#50). This change is
**planning only**: it records the contract, runtime seam, transport/whoami
bootstrap, surface split, slices and evidence. It implements no product code
and does not merge.

## 0. Planning (this change)

- [x] 0.1 Read jixoai/keel#550 (issue body + 2026-12-20 comment) and
  jixoai/fde2e-void#50 (Void's confirmed props: `view?(queue|task)`,
  `taskId?`, `channel?`, `data.transport {baseUrl, fetch}`, `layout/theme/
  density/readOnly`, `visibility`, `slots`, `onOpenTask(taskId)`/`onBack()`/
  `onNavigate`; queue+task read-only canvas only; same-engine Chat+Board
  supported with independent `chatViewRuntime`/`boardViewRuntime` and
  transports; one same-kind view per engine).
- [x] 0.2 Created isolated worktree `/private/tmp/keel-embed-board-plan` from
  `origin/main` `f41775ca` (fetched with proxy vars unset) on branch
  `docs/embeddable-board-view-plan`; main checkout untouched.
- [x] 0.3 Re-verified key facts on `origin/main` with file:line citations:
  `web/src/embed/{chat-view.tsx,contract.ts,runtime.ts}`,
  `docs/EMBEDDING-CHAT-VIEW.md`, `openspec/specs/embeddable-chat-view/
  spec.md`, `web/src/data/store.ts` (`installChatTransport` 3523,
  `loadIdentity` 1460, `boardApi` 3830, `setBoardTransport` 3799),
  `web/src/data/permissions.ts` (`can` 84, `permissionsLoaded` 39),
  `web/src/data/http.ts` (`KeelHttp` 1223/1253, `whoami` 1499, `boardMe`
  3264, `boardTasks` 3360, `boardStream` 3828),
  `web/src/data/board-wire.ts` (`BoardApi` 375, `BoardStreamOptions` 513),
  `web/src/data/board.ts` (`boardStore` 3074, `setTransport` 1430,
  `setActiveChannel` 2268, lifecycle methods),
  `web/src/screens/board/{page,queue,task,state}.tsx` (route reads, store
  calls, keymaps, dialogs, permission gates, `windowSize()` layout),
  `web/src/screens/books/common.tsx:64,77` and `web/App.tsx:584,787,806`.
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md` and
  `specs/embeddable-board-view/spec.md` with contract, runtime seam,
  transport/whoami bootstrap, `BoardPage` adapter + `BoardSurface` split,
  `store.*` → runtime mapping, keymap/dialog ownership, read-only vs writes,
  same-engine Chat+Board rules, B0–B4 slices, tests/evidence and out-of-scope.
- [x] 0.5 Ran strict OpenSpec validation and `git diff --check` (evidence:
  `openspec validate keel-embeddable-board-view --strict` valid; diff check
  clean).
- [x] 0.6 Committed only the OpenSpec files with title marker
  `🤖jixoai/keel@wedge1⌨️`, trailer `🤖 wedge1`, pushed
  `docs/embeddable-board-view-plan` and opened a PR against main whose body
  starts with `🤖jixoai/keel@wedge1⌨️`, contains `Refs #528 #550` and the
  planning-only note; not merged.

## B0. Contract, runtime seam, transport/permission bootstrap

- [ ] B0.1 Add `web/src/embed/board-contract.ts`: `BoardViewFace`,
  `BoardViewLayout`, `BoardViewTheme`, `BoardViewDensity`,
  `BoardViewTransport`, `BoardViewDataOptions`, `BoardViewVisibility`,
  `BoardViewNavigationIntent`, `BoardViewSlots`,
  `KeelHarnessBoardViewProps` per design §2 (aliases
  `onOpenTask`/`onBack`, `readOnly` default true, `channel` pin,
  `initialQuery` ignoring `project`).
- [ ] B0.2 Add `web/src/embed/board-runtime.ts`: `BoardViewRuntime`,
  `createBoardViewRuntime`, `setBoardViewRuntime`, `boardViewRuntime` plus
  `boardView*` readers (readOnly, visibility, openTask, back, navigate,
  queryChange, width, mobile, twoPane, density) with app-default fallbacks;
  document one BoardView per NSH engine and separate `chatViewRuntime` slot.
- [ ] B0.3 Add `store.installBoardTransport({ baseUrl?, fetch? })` in
  `web/src/data/store.ts`: dedicated `KeelHttp` via
  `boardStore.setTransport(http)` (never `store.http`/`store.client`, never
  ChatView's generation/session epoch), `boardTransportPhase`/error signal +
  generation token, whoami through the dedicated client →
  `this.identity.set(me)` + `setEffectivePermissions(me.permissions,
  me.isSuperAdmin)`, fail-closed `resetPermissions()` on error, no fallback to
  `store.boardApi()`/host origin; add detach/reset seam for BoardView unmount.
- [ ] B0.4 Add `web/src/embed/board-runtime.test.ts` and
  `web/src/data/board-transport.test.ts`: defaults (readOnly true; header/
  filters true; newTask/channelAdmin/sync/automation false), alias callback
  behavior + throwing handler swallow, layout readers, injected origin hits
  for whoami and board reads/stream, permissions applied, 401/5xx fail-closed,
  stale generation dropped, Chat transport untouched, no route/store
  navigation writes.
- [ ] B0.5 Gates: `cd web && nsh check`; focused headless tests; existing
  `chat-view`/`board` suites untouched; `git diff --check`.

## B1. BoardSurface extraction, BoardPage adapter, minimal embed component

- [ ] B1.1 Add `web/src/screens/board/surface.tsx` exporting `BoardSurface
  ({view, taskId})`: move `BoardContent` composition (header, tabs, notices,
  phase gates, queue/task, `TaskDialogs`, management faces, sheets) out of
  `page.tsx`; props-only view/taskId; runtime reads for width/layout/readOnly/
  visibility/navigation; root `testID="board-page"` with measure hook when
  runtime measures.
- [ ] B1.2 Add `web/src/screens/board/runtime.ts`:
  `createAppBoardViewRuntime` (readOnly false, all visibility true,
  `width=windowSize().width`, mobile 767, twoPane 1180, intents →
  `store.openBoardTask/closeBoardTask/openChapter/openBoard`,
  `queryChange` → `store.setBoardSearch` only when serialized search differs).
- [ ] B1.3 Reduce `web/src/screens/board/page.tsx` to the route adapter:
  keep exports `BoardPage`/`GonePage`, route effect (`boardStore.open/setQuery/
  openThread/closeThread/resumeLive/loadSync/loadAutomation`), Project filter
  effect, app runtime install/cleanup; render `<BoardSurface
  view={view()} taskId={taskId()} />`.
- [ ] B1.4 Add `web/src/embed/board-view.tsx` `KeelHarnessBoardView`:
  runtime set/clear, theme `setColorScheme`, transport install effect,
  bootstrap gate (`board-view-loading`/`board-view-error` + retry; ready
  renders `BoardSurface`), prop-driven boardStore effects (`reset` + `open`
  + query apply + `resumeLive`; task thread open/close; prop-change diffs;
  unmount cleanup `stopLive`/`closeThread`/`reset`/`setTransport(null)`),
  missing-task designed face.
- [ ] B1.5 Tests: app board TUI/web/i18n suites pass unchanged; embed smoke
  renders queue-only with injected transport; headless boardStore effect test
  (open/query/channel/task/unmount) with fake `KeelHttp`.
- [ ] B1.6 Gates: `nsh check`; `board.tui.test.tsx`, `board.web.test.tsx`
  (web target), `board.i18n.test.tsx`; `node scripts/web-tests-shards.mjs
  --check`.

## B2. Queue store decoupling and query/navigation runtime

- [ ] B2.1 `web/src/screens/board/queue.tsx`: `applyBoardQuery` calls only
  `boardStore.setQuery` + `boardViewQueryChange(boardSearchOf(next))`;
  filters-close restore uses `boardViewQueryChange`; workspace exits call
  `boardViewNavigate({kind:"workspace"})`; `BoardViewEscape` calls
  `boardViewNavigate({kind:"view", view:"queue"})`.
- [ ] B2.2 `web/src/data/board.ts`: `setActiveChannel` stops calling
  `store.setBoardSearch` (state + load + stream only) and `updateChannel`
  archive auto-clear stops writing the URL.
- [ ] B2.3 `web/src/screens/board/surface.tsx`: observe `boardStore.query()`
  and notify `boardViewQueryChange` when serialized search changed (app
  runtime writes URL guarded; embed no-op/`onQueryChange`); pass runtime
  open/back intents to queue/task/sheets; remove remaining `store.*` from
  shared board screens.
- [ ] B2.4 Tests: `web/src/screens/board/runtime.test.ts` (app mapping,
  guarded URL write, no-op when unchanged); move/substitute the
  `store.routeSearch()` assertion in `board.test.ts` (setActiveChannel test)
  to the adapter/runtime test; add embed "no route writes" test; existing
  board filter/escape/project TUI tests pass.
- [ ] B2.5 Gates: `nsh check`; focused tests; `grep -n "store\\." ` on
  `queue.tsx`/`surface.tsx` shows no direct store nav calls.

## B3. Task, keymaps, dialogs, read-only/visibility/layout/theme/density/slots

- [ ] B3.1 `web/src/screens/board/task.tsx`: remove unused `store` import
  (`task.tsx:75`); readOnly hides reply composer (`Composer`), `TaskActions`
  and `BoardTaskCard` write affordances; `twoPane()` reads
  `boardViewTwoPane()`; write actions gated also by `!boardViewReadOnly()`;
  `ShortcutHelp` hides write rows when readOnly.
- [ ] B3.2 Move page keymaps (`page.tsx:1242-1272`) into `BoardSurface`:
  `shift+/`, `escape` (dialog/sheet close → view queue / task back), and
  `bindTaskKeys` with runtime callbacks; move queue key bindings behind a
  focused-surface guard (focusable root, focus on mount/route enter, hint row
  focus entry); verify app key parity (TUI j/k, escape, `/`, `[`/`]`,
  `mod+enter`, task keys at 390/1280/1440) or record the alternative
  `keyScope` runtime flag decision in tasks evidence.
- [ ] B3.3 `BoardSurface` visibility gates: hide management faces
  (`sync`/`automation`/channel admin/create/new-task) in embed runtime
  regardless of visibility; hide `HealthBadge`/management tabs; render
  `slots.header`/`slots.footer`/`slots.empty`; apply
  `boardViewMobile()`/`boardViewDensity()`/layout to page/task/queue spacing;
  embed root width measurement via `onLayout` (fallback window width).
- [ ] B3.4 `web/src/embed/board-view.tsx`: final props (`view`, `taskId`,
  `channel` pin hiding switcher, `initialQuery`, `layout`, `theme`,
  `density`, `readOnly`, `visibility`, `slots`, `onOpenTask`/`onBack`/
  `onNavigate`/`onQueryChange`); emit only intents; no route reads.
- [ ] B3.5 Tests: TUI matrix (queue, task, channel-pinned, read-only hides
  writes + zero write fetches, writable action through injected transport,
  empty/error/permission/whoami-error/loading/no-nav/nav), same-engine
  Chat+Board dual mount and key isolation, app key/layout parity; web-target
  board clipping test.
- [ ] B3.6 Gates: `nsh check`; board TUI/web/i18n suites; chat view suites;
  `git diff --check`.

## B4. Harness, evidence, documentation

- [ ] B4.1 Add `web/src/embed/board-view.harness.tsx` (scenarios per design
  §12.1; launch params + `?scenario=` static mode; injected fetch/baseUrl
  answers whoami + `/v1/board/*`; event log text rows; chat+board dual mode;
  390/1280/1440 and narrow-pane-in-wide-window).
- [ ] B4.2 Add `web/src/embed/board-view.tui.test.tsx`; update
  `scripts/web-tests-shards.json` for the new test files (auto-placement rule
  or `--generate`).
- [ ] B4.3 Add `docs/EMBEDDING-BOARD-VIEW.md` (import, props, transport/auth
  incl. whoami bootstrap and shared-engine permission caveat, navigation
  events, read-only/writes, slices, same-engine Chat+Board + one-view-per-kind,
  limits and host verification); cross-reference from
  `docs/EMBEDDING-CHAT-VIEW.md`.
- [ ] B4.4 Add script-generated evidence
  `openspec/changes/keel-embeddable-board-view/evidence/<date>-board-view/
  capture.mjs` producing `report.json`, `report.html`, `shots/`:
  before = `origin/main` `f41775ca`, after = implementation commit; 390×844,
  1280×900, 1440×900 × light/dark; `/board` queue/task app parity + embed
  queue/task/channel-pinned/read-only/empty/error/permission + chat+board
  dual column; before/after per changed file or documented exemption;
  `UNCOVERED=0`; cleanup verified.
- [ ] B4.5 Final gates: `cd web && nsh check`; full affected TUI suite;
  `nsh test --target web src/screens/board/board.web.test.tsx` (+ embed web
  suite); `node scripts/web-tests-shards.mjs --check`;
  `node web/kit/gen-registry.mjs --check` if kit manifests touched;
  `git diff --check`; strict openspec validate when change is archived.

# Proposal: keel-embeddable-board-view

## Why

Void's task panel needs Keel's task queue and task thread beside
`KeelHarnessChatView` in one native NSH engine (jixoai/keel#550,
jixoai/fde2e-void#50). Chat already has an embeddable component and runtime
seam (`web/src/embed/chat-view.tsx`, `contract.ts`, `runtime.ts`). Board does
not: `web/src/screens/board/page.tsx` exports only `BoardPage`/`GonePage`, and
`BoardPage` is a route adapter that reads `store.route*`, drives
`boardStore`, binds route keymaps and owns management sheets. `queue.tsx`
calls `store.setBoardSearch`/`store.openBoard`/`store.openChapter` directly,
`BoardPage` starts with `can("board.read")` → `DeniedGate`, and layout reads
`windowSize()` through `isMobile()`. A native host therefore cannot render the
board without owning Keel's router, identity bootstrap and shell.

## What Changes

Planning only. This change records the contract, runtime seam, transport and
permission bootstrap, `BoardPage` split, slices, tests and evidence; it changes
no product code, no issue, no harness and no evidence.

### 1. `KeelHarnessBoardView` contract (`web/src/embed/board-contract.ts`)

Props: `view?("queue"|"task")`, `taskId?`, `channel?` (dedicated board =
pinned queue channel filter), `initialQuery?: Partial<BoardQuery>`, `data?:
{ transport?: { baseUrl?, fetch? } }`, `layout?("auto"|"wide"|"compact")`,
`theme?("light"|"dark"|"system")`, `density?("comfortable"|"compact")`,
`readOnly?` (default `true`, Void confirmed), `visibility?`, `slots?`;
intents `onOpenTask(taskId)`, `onBack()`, `onNavigate(BoardViewNavigationIntent)`
and the optional `onQueryChange(query)` notification. `onOpenTask`/`onBack`
are aliases of `onNavigate` kinds `task`/`back` (both run when both supplied).
Navigation is notification only; the component never reads or writes
`store.route*`.

### 2. Runtime seam (`web/src/embed/board-runtime.ts`)

Mirror `chatViewRuntime`: `boardViewRuntime` / `setBoardViewRuntime` /
`createBoardViewRuntime`, plus readers (`boardViewReadOnly`,
`boardViewVisibility`, `boardViewSlot`, `boardViewDensity`, `boardViewLayout`,
`boardViewChannel`, `boardViewProjectFilter`, `boardViewMeasuresView`,
`boardViewWidth`, `boardViewMobile`, `boardViewTwoPane`, `boardViewCompact`,
`boardViewOpenTask`, `boardViewBack`, `boardViewNavigate`,
`boardViewQueryChange`, `boardViewWorkspace`) with app defaults when no
runtime is installed. Includes a module-level measured-width signal with
`boardViewSetMeasuredWidth`/`boardViewResetMeasuredWidth` fed by
`BoardSurface`'s root `onLayout`, so a narrow pane in a wide window renders
compact. One BoardView per NSH engine; ChatView and BoardView use independent
slots and transports, so one ChatView + one BoardView in one engine works.

### 3. Transport and whoami/permission bootstrap

`store.installBoardTransport({ baseUrl, fetch })` builds a dedicated
`KeelHttp` attached with `boardStore.setTransport` (never `store.http`/
`store.client`, never ChatView's generations, never `installUnauthorized`),
reads `/v1/auth/whoami` through it, applies identity + effective permissions,
and exposes a phase (`idle|loading|ready|error`) plus
`uninstallBoardTransport()` that clears phase/error/generation, resets the
store and detaches. No transport ⇒ `board-view-no-transport` (no fetch, no
host-origin fallback). Board 401 stays board-local (no `store.auth` change,
no `resetPermissions`). Whoami failure ⇒ fail-closed permissions +
`board-view-error` with retry. Permission faces equal the app chain: missing
`board.read` ⇒ `DeniedGate` (migration/not-found); `BoardPermission` naming
`board.read` only on server 403 after `board.read` holds.

### 4. `BoardPage` → route adapter + `BoardSurface`

`web/src/screens/board/surface.tsx` exports `BoardSurface({ view: BoardView,
taskId })` using the app route vocabulary `"queue" | "sync" | "automation"`
(app passes `store.routeBoardView()`); the embed maps `view="task"` to
`view="queue"` + `taskId`. It owns the header, tabs, notices, phase/deny
faces (`BoardPhaseGate`, `DeniedGate`, `MigrationPage`, `NotFoundPage`,
`DisabledPage`, `BoardPermission`), queue/task, dialogs, sheets and keymaps,
reading navigation/layout/readOnly/visibility/slots only through the runtime.
`BoardPage` stays in `page.tsx` as the app route adapter (route effect,
Project effect, app runtime install, same `BoardSurface`; `GonePage` remains
the app-only retired face). Keel's workspace renders the same `BoardSurface`.

### 5. `store.*` calls become runtime callbacks

`applyBoardQuery`, `BoardViewEscape`, workspace exits, filters-close restore,
`BoardTaskPage`/`bindTaskKeys`, `ViewTabs`/`HealthBadge`, deny-face backs,
`BoardPermission`'s `PagePermission` back (new `onBack` prop), sync/automation
opens and `boardStore.setActiveChannel` (stops writing the URL; the surface's
query observation notifies the runtime) all go through runtime callbacks.
Keymaps (`page.tsx:1242-1272`) and module-level dialogs move to `BoardSurface`;
`resetBoardUi()` runs on mount/unmount; write dialogs are structurally gated
by readOnly; Escape precedence keeps embed task back (`onBack`) distinct from
app management (`BoardViewEscape` app-only).

### 6. Layout, theme, density, slots, common helpers

`BoardSurface` measures its own width; the app runtime keeps `windowSize()`
semantics. Board-facing helpers in `web/src/screens/books/common.tsx`
(`touchStyle`, `fieldHeightProp`, `SheetHead`, `SectionLabel`, `PageEmpty`,
`PagePermission`, `PageError`) gain an optional `mobile?` driven by
`boardViewMobile()`. `theme` calls NSH `setColorScheme` when provided;
`density` and `layout` affect spacing/breakpoints only. `slots` provide
`header`, `footer`, `empty` (empty replaces only the default zero-row queue
empty face). Project filter is app-only (`boardViewProjectFilter()` false in
the embed).

### 7. Documentation and evidence

`docs/EMBEDDING-BOARD-VIEW.md` (with a cross-reference and same-engine
permissions caveat in `docs/EMBEDDING-CHAT-VIEW.md`), TUI fixture harness
`web/src/embed/board-view.harness.tsx`, TUI/headless tests, and
script-generated before/after evidence at 390/1280/1440 × light/dark with
`UNCOVERED=0`.

## Capabilities

### New Capabilities

- `embeddable-board-view`: the `KeelHarnessBoardView` contract, the
  `boardViewRuntime` seam (channel, slots, measured width), transport/whoami
  bootstrap, `BoardPage` adapter + `BoardSurface` reuse, read-only canvas
  boundaries, same-engine Chat+Board scope, and the test/evidence matrix.

### Modified Capabilities

None in this planning change. Future implementation slices change product code
and add behavior under the new capability; base specs (`client-shell`,
`board-layout`, `agent-board`, `board-evidence`) are not edited by this change.

## Impact

- **This change:** only `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/`
  (`{proposal.md,design.md,tasks.md,specs/embeddable-board-view/spec.md}`).
  No product code, no evidence, no issue edits.
- **Future slices (not in this change):** `web/src/embed/{board-contract.ts,
  board-runtime.ts,board-view.tsx,board-view.harness.tsx,
  board-view.tui.test.tsx,board-runtime.test.ts,board-view.store.test.ts}`,
  `web/src/screens/board/{page.tsx,surface.tsx,runtime.ts,queue.tsx,task.tsx,
  state.ts,permission.tsx,sync.tsx,automation.tsx}`,
  `web/src/screens/books/common.tsx` (`mobile?` props + `PagePermission.onBack`),
  `web/src/data/{board.ts,store.ts}`, `docs/EMBEDDING-BOARD-VIEW.md`,
  `docs/EMBEDDING-CHAT-VIEW.md`, `scripts/web-tests-shards.json`, related
  board tests and a script-generated evidence report.
- **No Go/API/schema/route/permission changes.** No management faces in the
  embed first slice; task-workspace API (#551) stays separate.

## Owner acceptance

- Planning change validates with `openspec validate
  keel-embeddable-board-view --strict` and `git diff --check` clean.
- Each slice lands independently with its own PR; the final slice proves
  queue/task/task-missing/channel/initial-query/read-only/writable/empty/error/
  board-401/server-403/missing-board-read/whoami-error/no-transport/loading/
  no-nav/nav/visibility/slots/theme/density/layout/chat-board in the TUI fixture
  harness, Chat+Board in one engine, Keel's existing board behavior unchanged,
  and before/after evidence at 390/1280/1440 × light/dark with `UNCOVERED=0`.

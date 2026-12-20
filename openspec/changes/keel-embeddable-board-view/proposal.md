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
`BoardPage` starts with `can("board.read")`, and layout reads `windowSize()`
through `isMobile()`. A native host therefore cannot render the board without
owning Keel's router, identity bootstrap and shell.

## What Changes

Planning only. This change records the contract, runtime seam, transport and
permission bootstrap, `BoardPage` split, slices, tests and evidence; it changes
no product code, no issue, no harness and no evidence.

### 1. `KeelHarnessBoardView` contract (`web/src/embed/board-contract.ts`)

Props: `view?("queue"|"task")`, `taskId?`, `channel?` (dedicated board =
pinned queue channel filter), `initialQuery?: Partial<BoardQuery>`,
`data?: { transport?: { baseUrl?, fetch? } }`,
`layout?("auto"|"wide"|"compact")`, `theme?("light"|"dark"|"system")`,
`density?("comfortable"|"compact")`, `readOnly?` (default `true` for the embed
canvas), `visibility?`, `slots?`; intents `onOpenTask(taskId)`, `onBack()`,
`onNavigate(BoardViewNavigationIntent)`. Navigation is notification only; the
component never reads or writes `store.route*`.

### 2. Runtime seam (`web/src/embed/board-runtime.ts`)

Mirror `chatViewRuntime`: module-level `boardViewRuntime` /
`setBoardViewRuntime` / `createBoardViewRuntime`, plus read helpers
(`boardViewReadOnly`, `boardViewVisibility`, `boardViewOpenTask`,
`boardViewBack`, `boardViewNavigate`, `boardViewQueryChange`, `boardViewWidth`,
`boardViewMobile`, `boardViewTwoPane`, `boardViewDensity`). One BoardView per
NSH engine; ChatView and BoardView use independent slots and transports, so
one ChatView + one BoardView in one engine is supported.

### 3. Transport and whoami/permission bootstrap

`store.installBoardTransport({ baseUrl, fetch })` builds a dedicated
`KeelHttp` for the board surface, attaches it with
`boardStore.setTransport(api)` (never through `store.client`/`store.http`,
which ChatView owns), reads `/v1/auth/whoami` through that client and applies
identity + effective permissions, exposing an identity phase so the view shows
loading instead of a premature permission face. A failing whoami fails closed
to the permission face; it never falls back to the host origin or
`store.boardApi()`.

### 4. `BoardPage` → route adapter + `BoardSurface`

`web/src/screens/board/surface.tsx` exports `BoardSurface` (header, tabs,
notices, five states, queue/task, dialogs, management faces gated by runtime
visibility). `BoardPage` stays in `page.tsx` as the app route adapter: it keeps
the route effect (`store.route*` → `boardStore.open/setQuery/openThread/
resumeLive/loadSync/loadAutomation`) and Project resolution, installs the app
`BoardViewRuntime` (all visibility on, `readOnly: false`, width =
`windowSize()`), renders `<BoardSurface />`, and resets the runtime on
unmount. The Keel app renders the same `BoardSurface`; there is one board
implementation.

### 5. `store.*` calls become runtime callbacks

`applyBoardQuery`, `BoardViewEscape`, queue workspace/channel exits and
`BoardTaskPage`/`bindTaskKeys` route callbacks go through the runtime.
`boardStore.setActiveChannel` stops writing the URL; the adapter/surface calls
`boardViewQueryChange`. Keymaps and module-level dialogs move to
`BoardSurface` and are gated by `readOnly`/`can("board.write")`; the embed's
first slice hides management/sync/automation/new-task/channel-admin faces and
executes no writes when `readOnly` is true (default).

### 6. Layout, theme, density, slots

`BoardSurface` measures its own width and reads layout through the runtime;
app runtime keeps `windowSize()` semantics, embed uses measured width.
`theme` calls NSH `setColorScheme` when provided; `density` and `layout` only
affect spacing/breakpoints, never content. `slots` provide `header`, `footer`,
`empty`.

### 7. Documentation and evidence

`docs/EMBEDDING-BOARD-VIEW.md` (with a cross-reference in
`docs/EMBEDDING-CHAT-VIEW.md`), TUI fixture harness
`web/src/embed/board-view.harness.tsx`, TUI tests, headless runtime tests, and
script-generated before/after evidence at 390/1280/1440 × light/dark with
`UNCOVERED=0`.

## Capabilities

### New Capabilities

- `embeddable-board-view`: the `KeelHarnessBoardView` contract, the
  `boardViewRuntime` seam, transport/whoami bootstrap, `BoardPage` adapter +
  `BoardSurface` reuse, read-only canvas boundaries, same-engine Chat+Board
  scope, and the test/evidence matrix.

### Modified Capabilities

None in this planning change. Future implementation slices change product code
and add behavior under the new capability; base specs (`client-shell`,
`board-layout`, `agent-board`) are not edited by this change.

## Impact

- **This change:** only `openspec/changes/keel-embeddable-board-view/`
  (`{proposal.md,design.md,tasks.md,specs/embeddable-board-view/spec.md}`).
  No product code, no evidence, no issue edits.
- **Future slices (not in this change):** `web/src/embed/{board-contract.ts,
  board-runtime.ts,board-view.tsx,board-view.harness.tsx,
  board-view.tui.test.tsx,board-runtime.test.ts}`, `web/src/screens/board/
  {page.tsx,surface.tsx,queue.tsx,task.tsx,state.ts,permission.tsx,sync.tsx,
  automation.tsx}`, `web/src/data/{board.ts,store.ts}`, `docs/
  EMBEDDING-BOARD-VIEW.md`, `docs/EMBEDDING-CHAT-VIEW.md`, related board
  tests and a script-generated evidence report.
- **No Go/API/schema/route/permission changes.** No management faces in the
  embed first slice; task-workspace API (#551) stays separate.

## Owner acceptance

- Planning change validates with `openspec validate
  keel-embeddable-board-view --strict` and `git diff --check` clean.
- Each slice lands independently with its own PR; the final slice proves
  queue/task/empty/error/permission/read-only in the TUI fixture harness,
  Chat+Board in one engine, Keel's existing board behavior unchanged, and
  before/after evidence at 390/1280/1440 × light/dark with `UNCOVERED=0`.

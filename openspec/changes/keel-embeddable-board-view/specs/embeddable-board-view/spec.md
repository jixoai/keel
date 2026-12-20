# embeddable-board-view Specification

## Purpose

Define `KeelHarnessBoardView`: a native NSH component for hosts that compile
Keel source, rendering the existing task queue and task thread read-only or
with task writes through an injected transport. It mirrors
`KeelHarnessChatView`'s contract and runtime seam, never reads or writes the
Keel route, and keeps one board implementation with the Keel workspace.

## ADDED Requirements

### Requirement: Public component contract

`KeelHarnessBoardView` MUST accept scope props `view?: "queue" | "task"`,
`taskId?: string`, `channel?: string`, `initialQuery?: Partial<BoardQuery>`,
`data?: { transport?: { baseUrl?: string; fetch?: FetchLike } }`, and
presentation props `layout?: "auto" | "wide" | "compact"`, `theme?: "light" |
"dark" | "system"`, `density?: "comfortable" | "compact"`, `readOnly?:
boolean`, `visibility?: BoardViewVisibility`, `slots?: BoardViewSlots`.

#### Scenario: bare component renders the read-only queue
- **WHEN** a host renders `<KeelHarnessBoardView />` with only a transport
- **THEN** the queue (header, live badge, state tabs, filters, rows) renders
  without a reply composer, task action buttons, new-task entry, channel
  admin entry, or sync/automation tabs

#### Scenario: task view and defaults
- **WHEN** a host renders `<KeelHarnessBoardView taskId="809" />`
- **THEN** `view` defaults to `task`, the task thread for 809 renders, and
  back emits `onBack` and `onNavigate({ kind: "back" })`

#### Scenario: task view without a taskId
- **WHEN** `view="task"` is rendered without `taskId`
- **THEN** `board-view-task-missing` renders and no thread read is issued

#### Scenario: queue view ignores a taskId prop
- **WHEN** `view="queue"` is rendered with a `taskId`
- **THEN** the queue renders and no thread is opened

### Requirement: Prop defaults and visibility

`view` MUST default to `task` when `taskId` is set and `queue` otherwise;
`readOnly` MUST default `true`; `layout` `auto`; `density` `comfortable`.
`visibility.header` and `visibility.filters` MUST default on, while
`newTask`, `channelAdmin`, `sync` and `automation` MUST default off and MUST
never render in the embed runtime regardless of the value.

#### Scenario: visibility switches management faces off in the embed
- **WHEN** the embed runtime renders with any `visibility` value
- **THEN** new-task, channel-admin/create, sync and automation faces stay
  hidden; the Keel app runtime renders them from the same `BoardSurface`

#### Scenario: header and filters visibility
- **WHEN** `visibility.header` is false or `visibility.filters` is false
- **THEN** the header/tabs block or the state tabs/filter entry is omitted
  respectively while the queue rows and task content remain

### Requirement: Host-owned transport and whoami bootstrap

The component MUST use `data.transport` for every `/v1/board/*` read, write
and SSE stream via a dedicated `KeelHttp` attached with
`boardStore.setTransport`, never through `store.installChatTransport`,
`store.http` or `installUnauthorized`. It MUST read `/v1/auth/whoami` through
that same client and apply the identity and effective permissions
`can("board.read")` gates on.

#### Scenario: injected origin serves the board
- **WHEN** the host passes `baseUrl` and a `fetch`
- **THEN** `/v1/auth/whoami`, `/v1/board/me`, `/v1/board/channels`,
  `/v1/board/actors`, `/v1/board/tasks`, `/v1/board/thread` and
  `/v1/board/events` are requested through that transport only

#### Scenario: whoami lands before the permission gate
- **WHEN** the view mounts in a fresh NSH engine with no prior identity
- **THEN** `board-view-loading` renders until whoami settles, and a caller
  holding `board.read` reaches the queue instead of a permission face

#### Scenario: board 401 stays board-local
- **WHEN** a board read answers 401
- **THEN** the board error/auth face renders, `store.auth()` and identity are
  unchanged, no `installUnauthorized` handler is wired, and a sibling
  ChatView session is unaffected

### Requirement: No-transport and whoami-failure faces

With no `data.transport` (phase `"idle"`) or after `uninstallBoardTransport`,
the component MUST render `board-view-no-transport`, issue no board fetch and
MUST NOT fall back to `store.boardApi()` or the host origin. A whoami network
or 5xx failure MUST fail closed on permissions (`resetPermissions()`) and
render `board-view-error` with a retry.

#### Scenario: whoami failure fails closed
- **WHEN** whoami rejects with a network or 5xx error
- **THEN** `board-view-error` renders with a retry action, no board read is
  issued, permissions are cleared, and no host-origin fallback occurs

#### Scenario: no transport installed
- **WHEN** `data.transport` is omitted or unmounted/removed
- **THEN** phase returns to `"idle"`, transport and phase/error/generation are
  cleared, `board-view-no-transport` renders, and no board request is made

### Requirement: Permission faces match the app chain

The component and shared `BoardSurface` MUST keep the app's permission chain
unchanged. A caller lacking `board.read` MUST see `DeniedGate` (`MigrationPage`
when holding `task.read`, else `NotFoundPage`); `BoardPermission` naming
`board.read` MUST render only when `board.read` holds and the server answers
403 (`boardStore.phase() === "permission"`). All face back actions MUST go
through `boardViewWorkspace()`.

#### Scenario: caller lacks board.read
- **WHEN** whoami succeeds without `board.read`
- **THEN** `DeniedGate` renders (`MigrationPage` with `task.read`, otherwise
  `NotFoundPage`), not a `BoardPermission` card, and back emits the workspace
  intent

#### Scenario: server 403 after board.read holds
- **WHEN** whoami holds `board.read` and the board read answers 403
- **THEN** `BoardPhaseGate` renders `board-permission` naming `board.read`,
  and its back action calls `boardViewWorkspace()`

### Requirement: Navigation and query events are pure notifications

`BoardSurface`, `queue.tsx` and `task.tsx` MUST NOT read or write
`store.route*`, `store.openBoard*`, `store.closeBoardTask()`,
`store.setBoardSearch()`, `store.openChapter()`, `store.routeSearch()`,
`window.location` or history. `GonePage` alone stays in `page.tsx` as the
app-only retired route. Task open, back, workspace exits, filters and view
switches MUST emit intents or runtime calls only.

#### Scenario: no sink leaves state unchanged
- **WHEN** a row press, back control, workspace exit or filter change happens
  with no handler
- **THEN** no event is delivered, `store.route*` and `store.routeSearch()`
  remain unchanged, and the rendered board stays intact

#### Scenario: custom sink receives one intent
- **WHEN** the host supplies `onOpenTask`, `onBack` and `onNavigate`
- **THEN** opening row 809 delivers `{ kind: "task", taskId: "809" }`, back
  delivers `{ kind: "back" }`, both alias and `onNavigate` run when both are
  supplied, throwing handlers are swallowed, and the component does not
  navigate

#### Scenario: query change notification
- **WHEN** the reader changes a queue filter
- **THEN** `boardStore.setQuery` runs and `onQueryChange(query)` fires (the
  app runtime also writes the URL only when the serialized search differs);
  the embed writes no URL and no route

### Requirement: Channel pin and initial query

When `channel` is set, the queue MUST filter by it, the channel switcher MUST
be hidden, and `applyBoardQuery` MUST force the pinned channel through
clear-all and reset. `initialQuery` MUST apply once after `boardStore.open()`
settles, with `channel` winning over `initialQuery.channel`; `project` MUST be
forced `""` and `initialQuery.project` ignored.

#### Scenario: dedicated board channel
- **WHEN** the host mounts `<KeelHarnessBoardView channel="tasks/777" />`
- **THEN** `/v1/board/tasks` is queried with `channel=tasks/777`, the switcher
  is absent, and filter clear-all/reset leave the channel pinned

#### Scenario: initial query applies once
- **WHEN** `initialQuery` carries `state: "all"` and a filter change later
  sets another state
- **THEN** the initial query lands after open and the later change wins; a
  re-render with the same props does not reapply it; `project` stays `""`

### Requirement: Read-only canvas and opt-in task writes

With `readOnly: true` (the default), the component MUST hide the reply
composer, task action controls, new-task entry, channel create/manage and
management tabs, MUST NOT call any `boardStore` write method, and MUST keep
reads, task opening, filters, refresh and navigation usable. With
`readOnly: false`, task writes available under `can("board.write")` post
through the injected transport.

#### Scenario: read-only hides writes
- **WHEN** `readOnly` is true or omitted
- **THEN** no composer, action button, new-task or channel-manage control is
  drawn, and the injected fetch observes zero board write requests

#### Scenario: writable opt-in
- **WHEN** `readOnly` is false and the caller holds `board.write`
- **THEN** a reply or claim posts to the injected origin and the returned task
  state updates the visible row and thread

#### Scenario: stale write dialog cannot render
- **WHEN** `state.ts` holds a write dialog kind and the view mounts with
  `readOnly: true` or the `readOnly` prop flips to true
- **THEN** `TaskDialogs` does not render the write dialog and no write call is
  reachable; `ShortcutHelp` omits write key rows

#### Scenario: UI state resets across mounts
- **WHEN** the view unmounts and remounts or switches `readOnly`
- **THEN** `resetBoardUi()` runs on mount and unmount so dialogs, drafts,
  cursor and filter-sheet state do not leak across instances

#### Scenario: history and errors stay readable
- **WHEN** `readOnly` is true and the queue read fails
- **THEN** the designed error face, request id and retry render, and the task
  thread root/replies stay visible when opened

### Requirement: Reuse, not a second board renderer

`BoardSurface` MUST use the app route vocabulary `view: "queue" | "sync" |
"automation"` plus `taskId`, so the app adapter passes all three route views
and the embed maps `view="task"` to `view="queue"` + `taskId`. It MUST render
the existing `BoardQueue`, `BoardTaskPage`, `BoardTaskCard`, `TaskDialogs`,
`BoardHeader`, phase gates and state signals; `BoardPage` MUST remain the
route adapter rendering the same `BoardSurface`.

#### Scenario: app board behavior unchanged
- **WHEN** the Keel app opens `/board` at 390, 1280 and 1440
- **THEN** the queue, task, filters, sync, automation and gone faces, route
  effects, key bindings, permission gates and layout match the existing suite

#### Scenario: one implementation and type mapping
- **WHEN** the board code is inspected
- **THEN** `BoardPage` renders `BoardSurface` with `store.routeBoardView()`,
  `KeelHarnessBoardView` renders the same `BoardSurface` with `queue`+`taskId`,
  no `"sync"`/`"automation"` reaches the embed, and no duplicate queue/task
  tree exists

### Requirement: Runtime seam

The component MUST drive presentation, navigation and layout through a
`boardViewRuntime` seam mirroring `chatViewRuntime`: per-mount runtime from
props with call-time getters, a module slot set on mount and cleared on
unmount, measured-width setter, and readers for `readOnly`, `visibility`,
`slot`, `density`, `layout`, `channel`, `projectFilter`, `measuresView`,
geometry and navigation, with app defaults when no runtime is installed.

#### Scenario: runtime seam rules
- **WHEN** the board runtime is built from props
- **THEN** readOnly default true, visibility defaults, `slot(key)` returns
  `props.slots`, `channel()` returns the pinned channel, `projectFilter()` is
  false, `measuresView()` is true, layout readers derive from measured width,
  and handlers that throw are swallowed

#### Scenario: app defaults without a runtime
- **WHEN** no runtime is installed (app adapter, tests)
- **THEN** `boardView*` readers return the app behavior: readOnly false, all
  visibility true, `projectFilter()` true, `windowSize()` geometry, ambient
  navigation mapped to the store only by the app runtime

#### Scenario: measured width drives layout
- **WHEN** a 600px-wide BoardView renders inside a 1440px window
- **THEN** the surface's `onLayout` sets the measured width, `mobile()` and
  `compact()` are true, `twoPane()` is false, the compact single-pane task
  layout renders, and nothing clips

### Requirement: Same-engine Chat plus Board

`boardViewRuntime` and `chatViewRuntime` MUST be separate slots that never
overwrite each other, and the board transport MUST be independent of the chat
transport, so one `KeelHarnessChatView` plus one `KeelHarnessBoardView` in one
NSH engine is supported. Two same-kind views per engine are unsupported and
MUST be documented.

#### Scenario: chat plus board in one engine
- **WHEN** one engine mounts one ChatView and one BoardView with distinct
  transports
- **THEN** both render, each transport receives only its own paths, whoami
  hits only the board transport, and neither runtime slot is cleared by the
  other

#### Scenario: key presses stay in their view
- **WHEN** the reader presses board keys (`j`, `enter`, `escape`) while focus
  is in the chat view, or chat keys while focus is in the board
- **THEN** the other view's cursor, dialog or navigation state is unchanged

### Requirement: Escape precedence and dialog ownership

`BoardSurface` MUST own the page keymaps (`shift+/`, `escape`, `bindTaskKeys`)
with runtime callbacks. Escape precedence MUST be: open dialog untouched,
then new-channel/new-task/filter sheet close, then task view back
(`boardViewBack()`), then app-only management view to queue; `BoardViewEscape`
MUST render only in the app runtime so an embed task view Escape always emits
`back`.

#### Scenario: embed task escape emits back
- **WHEN** Escape is pressed on the embed task view with a filter sheet closed
- **THEN** only `onBack`/`{ kind: "back" }` is emitted, never `{ kind: "view",
  view: "queue" }`, and in the app the same press maps to `closeBoardTask()`

#### Scenario: management escape is app-only
- **WHEN** Escape is pressed on the app sync or automation view
- **THEN** `BoardViewEscape` maps to `store.openBoard("queue", null,
  boardSearchOf(boardStore.query()))`; the embed never mounts it

### Requirement: Layout, theme, density and slots

The embed MUST measure its own view width and derive compact/mobile (≤767px)
and two-pane (≥1180px) from it, with `layout: "compact"` forcing compact and
`"wide"` forcing wide; the app runtime keeps `windowSize()` semantics.
`theme` MUST apply through `setColorScheme` only when provided; `density`
MUST change spacing only, never content; board-facing common helpers MUST
accept a `mobile?` option driven by the runtime.

#### Scenario: narrow pane in a wide window
- **WHEN** a 600px-wide BoardView renders inside a 1440px window
- **THEN** the compact single-pane layout renders and nothing clips

#### Scenario: theme
- **WHEN** the host passes `theme="dark"`
- **THEN** the NSH color scheme is set; when `theme` is omitted the host
  scheme is untouched

#### Scenario: density changes spacing only
- **WHEN** `density="compact"` is set
- **THEN** chrome spacing narrows while rows, labels, states and task content
  stay semantically identical

#### Scenario: common helpers use runtime mobile
- **WHEN** the embed renders at a measured compact width inside a wide window
- **THEN** board callsites pass `boardViewMobile()` to `touchStyle`,
  `fieldHeightProp`, `SheetHead`, `SectionLabel`, `PageEmpty`,
  `PagePermission` and `PageError`; helpers not yet threaded keep
  `windowSize()` and are listed as a residual per-helper row

### Requirement: Slots and project gating

`slots.header` and `slots.footer` MUST add host-owned bands inside the view;
`slots.empty` MUST replace only the default zero-row queue empty face.
Embeds MUST keep `projectFilter()` false: no Project select, chip, note or
back action renders, `query.project` stays `""`, and `workNavigation` is
unreachable; the app runtime keeps today's Project filter behavior.

#### Scenario: host slots
- **WHEN** the host passes `slots.header`, `slots.footer` and `slots.empty`
- **THEN** host bands render above and below the content and the slot replaces
  only the default `board-queue-empty` branch, not filtered/archived/no-channel
  /project branches or loading/error/permission faces

#### Scenario: embed has no project filter
- **WHEN** the embed renders the queue
- **THEN** no Project control renders, `initialQuery.project` is ignored,
  `query.project` is `""`, and no `workNavigation` call is reachable

### Requirement: Slices, tests and script-generated evidence

The implementation MUST land in independent slices B0 (contract, runtime,
transport/whoami), B1 (`BoardSurface`, `BoardPage` adapter, minimal embed),
B2 (queue store decoupling), B3 (task, keys, dialogs, prop surface) and B4
(harness, tests, docs, evidence). B4 MUST ship a TUI fixture harness plus
TUI/headless tests and script-generated before/after evidence at 390/1280/1440
× light/dark with `UNCOVERED=0` and verified cleanup.

#### Scenario: planning change scope
- **WHEN** this planning change is reviewed
- **THEN** it contains only `openspec/changes/keel-embeddable-board-view/`
  files, changes no product code or evidence, validates with
  `openspec validate keel-embeddable-board-view --strict`, and `git diff
  --check` is clean

#### Scenario: final slice evidence
- **WHEN** B4 lands
- **THEN** the harness matrix (queue, task, task-missing, channel, initial
  query, read-only, writable, empty, error, board-401, server 403, missing
  board.read, whoami-error, no-transport, loading, no-nav, nav, visibility,
  slots, theme, density, layout, chat-board) passes on TUI, the web-target
  board clipping suite passes, the existing board/chat suites stay green, and
  the report shows before/after coverage for every changed file with
  `UNCOVERED=0`

#### Scenario: out of scope stays out
- **WHEN** the slices are compared with the contract
- **THEN** embed management faces, write intents, task-workspace API (#551),
  multiple same-kind views per engine and native-host verification are not
  claimed implemented

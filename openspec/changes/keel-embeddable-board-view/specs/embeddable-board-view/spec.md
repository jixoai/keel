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
  `onBack` is emitted when the back control is pressed

#### Scenario: task view without a taskId
- **WHEN** `view="task"` is rendered without `taskId`
- **THEN** a designed missing-task face renders and no thread read is issued

### Requirement: Prop defaults and visibility

`view` MUST default to `task` when `taskId` is set and `queue` otherwise;
`readOnly` MUST default `true`; `layout` `auto`; `density` `comfortable`.
`visibility.header` and `visibility.filters` MUST default on, while
`newTask`, `channelAdmin`, `sync` and `automation` MUST default off and MUST
stay hidden in the embed runtime regardless of the value.

#### Scenario: visibility switches management faces off in the embed
- **WHEN** the embed runtime renders with any `visibility` value
- **THEN** new-task, channel-admin/create, sync and automation faces stay
  hidden; the Keel app runtime renders them from the same `BoardSurface`

### Requirement: Host-owned transport and whoami bootstrap

The component MUST use `data.transport` for every `/v1/board/*` read, write
and SSE stream via a dedicated `KeelHttp` attached with
`boardStore.setTransport`, never through `store.installChatTransport` or
`store.http`. It MUST read `/v1/auth/whoami` through that same client and
apply the identity and effective permissions `can("board.read")` gates on.

#### Scenario: injected origin serves the board
- **WHEN** the host passes `baseUrl` and a `fetch`
- **THEN** `/v1/auth/whoami`, `/v1/board/me`, `/v1/board/channels`,
  `/v1/board/actors`, `/v1/board/tasks`, `/v1/board/thread` and
  `/v1/board/events` are requested through that transport only

#### Scenario: whoami lands before the permission gate
- **WHEN** the view mounts in a fresh NSH engine with no prior identity
- **THEN** a loading face renders until whoami settles, and a caller holding
  `board.read` reaches the queue instead of a permission-denied face

### Requirement: Whoami failure and missing permission faces

A failed whoami MUST show an error face with a retry action and MUST NOT fall
back to the host origin or `store.boardApi()`. A successful whoami without
`board.read` MUST render the designed `BoardPermission` face naming
`board.read`.

#### Scenario: whoami failure fails closed
- **WHEN** whoami rejects with a network or 5xx error
- **THEN** the error face renders with a retry action, no board read is
  issued, and no host-origin fallback occurs

#### Scenario: caller lacks board.read
- **WHEN** whoami succeeds without `board.read`
- **THEN** the designed permission face renders and names `board.read`

### Requirement: Navigation and query events are pure notifications

The component MUST NOT read or write `store.route*`, `store.openBoard*`,
`store.closeBoardTask()`, `store.setBoardSearch()`, `store.openChapter()`,
`window.location` or history. Task open, back, workspace/queue exits, filters
and view switches MUST emit intents only; `onOpenTask` and `onBack` are
aliases of `onNavigate` intents `task` and `back`.

#### Scenario: no sink leaves state unchanged
- **WHEN** a row press, back control, workspace exit or filter change happens
  with no handler
- **THEN** no event is delivered, `store.route*` and `store.routeSearch()`
  remain unchanged, and the rendered board stays intact

#### Scenario: custom sink receives one intent
- **WHEN** the host supplies `onOpenTask` and/or `onNavigate`
- **THEN** opening row 809 delivers `{ kind: "task", taskId: "809" }`,
  back delivers `{ kind: "back" }`, and the component does not navigate;
  both handlers run when both are supplied and throwing handlers are
  swallowed

#### Scenario: query change notification
- **WHEN** the reader changes a queue filter
- **THEN** `boardStore.setQuery` runs and `onQueryChange(query)` (and the app
  runtime's guarded URL write) receives the new query; the embed writes no URL

### Requirement: Channel pin and initial query

When `channel` is set, the queue MUST be filtered by it, the channel switcher
MUST be hidden, and `applyBoardQuery` MUST NOT clear or change the channel.
`initialQuery` MUST apply once after `boardStore.open()` settles, with
`channel` winning over `initialQuery.channel`; `project` MUST stay empty and
`initialQuery.project` MUST be ignored in the embed first slice.

#### Scenario: dedicated board channel
- **WHEN** the host mounts `<KeelHarnessBoardView channel="tasks/777" />`
- **THEN** `/v1/board/tasks` is queried with `channel=tasks/777`, the channel
  switcher is absent, and clearing filters leaves the channel pinned

#### Scenario: initial query applies once
- **WHEN** `initialQuery` carries `state: "all"` and a filter change later
  sets another state
- **THEN** the initial query lands after open and the later change wins; a
  re-render with the same props does not reapply it

### Requirement: Read-only canvas and opt-in task writes

With `readOnly: true` (the default), the component MUST hide the reply
composer, task action controls, new-task entry, channel create/manage and
management tabs, MUST NOT call any `boardStore` write method, and MUST keep
queue/task reads, task opening, filters, refresh and navigation usable. With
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

#### Scenario: history and errors stay readable
- **WHEN** `readOnly` is true and the queue read fails
- **THEN** the designed error face, request id and retry render, and the task
  thread root/replies stay visible when opened

### Requirement: Reuse, not a second board renderer

The component MUST render `BoardSurface` extracted from `BoardPage`, built on
the existing `BoardQueue`, `BoardTaskPage`, `BoardTaskCard`, `TaskDialogs`,
`BoardHeader`, phase gates and state signals. `BoardPage` MUST remain the Keel
route adapter, install the app runtime (`readOnly: false`, all visibility on,
`windowSize()` layout) and render the same `BoardSurface`; no second queue or
task renderer may exist.

#### Scenario: app board behavior unchanged
- **WHEN** the Keel app opens `/board` at 390, 1280 and 1440
- **THEN** the queue, task, filters, sync, automation and gone faces, route
  effects, key bindings, permission gates and layout match the existing suite

#### Scenario: one implementation
- **WHEN** the board code is inspected
- **THEN** `BoardPage` renders `BoardSurface`, `KeelHarnessBoardView` renders
  the same `BoardSurface`, and no duplicated queue/task component tree exists

### Requirement: Runtime seam

The component MUST drive presentation and navigation through a
`boardViewRuntime` module seam mirroring `chatViewRuntime`: a per-mount
runtime from props with call-time getters, a module slot set on mount and
cleared on unmount, and convenience readers with app defaults when no view is
mounted.

#### Scenario: runtime seam rules
- **WHEN** the board runtime is built from props
- **THEN** readOnly default true, visibility defaults, layout readers and
  intent aliases follow this capability, and handlers that throw are swallowed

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

### Requirement: Layout, theme, density and slots

In the embed, the component MUST measure its own view width and derive
compact/mobile (≤767px) and two-pane (≥1180px) from it, with `layout:
"compact"` forcing compact and `"wide"` forcing wide; the app runtime keeps
`windowSize()` semantics. `theme` MUST apply through `setColorScheme` only
when provided; `density` MUST change spacing only, never content.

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

### Requirement: Slots

`slots.header` and `slots.footer` MUST add host-owned bands inside the view;
`slots.empty` MUST replace only the zero-row queue empty face while loading,
error, permission and stale faces keep their designed states.

#### Scenario: host slots
- **WHEN** the host passes `slots.header`, `slots.footer` and `slots.empty`
- **THEN** host bands render above and below the board content and the
  zero-row empty face is replaced only for that state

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
- **THEN** the harness matrix passes on TUI, the web-target board clipping
  suite passes, the existing board/chat suites stay green, and the report
  shows before/after coverage for every changed file with `UNCOVERED=0`

#### Scenario: out of scope stays out
- **WHEN** the slices are compared with the contract
- **THEN** embed management faces, write intents, task-workspace API (#551),
  multiple same-kind views per engine and native-host verification are not
  claimed implemented

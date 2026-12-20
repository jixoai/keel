# Design — keel-embeddable-board-view (planning)

## 1. Baseline and verified facts (`origin/main` `f41775ca`)

All citations were re-read from the isolated worktree at
`origin/main` `f41775ca5c3bdbbb4dac26847b7bcb4d008200d9` on 2026-12-20.

### 1.1 Embeddable ChatView (the pattern to mirror)

- `KeelHarnessChatView` is `web/src/embed/chat-view.tsx:132`; its contract is
  `web/src/embed/contract.ts` (`ChatViewNavigationIntent` at
  `contract.ts:40-47`, `KeelHarnessChatViewProps` at `contract.ts:161-211`)
  and its runtime seam is `web/src/embed/runtime.ts` (`createChatViewRuntime`
  at `runtime.ts:84`, `chatViewRuntime` at `runtime.ts:154`,
  `setChatViewRuntime` at `runtime.ts:156`). `chat-view.tsx:150-162` installs
  the host transport synchronously via
  `store.installChatTransport({ baseUrl, fetch })` when `data.transport` is
  set; `chat-view.tsx:143-148` measures its own view width (`onLayout`) and
  falls back to `windowSize()` only before the first layout; `theme` applies
  through `setColorScheme` (`chat-view.tsx:203-206`).
- `store.installChatTransport` (`web/src/data/store.ts:3523-3581`) builds a
  `KeelHttp(options.baseUrl ?? apiBase(), options.fetch)` (line 3546-3547),
  sets `store.http`/`store.client` and fences prior reads, but does **not**
  read whoami or call `setEffectivePermissions` anywhere in the method.
  `settings`/`identity` stay untouched as its comment states.
- `loadIdentity()` (`store.ts:1460-1485`, called from `finishSignIn` at
  `store.ts:1452`) is the only production whoami → permissions path:
  `http.whoami()` (`store.ts:1468`), then
  `setEffectivePermissions(me.permissions, me.isSuperAdmin)` (`store.ts:1471`).
  `can()` reads the module-level effective map and super-admin flag
  (`web/src/data/permissions.ts:34-37,44-47,84-91`); `permissionsLoaded()` is
  `permissions.ts:39-41`. An empty set is "not read", not "denied".
- Thin single-view wrapper: `web/src/screens/board/harness.tsx` sets
  `store.setBoardTransport(...)` (`harness.tsx:661`), permissions
  (`harness.tsx:659`), `boardStore.reset()` (`harness.tsx:677`), then
  `store.openBoard(...)` (`harness.tsx:695-701`) and mounts `<BoardPage />`
  (`harness.tsx:737`). It also has `readOnly()`/`stripMoves()` transport
  wrappers (`harness.tsx:166,195`) proving mocks strip task moves.
- Tests/evidence pattern: `web/src/embed/chat-view.harness.tsx` + `open(...)`
  in `web/src/embed/chat-view.tui.test.tsx` (14 cases) and
  `web/src/embed/runtime.test.ts` (5 cases); both are declared in
  `scripts/web-tests-shards.json:31-32,89`. `docs/EMBEDDING-CHAT-VIEW.md`
  documents import, transport/auth, navigation events, scope and the
  one-ChatView-per-engine limit (`docs/EMBEDDING-CHAT-VIEW.md:146-161`);
  `openspec/specs/embeddable-chat-view/spec.md` is the archived capability.

### 1.2 Board page coupling (what must be split)

- `web/src/screens/board/page.tsx` exports only `BoardPage` (`page.tsx:1138`)
  and `GonePage` (`page.tsx:403`); the only app callers are
  `web/src/screens/books/chapters.tsx:22,77,86` and
  `web/src/screens/board/harness.tsx:53,737`.
- `BoardPage` reads route signals `store.routeBoardView()` /
  `store.routeObjectId()` (`page.tsx:1139-1140`) and in one effect
  (`page.tsx:1145-1185`) reads `store.route()` (`1146`), `routeBoardView()`
  (`1154`), `routeObjectId()` (`1155`), `routeSearch()` (`1156`) and drives
  `boardStore.open()` (`1171`), `boardStore.setQuery()` (`1175`),
  `boardStore.resumeLive()` (`1179`), `boardStore.openThread()` (`1181`),
  `boardStore.closeThread()` (`1182,1150`), `boardStore.loadSync()` (`1183`)
  and `boardStore.loadAutomation()` (`1184`).
- Project filter has its own effect (`page.tsx:1194-1240`) using
  `store.route()`/`store.routeSearch()` (`1195,1199`), `workNavigation`,
  `store.sessions()` (`1207`) and `can("project.read")` (`1201`).
- Keymaps live in the page: `shift+/` shortcuts and `escape`
  (`page.tsx:1242-1269`), and `bindTaskKeys(() => store.routeObjectId(), () =>
  store.closeBoardTask(), (id) => store.openBoardTask(id))` (`page.tsx:1272`,
  implementation `task.tsx:1376-1420`). `BoardContent`
  (`page.tsx:1328-1432`) reads `store.routeBoardView()`/`routeObjectId()`
  again (`1329-1330`), renders `BoardViewEscape` (`1368`), `BoardTaskPage`
  with `store.closeBoardTask()`/`store.openBoardTask()` (`1397-1400`),
  `BoardQueue` (`1404-1411`), management faces (`1414-1421`), `NewTaskSheet`
  (`1423`), the channel sheets (`1424-1427`) and `TaskDialogs` (`1428`).
- Gate: `BoardPage` returns `<If when={!can("board.read")} ...>` at
  `page.tsx:1279`; `BoardContent` computes `manage`/denials from
  `can("board.manage")` (`page.tsx:1336-1339`). `BoardHeader` uses
  `can("board.write") || can("board.manage")` (`page.tsx:290`),
  `can("board.manage")` (`291`), and `HealthBadge` calls
  `store.openBoard("sync")` (`247`). `ViewTabs` calls
  `store.openBoard(id, ...)` (`263`). `GonePage` calls
  `store.openBoard("queue")` (`417`) and `store.openChapter("workspace")`
  (`425`).
- `queue.tsx` imports `store` and calls it at seven sites:
  - `queue.tsx:119` `store.setBoardSearch(...)` inside `applyBoardQuery`
    (`111-120`), reached from the queue filter controls and the page;
  - `queue.tsx:519` (project-back), `807` and `821` (no-channel empty state's
    secondary "back to workspace") and `1202` (project-empty back) —
    `store.openChapter("workspace")`;
  - `queue.tsx:980` `store.routeBoardView()` +
    `store.openBoard("queue", null, ...)` inside `BoardViewEscape`
    (`975-986`);
  - `queue.tsx:1034` `store.setBoardSearch(...)` inside the Filters-sheet
    close restore (`afterFilterSheetClosed`, `1024-1036`).
  - queue writes/reads `boardStore` (`can("board.write")`/`can("board.manage")`
    at `queue.tsx:279,1193`); Project filter availability
    `can("project.read") && workNavigation.projectsAvailable()` at
    `queue.tsx:349`.
- `task.tsx` has no `store.*` calls; it imports `store` unused at
  `task.tsx:75`. `BoardTaskPage` receives `onBack`/`onOpenTask`
  (`task.tsx:679`); `BoardTaskCard`/`TaskActions` receive `onOpenTask`
  (`483,343`). Writes call `boardStore` directly: claim/renew (`379,382`),
  reply (`621`), complete/fail/block/unblock/assign/cancel/release/reopen
  (`963,1003,1044,1092,1131,1174,1208,1224`) and `bindTaskKeys`
  (`1402,1406,1410`). Write affordances are gated by `can("board.write")`
  (`task.tsx:346,485`) and `boardRenderableMoves`. Layout reads
  `windowSize().width >= 1180` for `twoPane` (`task.tsx:113`) and
  `isMobile()` (`task.tsx:252,497,646,745,784,818,1270`); keys:
  `mod+enter` reply (`625`), move keys + escape + `shift+/`
  (`1398-1420`).
- `state.ts` is module-level UI state: `boardDialog`/`newTaskOpen`/
  `filterSheetOpen`/drafts etc. (`state.ts:27-121`), `resetBoardUi()`
  (`state.ts:123-171`), `openDialog`/`closeDialog` (`173-177`).
- `page.tsx:1376,1378` and `queue.tsx` use `isMobile()` from
  `web/src/screens/books/common.tsx:77`, which reads `windowSize().width <=
  BOOK_MOBILE_MAX_PX` (`common.tsx:64` `BOOK_MOBILE_MAX_PX = 767`), not the
  view's measured width. `touchStyle()`/`fieldHeightProp()` also read
  `isMobile()` (`common.tsx:87-99`).

### 1.3 Board data and transport seam

- `boardStore` is the singleton `new BoardStoreImpl()` (`web/src/data/board.ts:3074`,
  class at `1326`). Its transport seam is `api()` → `this.attached ??
  store.boardApi()` (`board.ts:1425-1428`) and `setTransport(api | null)`
  (`board.ts:1430-1432`); `attached` is private (`board.ts:1404`) and is
  **not** cleared by `reset()` (`board.ts:1442-1510` verified).
- Lifecycle methods: `open()` (`board.ts:1556-1612`, idempotent, reads
  `boardMe`, `boardChannels`, `boardActors`, then `loadQueue`, then
  `connectStream`), `refresh()` (`1614`), `setQuery()` (`1630-1634`),
  `openThread()` (`1767-1770`), `closeThread()` (`1772-1780`), `stopLive()`
  (`1513`), `resumeLive()` (`1521`), `reconnect()` (`1530`), `loadSync()`
  (`2651`), `loadAutomation()` (`2807`), `canManage()` (`2640-2642`, uses
  `can("board.manage")`), `canManageChannels()` (`2226-2231`), and
  `setActiveChannel(path)` (`board.ts:2268-2276`) which currently writes the
  URL: `store.setBoardSearch(boardSearchOf(this.applyQuery({ channel: path })))`
  at `board.ts:2273`. `updateChannel` archiving the active channel calls
  `setActiveChannel("")` (`board.ts:2336`).
- `store.boardApi()` (`store.ts:3830-3834`) returns `this.boardClient ?? this.client`
  when it implements `boardTasks`; `store.setBoardTransport(client)`
  (`store.ts:3799-3801`) is the current test seam. `store.identityApi()`
  (`store.ts:3670-3672`) reads `identityClient ?? client`, not `boardClient`.
- `KeelHttp implements SettingsApi, BoardApi` (`web/src/data/http.ts:1223`),
  constructed `(base = "", fetchImpl?: FetchLike)` (`http.ts:1253-1257`,
  `FetchLike` at `http.ts:295`). It implements `whoami()` at
  `http.ts:1499-1502`, `boardMe()` (`3264`), `boardChannels()` (`3311`),
  `boardCreateChannel()` (`3318`), `boardTasks()` (`3360`),
  `boardCreateTask()` (`3404`), mutations, and `boardStream(opts)`
  (`http.ts:3828`; options at `web/src/data/board-wire.ts:513-518`).
  `BoardApi` is `web/src/data/board-wire.ts:375-465` (`boardMe?`,
  `boardChannels`, optional channel-admin/write methods, `boardStream`).
- `BoardFailure` maps 401→`auth`, 403→`permission`, 404→`not_found`,
  `board_disabled`→`disabled` (`board.ts:1111-1155`).
- Board permission keys in the UI: `board.read` gate (`page.tsx:1279`),
  `board.write` (`page.tsx:290`, `queue.tsx:279,1193`, `task.tsx:346,485`),
  `board.manage` (`page.tsx:291,329,865,1165,1336-1338`, `board.ts:2229,
  2284,2292,2641`).
- `App.tsx` root resets board state on auth change and on leaving
  workspace/board routes: `boardStore.reset()` at `web/App.tsx:786-787` and
  `804-807`; client capability `"board": true` at `App.tsx:116-120`. App shell
  mounts `KeelHarnessChatView` at `App.tsx:584` with `keelChatNavigate` at
  `App.tsx:479-507`.

### 1.4 Void confirmed props and scope (`jixoai/fde2e-void#50`,
`jixoai/keel#550` comment 2026-12-20)

- First slice: queue + task **read-only canvas**; no
  management/sync/automation/new-task sheets; writes either read-only or via
  intent to the host. Props: `view?("queue"|"task")`, `taskId?`, `channel?`
  (dedicated board = pinned channel filter), `data.transport {baseUrl, fetch}`
  (must load whoami/permissions from the injected transport and never fall to
  a domain permission-denied face), `layout/theme/density/readOnly`,
  `visibility`, `slots`, intents `onOpenTask(taskId)`, `onBack()`,
  `onNavigate`.
- **Same engine Chat + Board is supported** (one ChatView + one BoardView):
  independent runtime seams (`chatViewRuntime` vs `boardViewRuntime`) and
  independent transports (BoardView reads whoami through its injected
  transport; it does not fall back to the host origin and does not overwrite
  ChatView's `store.installChatTransport` client). Limit: one view per kind
  per engine (two ChatViews or two BoardViews in one engine unsupported).

## 2. Contract (`web/src/embed/board-contract.ts`, new)

Types mirror `web/src/embed/contract.ts`:

```ts
export type BoardViewFace = "queue" | "task";
export type BoardViewLayout = "auto" | "wide" | "compact";
export type BoardViewTheme = "light" | "dark" | "system";
export type BoardViewDensity = "comfortable" | "compact";

export interface BoardViewTransport {
  baseUrl?: string;
  fetch?: FetchLike; // web/src/data/http.ts:295
}
export interface BoardViewDataOptions { transport?: BoardViewTransport; }

export interface BoardViewVisibility {
  header?: boolean;          // default true
  filters?: boolean;         // default true (state tabs / filters control)
  newTask?: boolean;         // default false in embed; app runtime true
  channelAdmin?: boolean;    // default false in embed; app runtime true
  sync?: boolean;            // default false in embed; app runtime true
  automation?: boolean;      // default false in embed; app runtime true
}

export type BoardViewNavigationIntent =
  | { kind: "task"; taskId: string }
  | { kind: "back" }
  | { kind: "queue" }
  | { kind: "workspace" }
  | { kind: "view"; view: "queue" | "sync" | "automation" };

export interface BoardViewSlots {
  header?: JSX.Element; // inside the view, above BoardSurface's own header
  footer?: JSX.Element; // below the queue/task content
  empty?: JSX.Element;  // replaces only the zero-row queue empty face
}

export interface KeelHarnessBoardViewProps {
  view?: BoardViewFace;      // default: task when taskId is set, else queue
  taskId?: string;
  channel?: string;          // pinned queue channel filter; hides channel switcher
  initialQuery?: Partial<BoardQuery>; // applied once; channel wins; project unsupported
  data?: BoardViewDataOptions;
  layout?: BoardViewLayout;  // default auto (measures the view)
  theme?: BoardViewTheme;    // default: host scheme unchanged
  density?: BoardViewDensity; // default comfortable
  readOnly?: boolean;        // default true (read-only canvas)
  visibility?: BoardViewVisibility;
  slots?: BoardViewSlots;

  onOpenTask?: (taskId: string) => void;
  onBack?: () => void;
  onNavigate?: (intent: BoardViewNavigationIntent) => void;
  onQueryChange?: (query: BoardQuery) => void; // notified on user filter changes; no default
}
```

Decisions encoded in the types:

- **Navigation is an event, never a route read/write.** No `store.route*` read
  in the component tree; no `window.location`/history.
- **`onOpenTask`/`onBack` are aliases of `onNavigate`** (like ChatView
  `onDecision`/`onApproval`): when both are supplied both are called; a host
  wires one. No handler = no-op; the press never mutates Keel state.
- **`readOnly` defaults to `true`** for the embed canvas (Void's first slice).
  `readOnly: true` suppresses server writes (reply composer, claim/renew/move
  actions, new-task/channel-admin/sync/automation writes) and hides write
  controls; reads, task opening, filters/query and navigation remain usable.
  `readOnly: false` restores task action writes through the injected transport
  in the first slice; management faces stay gated by `visibility` (default
  off). Write intents (`onTaskAction`/`onReply`) are deferred.
- **`channel` is a pinned filter**: the query's `channel` is fixed to it;
  the channel switcher is hidden and `applyBoardQuery` cannot clear/change the
  channel while pinned. `initialQuery.channel` is replaced by `channel` when
  both are present. `initialQuery.project` is ignored in the first slice (the
  Project filter needs `workNavigation`/`store.identityApi`; embed keeps
  `project: ""`). Other `BoardQuery` fields are honored.
- **`visibility` defaults**: `header`/`filters` true; `newTask`,
  `channelAdmin`, `sync`, `automation` false in the embed runtime. The app
  runtime sets all true. `BoardSurface` gates each face on
  `runtime.visibility(key)` in addition to the existing `can(...)` gates.
- **`slots`**: `header` and `footer` are bands inside the view; `empty`
  replaces only the zero-row queue empty face (loading/error/permission/stale
  faces keep their designed states).

## 3. Runtime seam (`web/src/embed/board-runtime.ts`, new)

Mirror `web/src/embed/runtime.ts` exactly in shape:

- `BoardViewRuntime` interface: `readOnly()`, `visibility(key)`,
  `openTask(taskId)`, `back()`, `navigate(intent)`, `queryChange(search)`,
  `width()`, `mobile()`, `twoPane()`, `compact()`, `density()`,
  `onQueryChange(query)`.
- `createBoardViewRuntime(props: KeelHarnessBoardViewProps)` — getters read
  props at call time (like `createChatViewRuntime`, `runtime.ts:79-84`);
  handlers wrapped so a throwing host callback never breaks the board
  (pattern `runtime.ts:111-146`); `queryChange` calls `onQueryChange` if
  present (notification only).
- `setBoardViewRuntime(runtime | null)` / `boardViewRuntime()` module slot
  (`runtime.ts:150-158` pattern). Scope comment: **one BoardView per NSH
  engine**; ChatView and BoardView have two distinct slots
  (`chatViewRuntime` vs `boardViewRuntime`), so one of each in one engine is
  supported and they never overwrite each other.
- Convenience readers used by the board screens (default = app behavior when
  the slot is null): `boardViewReadOnly()`, `boardViewVisibility(key)`,
  `boardViewOpenTask(id)`, `boardViewBack()`, `boardViewNavigate(intent)`,
  `boardViewQueryChange(search)`, `boardViewWidth()`, `boardViewMobile()`,
  `boardViewTwoPane()`, `boardViewDensity()`.
- `createAppBoardViewRuntime(overrides?)` (in `web/src/screens/board/runtime.ts`,
  app host wiring) returns a runtime whose defaults match today's Keel app:
  `readOnly: false`, all visibility true, `width: windowSize().width`,
  `mobile: windowSize().width <= BOOK_MOBILE_MAX_PX` (767),
  `twoPane: windowSize().width >= 1180`, `openTask` →
  `store.openBoardTask`, `back` → `store.closeBoardTask`, `navigate` mapping
  in §5, `queryChange` → `store.setBoardSearch` only when the serialized
  search differs from `store.routeSearch()` (no self-navigation loop).
  `BoardPage` installs/clears this runtime; the embed installs/clears
  `createBoardViewRuntime(props)`.

## 4. Transport and whoami/permission bootstrap

### 4.1 `store.installBoardTransport(options)` (new, in `web/src/data/store.ts`)

- Builds a **dedicated** `new KeelHttp(options.baseUrl ?? apiBase(),
  options.fetch)` (constructor `http.ts:1253`); it is stored only as the board
  transport: `boardStore.setTransport(http)` (existing seam `board.ts:1430`).
  It MUST NOT assign `store.http`/`store.client`, must not call
  `installChatTransport`, and must not bump ChatView's transport generation or
  session epoch (ChatView owns `store.ts:3523-3581`).
- Installs `http` into a new store field/phase (e.g.
  `boardTransportPhase` signal: `"idle" | "loading" | "ready" | "error"`,
  plus `boardTransportError` and a generation token like
  `identityReadToken`, `store.ts:855-859`). Re-installing a different
  `{baseUrl, fetch}` increments the token, drops stale whoami answers,
  resets board caches (`boardStore.reset()`) and re-installs the transport.
- Calls `http.whoami()` (`http.ts:1499`) through this dedicated client and on
  success writes identity + permissions through the existing store methods:
  `this.identity.set(me)` and
  `setEffectivePermissions(me.permissions, me.isSuperAdmin)` (`store.ts:1470-1471`
  pattern). On failure: clear identity/permissions fail-closed
  (`resetPermissions()`, `store.ts:1481-1482` pattern) and record the phase as
  `"error"` (401 is reported as an auth error; network/5xx as an error with a
  retry). **Never falls back to `store.boardApi()`/host origin.**
- `boardStore.api()` (`board.ts:1425-1428`) prefers `attached`, which is the
  dedicated client, so every `/v1/board/*` read/write and `boardStream` SSE
  (`http.ts:3828`, `board-wire.ts:513`) goes to the injected origin and fetch.
- Engine-scoped permissions caveat: `permissions.ts` is a module singleton.
  In one engine with Chat+Board the board's whoami answer is the engine's
  effective permissions (ChatView's `installChatTransport` does not load
  them). A host that passes two different origins must ensure they represent
  the same account/permissions; document this in
  `docs/EMBEDDING-BOARD-VIEW.md`. On whoami failure the board fails closed
  (`resetPermissions()`), which also clears the engine's effective set for a
  sibling ChatView — same account, same fail-closed answer; record this in the
  doc. The board runtime does not restore identity/permissions on unmount
  (another view in the engine may rely on them); it does
  `boardStore.stopLive()`, `boardStore.reset()` and
  `boardStore.setTransport(null)` when it installed the transport.
- ChatView embedding stays unchanged: `installChatTransport` still does not
  load whoami; ChatView's own surface does not depend on permissions for its
  basic reads. BoardView bootstraps permissions itself.

### 4.2 Bootstrapping gate in `KeelHarnessBoardView`

- `web/src/embed/board-view.tsx` installs the transport in an effect keyed by
  `props.data?.transport` (pattern `chat-view.tsx:151-162`, synchronous before
  the open effect so ordering is deterministic).
- While `store.boardTransportPhase() !== "ready"` the component renders a
  loading skeleton (`board-view-loading`) — **not** `BoardSurface`'s
  `can("board.read")` gate, which would show `BoardPermission`/`NotFoundPage`
  on an empty permission set before whoami lands. On `"error"` it renders an
  error face (`board-view-error`) with the failure message and Retry
  (re-calls installation); on `"ready"` it renders `BoardSurface`.
- If whoami succeeds without `board.read`, `BoardSurface` renders the normal
  designed `BoardPermission` face (`board-permission`, naming `board.read`,
  `page.tsx:1307) — never a fallback deny before the answer.

## 5. `BoardPage` split: route adapter + `BoardSurface`

### 5.1 `web/src/screens/board/surface.tsx` (new)

`BoardSurface(props: { view: BoardViewFace; taskId: string | null })`:
- Owns all presentation currently in `BoardContent` (`page.tsx:1328-1432`):
  header (`BoardHeader`), view tabs, notices, connection notice, phase gates
  (`BoardPhaseGate`, `DeniedGate`, `NotFoundPage`, `DisabledPage`), queue
  (`BoardQueue`) / task (`BoardTaskPage`), dialogs (`TaskDialogs`), and the
  management faces only when the runtime visibility enables them
  (`sync`/`automation`, `NewTaskSheet`, channel sheets). The header's
  `HealthBadge`, `ViewTabs`, `BoardHeader` still render only when their
  visibility flag is true and existing `can(...)` holds.
- Reads `view`/`taskId` from props (never `store.route*`); reads
  `boardViewRuntime()` for layout/readOnly/visibility/readOnly and navigation
  sinks. Root View `testID="board-page"` measures its width via `onLayout`
  when the runtime measures the view (`chat-view.tsx:275-279` pattern) and
  exposes the width through the runtime; app runtime returns window width.
- Owns route-independent UI effects/keys: `resetBoardUi()` on
  `(view, taskId)` change (currently `page.tsx:1157-1160`), queue/task
  keymaps (§6), dialogs and sheets. `BoardViewEscape` semantics become
  runtime navigation (`view !== "queue"` → navigate `{kind:"view", view:"queue"}`
  in app; embed never mounts management, so it does not render).
- `BoardContent`/page-local components move here; `page.tsx` keeps only the
  route adapter (below) plus `GonePage` (unchanged export) and sheet helper
  components as needed by `BoardSurface`.

### 5.2 `BoardPage` (`page.tsx`) becomes the route adapter

- Keeps `export function BoardPage()` and `export function GonePage()`; keeps
  the route effect (`page.tsx:1145-1185`) mapping `store.route*` →
  `boardStore.open/setQuery/openThread/closeThread/resumeLive/loadSync/loadAutomation`
  and keeping app behavior identical (including `manage` preload
  `ensureChannelAdmin`, `page.tsx:1165-1179`).
- Keeps the Project filter effect (`page.tsx:1194-1240`) reading route search
  (it needs `store.route()`/`routeSearch` and `workNavigation`); it is app-only
  in the first slice. On unmount/leave it clears to idle as today.
- Installs `createAppBoardViewRuntime()` via `setBoardViewRuntime` in the
  component body and clears it in `cleanup` only if it is still the active
  runtime (pattern `chat-view.tsx:136-139`).
- Renders `<BoardSurface view={view()} taskId={taskId()} />`.
- The app route effect stays the single place that writes URL-driven board
  stores; the surface's `queryChange` goes through the app runtime's
  `store.setBoardSearch` (guarded by string comparison) so filter changes
  still update the URL exactly as `applyBoardQuery` did.

### 5.3 `KeelHarnessBoardView` (`web/src/embed/board-view.tsx`, new)

- Creates the embed runtime from props, sets/clears `boardViewRuntime`, sets
  theme via `setColorScheme(props.theme)` when provided (`chat-view.tsx:203-206`),
  installs the transport + whoami (§4), and once transport phase is ready
  drives the board store from props:
  - on mount/transport change: `boardStore.reset()` (board state belongs to
    this transport), `boardStore.open()`, then apply the effective query
    (`channel` beats `initialQuery.channel`; `project: ""`) when it differs
    from `boardStore.query()` (`boardStore.setQuery(parsed)`), then
    `boardStore.resumeLive()`;
  - `view === "task"` with `taskId` → `boardStore.openThread(taskId)` (after
    open settles or immediately; thread reads are independent);
    `view === "queue"` or no task → `boardStore.closeThread()`;
  - prop changes re-run only the affected step: `channel`/`initialQuery`
    changes call `boardStore.setQuery(...)`; `taskId` changes call
    `openThread`/`closeThread`; `view` changes toggle task/queue; all through
    the same query-comparison guard;
  - unmount/transport change cleanup: `boardStore.stopLive()`,
    `boardStore.closeThread()`, `boardStore.reset()`,
    `boardStore.setTransport(null)` (only if this view installed it).
  - `view === "task"` without `taskId` renders a designed empty/error face
    (`board-view-task-missing`) and issues no thread read.
- Renders loading/error bootstrap faces (§4.2) then
  `<BoardSurface view={face} taskId={taskId ?? null} />`.
- No `store.route*`, `store.openBoard*`, `store.openChapter`, `store.setBoardSearch`
  calls in `board-view.tsx`/`board-runtime.ts`; all navigation is intents.

## 6. `store.*` calls → runtime callbacks

| Current site | New ownership |
|---|---|
| `queue.tsx:119` `applyBoardQuery` → `store.setBoardSearch` | `applyBoardQuery` only calls `boardStore.setQuery(...)` and notifies `boardViewQueryChange(search)`; app runtime writes `store.setBoardSearch` (guarded), embed notifies `onQueryChange`/no-op. |
| `queue.tsx:1034` filters close restore → `store.setBoardSearch` | same `boardViewQueryChange(boardSearchOf(kept))`. |
| `queue.tsx:519,807,821,1202` `store.openChapter("workspace")` | `boardViewNavigate({ kind: "workspace" })`; app runtime → `store.openChapter("workspace")`; embed → `onNavigate` only. |
| `queue.tsx:980` `BoardViewEscape` `routeBoardView()`/`openBoard("queue")` | `boardViewNavigate({ kind: "view", view: "queue" })`; app runtime maps to `store.openBoard("queue", null, boardSearchOf(boardStore.query()))`; embed never mounts it. |
| `page.tsx:247,263,417,1266` view tab/queue/gone opens | `boardViewNavigate({ kind: "view", view })` / `{ kind: "queue" }`; app runtime maps to `store.openBoard(view, null, ...)`. |
| `page.tsx:1272` `bindTaskKeys(() => routeObjectId, closeBoardTask, openBoardTask)` | `BoardSurface` binds keys against `() => props.taskId`, `() => boardViewBack()`, `(id) => boardViewOpenTask(id)`; app runtime maps to `store.closeBoardTask`/`openBoardTask`; embed emits `onBack`/`onOpenTask`+`onNavigate({kind:"task"})`. |
| `page.tsx:1399-1400,1405,1423` `BoardTaskPage`/queue callbacks → `store.*` | `BoardSurface` passes `boardViewBack`/`boardViewOpenTask`; `NewTaskSheet.onCreated` uses `boardViewOpenTask` only when newTask visible (app). |
| `board.ts:2273` `setActiveChannel` → `store.setBoardSearch` | `setActiveChannel` stops touching the store route; it applies `{channel}` + `loadQueue` + `connectStream`. `BoardSurface` has an effect on `boardStore.query()` that calls `boardViewQueryChange(boardSearchOf(query()))` when the serialized search changed (app runtime writes URL guarded; embed no-op). This also covers `updateChannel` archive auto-clear (`board.ts:2336`). The existing `board.test.ts` assertion on `store.routeSearch()` after a direct data-layer `setActiveChannel` moves to the runtime/app adapter test; data-layer test asserts `boardStore.query().channel` and the surface/app test asserts the URL. |
| `sync.tsx`, `automation.tsx`, `page.tsx` management/gone nav (`store.openBoardTask/openBoard/...`) | app-only faces; route through `boardViewNavigate`/`boardViewOpenTask` too (same runtime) so no `store.*` remains in shared board screens; embed never mounts them. |

`boardStore` reads (`cache`, `queueIds`, `phase`, `threadPhase`, `actors`,
etc.) remain direct singleton reads — same pattern as `Conversation` reading
`store` in ChatView; the runtime seam covers navigation, presentation
options, layout and query notifications, not the data cache.

## 7. Keymap and dialog ownership

- **Dialogs/sheets**: module-level UI signals in `state.ts` remain (one
  BoardView per engine, same singleton rule as ChatView's store); `BoardSurface`
  renders `TaskDialogs` and the sheets it owns. In the embed first slice,
  `newTask/channelAdmin/sync/automation` faces are not rendered and
  `TaskDialogs` write dialogs are unreachable because write affordances are
  hidden under `readOnly` (and `TaskActions`/`Composer` are omitted). The
  read-only shortcuts help dialog remains (`BoardHeader`'s `?` button) and
  `ShortcutHelp` hides its write rows when `readOnly` is true, keeping the
  navigation rows.
- **Keymaps move from `page.tsx:1242-1272` into `BoardSurface`**:
  - `shift+/` opens `shortcuts` dialog (guarded by existing sheet checks);
  - `escape` closes dialog/channel/new-task/filter sheet, else navigates to
    queue when view is not queue (app management), else in task view calls
    `boardViewBack()` (embed back intent; app `store.closeBoardTask()`);
  - `bindTaskKeys` file-local (`task.tsx:1376-1420`) is bound by
    `BoardSurface` with runtime callbacks; in `readOnly` the move keys are
    not bound (no writes) and `?` help hides write rows; `mod+enter` reply
    binding (`task.tsx:625`) is not rendered because the composer is absent
    in `readOnly`/hidden;
  - queue keys (`j/k/up/down/home/end/enter/[ ]/1-5//`,
    `queue.tsx:1037-1073`) stay in `BoardQueue` but are gated by a
    `boardSurfaceFocused()` guard rather than binding globally, so in a
    same-engine Chat+Board app a reader typing/navigating in Chat does not
    move the board cursor and vice versa. To preserve Keel's current behavior
    (keys work right after entering `/board` from the nav), the `BoardSurface`
    root is `focusable` and gains focus on mount/route enter; `BoardQueue`'s
    keyboard hint row (`queue.tsx:1081-1091`, testID at `1082`) is the focus
    entry on TUI.
    Existing board TUI key tests (`board.tui.test.tsx:130-134` j/k and
    `board.tui.test.tsx:262,290` escape) must pass with the focus model; add
    a same-engine Chat+Board isolation test in B3/B4 (press `j` in chat does
    not move ` › #`; `enter` in board does not answer a chat decision;
    `escape` in chat does not call board back).
  - Risk: focus scoping is the one place where the app's global keymap
    behavior could change (keys currently fire without a focused board
    region). B3 must prove app key parity with existing tests at 390/1280/1440
    and record any deliberately changed key scope. Fallback if parity cannot
    be kept: bind only when no editable focus is active and no other
    board-view scope is mounted, or expose a runtime `keyScope` flag. This is
    an implementation risk to verify, not an open product decision.

## 8. Read-only vs writes-as-intents

- `readOnly` defaults to `true` in the embed runtime; the app runtime passes
  `false`.
- `readOnly: true`:
  - `BoardTaskPage`: hides the reply composer (`Composer` at `task.tsx:755`,
    `767`, `790` inside `BoardTaskPage`), hides `TaskActions` write buttons
    (`task.tsx:343-481`), `BoardTaskCard` write affordances, and the `?`
    shortcuts write rows; no `boardStore.claim/renew/reply/complete/fail/
    block/unblock/reopen/assign/needs/cancel/release` call is reachable;
  - `BoardQueue`: hides `board-new-task` (`page.tsx:352-361`), the channel
    create/manage entry (`queue.tsx:297-315`), and write-gated empty CTAs;
    `applyBoardQuery`/filters remain (local view query, not server writes);
  - `BoardHeader`: hides `board-new-task`, management tabs and `HealthBadge`
    (visibility off), keeps the live badge, identity badge, refresh (reads)
    and shortcuts `?` (read-only navigation rows).
- `readOnly: false` in the embed first slice: task write controls render
  through `can("board.write")` and `boardRenderableMoves` as in the app and
  write via the injected transport (`boardStore` → `api()` = dedicated
  `KeelHttp`). Management faces (`newTask`, `channelAdmin`, `sync`,
  `automation`) are **out of the embed first slice**: the embed runtime never
  renders them regardless of `visibility`; the app runtime renders them from
  the same `BoardSurface` with all visibility flags on. The contract type
  keeps those keys for the later slice; B3 tests assert they stay hidden in
  the embed.
- **Write intents**: `onTaskAction`/`onReply` are deferred to a later slice;
  the first slice uses `readOnly` (default true) + navigation intents only.
  A host that wants its own write UI keeps `readOnly: true` and opens its own
  dialog from `onOpenTask`.

## 9. Layout, theme, density, slots

- Runtime provides `width()`/`mobile()`/`twoPane()`/`compact()`:
  - app runtime: `width = windowSize().width`; `mobile = width <= 767`
    (`BOOK_MOBILE_MAX_PX`, `books/common.tsx:64,77`); `twoPane = width >= 1180`
    (`task.tsx:113`); `compact` false — identical to today's window checks.
  - embed runtime: measured width from root `onLayout` (fallback
    `windowSize().width` before first layout, `chat-view.tsx:143-148`);
    `layout: "compact"` forces compact (mobile true, twoPane false);
    `layout: "wide"` forces wide (mobile false); `layout: "auto"` uses
    measured `<= 767` for mobile/compact and `>= 1180` for twoPane (so a
    700px board pane inside a 1440 window renders the compact single-pane
    task view, not a cramped two-pane).
- Replace `isMobile()` calls in `page.tsx`/`queue.tsx`/`task.tsx`/`sync.tsx`/
  `automation.tsx` with `boardViewMobile()` (runtime readers). `twoPane()` in
  `task.tsx:113` becomes `boardViewTwoPane()`. `fieldHeightProp()`/
  `touchStyle()` still read `windowSize()` through `books/common.tsx:87-99`;
  first slice records as residual (no clipping; at 390 window they already
  return 44px; a narrow pane in a wide pointer window keeps 34px controls).
- Header paddings and root `BOOK_PAPER_MAX_WIDTH_PX` (`page.tsx:1370-1381`)
  remain; `density` scales the board chrome spacing through runtime
  (`compact` narrows row padding/gaps and header vertical padding; content
  and states unchanged). App runtime `comfortable` preserves current layout.
- `theme`: `setColorScheme(props.theme)` only when provided (same as ChatView).
- Slots: `header` band above `BoardHeader`, `footer` band below the content,
  `empty` replacing only the queue zero-row `QueueEmpty` face.

## 10. Same-engine Chat + Board

- Independent seams: `chatViewRuntime` (`embed/runtime.ts:150-158`) and
  `boardViewRuntime` (`embed/board-runtime.ts`); `KeelHarnessChatView` sets
  only the chat slot (`chat-view.tsx:136`), `KeelHarnessBoardView` sets only
  the board slot. Neither clears the other.
- Independent transports: ChatView calls `store.installChatTransport`
  (`chat-view.tsx:161`); BoardView calls `store.installBoardTransport`
  (`store.ts` new), which installs `boardStore.setTransport(http)` and never
  touches `store.http`/`store.client`. ChatView's reads keep using the chat
  client; BoardView's reads use the board client.
- Shared module state: `boardStore` singleton, `state.ts` signals and
  `permissions` signal are per-engine; one BoardView per engine is supported;
  two BoardViews or two ChatViews in one engine remain unsupported (document
  in both docs; same wording as `docs/EMBEDDING-CHAT-VIEW.md:148-151`).
- Key isolation: §7 focus-scoped board keymaps.
- Both may be mounted side by side in one engine; the TUI harness includes a
  scenario mounting both and asserts both render, chat transport hits its own
  baseUrl, board transport hits its own baseUrl, whoami goes only to the board
  transport, and key presses do not cross-act.

## 11. Slices and file lists

Each slice is a separate PR/change-per-slice commit sequence; this planning
change implements none.

### B0 — Contract, runtime seam, transport/permission bootstrap (no UI change)

- Files: `web/src/embed/board-contract.ts`,
  `web/src/embed/board-runtime.ts` (types + runtime helpers; no component),
  `web/src/data/store.ts` (`installBoardTransport`, board transport phase
  signal/token, tests seam adjustment if needed),
  `web/src/data/board-transport.test.ts` (new headless: injected origin hit
  for `/v1/auth/whoami`, `/v1/board/me|channels|actors|tasks|events`,
  permissions applied, 401/no-read fail-closed, stale generation dropped,
  Chat `installChatTransport` client untouched, `boardStore.setTransport`
  receives dedicated client, no fallback to `store.boardApi()`),
  `web/src/embed/board-runtime.test.ts` (defaults: readOnly true, visibility
  defaults, intent alias callbacks, throwing handlers swallowed, layout
  readers).
- Acceptance: `nsh check` web clean; focused headless tests green; existing
  board/chat TUI suites unchanged; `git diff --check`.

### B1 — Surface extraction + route adapter + minimal `KeelHarnessBoardView`

- Files: `web/src/screens/board/surface.tsx` (new: `BoardSurface` moved from
  `page.tsx` `BoardContent`/header/sheets/phase gates with `view`/`taskId`
  props and runtime reads), `web/src/screens/board/page.tsx` (route adapter +
  project effect + app runtime install/clear; keeps `GonePage`),
  `web/src/screens/board/runtime.ts` (new `createAppBoardViewRuntime`),
  `web/src/embed/board-view.tsx` (new: transport/bootstrap gate + runtime +
  prop-driven boardStore effects + `<BoardSurface>`),
  `web/src/screens/board/state.ts` (unchanged or export needed helpers).
- Acceptance: app `/board` queue/task/sync/automation/gone behavior unchanged
  (existing `board.tui.test.tsx`, `board.web.test.tsx`,
  `board.i18n.test.tsx`, `web-tests-shards --check`); component mounts
  queue-only in embed smoke (no nav yet); `nsh check`.

### B2 — Queue store decoupling + query/navigation runtime

- Files: `web/src/screens/board/queue.tsx` (`applyBoardQuery`,
  `BoardViewEscape`, workspace exits, filters-close restore → runtime
  callbacks; `canCreate`/`canManage` gates unchanged),
  `web/src/data/board.ts` (`setActiveChannel` stops writing URL;
  `updateChannel` archive auto-clear no URL write),
  `web/src/screens/board/surface.tsx` (query observation effect →
  `boardViewQueryChange`; navigation callbacks), `web/src/data/board.test.ts`
  (routeSearch assertion moved to adapter/runtime test),
  `web/src/screens/board/runtime.test.ts` (app runtime maps query/workspace/
  view intents to store).
- Acceptance: every `store.*` in `queue.tsx`/`surface.tsx` removed except app
  runtime; app URL filter sync/back behavior identical
  (`board.tui.test.tsx` filters/escape/project tests); embed never writes
  `store.routeSearch` (test asserts unchanged).

### B3 — Task, keymaps, dialogs, read-only/visibility/layout/theme/density/slots

- Files: `web/src/screens/board/task.tsx` (remove unused `store` import;
  readOnly gates on `TaskActions`/`Composer`/`BoardTaskCard` write affordances;
  `twoPane` via runtime; `bindTaskKeys`/`mod+enter` gated; `ShortcutHelp`
  rows), `web/src/screens/board/surface.tsx` (move `page.tsx:1242-1272`
  keymaps in; focusable root + focus guard; dialogs; visibility gates for
  management/new-task/channel sheets; slots `header`/`footer`/`empty`;
  density; width measurement), `web/src/screens/board/queue.tsx` (queue keys
  focus guard, visibility gates for new-task/channel-manage, slots empty,
  density), `web/src/screens/board/sync.tsx`/`automation.tsx`/`page.tsx`
  (runtime navigation, `boardViewMobile`), `web/src/embed/board-view.tsx`
  (final props: `view/taskId/channel/initialQuery/layout/theme/density/
  readOnly/visibility/slots`; task view, channel pin, intent emission).
- Acceptance: TUI matrix (queue, task, channel-pinned, read-only hides
  writes/composer/actions and emits no boardStore writes, writable task
  actions via injected transport, navigation intents with/without handlers,
  no route mutation, chat+board dual engine key isolation), app key/layout
  parity at 390/1280/1440 (`board.tui.test.tsx`, `board.web.test.tsx`).

### B4 — Harness, tests, docs, script-generated evidence

- Files: `web/src/embed/board-view.harness.tsx` (new; scenarios read from
  launch params and `?scenario=` for static web evidence; fixture whoami +
  board fetch stub over injected baseUrl; records event rows like
  `chat-view.harness.tsx:118-147`; models 390/1280/1440 widths and a
  narrow-pane-in-wide-window scenario), `web/src/embed/board-view.tui.test.tsx`
  (new), `scripts/web-tests-shards.json` (new test paths via
  `--generate`/auto rule), `docs/EMBEDDING-BOARD-VIEW.md` (new),
  `docs/EMBEDDING-CHAT-VIEW.md` (cross-reference + same-engine note),
  `openspec/changes/keel-embeddable-board-view/evidence/<date>-board-view/`
  (`capture.mjs`, `report.json`, `report.html`, `shots/`).
- Acceptance: evidence matrix below, `UNCOVERED=0`, full affected TUI suite
  green, evidence cleanup verified.

## 12. Tests and evidence contract (final slice)

### 12.1 TUI fixture harness scenarios (`board-view.harness.tsx`)

| Scenario | Expected |
|---|---|
| `queue` | header, live badge, tabs, filters, rows from injected transport; `board-view-loading` appears first then content; injected baseUrl sees `/v1/board/me/channels/actors/tasks` |
| `task` | `taskId` opens thread; root/replies; `onOpenTask`/`onBack`; no queue mutation |
| `channel` | `channel="tasks/777"` query is pinned in `/v1/board/tasks?channel=...`; channel switcher hidden; rows only that channel |
| `readonly` (default) | no `board-reply-input`, no `board-action-*`, no `board-new-task`, no channel manage, no sync/automation tabs; opening task and filters still work; no board write requests observed by fetch |
| `writable` (`readOnly: false`) | reply/claim action posts to injected origin and updates row (proves readOnly opt-in path) |
| `empty` | readable channels, zero rows → empty face (or `slots.empty` when supplied) |
| `error` | queue 500 → error face with request id + retry |
| `permission` | whoami lacks `board.read` → `board-permission` naming `board.read`, not premature deny |
| `whoami-error` | whoami network/5xx → `board-view-error` with retry; no board read is issued; recovery retries install |
| `loading` | reads pending → skeleton/loading face |
| `no-nav` | `visibility`/intents omitted: row press, workspace empty CTA, back → no-op; `store.route()` unchanged and no `onNavigate` logs |
| `nav` | handlers log `task:<id>`, `back`, `workspace`, `query:<search>`; no `store.route*` mutation |
| `chat-board` | one engine mounts `KeelHarnessChatView sessionId` + `KeelHarnessBoardView taskId` with distinct baseUrls; both render; whoami hits only the board baseUrl; chat baseUrl never sees `/v1/board/*`; board baseUrl never sees session/chat paths; pressing `j` in chat leaves board cursor; Enter in board does not answer chat decision; escape in chat does not call board back |

### 12.2 Headless / unit tests

- `web/src/embed/board-runtime.test.ts`: defaults (readOnly true, visibility
  newTask/channelAdmin/sync/automation false, header/filters true),
  aliases (`onOpenTask` + `onNavigate task` both called when both present;
  throwing handler swallowed), layout readers, `channel` precedence, task
  default.
- `web/src/data/board-transport.test.ts`: `installBoardTransport` creates
  dedicated `KeelHttp` with injected `baseUrl`/`fetch`; whoami applied;
  permissions fail-closed; generation drops stale answers; `boardStore.api()`
  returns attached; ChatView transport untouched; unmount/detach resets.
- `web/src/screens/board/runtime.test.ts`: app runtime maps intents to store
  `openBoardTask/closeBoardTask/openChapter/openBoard/setBoardSearch` only
  when search differs; window layout readers preserve 767/1180.
- Existing retained: `board.tui.test.tsx` (44), `board.web.test.tsx` (11,
  browser only), `board.test.ts`, `board-sse.test.ts`,
  `board.i18n.test.tsx`, `chat-view.tui.test.tsx`, `runtime.test.ts`,
  `work-navigation` tests.

### 12.3 Visual evidence (script-generated, before/after)

- `openspec/changes/keel-embeddable-board-view/evidence/<date>-board-view/capture.mjs`:
  builds before = `origin/main` (`f41775ca`) and after = implementation
  commit via `nsh package --target web` on the product app (`?fixture=1`) and
  the static board-view harness; drives headless Chrome over CDP; writes
  `report.json`, `report.html`, `shots/`; every screenshot hash/geometry/row
  is produced by the script (no hand-written report).
- Matrix: 390×844, 1280×900, 1440×900 × light/dark; surfaces: `/board` queue
  and task (before/after app parity), embed queue, embed task, channel-pinned
  embed, embed read-only, empty/error/permission states, chat+board dual
  column; each changed file gets a before/after pair or one of the three
  explicit exemptions from `visual-audit.md`; `UNCOVERED=0`; cleanup verified
  (browser/server closed, port released).
- Web-target clipping gate: `cd web && nsh test --target web
  src/screens/board/board.web.test.tsx` and the embed web suite remain green.

## 13. Out of scope / later

- Management faces in the embed (sync, automation, channel admin/create,
  new-task sheet) — later slice; first slice read-only queue+task canvas.
- Write intents (`onTaskAction`/`onReply`) and host-owned task dialogs —
  later slice; first slice reads only, `readOnly: false` writes through the
  injected transport.
- Task-workspace binding API (`#551`) and `tasks/<taskId>` channel creation —
  separate change; BoardView only filters by the `channel` prop.
- Multiple BoardViews per NSH engine; multiple ChatViews per engine.
- Project filter inside the embed first slice (stays in `BoardPage` adapter;
  embed query forces `project: ""`; `initialQuery.project` ignored). Host can
  apply its own project selection later.
- Native host packaging/window/auth verification (Void verifies its host;
  Keel proves the TUI fixture harness + web package only).
- Kit `touchStyle`/`fieldHeightProp` measure-window residual for narrow panes
  in wide pointer windows (documented; no clipping; later pass runtime mobile
  into kit helpers if needed).
- App-side non-board screens (workspace header/sidebar) are unchanged;
  `BoardPage` adapter keeps route/project effects as today.

## 14. Resolved defaults and confirmations

Resolved without blocking (recorded in the spec):

1. `view` omitted + `taskId` given ⇒ task face; `view="task"` without
   `taskId` ⇒ designed missing-task face, no network.
2. `onOpenTask`/`onBack` are aliases of `onNavigate` kinds `task`/`back`; both
   called if both supplied; no handler = no-op.
3. `readOnly` defaults to true for the embed; `readOnly: false` enables task
   action writes via injected transport.
4. `channel` pins the queue channel filter and hides the channel switcher.
5. Whoami failure ⇒ error face with retry; whoami success without
   `board.read` ⇒ `BoardPermission` naming `board.read`.

Open confirmations for Void (non-blocking; can be answered on #550 before
B3 lands): (a) whether `readOnly` should default `true` as designed; (b)
whether `onOpenTask`/`onBack` alias duplication is acceptable vs only
`onNavigate`; (c) whether a host-supplied `slot.empty` should replace only
the queue-empty face (as designed) or also the task-missing face.

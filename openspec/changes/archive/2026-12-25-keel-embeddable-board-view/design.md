# Design — keel-embeddable-board-view (planning)

## 1. Baseline and verified facts (`origin/main` `82616bbc`)

All citations were re-read from the isolated worktree at
`origin/main` `82616bbc9bc4e607da41de1a20d0f841a834509b` on 2026-12-21.
Since the earlier `f41775ca` baseline only `web/App.tsx` changed among cited
files (+9 lines, `nativeGlass={false}` in `ProductShell`); every other cited
line number is unchanged.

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
- `store.installChatTransport` (`web/src/data/store.ts:3542-3596`) builds a
  `KeelHttp(options.baseUrl ?? apiBase(), options.fetch)` (lines 3544-3547),
  sets `store.http`/`store.client`, installs `installUnauthorized(http)`
  (line 3549) and fences prior reads, but does **not** read whoami or call
  `setEffectivePermissions` anywhere in the method.
- `loadIdentity()` (`store.ts:1479-1507`, called from `finishSignIn` at
  `store.ts:1471`) is the only production whoami → permissions path:
  `http.whoami()` (`store.ts:1487`), then
  `setEffectivePermissions(me.permissions, me.isSuperAdmin)` (`store.ts:1490`);
  a failed read sets identity null and calls `resetPermissions()`
  (`store.ts:1493-1494`). `can()` reads the module-level effective map and
  super-admin flag (`web/src/data/permissions.ts:44-47,62-91`);
  `permissionsLoaded()` is `permissions.ts:39-41`. An empty set is "not read",
  not "denied".
- `installUnauthorized(http)` (`store.ts:1708-1733`) wires
  `setSessionEpoch`, `setSignInStart` and `onUnauthorized`; on a live 401 it
  calls `clearSessionState()`, sets `auth "required"` and records a notice.
  `KeelHttp.request` calls `unauthorizedHandler` only when one is installed
  (`web/src/data/http.ts:1395-1405`); `boardStream` treats 401 as `offline`
  (`http.ts:3873-3876`).
- Thin single-view harness: `web/src/screens/board/harness.tsx` sets
  `store.setBoardTransport(...)` (`harness.tsx:661`), permissions
  (`harness.tsx:659`), `boardStore.reset()` (`harness.tsx:677`), then
  `store.openBoard(...)` (`harness.tsx:695-701`) and mounts `<BoardPage />`
  (`harness.tsx:737`); it also has `readOnly()`/`stripMoves()` transport
  wrappers (`harness.tsx:166,195`).
- Tests/evidence pattern: `web/src/embed/chat-view.harness.tsx` + `open(...)`
  in `web/src/embed/chat-view.tui.test.tsx` (14 cases) and
  `web/src/embed/runtime.test.ts` (5 cases); declared in
  `scripts/web-tests-shards.json:31-32`. `docs/EMBEDDING-CHAT-VIEW.md`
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
  implementation `task.tsx:1376-1421`).
- **Real permission gates** (verified):
  - `BoardPage` returns `<If when={!can("board.read")} else={<BoardPhaseGate />}>
    <DeniedGate /></If>` (`page.tsx:1278-1282`).
  - `DeniedGate` (`page.tsx:1285-1291`): `can("task.read")` →
    `MigrationPage` (`page.tsx:1434-1449`, secondary button at `1445` calls
    `store.openChapter("workspace")`), else `NotFoundPage`
    (`page.tsx:1451-1473`, back button at `1460` calls
    `store.openChapter("workspace")`).
  - `BoardPhaseGate` (`page.tsx:1293-1315`): `boardStore.phase() === "disabled"`
    → `DisabledPage` (`page.tsx:1475-1489`, back at `1484` calls
    `store.openChapter("workspace")`); `phase() === "permission"` →
    `BoardPermission` naming `board.read` (`page.tsx:1307`,
    `testID="board-permission"`); `phase() === "not_found"` → `NotFoundPage`;
    else `BoardContent`.
  - Therefore the `BoardPermission` card naming `board.read` is reachable only
    after `can("board.read")` passes and the server answers 403
    (`boardStore.phase() === "permission"`); a caller lacking `board.read`
    sees `DeniedGate` (migration or not-found), matching the existing tests
    (`board.tui.test.tsx:719-722` server-403 permission; `744-752` denied and
    legacy). `BoardPermission` also renders at `page.tsx:888,1323`,
    `sync.tsx:717,733`, `automation.tsx:544,559`.
  - `BoardPermission` (`web/src/screens/board/permission.tsx:9-30`) wraps
    `PagePermission` (`web/src/screens/books/common.tsx:1010-1085`) and reads
    `store.identity()` for the account name (`permission.tsx:10`);
    `PagePermission`'s back button calls `store.openChapter("workspace")`
    unconditionally (`common.tsx:1065`).
- `BoardContent` (`page.tsx:1328-1432`) reads `store.routeBoardView()`/
  `routeObjectId()` again (`1329-1330`), computes `denied` from
  `can("board.manage")`/sync/automation phases (`1334-1339`), `refresh`
  (`1340-1343`), renders `BoardViewEscape` (`1368`), the `BoardHeader`
  (`1384-1392`), `BoardTaskPage` with `store.closeBoardTask()`/
  `store.openBoardTask()` (`1396-1402`), `BoardQueue` (`1403-1412`), sync and
  automation faces (`1413-1422`), `NewTaskSheet` (`1423`), the channel sheets
  (`1424-1427`) and `TaskDialogs` (`1428`).
- `BoardHeader` (`page.tsx:278-382`) uses `can("board.write") ||
  can("board.manage")` (`290`), `can("board.manage")` (`291`),
  `HealthBadge` calls `store.openBoard("sync")` (`247`), `ViewTabs` calls
  `store.openBoard(id, null, ...)` (`253-276`, press at `263`), and renders
  `SheetHead` (`317-379`). `GonePage` calls `store.openBoard("queue")` (`417`)
  and `store.openChapter("workspace")` (`425`); `ChannelManageSheet` calls
  `boardStore.setActiveChannel` via `navigateAfterDialogClose`
  (`page.tsx:860`).
- `queue.tsx` imports `store` and calls it at seven sites:
  - `queue.tsx:119` `store.setBoardSearch(...)` inside `applyBoardQuery`
    (`111-120`);
  - `queue.tsx:519` (project-back), `807` and `821` (no-channel empty state's
    secondary "back to workspace") and `1202` (project-empty back) —
    `store.openChapter("workspace")`;
  - `queue.tsx:980` `store.routeBoardView()` +
    `store.openBoard("queue", null, ...)` inside `BoardViewEscape`
    (`975-986`);
  - `queue.tsx:1034` `store.setBoardSearch(...)` inside the Filters-sheet
    close restore (`afterFilterSheetClosed`, `1024-1036`).
  - Pinned-channel touch points: `ChannelSwitcher` (`queue.tsx:269-319`,
    mounted `1160`), `applyBoardQuery` (`111-120`), filter clear-all
    (`445`), channel chip (`461`, press `504`), Filters reset (`1121`),
    empty-state clear (`1197`), `ActiveFilterChips` (`458-525`), project
    back (`509-525`).
  - Project (`workNavigation`) uses in `queue.tsx`: `349,352,455,518,1201`;
    Project filter availability `can("project.read") &&
    workNavigation.projectsAvailable()` (`349`). `ProjectFilterNote`
    (`899-940`) and `QueueEmpty` project branch (`842-861`).
  - `can("board.write")`/`can("board.manage")` at `queue.tsx:279,1193`.
  - `isMobile()`/`touchStyle()`/`fieldHeightProp()` used throughout (28
    `isMobile()` calls in `queue.tsx`).
- `task.tsx` has no `store.*` calls; it imports `store` unused at
  `task.tsx:75`. `BoardTaskPage` receives `onBack`/`onOpenTask`
  (`task.tsx:679`); `BoardTaskCard`/`TaskActions` receive `onOpenTask`
  (`483,343`). Writes call `boardStore` directly: claim/renew (`379,382`),
  reply (`621`), complete/fail/block/unblock/assign/cancel/release/reopen
  (`963,1003,1044,1092,1131,1174,1208,1224`) and `bindTaskKeys` (`1402,1406,
  1410`). Write affordances are gated by `can("board.write")` (`346,485`),
  `boardRenderableMoves`; composer rendered at `755,767,790`; `TaskDialogs`
  (`908-1232`) renders write dialogs + `ShortcutHelp` (`1229`, `1327-1365`);
  keys `mod+enter` reply (`625`), move keys + escape + `shift+/`
  (`1376-1421`). Layout reads `windowSize().width >= 1180` for `twoPane`
  (`113`) and `isMobile()` (`252,497,646,745,784,818,1270`).
- `state.ts` is module-level UI state: `boardDialog`/`newTaskOpen`/
  `filterSheetOpen`/drafts etc. (`state.ts:27-121`), `resetBoardUi()`
  (`state.ts:123-171`), `openDialog`/`closeDialog` (`173-177`). Write dialog
  kinds live in `BoardDialogKind` (`state.ts:9-20`).
- `isMobile()` (`web/src/screens/books/common.tsx:77`) reads
  `windowSize().width <= BOOK_MOBILE_MAX_PX` (`common.tsx:64`
  `BOOK_MOBILE_MAX_PX = 767`), not the view's measured width; `touchStyle()`,
  `touchSquare()`, `fieldHeight()`, `fieldHeightProp()` (`common.tsx:87-99`),
  `SheetHead` (`common.tsx:250-324`, lines `264,291-297`), `SectionLabel`
  (`common.tsx:361-397`, lines `371,379`), `PaperBody` (`common.tsx:603-615`,
  line `611`), `PageEmpty` (`common.tsx:959-1004`, `touchStyle()` at
  `986,997`), `PagePermission` (`common.tsx:1010-1085`, `touchStyle()` at
  `1066,1075`) and `PageError` (`common.tsx:917-956`, `touchStyle()` at
  `950`) all read `windowSize()` through `isMobile()`. `PaperBody` is not
  imported by any board file.
- `page.tsx` uses `isMobile()` at `322,336,368,479,481,686,849,944,1035,
  1376,1378,1388`; `Sheet` `side=`/`fullscreen=` at `479,481,686,849,944,1035`
  and `queue.tsx:1102,1106`.

### 1.3 Board data and transport seam

- `boardStore` is the singleton `new BoardStoreImpl()` (`web/src/data/board.ts:3097`,
  class at `1326`). Its transport seam is `api()` → `this.attached ??
  store.boardApi()` (`board.ts:1433-1437`) and `setTransport(api | null, opts?)`
  (`board.ts:1439-1447`); `attached` is private (`board.ts:1404`) and is
  **not** cleared by `reset()` (`board.ts:1457-1526`).
- Lifecycle methods: `open()` (`board.ts:1573-1634`, idempotent, reads
  `boardMe`, `boardChannels`, `boardActors`, then `loadQueue`, then
  `connectStream`), `refresh()` (`1614`), `setQuery()` (`1630-1634`),
  `openThread()` (`1767-1770`), `closeThread()` (`1772-1780`), `stopLive()`
  (`1513`), `resumeLive()` (`1521`), `reconnect()` (`1530`), `loadSync()`
  (`2651`), `loadAutomation()` (`2807`), `canManage()` (`2640-2642`), and
  `setActiveChannel(path)` (`board.ts:2291-2299`) which currently writes the
  URL: `store.setBoardSearch(boardSearchOf(this.applyQuery({ channel: path })))`
  at `board.ts:2296`. `updateChannel` archiving the active channel calls
  `setActiveChannel("")` (`board.ts:2359`).
- `store.boardApi()` (`store.ts:3907-3910`) returns
  `this.boardClient ?? this.client` when it implements `boardTasks`;
  `store.setBoardTransport(client)` (`store.ts:3876-3878`) is the current test
  seam. `store.identityApi()` (`store.ts:3747-3750`) reads
  `identityClient ?? client`, not `boardClient`.
- `KeelHttp implements SettingsApi, BoardApi` (`web/src/data/http.ts:1231`),
  constructed `(base = "", fetchImpl?: FetchLike, options?)` (`http.ts:1266-1272`,
  `FetchLike` at `http.ts:295`). It implements `whoami()` at
  `http.ts:1513-1516`, `boardMe()` (`3278`), `boardChannels()` (`3325`),
  `boardCreateChannel()` (`3318`), `boardTasks()` (`3360`),
  `boardCreateTask()` (`http.ts:3418`), mutations, and `boardStream(opts)`
  (`http.ts:3842`; options at `web/src/data/board-wire.ts:513-518`).
  `BoardApi` is `web/src/data/board-wire.ts:375-465`.
- `BoardFailure` maps 401→`auth`, 403→`permission`, 404→`not_found`,
  `board_disabled`→`disabled` (`board.ts:1111-1171`).
- Board permission keys in the UI: `board.read` gate (`page.tsx:1279`),
  `board.write` (`page.tsx:290`, `queue.tsx:279,1193`, `task.tsx:346,485`),
  `board.manage` (`page.tsx:291,329,865,1165,1336-1338`, `board.ts:2252,2307,
  2315,2664`).
- `web/App.tsx` root resets board state on auth change (`boardStore.reset()`
  at `App.tsx:796`) and when leaving workspace/board routes (`App.tsx:812-816`);
  client capability `"board": true` at `App.tsx:109-120`; App shell mounts
  `KeelHarnessChatView` at `App.tsx:584` with `keelChatNavigate` at
  `App.tsx:479-506`.

### 1.4 Void confirmed props and scope (`jixoai/fde2e-void#50`,
`jixoai/keel#550` comment 2026-12-20)

- First slice: queue + task **read-only canvas**; no
  management/sync/automation/new-task sheets; writes either read-only or via
  intent to the host. Props: `view?("queue"|"task")`, `taskId?`, `channel?`
  (dedicated board = pinned channel filter), `data.transport {baseUrl, fetch}`
  (must load whoami/permissions from the injected transport and not fall to a
  permission-denied face when the caller has permission), `layout/theme/
  density/readOnly`, `visibility`, `slots`, intents `onOpenTask(taskId)`,
  `onBack()`, `onNavigate`.
- **Confirmed in fde2e-void#50** (resolved, not reopened): queue+task read-only
  canvas only; `readOnly` default true; `onOpenTask(taskId)` + `onBack()` +
  `onNavigate`; same-engine Chat + Board = one ChatView + one BoardView with
  independent runtime seams (`chatViewRuntime` vs `boardViewRuntime`) and
  independent transports (BoardView reads whoami through its injected
  transport; does not fall back to host origin; does not overwrite ChatView's
  `store.installChatTransport` client); limit one view per kind per engine.

## 2. Contract (`web/src/embed/board-contract.ts`, new)

Types mirror `web/src/embed/contract.ts`:

```ts
export type BoardViewFace = "queue" | "task"; // embed props only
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
  filters?: boolean;         // default true
  newTask?: boolean;         // default false; embed never renders it
  channelAdmin?: boolean;    // default false; embed never renders it
  sync?: boolean;            // default false; embed never renders it
  automation?: boolean;      // default false; embed never renders it
}

export type BoardViewNavigationIntent =
  | { kind: "task"; taskId: string }
  | { kind: "back" }
  | { kind: "queue" }
  | { kind: "workspace" }
  | { kind: "view"; view: "queue" | "sync" | "automation" };

export interface BoardViewSlots {
  header?: JSX.Element; // band inside the view, above BoardSurface's header
  footer?: JSX.Element; // band below the queue/task content
  empty?: JSX.Element;  // replaces only the default zero-row queue empty face
}

export interface KeelHarnessBoardViewProps {
  view?: BoardViewFace;      // default: task when taskId set, else queue
  taskId?: string;
  channel?: string;          // pinned queue channel filter; hides switcher
  initialQuery?: Partial<BoardQuery>; // applied once; channel wins; project ignored
  data?: BoardViewDataOptions;
  layout?: BoardViewLayout;   // default auto (measured view width)
  theme?: BoardViewTheme;     // default: host scheme unchanged
  density?: BoardViewDensity; // default comfortable
  readOnly?: boolean;         // default true
  visibility?: BoardViewVisibility;
  slots?: BoardViewSlots;

  onOpenTask?: (taskId: string) => void;
  onBack?: () => void;
  onNavigate?: (intent: BoardViewNavigationIntent) => void;
  onQueryChange?: (query: BoardQuery) => void;
}
```

Decisions encoded in the types:

- **Navigation is an event, never a route read/write.** No `store.route*` read
  in `board-view.tsx`/`board-runtime.ts`/`BoardSurface`/`queue.tsx`/`task.tsx`;
  no `window.location`/history. The app route adapter (`page.tsx`, including
  `GonePage`) is the only place that maps route ↔ store.
- **`onOpenTask`/`onBack` are aliases of `onNavigate` kinds `task`/`back`**:
  both handlers run when both are supplied; a missing handler is a no-op;
  throwing handlers are swallowed (same pattern `runtime.ts:111-146`).
  Navigation has no "handled" return semantics.
- **`readOnly` defaults to `true`** (Void confirmed). `readOnly: true`
  suppresses every server write and write control; reads, task opening,
  filters/query and navigation stay usable. `readOnly: false` restores task
  action writes through the injected transport; management faces stay out of
  the embed.
- **`channel` is a pinned filter**: effective query channel is always
  `channel`; the channel switcher is hidden; `applyBoardQuery` forces the
  pinned value and ignores a channel clear; `initialQuery.channel` is
  overridden by `channel`. `initialQuery.project` is ignored and the effective
  query `project` is always `""` in the embed (`projectFilter()` runtime
  false).
- **`view` precedence**: `view` omitted + `taskId` ⇒ task; `view="task"` ⇒
  task (missing `taskId` ⇒ designed task-missing face, no thread read);
  `view="queue"` ⇒ queue (a `taskId` prop is ignored).
- **`visibility` defaults**: `header`/`filters` true; `newTask`,
  `channelAdmin`, `sync`, `automation` false in embed and never rendered in
  the embed runtime regardless of the value; app runtime true. `visibility`
  gates the header band and filter controls in embed (`header:false` hides
  the header; `filters:false` hides the state tabs/filter entry).
- **`slots`**: `header`/`footer` bands inside the view; `empty` replaces only
  the default zero-row queue empty face (`queue.tsx:879-892`) when no filter
  is active (not the filtered/archived/no-channel/project branches).

## 3. Runtime seam (`web/src/embed/board-runtime.ts`, new)

Mirror `web/src/embed/runtime.ts` in shape, and add the mutators/accessors the
shared surface needs (review P1-4):

- `BoardViewRuntime` interface:
  - presentation: `readOnly()`, `visibility(key)`, `slot(key: "header" |
    "footer" | "empty"): JSX.Element | undefined`, `density()`, `layout()`.
  - navigation: `openTask(taskId)`, `back()`, `navigate(intent)`,
    `view()` (current app route view; app default `store.routeBoardView()`,
    embed `"queue"`), `queryChange(search)` (notify only), `workspace()`.
  - scope/layout: `channel()` (pinned channel; app `""`), `projectFilter()`
    (app `true`, embed `false`), `measuresView()` (app `false`, embed `true`),
    and geometry readers `width()`, `mobile()`, `twoPane()`, `compact()`.
- Module-level measured width: `const measuredWidth = signal(0)` with
  `boardViewSetMeasuredWidth(px)` / `boardViewResetMeasuredWidth()`;
  `BoardSurface`'s root `onLayout` calls `boardViewSetMeasuredWidth(width)`
  when `boardViewMeasuresView()` is true. Embed runtime's `width()` returns
  `measuredWidth() > 0 ? measuredWidth() : windowSize().width` (same fallback
  as `chat-view.tsx:143-148`); `mobile()`/`compact()`/`twoPane()` derive from
  `width()` and `layout()`: `layout="compact"` ⇒ mobile true/twoPane false;
  `layout="wide"` ⇒ mobile false; `layout="auto"` ⇒ `mobile = width <= 767`,
  `twoPane = width >= 1180`, `compact = mobile`. App runtime's `width()` is
  `windowSize().width`, `mobile` `<= 767`, `twoPane` `>= 1180`, `compact`
  false, `measuresView` false — identical to today.
- `createBoardViewRuntime(props: KeelHarnessBoardViewProps)` — getters read
  props at call time exactly like `createChatViewRuntime` (`runtime.ts:79-84`);
  `navigate(intent)` invokes `props.onNavigate`, `openTask(taskId)` invokes
  `onOpenTask` and `onNavigate({kind:"task",taskId})`, `back()` invokes
  `onBack` and `onNavigate({kind:"back"})`, `queryChange(search)` notifies
  `props.onQueryChange` only (no store write), `slot(key)` returns
  `props.slots?.[key]`, `channel()` returns `props.channel ?? ""`,
  `projectFilter()` false, `measuresView()` true.
  All host callbacks are wrapped so a throw never breaks the board.
- `setBoardViewRuntime(runtime | null)` / `boardViewRuntime()` slot
  (`runtime.ts:150-158` pattern). Scope: **one BoardView per NSH engine**;
  `chatViewRuntime` and `boardViewRuntime` are separate slots.
- Convenience readers with **app defaults when the slot is null** (so the app
  and tests that never mount a view keep today's behavior): `boardViewReadOnly()`
  (false), `boardViewVisibility(key)` (true), `boardViewSlot(key)` (undefined),
  `boardViewDensity()` ("comfortable"), `boardViewLayout()` ("auto"),
  `boardViewChannel()` (""), `boardViewProjectFilter()` (true),
  `boardViewMeasuresView()` (false), `boardViewView()`
  (`store.routeBoardView()`), `boardViewWidth()` (`windowSize().width`),
  `boardViewMobile()` (`windowSize().width <= BOOK_MOBILE_MAX_PX`),
  `boardViewTwoPane()` (`windowSize().width >= 1180`), `boardViewCompact()`
  (false), `boardViewOpenTask(id)` (`store.openBoardTask(id)`),
  `boardViewBack()` (`store.closeBoardTask()`), `boardViewNavigate(intent)`
  (`{kind:"task",taskId}` → `store.openBoardTask(taskId)`; `{kind:"back"}` →
  `store.closeBoardTask()`; `{kind:"workspace"}` →
  `store.openChapter("workspace")`; `{kind:"queue"}` →
  `store.openBoard("queue", null, boardSearchOf(query()))`;
  `{kind:"view",view}` → `store.openBoard(view, null, view === "queue" ?
  boardSearchOf(query()) : "")`), `boardViewQueryChange(search)`
  (`store.setBoardSearch` only when the serialized search differs),
  `boardViewWorkspace()` (`store.openChapter("workspace")`),
  `boardViewSetMeasuredWidth`, `boardViewResetMeasuredWidth`.
- `web/src/screens/board/page.tsx` (`BoardPage`) and tests keep working
  without installing a runtime (readers fall back to app defaults). The app
  adapter installs an explicit `createAppBoardViewRuntime()` (all visibility
  true, readOnly false, projectFilter true, `windowSize()` geometry, intents
  mapped to `store.openBoardTask/closeBoardTask/openBoard/openChapter`,
  `queryChange` → guarded `store.setBoardSearch`), cleared in `cleanup` if it
  is still active (pattern `chat-view.tsx:136-139`).

## 4. Transport and whoami/permission bootstrap

### 4.1 `store.installBoardTransport(options)` (new, `web/src/data/store.ts`)

- Builds a **dedicated** `new KeelHttp(options.baseUrl ?? apiBase(),
  options.fetch, { ambientToken: false })` (`http.ts:1266`), stored only via
  `boardStore.setTransport(http)` (`board.ts:1439-1447`). It MUST NOT assign
  `store.http`/`store.client`, MUST NOT call `installChatTransport`, MUST NOT
  bump ChatView's `transportGeneration`/`sessionEpoch`/`identityReadToken`,
  and MUST NOT call `installUnauthorized(http)` or wire `onUnauthorized`,
  `setSessionEpoch` or `setSignInStart` on the board client.
- **Board 401 is board-local**: `KeelHttp.request` invokes an unauthorized
  handler only when one is installed (`http.ts:1395-1405`); with none
  installed the request throws `KeelApiError(401)`, `boardStore` maps it to
  `BoardFailure kind "auth"` (`board.ts:1114-1116`) and the board shows its
  error/auth face. `store.auth`, `store.identity` and the sibling ChatView's
  session are untouched. `resetPermissions()` is NOT called on a board 401
  (only on whoami failure while bootstrapping).
- New store state (module singletons, generation-fenced like
  `identityReadToken`, `store.ts:866-870`): `boardTransportPhase` signal
  `"idle" | "loading" | "ready" | "error"`, `boardTransportError` signal, a
  private generation counter.
  - `installBoardTransport({baseUrl, fetch})`: increment generation; set
    phase `"loading"`, clear error; build the dedicated client; attach
    `boardStore.setTransport(http)`; `boardStore.reset()`; read `whoami()`
    through that client (`http.ts:1513`); on success (generation still
    current) `this.identity.set(me)` and
    `setEffectivePermissions(me.permissions, me.isSuperAdmin)`
    (`store.ts:1489-1490` pattern), phase `"ready"`; on failure fail closed
    on permissions (`resetPermissions()`, `store.ts:1493-1494` pattern), set
    `boardTransportError` and phase `"error"`.
  - `uninstallBoardTransport()`: increment generation; `boardStore.stopLive()`,
    `boardStore.closeThread()`, `boardStore.reset()`,
    `boardStore.setTransport(null, { detach: true })`; phase back to `"idle"`, error null —
    stale `"ready"` can never survive an unmount/remount or prop removal.
  - `boardTransportPhase() === "idle"` means no transport was installed: the
    embed renders `board-view-no-transport` (needs `data.transport`) and issues
    no board reads and never falls back to `store.boardApi()`/host origin.
- `boardStore.api()` (`board.ts:1433-1437`) prefers `attached`, i.e. the
  dedicated client, so every `/v1/board/*` read/write and `boardStream` SSE
  (`http.ts:3842`, `board-wire.ts:513-518`) follows the injected origin/fetch.
  An `openToken` fence (`board.ts:1411,1444,1523,1576,1594,1629`) drops a boot
  read that settles after a reset/transport replacement, so a stale `open()`
  cannot commit data or set phase `"ready"`. The dedicated client opts out of
  the app's ambient session bearer (`ambientToken: false`), so board requests
  carry no Authorization header unless the host `fetch` adds one.
- Engine-scoped permissions caveat: `permissions.ts` is a module singleton, so
  in one engine with Chat+Board the board's whoami answer is the engine's
  effective set. ChatView's `installChatTransport` never reads whoami; ChatView
  consults the engine's effective permission set where it gates affordances
  (e.g. `session.freeze` in `screens/session-freeze.tsx`), while the decision
  skip/batch gates use the deployment capability gate in
  `data/capabilities.ts`. On whoami success/failure the same account's
  permissions apply to both views; a host passing two different origins must
  ensure they represent the same account. Document in
  `docs/EMBEDDING-BOARD-VIEW.md`.

### 4.2 Bootstrap gate and permission faces in `KeelHarnessBoardView`

- `web/src/embed/board-view.tsx` installs the transport in an effect keyed by
  `props.data?.transport` (pattern `chat-view.tsx:151-162`, synchronous before
  the open effect). Prop-change guard: same `baseUrl`/`fetch` does not
  reinstall.
- Phases:
  - no `data.transport` or phase `"idle"` ⇒ `board-view-no-transport` face
    (designed empty/error state with explanation; no fetch, no fallback);
  - `"loading"` ⇒ `board-view-loading` skeleton;
  - `"error"` ⇒ `board-view-error` face with message + Retry (re-runs
    `installBoardTransport`);
  - `"ready"` ⇒ render `BoardSurface`.
- Permission faces are the **existing app chain**, unchanged in both hosts
  (P1-1):
  - whoami succeeds but lacks `board.read` ⇒ `BoardSurface`'s
    `!can("board.read")` gate renders `DeniedGate`: `can("task.read")` ⇒
    `MigrationPage`, else `NotFoundPage` (`page.tsx:1279-1291`). No separate
    embed-only permission card.
  - whoami succeeds, holds `board.read`, and the server answers 403 to the
    queue/channel read (`boardStore.phase() === "permission"`) ⇒
    `BoardPhaseGate` renders `BoardPermission` with `capabilityKey="board.read"`
    (`page.tsx:1307`, `testID="board-permission"`).
  - `BoardPhaseGate` also keeps `DisabledPage` (`phase "disabled"`) and
    `NotFoundPage` (`phase "not_found"`) exactly as today.
- Because `BoardPage`'s route effect opens the board independently of the
  display gate, the embed does the same: after whoami `"ready"`, it calls
  `boardStore.open()`; if the caller lacks `board.read` the server 403 is
  recorded but `DeniedGate` owns the screen.

## 5. `BoardPage` split: route adapter + `BoardSurface`

### 5.1 `web/src/screens/board/surface.tsx` (new)

> **Post-B1 locations (implemented):** the pre-split `page.tsx` line refs in
> §1.2/§5/§6 are the planning baseline; after B1 those symbols live in
> `surface.tsx` (`BoardHeader` 280, `NewTaskSheet` 406, `ChannelSheet` 618,
> `ChannelManageSheet` 801, `BoardSurface` 1168, `DeniedGate` 1172,
> `BoardPhaseGate` 1180, `QuietBoardPermission` 1207, `BoardSurfaceContent`
> 1215, `MigrationPage` 1343, `NotFoundPage` 1361, `DisabledPage` 1385), and
> `page.tsx` is the adapter (`GonePage` 44, `BoardPage` 77, route effect 92,
> Project effect 141, `BoardSurface` render 189). `common.tsx` helper lines:
> `touchStyle` 88, `touchSquare` 91, `fieldHeight` 94, `fieldHeightProp` 100,
> `SheetHead` 251, `SectionLabel` 365, `PageLoading` 747, `PageError` 924,
> `PageEmpty` 972, `PagePermission` 1029.

Type boundary (P1-3): `BoardSurface` uses the app route vocabulary for its
`view` prop, so it can carry all three app faces and the task thread, while
the embed maps its `view="task"` to the queue route entry plus `taskId`:

```ts
export type BoardSurfaceView = "queue" | "sync" | "automation"; // = BoardView, route.ts:23
export interface BoardSurfaceProps { view: BoardSurfaceView; taskId: string | null }
export function BoardSurface(props: BoardSurfaceProps) { … }
```

- Embed mapping (`board-view.tsx`):
  `view="task"` (or omitted with `taskId`) ⇒ `<BoardSurface view="queue"
  taskId={props.taskId} />`; `view="queue"` ⇒ `<BoardSurface view="queue"
  taskId={null} />`. `"sync"`/`"automation"` are never passed by the embed.
- App adapter mapping (`page.tsx`): `<BoardSurface view={store.routeBoardView()}
  taskId={store.routeObjectId()} />` — exactly the three route views
  (`route.ts:23`).
- `BoardSurface` owns all presentation from `BoardContent` (`page.tsx:1328-1432`):
  `BoardViewEscape` (rendered only when `boardViewVisibility("sync") ||
  boardViewVisibility("automation")`, i.e. app runtime; embed never), the
  `BoardHeader` (`view`, `taskId`, title/purpose/kicker computed from props +
  runtime), notices, the `denied`/refresh logic, `BoardPhaseGate`/`DeniedGate`
  and the faces `MigrationPage`/`NotFoundPage`/`DisabledPage`/`BoardPermission`
  (moved from `page.tsx:1285-1315,1434-1489`) and the permission chain
  itself: the `!can("board.read")` → `DeniedGate` check and `BoardPhaseGate`'s
  `disabled`/`permission`/`not_found` branches (`page.tsx:1278-1315`), moved as
  one unit so both hosts share it. The paper column
  (`page.tsx:1367-1382`, padding via `boardViewMobile()`), `BoardTaskPage`,
  `BoardQueue`, management faces only when runtime visibility true (app),
  sheets and `TaskDialogs` gated by visibility/readOnly.
- All route/navigation callbacks in the surface use runtime readers:
  `boardViewOpenTask`, `boardViewBack`, `boardViewNavigate`,
  `boardViewQueryChange`, `boardViewWorkspace`. All permission-face back
  buttons (`MigrationPage` secondary, `NotFoundPage` back, `DisabledPage`
  back, `BoardPermission` via `PagePermission`) call `boardViewWorkspace()`
  (app default `store.openChapter("workspace")`; app runtime also maps to it;
  embed emits `{kind:"workspace"}`).
- `BoardSurface` root `testID="board-page"` measures its width via `onLayout`
  (`boardViewSetMeasuredWidth`) when `boardViewMeasuresView()`; it is
  `focusable` and takes focus on mount/route enter for the queue key scope
  (§7). On mount it calls `resetBoardUi()`; unmount also resets UI state via
  `cleanup(() => resetBoardUi())` (in addition to the board view cleanup).
- `BoardSurface` renders `slots.header` above the header band and
  `slots.footer` below the content when `boardViewSlot(...)` is defined;
  `QueueEmpty`'s default zero-row branch (`queue.tsx:879-892`) renders
  `boardViewSlot("empty")` when defined. Visibility `header:false` hides the
  header/tabs block; `filters:false` hides state tabs/filter entry.
- Remaining `BoardPage`-local helpers moved here: `BoardHeader`, `ViewTabs`,
  `BoardNotice`, `NewTaskSheet`, channel sheets, `MigrationPage`,
  `NotFoundPage`, `DisabledPage`, `QuietBoardPermission`.

### 5.2 `BoardPage` (`page.tsx`) remains the app route adapter

- Exports `BoardPage` (`page.tsx:1138`) and `GonePage` (`page.tsx:403`).
  `GonePage` is app-only (mounted by `chapters.tsx:86`/`harness.tsx:737` on
  the retired route, never by `BoardSurface`/embed); it keeps `store.openBoard`/
  `store.openChapter` calls (`page.tsx:417,425`) — recorded in §6 as an
  app-adapter exception, not a component route write.
- Keeps the route effect (`page.tsx:1145-1185`) driving
  `boardStore.open/setQuery/openThread/closeThread/resumeLive/loadSync/loadAutomation`
  and the `manage` preload (`1165-1180`), unchanged.
- Keeps the Project filter effect (`page.tsx:1194-1240`) reading
  `store.route()/routeSearch()`; app-only, not mounted in the embed.
- Installs `createAppBoardViewRuntime()` in the body and clears it in
  `cleanup` only when it is still active; clears `boardViewResetMeasuredWidth`.
- Renders `<BoardSurface view={store.routeBoardView()}
  taskId={store.routeObjectId()} />`.
- Renders `GonePage` unchanged.

### 5.3 `KeelHarnessBoardView` (`web/src/embed/board-view.tsx`, new)

- Creates the embed runtime from props; `setBoardViewRuntime(runtime)` and
  `cleanup` clears it if still active (pattern `chat-view.tsx:136-139`);
  resets measured width on cleanup.
- `theme`: `effect` applies `setColorScheme(props.theme)` only when provided
  (`chat-view.tsx:203-206`).
- Transport effect (keyed by `data.transport`) calls
  `store.installBoardTransport({baseUrl, fetch})`; cleanup calls
  `store.uninstallBoardTransport()` when this view installed it. Remount or
  prop removal therefore starts at `"idle"` and can never see a stale
  `"ready"` or fall back to `store.boardApi()`.
- Once phase `"ready"`, prop-driven board-store effects (all compare against
  `boardStore.query()`/`threadId()` so a re-render does not reapply):
  - mount/transport change: `boardStore.open().then(() => { apply effective
    query if different; boardStore.resumeLive(); })`; effective query =
    `defaultBoardQuery()` merged with `initialQuery` (non-channel/project
    fields), then `channel` replaces `channel`, `project` forced `""`;
  - `view === "task"` (or omitted + `taskId`) with a `taskId` ⇒
    `boardStore.openThread(taskId)`; otherwise `boardStore.closeThread()`;
  - prop changes to `channel`/`initialQuery` re-run the query comparison;
    `taskId`/`view` changes toggle `openThread/closeThread`;
  - cleanup: `boardStore.stopLive()`, `boardStore.closeThread()`,
    `resetBoardUi()`; the transport cleanup (`uninstallBoardTransport`) does
    `boardStore.reset()`/`setTransport(null)`.
- `view="task"` without `taskId` renders `board-view-task-missing` (a designed
  empty face) and issues no thread read.
- Renders `board-view-no-transport`/`board-view-loading`/`board-view-error`
  per §4.2, else `<BoardSurface view="queue" taskId={face === "task" ?
  props.taskId : null} />`.
- No `store.route*`, `store.openBoard*`, `store.closeBoardTask`,
  `store.openChapter`, `store.setBoardSearch` calls in `board-view.tsx`,
  `board-runtime.ts`, `surface.tsx`, `queue.tsx`, `task.tsx` (except the
  runtime app defaults).

## 6. `store.*`/route calls → runtime callbacks

| Current site | New ownership |
|---|---|
| `queue.tsx:119` `applyBoardQuery` → `store.setBoardSearch` | `applyBoardQuery` enforces pinned `channel` (`boardViewChannel()`) in the merged patch, calls `boardStore.setQuery(...)`, then `boardViewQueryChange(boardSearchOf(next))`. App default/runtime maps to guarded `store.setBoardSearch`; embed only notifies `onQueryChange`. |
| `queue.tsx:1034` filters close restore → `store.setBoardSearch` | `boardViewQueryChange(boardSearchOf(kept))` after `boardStore.setQuery(kept)`. |
| `queue.tsx:519,807,821,1202` `store.openChapter("workspace")` | `boardViewWorkspace()` (app default/runtime → `store.openChapter("workspace")`; embed → `onNavigate({kind:"workspace"})`). |
| `queue.tsx:980` `BoardViewEscape` | Stays in `queue.tsx` as an app-only component; `BoardSurface` renders it only when runtime visibility enables sync/automation (app). Its `routeBoardView()` check is replaced by a runtime `view()`/`navigate({kind:"view",view:"queue"})`; app default maps to `store.openBoard("queue", null, boardSearchOf(boardStore.query()))`. Embed never mounts it; embed task-view Escape is `bindTaskKeys` → `boardViewBack()` (`onBack`). |
| `page.tsx:247` `HealthBadge` → `store.openBoard("sync")` | `boardViewNavigate({kind:"view",view:"sync"})`; app maps to `store.openBoard("sync")`. |
| `page.tsx:263` `ViewTabs` → `store.openBoard(id, ...)` | `boardViewNavigate({kind:"view",view:id})`; the queue tab carries `boardSearchOf(boardStore.query())` in the app mapping. |
| `page.tsx:417,425` `GonePage` | App-only route adapter exception: stays in `page.tsx` with `store.openBoard("queue")`/`store.openChapter("workspace")`; `BoardSurface`/embed never render `GonePage`. |
| `page.tsx:860` `ChannelManageSheet` → `boardStore.setActiveChannel` | Data call only; `setActiveChannel` (§B2) no longer writes URL; the surface's query observation emits `boardViewQueryChange`. |
| `page.tsx:1272` `bindTaskKeys(...)` | Bound in `BoardSurface` with `() => props.taskId`, `() => boardViewBack()`, `(id) => boardViewOpenTask(id)`. |
| `page.tsx:1399-1400,1405,1423` callbacks → `store.closeBoardTask`/`openBoardTask` | `BoardSurface` passes `boardViewBack`/`boardViewOpenTask`. |
| `page.tsx:1445,1460,1484` deny faces → `store.openChapter("workspace")` | `boardViewWorkspace()` (moved with the faces into `surface.tsx`). |
| `permission.tsx:12` `BoardPermission` → `PagePermission` default back (`common.tsx:1065` `store.openChapter("workspace")`) | `PagePermission` gains optional `onBack?: () => void` (default keeps `store.openChapter("workspace")` for other callers); `BoardPermission` passes `onBack={() => boardViewWorkspace()}`. `common.tsx` enters the future file list. |
| `sync.tsx:134` `store.openBoardTask`; `sync.tsx:760,779` `store.openBoard("queue")` | `boardViewOpenTask(id)` / `boardViewNavigate({kind:"view",view:"queue"})`; app mappings preserve current behavior. |
| `board.ts:2296` `setActiveChannel` → `store.setBoardSearch`; `board.ts:2359` archive auto-clear | `setActiveChannel` stops touching the store route (state + `loadQueue` + `connectStream` only). `BoardSurface` observes `boardStore.query()` and calls `boardViewQueryChange(boardSearchOf(query()))` when the serialized search changes (app runtime writes URL only when different from `store.routeSearch()`; embed no-op/`onQueryChange`). `board.test.ts` `routeSearch` assertion moves to the runtime/adapter test. |
| `queue.tsx:349,352,455,518,1201` `workNavigation`/project | Gated by runtime `projectFilter()` (app `true`, embed `false`): `FilterBar.projectFilterAvailable` adds `boardViewProjectFilter()`; the Project Select, `ActiveFilterChips` project chip/back (`509-525`), `ProjectFilterNote` (`899-940`) and `QueueEmpty` project branch (`842-861`) cannot appear in the embed because `query.project` is forced `""` and `projectFilter()` is false; `projectDisplayName` (`454-456`) is only reached with a non-empty project; `onBackProject` calls `boardViewWorkspace()` after the app-only `workNavigation.focusProject`. The `workNavigation` import remains in `queue.tsx` but no call is reachable in the embed. |
| `task.tsx:75` unused `store` import | Removed; `task.tsx` keeps only `boardStore` data calls. |

`boardStore` reads (`cache`, `queueIds`, `phase`, `threadPhase`, `actors`,
etc.) remain direct singleton reads — same pattern as `Conversation` reading
`store` in ChatView; the runtime seam covers navigation, presentation options,
layout, channel/project gating and query notifications, not the data cache.

## 7. Keymap, dialog, state and read-only ownership

- **Dialogs/sheets**: module-level `state.ts` signals remain (one BoardView
  per engine). `BoardSurface` calls `resetBoardUi()` on mount and unmount so
  lingering `boardDialog`/drafts/`queueCursor`/filter-sheet state cannot cross
  a view instance or a `readOnly` prop transition. Write dialogs are
  **structurally gated**: `TaskDialogs` renders the write kinds
  (`complete/fail/block/unblock/reopen/assign/needs/cancel/release/access`
  per `state.ts:9-20`) only when `!boardViewReadOnly()` and the runtime
  visibility permits; even if `boardDialog()` holds a stale write kind, it
  cannot render or call `boardStore`. `ShortcutHelp` renders in readOnly but
  its rows omit write moves (`task.tsx:1329-1350` rows `c/r/l/e/f/b/u/o/a/n/x`,
  `Cmd/Ctrl+Enter`), keeping navigation rows.
- **Keymaps move from `page.tsx:1242-1272` into `BoardSurface`**:
  - `shift+/` opens the shortcuts dialog (guarded by open dialog/sheets);
  - `escape` precedence: (1) any open `boardDialog()` → no-op (the dialog's
    own scope owns the close); (2) `newChannelOpen`/`newTaskOpen`/
    `filterSheetOpen` close;
    (3) task view (`view === "queue"` && `taskId !== null`) →
    `boardViewBack()` (app `store.closeBoardTask`; embed emits `onBack` only);
    (4) management view (app only, `view !== "queue"`) →
    `boardViewNavigate({kind:"view",view:"queue"})`; (5) queue view → no-op.
    `BoardViewEscape` is not mounted in the embed (no management faces), so an
    embed task-view Escape always goes to `onBack`, never to a queue view
    intent; tests assert both precedence orders.
  - `bindTaskKeys` (`task.tsx:1376-1421`) bound by `BoardSurface` with runtime
    callbacks; with `boardViewReadOnly()` the move/claim/renew keys are not
    bound (no writes), `escape` and `shift+/` remain.
  - queue keys (`queue.tsx:1037-1073`) stay in `BoardQueue` but only fire when
    the board surface owns focus (`boardSurfaceFocused()`, root `focusable`,
    focus on mount/route enter; hint row `queue.tsx:1081-1091` stays a TUI
    focus entry) so in a same-engine Chat+Board layout a reader typing in Chat
    does not move the board cursor and vice versa. Existing app key tests
    (`board.tui.test.tsx:130-133` j/k, `:262` filter Escape, `:290` view
    Escape) must pass; app key parity is a B3 gate and a `keyScope` runtime
    flag is the recorded fallback if focus-gating cannot keep parity.
- **Read-only vs writes** (embed runtime `readOnly` default true; app runtime
  false):
  - `BoardTaskPage`: hides the reply composer (`task.tsx:755,767,790`), hides
    `TaskActions` write buttons (`task.tsx:343-481`), `BoardTaskCard` write
    affordances and the shortcuts write rows; no `boardStore.claim/renew/reply/
    complete/fail/block/unblock/reopen/assign/needs/cancel/release` call is
    reachable (`task.tsx:379,382,621,963,1003,1044,1092,1131,1174,1208,1224`);
  - `BoardQueue`/`BoardHeader`: hides `board-new-task` (`page.tsx:352-361`),
    channel create/manage (`queue.tsx:297-315`), and write-gated empty CTAs;
    filters/query remain;
  - `readOnly: false` in the embed first slice: task write controls render
    under `can("board.write")` + `boardRenderableMoves` and post through the
    injected transport. Management faces (`newTask`, `channelAdmin`, `sync`,
    `automation`) are out of the embed first slice: the embed runtime never
    renders them regardless of `visibility`; the app runtime renders them
    from the same `BoardSurface` with all visibility flags on. `visibility`
    keys stay in the contract for a later slice.
- **Write intents** (`onTaskAction`/`onReply`) are deferred; a host wanting
  its own write UI keeps `readOnly: true` and opens its own dialog from
  `onOpenTask`.

## 8. Layout, theme, density, slots and common-helper mobile seam

- Runtime geometry per §3: embed measures its own width (`onLayout` →
  `boardViewSetMeasuredWidth`); `layout` compact/wide/auto; app uses
  `windowSize()` via runtime readers (`mobile` ≤767, `twoPane` ≥1180,
  `compact` false). All board `isMobile()`/`windowSize()`/`twoPane()` reads
  in `page.tsx`/`queue.tsx`/`task.tsx`/`sync.tsx`/`automation.tsx` become
  `boardViewMobile()`/`boardViewTwoPane()` (e.g. `page.tsx:322,336,368,479,
  481,686,849,944,1035,1376,1378,1388`; `task.tsx:113,252,497,646,745,784,
  818,1270`; `queue.tsx` 28 `isMobile()` sites; `automation.tsx:113,114,197,
  198,372,459`; `sync.tsx:450,451,458,498,499,508,519,525,534,542`).
- **Common-helper mobile seam** (`web/src/screens/books/common.tsx`, P2):
  add an optional `mobile?: boolean` argument/prop defaulting to the current
  `isMobile()` value, so board callsites pass `boardViewMobile()` while other
  screens keep today's behavior:
  - `touchStyle(mobile?)`, `touchSquare(mobile?)`, `fieldHeight(mobile?)`,
    `fieldHeightProp(mobile?)` (`common.tsx:87-99`);
  - `SheetHead({mobile?})` (`common.tsx:250-324`, lines `264,291-297`) — used
    by `BoardHeader` (`page.tsx:317`);
  - `SectionLabel({mobile?})` (`common.tsx:361-397`, lines `371,379`) — used
    by `task.tsx:217,334,557`;
  - `PageEmpty({mobile?})` (`common.tsx:959-1004`, lines `986,997`);
  - `PagePermission({mobile?, onBack?})` (`common.tsx:1010-1085`, lines
    `1065,1066,1075`) — `onBack` added for P1-2; `BoardPermission` passes
    `onBack`, `mobile`, `buttonSize`, `title`, `description`, `request`,
    `backLabel`, `copyLabel`, `technicalDetail`;
  - `PageError({mobile?})` (`common.tsx:917-956`, line `950`);
    `PageLoading({mobile?})` (`common.tsx:743-770`).
  - `PaperBody` (`common.tsx:603-615`) is not imported by any board file and
    stays app-only; no board callsite exists.
  - Residual recorded: helper prop threading is mechanical but touches many
    callsites; any helper not yet given `mobile?` keeps `windowSize()`
    (a narrow pane in a wide pointer window then keeps pointer sizing for that
    helper), and this is listed in B3 evidence as a per-helper coverage row.
- `density`: runtime `density()` (`comfortable` default). In compact density
  the board chrome spacing narrows (header vertical padding, tab/row/filter
  gaps, empty-state padding) through runtime reads; content, labels, states
  and task data are unchanged. App runtime comfortable = today's layout.
- `theme`: `setColorScheme(props.theme)` only when provided (ChatView
  pattern), no scheme change when omitted.
- Slots: `slots.header`/`slots.footer` bands; `slots.empty` only the default
  zero-row queue empty branch (`queue.tsx:879-892`), not the filtered
  (`862-878`), archived (`825-841`), no-channel (`794-824`) or project
  (`842-861`) branches. Loading/error/permission/stale faces are unchanged.
  Void confirmed `slots.empty` (2026-12-21) for host-themed no-task/no-channel
  guidance; B0 reserves the `task-missing` face for a later slice (`B3`
  decides), and B0/B3 wire `slots.empty` only into the default zero-row queue
  empty branch.

## 9. Same-engine Chat + Board

- Independent seams: `chatViewRuntime` (`embed/runtime.ts:150-158`) and
  `boardViewRuntime` (`embed/board-runtime.ts`); `KeelHarnessChatView` sets
  only the chat slot (`chat-view.tsx:136`), `KeelHarnessBoardView` sets only
  the board slot. Neither clears the other (each cleanup checks identity).
- Independent transports: ChatView calls `store.installChatTransport`
  (`chat-view.tsx:161`, `store.ts:3542-3596`); BoardView calls
  `store.installBoardTransport` (§4.1), which uses `boardStore.setTransport`
  and never touches `store.http`/`store.client`, ChatView's install
  generations, `installUnauthorized` or `store.auth`.
- Shared module state per engine: `boardStore`, `state.ts`, `permissions`
  singleton; one ChatView + one BoardView supported; two same-kind views
  unsupported (document in both docs).
- Key isolation: §7 focus-scoped board keys; both mounted side by side in the
  TUI harness (`chat-board` scenario).
- Engine permissions: both views share the engine's effective permission set
  from the board transport's whoami (§4.1 caveat).

## 10. Slices and file lists

Each slice is a separate PR; this planning change implements none.

### B0 — Contract, runtime seam, transport/permission bootstrap (no UI change)

- Files: `web/src/embed/board-contract.ts`; `web/src/embed/board-runtime.ts`
  (runtime interface/readers incl. `channel`, `slots`, `projectFilter`,
  `measuresView`, `setMeasuredWidth`, app-default fallbacks);
  `web/src/data/store.ts` (`installBoardTransport`,
  `uninstallBoardTransport`, phase/error signals, generation fence, whoami
  through dedicated client, no `installUnauthorized` wiring);
  `web/src/embed/board-runtime.test.ts`; `web/src/data/board-transport.test.ts`.
- Acceptance: injected origin/fetch hits whoami + `/v1/board/*`; permissions
  applied; whoami failure fail-closed and phase `"error"`; board 401 does not
  touch `store.auth`/session identity (sibling ChatView unaffected);
  `uninstallBoardTransport` clears phase/error/generation, resets store,
  detaches transport; no fallback to `store.boardApi()`; `queryChange`
  notifies only; no route writes; `nsh check`; focused headless tests;
  existing board/chat suites untouched; `git diff --check`.

### B1 — `BoardSurface` extraction, `BoardPage` adapter, minimal embed

- Files: `web/src/screens/board/surface.tsx` (`BoardSurface({view: BoardView,
  taskId})`; moves `BoardContent`, header, tabs, notices, gates and deny faces
  `MigrationPage`/`NotFoundPage`/`DisabledPage`/`QuietBoardPermission`, sheets,
  `TaskDialogs`; runtime readers; `onLayout` measure; focus root; reset UI on
  mount/unmount); `web/src/screens/board/page.tsx` (route adapter + Project
  effect + app runtime install/clear + `GonePage` unchanged);
  `web/src/screens/board/runtime.ts` (app runtime + app-default mapping);
  `web/src/screens/books/common.tsx` (`PagePermission.onBack` seam, mobile
  props per §8); `web/src/screens/board/permission.tsx` (`BoardPermission`
  passes `onBack`/`mobile`); `web/src/embed/board-view.tsx` (bootstrap gate
  idle/loading/ready/error + transport install/uninstall + runtime + prop-driven
  boardStore effects per §5.3); B1 tests: `web/src/embed/board-view.store.test.tsx`
  (headless store effects) and `web/src/embed/board-view.smoke.{harness,tui.test}.tsx`
  (embed smoke); the embedded faces' copy in `web/locales/{en,zh-CN}.json`
  (`board.embed.*`).
- Acceptance: app board behavior unchanged —
  `board.tui.test.tsx` (45), `board.web.test.tsx` (15, browser target),
  `board.i18n.test.tsx` (5) pass; `web-tests-shards --check`; embed smoke
  queue-only; headless boardStore effect test with fake dedicated client;
  `nsh check`. B1 evidence (2026-12-24): 45/45 TUI, 5/5 i18n, 14/15 web —
  `WEB: 390 claimed 任务…折叠以下的复制链接滚动后完整可见` fails by the same
  1px `clipped` flag on pristine `origin/main` `8d1056988` (pre-existing, not
  caused by B1).

### B2 — Queue store decoupling and query/navigation runtime

- Files: `web/src/screens/board/queue.tsx` (`applyBoardQuery` channel pin +
  `boardViewQueryChange`; filters close; workspace exits; `BoardViewEscape`
  app-only via runtime view/navigate; channel switcher hidden when pinned;
  project gating via `boardViewProjectFilter()`; `QueueEmpty` slot/empty and
  write gates); `web/src/data/board.ts` (`setActiveChannel` and archive
  auto-clear stop writing URL); `web/src/screens/board/surface.tsx` (query
  observation → `boardViewQueryChange`; runtime navigation; slots);
  `web/src/screens/board/sync.tsx`/`automation.tsx` (runtime open-task/view
  nav, `boardViewMobile`); `web/src/data/board.test.ts` (routeSearch assertion
  moved); `web/src/screens/board/runtime.test.ts`.
- Acceptance: no `store.*` in `queue.tsx`/`surface.tsx`/`task.tsx`/`sync.tsx`/
  `automation.tsx`; app URL filter/escape/project behavior identical;
  pinned-channel tests (`channel` wins, clear-all keeps pinned, switcher
  hidden); embed writes no route; `nsh check`.

### B3 — Task, keymaps, dialogs, read-only/visibility/layout/theme/density/slots

- Files: `web/src/screens/board/task.tsx` (remove unused `store`; readOnly
  gates on composer/actions/card; `twoPane` runtime; `TaskDialogs` structural
  write-kind gate; `ShortcutHelp` readOnly rows; `mod+enter` only in composer;
  `mobile` helper args); `web/src/screens/board/surface.tsx` (page keymaps +
  escape precedence, focus guard, visibility gates (`header`/`filters` and
  embed never management/new-task/channel sheets), `slots`, density, theme,
  width measure); `web/src/screens/board/queue.tsx` (queue key focus guard,
  new-task/channel manage visibility, empty slot, mobile/density args);
  `web/src/screens/board/page.tsx`/`sync.tsx`/`automation.tsx`/`permission.tsx`
  (`boardViewMobile` args, runtime nav); `web/src/embed/board-view.tsx`
  (final props `view/taskId/channel/initialQuery/layout/theme/density/readOnly/
  visibility/slots` + intents; `view="task"` → `BoardSurface view="queue"
  taskId`; missing-task face).
- Acceptance: TUI matrix (design §11.1) incl. readOnly zero writes, write
  dialog guard after readOnly transition, missing board.read → DeniedGate,
  server 403 → `BoardPermission`, board 401 → error face without session
  change, no-transport face, escape precedence, channel pin, slots, density,
  theme, layout/narrow-pane, initialQuery applied-once, visibility header/
  filters, onQueryChange, task-missing, writable, chat+board dual mount with
  key isolation and transport separation; app key/layout parity at
  390/1280/1440; `board.tui.test.tsx`, `board.web.test.tsx`;
  `nsh check`.

### B4 — Harness, tests, docs, script-generated evidence

- Files: `web/src/embed/board-view.harness.tsx` (scenarios per §11.1;
  launch params + `?scenario=` static mode; injected fetch/baseUrl answers
  whoami + `/v1/board/*`; event log text rows; chat+board dual mode; 390/1280/
  1440 and 600px-pane-in-1440-window); `web/src/embed/board-view.tui.test.tsx`;
  `scripts/web-tests-shards.json` (new test paths via auto rule/`--generate`);
  `docs/EMBEDDING-BOARD-VIEW.md` (new); `docs/EMBEDDING-CHAT-VIEW.md`
  (cross-reference + same-engine note + engine permissions caveat);
  `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/evidence/<date>-board-view/`
  (`capture.mjs`, `report.json`, `report.html`, `shots/`).
- Acceptance: evidence matrix §11.3, `UNCOVERED=0`, full affected TUI suite
  green, cleanup verified.

## 11. Tests and evidence contract (final slice)

### 11.1 TUI fixture harness scenarios (`board-view.harness.tsx`)

| Scenario | Expected |
|---|---|
| `queue` | header, live badge, tabs, filters, rows from injected transport; `board-view-loading` appears first then content; injected baseUrl sees `/v1/auth/whoami`, `/v1/board/me|channels|actors|tasks|events` |
| `task` | `taskId` opens thread; root/replies; `onOpenTask`/`onBack`; no queue mutation |
| `task-missing` | `view="task"` without `taskId` → `board-view-task-missing`; no thread fetch |
| `channel` | `channel="tasks/777"` pinned in `/v1/board/tasks?channel=...`; channel switcher hidden; clear-all keeps the pinned channel; `initialQuery.channel` overridden |
| `initial-query` | `initialQuery` (`state:"all"`, `labelKey`, `archived`) applied once after open; later filter change wins; re-render with same props does not reapply; `initialQuery.project` ignored (`project:""`) |
| `readonly` (default) | no `board-reply-input`, no `board-action-*`, no `board-new-task`, no channel manage, no sync/automation tabs; task opening/filters work; zero board write requests; write dialog kind cannot render even if state seeded |
| `writable` (`readOnly: false`) | reply/claim posts to injected origin and updates row (proves opt-in path) |
| `empty` | readable channels, zero rows → default empty face; with `slots.empty` the slot replaces only the default branch (`board-queue-empty`), not filtered/archived/no-channel/project branches |
| `error` | queue 500 → error face with request id + retry |
| `board-401` | board read 401 → board error/auth face; `store.auth()` unchanged; sibling ChatView still renders |
| `permission-server-403` | whoami holds `board.read`, queue read 403 → `board-permission` naming `board.read` (`BoardPhaseGate`) |
| `missing-board-read` | whoami lacks `board.read` → `DeniedGate` (`MigrationPage` when `task.read`, else `NotFoundPage`), not `board-permission` |
| `whoami-error` | whoami network/5xx → `board-view-error` with retry; no board read; recovery retries install; permissions fail closed |
| `no-transport` | no `data.transport` (or phase `"idle"`) → `board-view-no-transport`; no fetch; no host-origin fallback |
| `loading` | reads pending → skeleton/loading face |
| `no-nav` | no handlers: row press, workspace CTA, back → no-op; `store.route()` unchanged and no event log |
| `nav` | handlers log `task:<id>`, `back`, `workspace`, `query:<search>`; `onQueryChange` fires; no `store.route*` mutation; both `onOpenTask`/`onBack` and `onNavigate` run when both supplied |
| `visibility` | `visibility.header:false` hides header/tabs; `filters:false` hides state tabs/filter entry |
| `slots` | `slots.header`/`slots.footer` bands render; `slots.empty` replaces default empty |
| `theme` | `theme="dark"` sets the NSH scheme; omitted leaves it untouched |
| `density` | `density="compact"` narrows chrome spacing; labels/rows/content identical |
| `layout` | `layout="compact"` on wide viewport → compact; `"wide"` on narrow → wide; `"auto"` uses measured width; 600px pane in 1440 window renders compact single-pane with no clipping |
| `chat-board` | one engine mounts `KeelHarnessChatView sessionId` + `KeelHarnessBoardView taskId` with distinct baseUrls; both render; whoami hits only the board baseUrl; chat baseUrl never sees `/v1/board/*`; board baseUrl never sees session/chat paths; pressing `j` in chat leaves board cursor; Enter in board does not answer chat decision; escape in chat does not call board back; board escape in task emits `back` not `view` |

### 11.2 Headless / unit tests

- `web/src/embed/board-runtime.test.ts`: defaults (readOnly true; header/
  filters true; newTask/channelAdmin/sync/automation false), alias callbacks
  (both run, handler throw swallowed), layout readers (auto/compact/wide,
  measured-width fallback), `channel` precedence, `view` defaults, slots
  accessor, `queryChange` notification only.
- `web/src/data/board-transport.test.ts`: dedicated `KeelHttp` with injected
  `baseUrl`/`fetch`; whoami applied; permissions fail-closed; generation drops
  stale answers; `boardStore.api()` returns attached; ChatView transport
  untouched; `installUnauthorized` never called (`store.auth` unchanged on
  board 401); `uninstallBoardTransport` clears phase/error/generation and
  detaches; no `store.boardApi()` fallback when no transport.
- `web/src/screens/board/runtime.test.ts`: app runtime maps intents to
  `openBoardTask/closeBoardTask/openChapter/openBoard/setBoardSearch`;
  `queryChange` writes only when search differs; window layout readers keep
  767/1180; app `projectFilter()` true; app-default readers (no runtime)
  equal the app mappings.
- `web/src/embed/board-view.store.test.ts` (new, headless): prop-driven
  effects — open/query/channel/task/unmount; `initialQuery` applied once;
  channel pin; view/task mapping to `BoardSurface`; reset UI on unmount.
- Existing retained: `board.tui.test.tsx` (45), `board.web.test.tsx` (15,
  browser only), `board.i18n.test.tsx` (5), `board.test.ts` (routeSearch
  assertion moved), `board-sse.test.ts`, `chat-view.tui.test.tsx` (14),
  `runtime.test.ts` (5), `work-navigation` tests.

### 11.3 Visual evidence (script-generated, before/after)

- `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/evidence/<date>-board-view/capture.mjs`:
  builds before = `origin/main` `82616bbc` and after = implementation commit
  via `nsh package --target web` on the product app (`?fixture=1`) and the
  static board-view harness; drives headless Chrome over CDP; writes
  `report.json`, `report.html`, `shots/`; every screenshot hash/geometry/row
  is produced by the script (no hand-written report).
- Matrix: 390×844, 1280×900, 1440×900 × light/dark; surfaces: `/board` queue
  and task (before/after app parity, incl. sync/automation), embed queue,
  embed task, channel-pinned, read-only, writable, empty, error,
  `board-401`, `permission-server-403`, `missing-board-read`, `whoami-error`,
  `no-transport`, `task-missing`, chat+board dual column, 600px pane in 1440
  window; each changed file gets a before/after pair or one of the three
  explicit exemptions defined by the tracked evidence scripts
  (`web/scripts/work-ia-evidence.mjs:448-473` and
  `openspec/changes/keel-ui-sg-as-is/evidence/2026-12-19-sg-v1.5.3/normalize.mjs:16-17,125-126`:
  type 1 test/tool/config/documentation, type 2 comment-only with diff proof,
  type 3 unreachable/deleted); `UNCOVERED=0`; cleanup verified (browser/server
  closed, port released).

## 12. Out of scope / later

- Management faces in the embed (sync, automation, channel admin/create,
  new-task sheet) — later slice; first slice read-only queue+task canvas.
- Write intents (`onTaskAction`/`onReply`) and host-owned task dialogs —
  later slice; first slice reads only, `readOnly: false` writes through the
  injected transport.
- Task-workspace binding API (`#551`) and `tasks/<taskId>` channel creation —
  separate change; BoardView only filters by the `channel` prop.
- Multiple BoardViews or ChatViews per NSH engine.
- Project filter inside the embed first slice (the `BoardPage` adapter keeps
  the Project effect; embed `projectFilter()` is false, `project` forced
  `""`, `initialQuery.project` ignored).
- Native host packaging/window/auth verification (Void verifies its host;
  Keel proves the TUI fixture harness + web package only).
- Kit/common helpers not yet given a `mobile?` prop keep `windowSize()`
  (recorded per-helper in B3 evidence; no clipping).
- App-side non-board screens (workspace header/sidebar) unchanged; `GonePage`
  remains the app-only retired face in `page.tsx`; `BoardPage` keeps its route
  and Project effects.

## 13. Resolved decisions and remaining confirmation

Resolved in this plan (per Void's confirmed props and source behavior):

1. `view` omitted + `taskId` ⇒ task; `view="task"` without `taskId` ⇒
   `board-view-task-missing`, no network; `view="queue"` ignores `taskId`.
2. `readOnly` defaults `true` (Void confirmed read-only canvas; opt-in
   `readOnly:false` for task writes).
3. `onOpenTask`/`onBack` remain accepted aliases of `onNavigate` kinds `task`/
   `back`; both handlers run when both supplied (Void confirmed both names);
   no handler = no-op; throwing handlers swallowed.
4. `channel` pins the queue channel filter, hides the switcher, forces the
   pinned value through clear-all/reset; `initialQuery.channel` loses.
5. Missing `board.read` ⇒ existing `DeniedGate` (migration/not-found);
   `BoardPermission` naming `board.read` only on server 403 after
   `board.read` holds; whoami failure ⇒ embed error+retry face; no transport ⇒
   `board-view-no-transport`.
6. Board 401 stays board-local (no `installUnauthorized`, no `store.auth`
   change, no `resetPermissions`).
7. `BoardSurface` takes `{ view: BoardView("queue"|"sync"|"automation"),
   taskId }`; embed `view="task"` maps to `view="queue"` + `taskId`.
8. Embed management faces are never rendered in the first slice regardless of
   `visibility`; app runtime renders them.

Resolved after Void confirmed `slots.empty` (2026-12-21): `slots.empty` is
required for host-themed empty/no-task guidance. The B0 contract reserves the
`task-missing` face (`view="task"` without `taskId`) as an optional extension
(plan default: `slots.empty` replaces only the default zero-row queue empty
face; `B3` decides whether `task-missing` also consumes it), and B0/B3 wire it
only into the default zero-row queue empty branch.

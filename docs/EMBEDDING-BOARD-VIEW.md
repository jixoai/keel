# Embedding the Keel board view

`KeelHarnessBoardView` renders one task queue and task thread as a native NSH
component (change `keel-embeddable-board-view`). A downstream app that compiles
Keel source imports it and mounts it in any native view — for example a
Void-style task panel — without a webview, `nsh-web` embedding or an iframe.

The component is the app's own board surface: the queue, task thread, dialogs,
permission faces and read-only gates are `BoardSurface` (`web/src/screens/board/surface.tsx`),
the same tree the Keel `/board` route renders through `BoardPage`
(`web/src/screens/board/page.tsx`). There is one board implementation.

## Import

```tsx
import { KeelHarnessBoardView } from "../../keel/web/src/embed/board-view";
import type {
  BoardViewDataOptions,
  BoardViewDensity,
  BoardViewFace,
  BoardViewLayout,
  BoardViewNavigationIntent,
  BoardViewSlots,
  BoardViewTheme,
  BoardViewTransport,
  BoardViewVisibility,
  KeelHarnessBoardViewProps,
} from "../../keel/web/src/embed/board-contract";
```

The exact relative path depends on where Keel source sits in the host tree. The
host compiles TSX with NSH and links the same `nsh` runtime version the Keel
client pins (`nsh 0.11.0`, pinned by `.github/workflows/ci.yml` `version:
v0.11.0`; the `nsh-extra` 0.11.0 module is pinned in `web/nsh.lock`); the
component draws only native NSH views and the project kit.

## Minimal embed

```tsx
<KeelHarnessBoardView
  view="queue"
  data={{ transport: { baseUrl: "https://keel.internal:8443", fetch } }}
/>
```

`readOnly` defaults to **true** (the queue + task read-only canvas). Without
`data.transport` the component shows the designed no-transport face and issues
no request; it never falls back to the host page origin or the app's own
client.

## Props

| Prop | Type | Default | Meaning |
| --- | --- | --- | --- |
| `view` | `"queue" \| "task"` | `task` when `taskId` is set, else `queue` | Face to render. `view="queue"` ignores a `taskId`; `view="task"` without `taskId` shows the task-missing face and issues no thread read. |
| `taskId` | `string` | — | Task thread to open when the face is `task`. |
| `channel` | `string` | — | Pins the queue channel filter. The channel switcher is hidden, clear-all/reset keep the pin, and it wins over `initialQuery.channel`. |
| `initialQuery` | `Partial<BoardQuery>` | — | Applied once after the board opens; `channel` wins and `project` is forced empty (ignored). Re-renders with the same props do not reapply it. |
| `data` | `{ transport?: { baseUrl?: string; fetch?: FetchLike } }` | — | The injected board origin/fetch. Absent → no-transport face, zero requests, no fallback. |
| `layout` | `"auto" \| "wide" \| "compact"` | `"auto"` | `auto` measures the view itself (a pane inside a wider window); `wide`/`compact` force the desktop/compact layout. |
| `theme` | `"light" \| "dark" \| "system"` | omitted (host scheme stands) | Calls NSH `setColorScheme` only when provided. |
| `density` | `"comfortable" \| "compact"` | `"comfortable"` | Compact narrows chrome spacing; labels, rows and content stay identical. |
| `readOnly` | `boolean` | `true` | `true` hides the reply composer, task action buttons, new-task entry and write dialogs; reads, task opening, filters and navigation stay usable. `false` restores task writes through the injected transport. |
| `visibility` | `BoardViewVisibility` | `header`/`filters` true; management keys false | `header: false` hides the header band and its tabs; `filters: false` hides the state tabs and filter entry. `newTask`, `channelAdmin`, `sync` and `automation` never render in the embed regardless of the value. |
| `slots` | `BoardViewSlots` | — | `header` / `footer` host bands inside the view; `empty` replaces only the default zero-row queue empty face (not the filtered/archived/no-channel/project branches). |
| `onOpenTask` | `(taskId: string) => void` | — | Alias of `onNavigate({ kind: "task", taskId })`. |
| `onBack` | `() => void` | — | Alias of `onNavigate({ kind: "back" })`. |
| `onNavigate` | `(intent: BoardViewNavigationIntent) => void` | — | Navigation intent. The view never navigates by itself. |
| `onQueryChange` | `(query: BoardQuery) => void` | — | Notification when the queue query changes; the embed writes no URL and no route. |

The contract types live in `web/src/embed/board-contract.ts`. `onOpenTask` and
`onBack` are aliases: when both an alias and `onNavigate` are supplied both run;
a missing handler is a no-op; a throwing handler is swallowed. There is no
"handled" return value for board navigation.

## Transport and authentication

The data source is the Keel Harness API through the dedicated transport:

```tsx
<KeelHarnessBoardView
  view="queue"
  data={{
    transport: {
      baseUrl: "https://keel.internal:8443",
      fetch: (input, init) => fetch(input, { ...init, credentials: "include" }),
    },
  }}
/>
```

- **Whoami bootstrap.** On mount (or when `data.transport` changes) the view
  calls `store.installBoardTransport({ baseUrl, fetch })`, which builds a
  dedicated `KeelHttp(baseUrl, fetch, { ambientToken: false })`, attaches it to
  `boardStore` only, and reads `/v1/auth/whoami` through that client. On success
  the identity and effective permissions apply; on failure the component fails
  closed (`resetPermissions()`) and shows the `board-view-error` face with
  Retry (no board read is issued). Retry installs the transport again.
- **Bootstrap faces.** No `data.transport` or phase `"idle"` →
  `board-view-no-transport`; `"loading"` → `board-view-loading`; `"error"` →
  `board-view-error` + Retry; `"ready"` → the board surface.
- **The dedicated client is not the chat transport.** `installBoardTransport`
  never assigns `store.http`/`store.client`, never touches ChatView's
  transport generations or session epoch, and never wires
  `installUnauthorized`. Every `/v1/board/*` read, write and SSE stream plus the
  bootstrap whoami go through the injected origin/fetch only. The client opts
  out of the app's ambient session bearer (`ambientToken: false`), so the
  host's `fetch` is the credential source.
- **Board-local 401.** A 401 on a board read is the board's own error/auth
  face (`board-queue-error` with the re-login sentence and retry). `store.auth`,
  the identity and a sibling ChatView's session are untouched; `resetPermissions()`
  is not called on a board 401 (only on a whoami failure while bootstrapping).
- **Permission faces** are the app's existing chain, unchanged in both hosts:
  whoami succeeds but lacks `board.read` → the `DeniedGate` chain (migration
  page when `task.read` holds, else the not-found page), never the
  `board-permission` card. Whoami holds `board.read` and the server answers 403
  to the queue/channel read → `board-permission` naming `board.read`.
- **Engine permissions caveat.** `web/src/data/permissions.ts` is a module
  singleton: in one engine with Chat + Board, the board's whoami answer is the
  engine's effective permission set. ChatView's `installChatTransport` never
  reads whoami; ChatView consults the engine's effective permission set where
  it gates affordances (for example `session.freeze` in
  `web/src/screens/session-freeze.tsx`), while the decision skip/batch gates
  use the deployment capability gate (`web/src/data/capabilities.ts`). On
  whoami success/failure the same account's permissions apply to both views; a
  host passing two different origins must ensure they represent the same
  account.

The host owns authentication. Keel does not issue a login flow inside the
component; an unauthenticated transport surfaces as the board's own error/auth
face or the permission chain above.

## Navigation is an event

The component never navigates by itself. It emits intents and the host decides:

```tsx
const navigate = (intent: BoardViewNavigationIntent) => {
  switch (intent.kind) {
    case "task": openTaskWindow(intent.taskId); break;
    case "back": closeTaskWindow(); break;
    case "workspace": openWorkspace(); break;
    case "queue": openQueueWindow(); break;
    case "view": openBoardView(intent.view); break;
  }
};

<KeelHarnessBoardView
  view="task"
  taskId={taskId}
  data={{ transport }}
  onOpenTask={(id) => openTaskWindow(id)}
  onBack={() => closeTaskWindow()}
  onNavigate={navigate}
  onQueryChange={(query) => rememberFilter(query)}
/>
```

If `onNavigate`/`onOpenTask`/`onBack` are omitted, every navigation entry is a
no-op and the surface stays put. The embed writes no route and reads no route:
`store.route()`, `store.routeBoardView()`, `store.routeObjectId()` and
`store.routeSearch()` are unchanged by anything the embed does. Queue keyboard
keys (`j`/`k`, `/`, `[`/`]`, digits, Escape) fire only while the board surface
owns focus, so a sibling ChatView keeps its own keys; in a task view Escape
emits `back` (not a management-view queue switch).

## Read-only and writes

- Default `readOnly: true` is the read-only canvas: no reply composer, no task
  action buttons, no new-task entry, no channel management, no sync/automation
  tabs; zero board write requests. Opening tasks, filters, query events and
  navigation work. A write dialog kind cannot render while read-only, even if
  UI state was seeded.
- `readOnly: false` is the explicit opt-in: task writes render under
  `can("board.write")` and the server's `moves` contract, and post through the
  injected transport. Management faces (new task, channel admin, sync,
  automation) remain out of the embed regardless of `visibility`.
- Write intents (`onTaskAction`/`onReply`) are not part of the first slice; a
  host wanting its own write UI keeps `readOnly: true` and opens its own dialog
  from `onOpenTask`.

## Slots, layout, density, theme

- `slots.header` / `slots.footer` are bands inside the view above/below the
  board content. `slots.empty` replaces only the default zero-row queue empty
  face (`board-queue-empty`); the filtered, archived, no-channel, project,
  loading, error and permission faces keep their own copy. The task-missing
  face keeps its own designed face.
- `layout="auto"` measures the view itself (`onLayout`) and falls back to the
  window width before the first layout. `layout="compact"` forces the mobile
  single-column layout; `layout="wide"` forces the two-pane desktop layout.
  A 600px pane inside a 1440px window renders the compact single-column task
  page with no clipping.
- `density="compact"` narrows the board chrome spacing only, at these
  `boardViewDensity()` sites: `surface.tsx:1343` (slot-header paddingTop),
  `surface.tsx:1356` (content paddingTop), `surface.tsx:1359` (content gap),
  `queue.tsx:187` (state-chips paddingTop), `queue.tsx:217` (filter-button
  wrapper paddingTop) and `queue.tsx:1165` (keyboard-hint paddingTop). Labels,
  rows and content are identical.
- `theme` calls NSH `setColorScheme` only when provided; omitted, the host's
  scheme stands (including host-side switches).

## Slices and scope

The change landed in slices B0–B4:

- **B0** contract (`board-contract.ts`), runtime seam (`board-runtime.ts`), and
  `store.installBoardTransport`/`uninstallBoardTransport` with the whoami
  bootstrap and permission handoff.
- **B1** `BoardSurface` extraction, the `BoardPage` route adapter, `common.tsx`
  `mobile?` seams, and the minimal `KeelHarnessBoardView`.
- **B2** queue store decoupling into runtime navigation and query
  notifications (`boardViewQueryChange`).
- **B3** task read-only gates, keymaps/escape precedence, visibility, slots,
  layout/theme/density, and the final props surface.
- **B4** the TUI fixture harness (`web/src/embed/board-view.harness.tsx`) and
  its top-level evidence entry (`web/board-view-harness.tsx`), the TUI matrix
  (`board-view.tui.test.tsx`), this guide and the script-generated evidence
  under `openspec/changes/archive/2026-12-25-keel-embeddable-board-view/evidence/`. The existing
  B1 headless store suite (`board-view.store.test.tsx`) is exercised as-is.

The first slice is queue + task read-only canvas (or opt-in task writes);
management faces, write intents, task-workspace binding and multiple BoardViews
per engine are out of scope for now.

## Same-engine Chat + Board

- **One ChatView + one BoardView per NSH engine** is supported. Their runtime
  seams are separate slots: `chatViewRuntime` (`web/src/embed/runtime.ts`) and
  `boardViewRuntime` (`web/src/embed/board-runtime.ts`). Neither clears the
  other on cleanup.
- Each view has an independent transport: ChatView uses
  `store.installChatTransport`, BoardView uses `store.installBoardTransport`.
  With distinct base URLs, the chat origin never sees `/v1/board/*` and the
  board origin never sees session/chat paths; whoami hits the board transport
  only.
- Shared module state per engine: the Keel `store` singleton, `boardStore`,
  the board UI state signals (`web/src/screens/board/state.ts`) and permissions.
  One view of each kind is the supported shape. **Two BoardViews** (or two
  ChatViews) in one engine share that state and are unsupported.
- Key isolation: the board surface binds its queue/surface keys only while it
  owns focus, so typing in the ChatView does not move the board cursor and the
  board's Escape/Enter do not answer the chat's approval card. Escape in a
  board task view emits `back` only.
- Permissions caveat: see the transport section — the board's whoami is the
  engine's effective set.

## Limits and host verification

- Keel's tests cover the component on the Keel host: the TUI fixture harness
  across the §11.1 scenario matrix, headless store/runtime/transport tests and
  a browser-target clipping check (`board-embed.web.test.tsx`). They do not
  prove a downstream app's window management, focus routing, authentication
  store, packaging or platform integration — the downstream app must verify
  those itself (native hosts are not claimed by this change).
- The component is not a whole app: it renders no global navigation, login
  gate, session list, settings or management faces (sync/automation/channel
  admin/new-task). Those are host concerns or later slices.
- The Project filter is app-only: in the embed `projectFilter()` is false,
  `project` is forced empty and `initialQuery.project` is ignored.
- The component draws only native NSH views and the project kit; no webview and
  no DOM dependency.
- Windows hosts are not verified by this change.

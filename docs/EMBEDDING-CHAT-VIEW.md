# Embedding the Keel chat view

`KeelHarnessChatView` renders one session's chat surface as a native NSH
component (change `keel-embeddable-chat-view`). A downstream app that compiles
Keel source imports it and mounts it in any native view — for example a
floating window — without a webview, `nsh-web` embedding or an iframe.

The component is the app's own chat surface: `Conversation`, `TurnRow`,
`ApprovalCard`, `Composer` and `AttachmentRow` are reused, not forked. The Keel
workspace renders the same component with its own navigation sink, so there is
one chat implementation.

## Import

```tsx
import { KeelHarnessChatView } from "../../keel/web/src/embed/chat-view";
import type { ChatViewNavigationIntent } from "../../keel/web/src/embed/contract";
```

The exact relative path depends on where Keel source sits in the host tree. The
host compiles TSX with NSH and links the same `nsh` runtime version the Keel
client pins (`nsh 0.11.0`, pinned by `.github/workflows/ci.yml` `version:
v0.11.0`; the `nsh-extra` 0.11.0 module is pinned in `web/nsh.lock`); the
component draws only native NSH views and the project kit.

## Minimal embed

```tsx
<KeelHarnessChatView sessionId={sessionId} />
```

This draws the main bot conversation, composer and approvals only. It reads no
page route, opens no Keel chapter, and shows no collaboration rail.

## Transport and authentication

The data source is the Keel Harness API. A host can supply its own origin and
`fetch`:

```tsx
<KeelHarnessChatView
  sessionId={sessionId}
  data={{
    transport: {
      baseUrl: "https://keel.internal:8443",
      fetch: (input, init) => fetch(input, { ...init, credentials: "include" }),
    },
  }}
/>
```

The host must provide authentication:

- a shared cookie jar (a native webview/NSURLSession-like store), or
- a `fetch` that adds the deployment's credentials/headers.

Keel does not issue a second login flow inside the component. An unauthenticated
transport surfaces as the store's normal error/empty faces.

Without `data.transport` the component uses the app's own origin resolution
(same-origin page, `KEEL_AGENT_URL`, or the documented loopback default).

## Navigation is an event

The component never navigates by itself. It emits intents and the host decides:

```tsx
const navigate = (intent: ChatViewNavigationIntent) => {
  switch (intent.kind) {
    case "board": openBoardWindow(intent.taskId); break;
    case "settings": openSettingsWindow(); break;
    case "session": openSessionWindow(intent.sessionId); break;
    default: break;
  }
};

<KeelHarnessChatView
  sessionId={sessionId}
  visibility={{ board: true, settings: true }}
  onNavigate={navigate}
/>
```

If `onNavigate` is omitted, every navigation entry is a no-op. A host that has
none of Keel's bot/team/account/board/plugin views can ignore all of them and
the chat keeps rendering. The component does not change the Keel store route.

## Captain-only and full collaboration

- `mode="captain-only"` (default): only the main bot conversation. No team or
  subagent read is issued.
- `mode="collaboration"`: adds a read-only collaboration rail with the
  session's member task cards (`GET /v1/sessions/{id}/team-tasks`) and subagent
  records (`GET /v1/subagents`). Selecting a row emits
  `onNavigate({ kind: "session", sessionId })`.
- `visibility.team` / `visibility.subagents` switch the rail's sections
  independently. The rail needs at least 720px of view width; a narrower host
  can supply `slots.collaboration` with its own face.

## Composer, read-only and presentation

```tsx
<KeelHarnessChatView
  sessionId={sessionId}
  readOnly={false}
  composer={{ send: true, queue: true, guide: true, stop: true, attachments: true }}
  initialScroll="bottom"
  layout="auto"            // measures the view, not the window
  density="comfortable"
  theme="dark"             // optional; omit to inherit the host's scheme
  capabilities={{ openExternal: (url) => hostOpen(url), plugins: true }}
/>
```

- `readOnly` hides the composer and locks approval options; history, approvals
  and errors stay readable.
- `initialScroll`: `saved` (the Keel per-session memory), `bottom`, `top`, or
  `{ offset }`. It applies once when the session first lands.
- `theme` calls NSH's color scheme; omit it when the host already themed the
  engine.
- `capabilities.openExternal` intercepts attachment downloads/external links;
  without it the component uses NSH `openUrl`.
- `capabilities.plugins: false` hides plugin contributions from the transcript.

## Events

| Event | Shape | Handled/default |
| --- | --- | --- |
| `onNavigate` | `{ kind: "session" \| "bot" \| "team" \| "account" \| "settings" \| "board" \| "plugin", ... }` | notification only; no handler = no-op |
| `onOpenExternal` | `url` | `false` reports not opened; no handler uses NSH `openUrl` |
| `onDecision` / `onApproval` | `{ sessionId, decisionId, optionId, question, questionId?, skipped? }` | `true` = host answered; otherwise Keel writes the answer (multi-question `questionId` and `skip` included) |
| `onSend` | `{ sessionId, text, delivery, attachmentCount, mentions }` | `true` = host sent; otherwise Keel's store sends |
| `onStop` | `{ sessionId }` | `true` = host stopped; otherwise Keel's store stops |
| `onError` | `{ sessionId, phase, message, retryable? }` | notification |
| `onSessionChange` | `sessionId \| null` | notification |
| `onMention` | `{ sessionId, text, mentions }` | notification at send time |

`onDecision` and `onApproval` are aliases: when both are provided both are
called, and either returning `true` means the host handled the answer.

## Slots

`slots.header`, `slots.footer`, `slots.empty`, `slots.composerBanner` and
`slots.collaboration` accept host-owned elements. Slots never change the chat
data; they replace a face (greeting, rail) or add a host band.

## Same-engine board view

The queue/task board is a sibling embeddable component,
`KeelHarnessBoardView` (change `keel-embeddable-board-view`); its import,
props, transport/whoami bootstrap, navigation events, read-only/write rules
and limits are in [EMBEDDING-BOARD-VIEW.md](EMBEDDING-BOARD-VIEW.md).

One ChatView plus one BoardView in the same NSH engine is supported: the two
runtime seams (`chatViewRuntime` and `boardViewRuntime`) and the two transports
(`store.installChatTransport` vs `store.installBoardTransport`) stay
independent, and neither view clears the other on cleanup. They share the
engine's Keel store, board UI state and **permissions**: the board transport's
whoami answer is the engine's effective permission set, so two different
origins must represent the same account. One view of each kind per engine; two
ChatViews or two BoardViews in one engine are unsupported.

## Scope and limits

- **One ChatView per NSH engine.** An embedded NSH view is its own engine; the
  view uses the engine's Keel store singleton. Two ChatViews in one engine
  share the store and are unsupported. Two embedded views in two engines are
  independent.
- The app's plugin inventory is boot-time state. A host that never installs the
  plugin runtime simply has no plugin contributions.
- The component is not a whole app: it renders no session list, login gate,
  settings page, bot/team/account page or status pane. Those are navigation
  intents or host slots.
- The collaboration rail is a side pane, not a drawer; below 720px it is
  omitted. Use `slots.collaboration` for a phone-width design.
- Keel's tests cover the component on the Keel host (TUI fixture). They do not
  prove a downstream app's windowing, focus, authentication, packaging or
  platform integration; the downstream app must verify those itself.

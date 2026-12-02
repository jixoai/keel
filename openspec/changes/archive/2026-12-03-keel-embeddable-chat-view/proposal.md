# Proposal: keel-embeddable-chat-view

## Why

A downstream native app that compiles Keel source needs one session's chat
surface inside its own native view (for example a floating window). It must not
use a webview, `nsh-web` embedding, or an iframe: it links Keel and renders a
native NSH component.

Today the chat surface is a route-owned screen. `App.tsx` picks the shell,
`Conversation` reads the app-wide store singleton, the composer and message
rows open Keel chapters directly, and the workspace header/sidebar/status pane
belong to the app shell. A downstream host cannot render that surface without
also owning Keel's router, chapters and shell.

At the same time Keel must keep one chat implementation. The extraction must
reuse `web/src/screens/conversation.tsx`, `messages.tsx`, `composer.tsx`,
`attachment-row.tsx` and the approval card; it must not fork a second
conversation renderer.

## What Changes

### 1. `KeelHarnessChatView` — the public component

Add `web/src/embed/chat-view.tsx` exporting `KeelHarnessChatView`, plus its
public contract in `web/src/embed/contract.ts` and the runtime seam in
`web/src/embed/runtime.ts`.

The component renders one session's chat surface natively:

- the existing conversation column, list, turn rows, tool cards, approval
  cards and composer dock;
- an optional collaboration rail (team task cards and subagent records) in
  full-collaboration mode;
- an optional slim navigation row for board / plugins / settings / account /
  bot / team, only when the host opts in;
- optional host slots for a header, footer, empty state, composer banner and a
  full replacement of the collaboration rail.

### 2. Props

The contract covers:

- **scope/data**: `sessionId` (the session scope), `data.transport`
  (`baseUrl` + injectable `fetch`) for a host-owned Keel Harness API origin,
  and optional `onStoreReady` for a host that already owns a store.
- **mode**: `captain-only` (default) or `collaboration`.
- **visibility**: `subagents`, `team`, `board`, `plugins`, `settings`,
  `account`, `bot`. Every navigation/collaboration entry defaults to off so a
  bare component has no Keel-specific chrome; plugin *contributions* stay on
  by default (they belong to the transcript), and `capabilities.plugins: false`
  hides them.
- **composer**: `enabled`, `send`, `queue`, `guide`, `stop`, `attachments`,
  `placeholder`.
- **presentation**: `layout` (`auto` / `wide` / `compact`), `theme`
  (`light` / `dark` / `system`), `density`, `readOnly`, `initialScroll`
  (`saved` / `bottom` / `top` / `{ offset }`).
- **host capabilities**: `openExternal` (default NSH `openUrl`) and
  `plugins` (whether plugin contributions may draw).
- **slots**: `header`, `footer`, `empty`, `composerBanner`,
  `collaboration`.

### 3. Events

The component emits typed events and never routes by itself:

- `onNavigate(intent)` — `session` / `bot` / `team` / `account` / `settings` /
  `board` / `plugin`, with optional object ids. No handler means a no-op: a
  host that lacks those Keel views is never dragged into them.
- `onOpenExternal(url)` — attachment downloads and external links.
- `onDecision` / `onApproval` — an approval option was chosen. A `true`
  return means the host handled it; otherwise the Keel store answers.
- `onSend` / `onStop` — with the same handled/default rule.
- `onError` — turn errors, send/stop failures, connection failures.
- `onSessionChange(sessionId | null)`.
- `onMention({ text, mentions })` — extracted when a send is attempted.

### 4. Captain-only and full collaboration

`mode="captain-only"` renders only the main bot conversation: no team cards,
no subagent records, no collaboration queries. `mode="collaboration"` reads
`GET /v1/sessions/{id}/team-tasks` and `GET /v1/subagents` for the session and
draws the rail, still honoring the per-surface `visibility` flags. Hiding
collaboration never hides the conversation, composer, approvals or errors.

### 5. Keel host stays the default

`App.tsx` renders `KeelHarnessChatView` in the workspace's main slot with
`onNavigate` wired to the existing store routes. All visibility entries stay
off, the collaboration rail stays off (captain-only), and the app shell keeps
its header, sidebar and status pane. The current Keel behavior is unchanged.

### 6. Host-agnostic boundaries

- No `window.location`, `history`, `URLSearchParams` or Keel route reads in the
  component. Navigation is the host callback.
- No webview, iframe or `nsh-web`; the view hierarchy is native NSH views from
  `nsh` and the kit.
- The data source is the Keel store fed by an injected transport; the app's
  singleton remains the default for the Keel host.
- One ChatView per NSH engine is the supported scope. NSH gives each embedded
  view its own engine, which matches that rule; two instances sharing one
  engine share the store and are documented as unsupported.

## Capabilities

### New Capabilities

- `embeddable-chat-view`: the public `KeelHarnessChatView` component, its
  props/events contract, captain-only/collaboration modes, navigation
  ignoring, transport injection and test matrix.

### Modified Capabilities

- `client-shell`: the workspace chat surface is now the same component a
  downstream host compiles; the Keel shell passes defaults and its own
  navigation sink.

## Impact

- `web/src/embed/` (new entry, contract, runtime and harness)
- `web/src/screens/conversation.tsx`, `messages.tsx`, `composer.tsx`,
  `attachment-row.tsx` (optional props and runtime reads; no second renderer)
- `web/App.tsx` (workspace renders the component with Keel navigation)
- `web/src/embed/chat-view.tui.test.tsx` (props/events matrix)
- `docs/EMBEDDING-CHAT-VIEW.md` (downstream integration guide)
- `openspec/changes/keel-embeddable-chat-view/specs/embeddable-chat-view/spec.md`

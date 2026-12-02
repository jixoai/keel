# embeddable-chat-view Specification

## Purpose

One session's full chat surface as a reusable native NSH component,
`KeelHarnessChatView`, for hosts that compile Keel source. The component owns
no router, webview or nested embedding; it renders the existing conversation,
composer, approval and collaboration views and reports navigation and actions
to the host as events.

## ADDED Requirements

### Requirement: Public component contract

`KeelHarnessChatView` MUST accept the following props, all optional except
where noted:

- **scope/data**: `sessionId?: string`; `data?: { transport?: { baseUrl?:
  string; fetch?: FetchLike } }`; the component MUST use the given transport
  for every Keel Harness API read/write of its surface and MUST NOT read the
  page's `location` or Keel route to decide what to show.
- **mode**: `mode?: "captain-only" | "collaboration"` (default
  `captain-only`).
- **visibility**: `visibility?: { subagents?: boolean; team?: boolean;
  board?: boolean; plugins?: boolean; settings?: boolean; account?: boolean;
  bot?: boolean }` — `subagents`/`team`/`board`/`settings`/`account`/`bot`
  default off; `plugins` defaults on because plugin contributions are part of
  the transcript's own content. `capabilities.plugins: false` hides plugin
  contributions even when `visibility.plugins` is true.
- **composer**: `composer?: { enabled?: boolean; send?: boolean; queue?:
  boolean; guide?: boolean; stop?: boolean; attachments?: boolean;
  placeholder?: string }` (default all true, no placeholder override).
- **presentation**: `layout?: "auto" | "wide" | "compact"`; `theme?: "light" |
  "dark" | "system"`; `density?: "comfortable" | "compact"`; `readOnly?:
  boolean`; `initialScroll?: "saved" | "bottom" | "top" | { offset: number }`.
- **host capabilities**: `capabilities?: { openExternal?: (url: string) =>
  boolean | void | Promise<boolean | void>; plugins?: boolean }`.
- **slots**: `slots?: { header?: JSX.Element; footer?: JSX.Element; empty?:
  JSX.Element; composerBanner?: JSX.Element; collaboration?: JSX.Element }`.
- **events**: the handler fields below; every handler is optional.

#### Scenario: bare component renders the conversation only
- **WHEN** a host renders `<KeelHarnessChatView sessionId={id} />` with no other
  props
- **THEN** the main bot conversation, composer and approval cards render;
  there is no collaboration rail, no navigation row, no Keel header/sidebar
  and no route read

#### Scenario: host-owned transport
- **WHEN** the host passes `data.transport.baseUrl` and a `fetch`
- **THEN** session, conversation, command, approval, team-task and subagent
  reads use that transport; no same-origin or page-route discovery happens

### Requirement: Events and ignorable navigation

The component MUST expose typed events:

- `onNavigate(intent: ChatViewNavigationIntent)` where the intent kind is
  `session` (`sessionId`), `bot` (`botId?`), `team` (`teamId?`, `runId?`),
  `account` (`accountId?`), `settings`, `board` (`taskId?`), or `plugin`
  (`pluginId?`).
- `onOpenExternal(url)`, `onDecision(answer)`, `onApproval(answer)`,
  `onSend(input)`, `onStop(input)`, `onError(error)`,
  `onSessionChange(sessionId | null)`, `onMention(mention)`.

Navigation MUST be a pure notification: a host that has none of Keel's views
MUST be able to omit `onNavigate`, and pressing a navigation entry MUST NOT
change the Keel store route, throw, or hide the conversation. A `true` return
from `onSend`, `onStop`, `onDecision` or `onApproval` means the host handled
the action and the Keel store MUST NOT perform its default write; any other
return performs the default Keel write.

#### Scenario: navigation without a host sink
- **WHEN** `visibility.board` is true and the host passes no `onNavigate`
- **THEN** the board entry is visible; pressing it leaves the chat and the
  Keel route unchanged

#### Scenario: custom navigation sink
- **WHEN** the host passes `onNavigate`
- **THEN** pressing the board/settings/team/session entry delivers exactly one
  intent with the right kind and id, and the chat does not navigate itself

#### Scenario: approval event
- **WHEN** the reader answers an open decision
- **THEN** `onDecision` receives `{ sessionId, decisionId, optionId,
  question }`; if it returns `true`, no answer is written by Keel, otherwise
  the Keel store writes it

### Requirement: Captain-only and full collaboration

`mode="captain-only"` MUST render only the main bot conversation and MUST NOT
read team-task or subagent data. `mode="collaboration"` MUST render a
collaboration rail fed by `GET /v1/sessions/{id}/team-tasks` (when
`visibility.team`) and `GET /v1/subagents` (when `visibility.subagents`), and
MUST keep the main conversation complete beside it. Selecting a member card
MUST emit `onNavigate({ kind: "session", sessionId })`; when no handler exists
the selection is a no-op.

#### Scenario: captain-only hides collaboration
- **WHEN** the mode is `captain-only` even with `visibility.team` and
  `visibility.subagents` true
- **THEN** no team card or subagent row is drawn and no team/subagent request
  is issued

#### Scenario: subagents hidden, team shown
- **WHEN** mode is `collaboration`, `visibility.team` is true and
  `visibility.subagents` is false
- **THEN** team member cards render, subagent rows do not, and the main
  conversation remains unchanged

### Requirement: Composer, read-only and presentation

Composer options MUST control each affordance independently: `enabled`
(false hides the composer), `send` (false disables sending and Enter),
`queue` (false hides the queue tab and queue card), `guide` (false hides the
guide tab and forces queue), `stop` (false hides the stop button),
`attachments` (false hides the attach control), and `placeholder` replaces the
field's placeholder. `readOnly` MUST hide the composer and lock every approval
option while keeping history, approvals and errors readable. `initialScroll`
MUST be honored once per session: `saved` restores the stored position,
`bottom` follows the tail, `top` and `{ offset }` place the list accordingly.
`theme` MUST apply through NSH's color scheme when provided; `density` and
`layout` MUST only affect spacing/compact decisions, never content.

#### Scenario: read-only embed
- **WHEN** `readOnly` is true
- **THEN** no composer is drawn and approval options cannot be answered

#### Scenario: send disabled
- **WHEN** `composer.send` is false
- **THEN** the send button and Enter submission are disabled; the field and
  history stay visible

### Requirement: Reuse, not a second renderer

The component MUST render the existing `Conversation`/`TurnRow`/`ApprovalCard`/
`Composer`/`AttachmentRow` implementation. It MUST NOT introduce an
alternative conversation renderer, message model or approval UI. The Keel app
MUST render the same component in its workspace main slot with its own
`onNavigate` sink, default (captain-only) mode and all visibility entries off,
so current Keel behavior is unchanged.

#### Scenario: Keel host behavior unchanged
- **WHEN** the Keel app opens the workspace
- **THEN** the same conversation, approvals, composer, session list, header and
  status pane appear; no collaboration rail or new navigation row appears

### Requirement: Host-agnostic boundaries

The component MUST NOT depend on `window.location`, browser history, the Keel
route module, a webview, an iframe or `nsh-web`. It MUST render only native
NSH views and the project kit. It MUST document that one ChatView per NSH
engine is supported (each embedded NSH view is its own engine) and that a
downstream host must supply authentication (shared cookies or a `fetch` that
adds credentials) and the NSH runtime/theme.

#### Scenario: no webview in the tree
- **WHEN** the component is rendered on the terminal or a native host
- **THEN** no `WebView`, iframe or browser navigation is created by the
  component itself

#### Scenario: no route reads
- **WHEN** the host never installs `keel.route`/page-route plumbing
- **THEN** the component still opens its `sessionId` and renders the session

### Requirement: Test matrix

The change MUST ship TUI tests for the props/events matrix: captain-only,
collaboration, subagent visibility off, navigation ignored with no handler,
custom navigation delivery, approval event emission, read-only suppression and
composer option gating. The existing TUI suite MUST remain green.

#### Scenario: matrix is green
- **WHEN** `nsh test --target tui` runs the new test file and the existing
  suite
- **THEN** every matrix case passes

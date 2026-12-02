# Tasks: keel-embeddable-chat-view

## 1. Contract and runtime seam

- [x] 1.1 Add `web/src/embed/contract.ts`: `KeelHarnessChatViewProps`,
      `ChatViewNavigationIntent`, `ChatViewEvents`, `ChatViewVisibility`,
      `ChatViewComposerOptions`, `ChatViewSlots`, `ChatViewHostCapabilities`,
      `ChatViewTransport`, `ChatViewInitialScroll`.
- [x] 1.2 Add `web/src/embed/runtime.ts`: the active-view options a host sets
      once per engine (read-only, visibility, composer options, capabilities,
      event sinks) with no-op defaults; document the one-view-per-engine scope.
- [x] 1.3 Add a store transport seam: install a host-supplied `KeelHttp`
      (`baseUrl` + `fetch`) and settle the live mode without touching the
      router; a host with no transport keeps the app's own transport.

## 2. Component

- [x] 2.1 Add `web/src/embed/chat-view.tsx` exporting
      `KeelHarnessChatView`; compose the existing `Conversation`, `Composer`,
      `AttachmentRow`, approval card and message rows (no fork).
- [x] 2.2 Session scope: open `sessionId` when given, emit
      `onSessionChange`, never read the route.
- [x] 2.3 Captain-only mode: conversation, composer and approvals only; no
      team/subagent reads and no collaboration chrome.
- [x] 2.4 Collaboration mode: a rail reading team task cards and subagent
      records for the session, gated by `visibility.team` /
      `visibility.subagents`; rows emit `onNavigate({ kind: "session" })`.
- [x] 2.5 Optional navigation row for `board` / `plugins` / `settings` /
      `account` / `bot` / `team`; emitting is the only side effect, a missing
      `onNavigate` is a no-op.
- [x] 2.6 Composer options: `enabled`/`send`/`queue`/`guide`/`stop`/
      `attachments`/`placeholder`; read-only hides the composer and locks
      approval answers.
- [x] 2.7 Events: `onSend`, `onStop`, `onDecision`/`onApproval` (a `true`
      return means host-handled), `onOpenExternal`, `onError`, `onMention`.
- [x] 2.8 Presentation: `layout` auto/wide/compact, `theme`, `density`,
      `initialScroll` (`saved`/`bottom`/`top`/offset), host slots
      (`header`/`footer`/`empty`/`composerBanner`/`collaboration`).
- [x] 2.9 Hide plugin-contributed chat slots when `visibility.plugins` is off.

## 3. Keel host wiring

- [x] 3.1 `App.tsx` workspace main slot renders `KeelHarnessChatView` with
      `onNavigate` mapped to the existing store routes, all opt-in visibility
      entries off and captain-only mode; the app header, sidebar and status
      pane stay where they are.
- [x] 3.2 Existing tests (`App.tui.test.tsx`, `commands.tui.test.tsx`,
      `attachment-row.tui.test.tsx`, `share.tui.test.tsx`) pass unchanged.

## 4. Tests

- [x] 4.1 Add `web/src/embed/chat-view.harness.tsx`: mounts the component on
      the fixture transport with a scripted identity transport for team tasks
      and subagents; records emitted events into addressable text rows.
- [x] 4.2 Add `web/src/embed/chat-view.tui.test.tsx` covering:
      - captain-only (no collaboration rail, main conversation only);
      - collaboration (team cards + subagents visible);
      - `visibility.subagents: false` (team only);
      - navigation ignored with no handler (no crash, view unchanged);
      - custom navigation handler receives the session intent;
      - approval event (option press emits the decision; read-only suppresses);
      - composer options (send disabled / stop hidden / read-only);
      - read-only with a failed turn: composer gone, failure banner readable;
      - a host `slots.collaboration` renders in a narrow (390px) view without
        `visibility.team/subagents`.
- [x] 4.3 `nsh check` and targeted `nsh test --target tui` are green. The
      runtime seams are pinned by `web/src/embed/runtime.test.ts` (headless).
- [x] 4.4 Independent review fixes: read-only/composer-hidden keeps the
      offline and turn-error banners; the host collaboration slot is not
      width-gated; the rail invalidates a late answer and still loads after a
      session switch (`collaboration.test.ts`); transport is installed before
      the session-open effect; initialScroll no longer overwrites the saved
      scroll memory; a hidden composer no longer offers dead suggestions.

## 5. Documentation

- [x] 5.1 Add `docs/EMBEDDING-CHAT-VIEW.md`: what a downstream native app
      provides (NSH runtime, theme, transport/auth, navigation sink), import
      path, slot/event usage, one-view-per-engine limit and what Keel does not
      verify for the host app.

## Evidence

- `nsh check` (web/): clean.
- `nsh test src/embed/chat-view.tui.test.tsx --target tui`: 11/11.
- `nsh test src/embed/runtime.test.ts --target tui`: 5/5.
- `nsh test src/embed/collaboration.test.ts --target tui`: 1/1.
- Full `nsh test --target tui`: 587/587 (before the review fixes; the
  conversation/messages changes are covered by the targeted tests above and the
  full suite is rerun before merge).
- No host-app (downstream) integration was verified; only the Keel host and the
  TUI fixture transport.

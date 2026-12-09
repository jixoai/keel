# Proposal: keel-approval-visible

## Why

Issue #116 (P0, Owner report on 0.12.0): “现在卡在 approve，我看不到消息确认框。”
The session list and the transcript show a run parked on the `approve` tool, but
no confirmation card is drawn, so the reader cannot answer and the run cannot
proceed until the decision times out (default 5 minutes) or the page is
reloaded.

Root cause (verified against `v0.12.0` = `370b625b` and `origin/main`):

- Decisions are product-layer state, not kernel event kinds
  (`internal/harnessext/decisions.go`, `docs/CHAT-SURFACE.md` §3). The kernel
  event stream the web/native client consumes (`GET /v1/sessions/{id}/events`
  and `/events/stream`) therefore never carries a `decision` event.
- The client projects the durable journal
  (`GET /v1/sessions/{id}/decisions`) into `decision` events itself
  (`web/src/data/store.ts` `syncDecisions`). It did so only at session open and
  on a live `run.finished`.
- The `approve` tool (`internal/harnessext/approve_plugin.go`) and the MCP
  approval gate (`cmd/keel/mcp_approval.go`) open the decision and **block the
  run** on `DecisionBroker.Wait`. While the run waits, no `run.finished` is
  committed, so the journal was never re-read: the card could not appear. A
  reload or a session switch re-ran the open-time read and showed it — the
  “刷新才有” shape the chat contract forbids.
- The creation approval path is not affected in the same way: its tool returns
  `approvalRequired` and the run finishes, which is the `run.finished` re-read
  the code was written for (change `keel-creation`). The fixture transport
  delivers decisions as stream events, so fixture-only tests could not see the
  gap; a real-service browser test opened the session *after* the decision
  existed, so it passed too.

The Windows native client and the web client are the same NSH bundle
(`web/App.tsx` packaged by `scripts/package-native.sh` /
`scripts/package-native-windows.sh`), so the missing card is one shared render
path, not a platform-specific dialog. The embeddable `KeelHarnessChatView`
(`web/src/embed`) mounts the same conversation/`ApprovalCard` code.

## What Changes

- While the open conversation’s newest turn is **inside an unfinished tool
  call** (the parked window the `approve`/MCP gate opens), or an open decision
  is already known (another client may answer it), the store re-reads the
  durable decision journal at most once a second and projects new or moved rows
  into the conversation. The first read is immediate.
- Only rows that moved are applied (`decisionId` + `status` + journal `seq`), so
  a one-second poll does not re-render an unchanged card. Terminal transitions
  (answered / timeout / cancelled) still apply.
- The synthesized row is anchored at the conversation’s current ledger tail,
  not at the journal `seq`: the journal sequence counts one decision’s own
  entries, so using it as a row anchor would sort a question opened late in a
  long session near the top (drawn off-screen). The parked activity is the tail.
- The poll is token-guarded by the open session (a late read cannot draw a card
  into another session) and stops as soon as the conversation settles, the
  session closes or the transport has no journal read. No timer is left behind.
- A regression test drives the **real** store and the real `KeelHttp` over a
  stub `fetch` that serves the live shapes: a committed transcript with an
  unfinished `approve` tool call and a journal that gains an open row after the
  turn is already running. It fails on `v0.12.0` (the journal is read once, at
  open) and passes on the fix, including the answer-from-another-client update
  and the “poll stops after `run.finished`” case.

Out of scope: a server-side push channel for decisions (a decision hub feeding
the SSE stream) — the journal remains the authority and the host keeps the
projection, per `docs/CHAT-SURFACE.md`. The bounded read only runs while a turn
is parked on a tool call or a question is open; an idle conversation never
reads it.

## Impact

- Affected specs: `client-shell` (workspace chat surface / approvals).
- Affected code: `web/src/data/store.ts` (parked-window journal sync, dedupe,
  stop conditions) and `web/src/data/store.decisions-live.test.ts` (new
  regression gate). No server, protocol, storage or message-state change.
- Clients: web, macOS NSH app and Windows NSH app share the same bundle, so one
  fix covers all three; the embeddable chat view consumes the same store and
  card.

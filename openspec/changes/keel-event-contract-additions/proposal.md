# Proposal: keel-event-contract-additions

## Why

Void's Team Grid (jixoai/fde2e-void#35) needs to render dozens of live team
cells and derive directional agent/tool edges from Keel facts. Three contract
gaps were filed upstream:

- **jixoai/keel#523** — only one SSE stream per session exists, so a 12–50 cell
  grid needs 12–50 connections and cursors.
- **jixoai/keel#524** — a tool call is visible only when the assistant message
  commits and its result when `tool.result` arrives; there is no durable start
  fact and no explicit progress frame.
- **jixoai/keel#525** — a team start, a captain→member dispatch and a
  member→captain reply are inferred from unrelated facts; a client that
  connects after a spawn cannot replay the edge.

This change adds those contracts without changing the existing per-session
stream, its `id: <seq>` frames or any existing event kind's meaning.

## What Changes

- Add `GET /v1/events/stream?sessions=<id,…>&after=<cursor>`: one SSE
  connection for up to 64 sessions of the same tenant. Frames are
  `event: flow` with an opaque `id: <base64url({sessionId,seq})>` and data
  `{sessionId,seq,kind,ts,payload}`. The cursor is a base64url JSON map
  `{sessionId: seq}`; omitting it means live-only. A bounded queue announces a
  slow consumer with `event: lag {sessionId,fromSeq,toSeq}`; committed events
  are replayed through the existing per-session `GET /events?after=`, never
  silently dropped.
- Add committed `tool.started` (owner lane, keyed by `toolCallId` in its own
  idempotency space) before tool execution, plus the additive transient
  `event: tool.progress` frame. The existing `partial` frame and `tool.result`
  stay unchanged.
- Add committed `team.started`, `agent.dispatch` and `agent.message` (system
  lane) in the parent/child ledgers. `agent.dispatch` reuses the model
  `toolCallId`; `agent.message` names the reply direction without duplicating
  the child's first `user.message`.
- Document the routes/events in `docs/HARNESS.md` and `docs/KERNEL.md`; add
  OpenSpec deltas for `realtime-session-events` and a new
  `agent-lifecycle-events` capability.

## Capabilities

### New Capabilities

- `agent-lifecycle-events`: durable tool start facts, transient tool progress,
  and team/A2A dispatch/reply edges.

### Modified Capabilities

- `realtime-session-events`: adds the tenant-wide multiplexed stream alongside
  the existing per-session stream. No existing requirement changes.

## Impact

- `internal/kernel`: `tool.started`/`team.started`/`agent.dispatch`/
  `agent.message` kind registry entries and idempotency spaces.
- `internal/agent`, `internal/agenttool`: synchronous `tool.started` seam; the
  worker stamps the durable attempt id on the run context.
- `internal/harnessext`: `team.started` on the one turn-append seam;
  dispatch/reply edges after a durable child input/result.
- `internal/harnessapi`, `internal/httpapi`, `internal/accessgate`,
  `cmd/keel`: start-request team identity, multiplexed route, permission
  declaration and stream-shaped edge accounting.
- `internal/store`: new durable kind constants (no schema change).
- Existing consumers: no event name, field or cursor changes. `partial` frames
  remain first and unchanged; `tool.progress` is additive.

Refs jixoai/keel#523, jixoai/keel#524, jixoai/keel#525,
jixoai/fde2e-void#35.

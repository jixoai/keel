# Proposal: keel-decision-events

## Why

Issue #299 item 4: the chat client learns decision changes only by polling the
durable journal. Two 1s polls exist today:

- `web/src/data/store.ts:2956,2959` — a pending destructive command polls
  `GET /v1/sessions/{id}/decisions` once a second until its decision settles;
- `web/src/data/store.ts:4173,4193` — a parked window polls the same journal
  once a second while a tool call/question is open.

Decisions are product-layer state, not kernel event kinds
(`internal/harnessext/decisions.go`, `docs/CHAT-SURFACE.md` §3), so the kernel
SSE stream (`internal/httpapi/server.go:1082`, `GET /v1/sessions/{id}/events/stream`)
never carries them. The only server-side pushes today are the plugin hooks
`decision.opened`/`decision.answered` (`internal/harnessext/decisions.go:337,404`),
which are an extension bus, not a session stream the chat client subscribes to.

Consequences:

- an approval opened while a run is parked appears at best one poll later;
- an answer from another client, a server timeout and a session cancel are only
  observed by the next poll;
- issue #299's approval UX (pause the countdown while the reader is typing,
  stop the countdown, extend it) has no server-authoritative primitive: the
  client cannot stop a server timer without lying about the durable deadline.

## What Changes

### 1. Session-level decision event stream (SSE)

New `GET /v1/sessions/{id}/decisions/stream`:

- fresh connect: one `decisions.snapshot` frame whose `data.decisions` is the
  `GET /v1/sessions/{id}/decisions` list without the journal (`events[]` is
  omitted), plus the session-bound stream `epoch`. The snapshot has **no `id:`
  line and no `seq`**: it is state, never a cursor;
- then `decision.opened`, `decision.answered`, `decision.timed_out`,
  `decision.cancelled`, `decision.paused`, `decision.resumed`,
  `decision.extended` frames in the kernel SSE frame format
  (`id: <epoch>:<seq>`, `event:`, `data:`); a frame carries render fields plus
  the decision without its journal;
- reconnect with `Last-Event-ID: <epoch>:<seq>`: the epoch is bound to the
  session, so a foreign session's cursor cannot replay; the same epoch replays
  the process-local ring after the cursor and then continues live (no snapshot,
  no duplicate); an unknown/foreign epoch or an evicted cursor falls back to a
  fresh snapshot (replacement state), so a process restart loses nothing;
- a session with no live reader keeps no ring/stream: the last subscriber
  releases them, and each session has a small subscriber budget (8) so a bug
  cannot hold unbounded streams;
- timeout and cancel are emitted by the broker where they actually happen:
  `expireIfDue` (timer and lazy read) and `CancelSession`; they no longer depend
  on a client read.

The kernel event stream is untouched: no new kernel event kind, no change to
`internal/httpapi` framing or `Last-Event-ID` semantics.

### 2. Server-authoritative countdown pause/resume/extend

New `POST /v1/sessions/{id}/decisions/{decisionId}/deadline`:

- `{"mode":"pause"}` freezes the countdown: the durable `deadline` is kept and
  `pausedAt` records the freeze instant, so the remaining time is
  `deadline - pausedAt`; the timeout timer is stopped and a due deadline cannot
  expire while paused;
- `{"mode":"resume"}` re-arms the countdown at `now + (deadline - pausedAt)`;
- `{"mode":"extend","seconds":N,"requestId?":"..."}` adds N seconds to the
  remaining countdown (capped at the 24h decision timeout);
- pause/resume are naturally idempotent; `extend` accepts a `requestId`
  idempotency key so a retried request cannot add time twice;
- the row stays `status=open` with `paused:true` (not a new terminal status),
  and every transition appends a journal entry (`paused`/`resumed`/`extended`,
  with actor attribution), so a restart reconstructs the frozen/armed state from
  the same `tasks` row;
- one decision's adjustment journal is capped (64 entries); further adjustments
  answer 409 and the decision stays answerable, so the row/read payload stays
  bounded. Terminal transitions clear `paused`/`pausedAt`;
- the transition is pushed on the decision stream;
- permissions mirror answering: session write for the normal path, and a
  `plugin.*` lifecycle decision reuses the plugin-answer gate (a machine key is
  refused; a human needs the action's `plugin.lifecycle.*` key), so a bot
  cannot keep its own fail-closed timeout open.

Permissions: stream = session read; deadline change = session write, the same
gate as answering (`internal/accessgate/matrix.go`), plus the freeze/archive
write guard the answer path uses.

## Impact

- Affected specs: `harness-core` (durable approval facts gain a live stream and
  a server-owned countdown).
- Affected code: `internal/harnessext/decisions.go`,
  `internal/harnessext/decisions_store.go`, `internal/harnessapi/decisions.go`,
  `internal/harnessapi/decisions_stream.go`, `internal/harnessapi/api.go`,
  `internal/accessgate/matrix.go`.
- No `web/` change in this lane: the client keeps both 1s polls until a
  follow-up lane subscribes to the stream and deletes them. The wire contract
  and the event names are documented in `docs/CHAT-SURFACE.md` for that lane.
- No schema migration: pause state and its journal entries live in the existing
  decisions task row (`Input` document + `Checkpoint` journal).
- Residual (documented): the live fan-out is process-local. A decision changed
  in another process is recovered by a reconnect snapshot (epoch mismatch), not
  pushed cross-process; the current deployment serves a session in one process.

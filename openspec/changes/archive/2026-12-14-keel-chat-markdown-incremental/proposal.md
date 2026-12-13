# Proposal: keel-chat-markdown-incremental

## Why

Issue #117 (P1, Owner report on v0.12.0): while the model streams Markdown,
the chat shows **only the newest fragment**, and the whole document appears
only when the turn completes.

The Markdown renderer from `keel-chat-markdown-streaming` /
`keel-chat-markdown-hardening` is not at fault. The frames it receives are:

- `keel serve` publishes token frames as
  `event: partial` / `data: {"type":"assistant.delta","delta":"<suffix>","at":…}`
  (`internal/harnessext/streamtee.go` `publishDelta`, forwarded by
  `internal/harnessapi/partials.go`). `thinking.delta` and `mcp.progress`
  share the channel; partial frames carry no SSE `id` and never move a
  cursor.
- The renderer's contract is the opposite:
  `EventSource.stream({onPartial})` hands the engine a
  `{text}` = **the whole text so far**
  (`packages/chat-surface/src/types.ts`), and `MessageResponse` renders that
  text as the document.

The v0.12.0 transport (`web/src/data/http.ts` `frame()`) copied `delta` into
`text` verbatim. So every partial frame *was* a one-fragment document: the
previous paragraph, list and code block disappeared on the next token, and
the committed `assistant.message` (which carries the full text) was the first
frame that showed the whole answer. The same mapping also let a
`thinking.delta` frame replace the answer text and an `mcp.progress` frame
(no `delta`) blank it.

The fixture never caught this because `web/src/data/fixture.ts` emits
**cumulative** text (`chunks.slice(0, index + 1).join("")`); only the real
HTTP/SSE source speaks deltas.

Captured from the running server: `evidence/delta-sequence.json` summarises
the **scripted** fixture (72 partials, 4 `thinking.delta` + 68
`assistant.delta`, deltas 1–6 characters, 203 committed characters);
`evidence/real-magpie-sequence.json` is the one **redacted real** capture
(Magpie `group/free`). That request produced six attempt events plus one user event: `user.message`
#1, then two upstream-error attempts with no text and no partials
(`assistant.message` #2/#4, `run.finished` #3/#5), then the successful attempt
(`assistant.message` #6, 1,183 characters; `run.finished` #7), which carries
all 118 partials (22 `thinking.delta` + 96 `assistant.delta`, deltas 1–33
characters, no empty deltas, no SSE ids). Its advisory delta stream
reconstructed 983 characters and diverged from the commit after a common
137-character prefix: partials are best-effort, the committed message is
authoritative.

## What Changes

- **The transport owns the delta → whole-text reduction.** A new pure module
  `web/src/data/partial-stream.ts` (`PartialAccumulator`) appends
  `assistant.delta` suffixes, lets a frame that already carries `text` or is
  marked `replace: true` replace the accumulation (a BFF, a fixture or a
  provider rewrite stays valid), and drops frames that are not assistant text
  (`thinking.delta` has its own committed segment; `mcp.progress` carries no
  text and would blank the preview).
- `HttpEventSource.stream()` keeps one accumulator **per subscription** and
  resets it at every committed boundary — `assistant.message`, `run.finished`
  and `run.failed` — so a multi-step tool turn starts its next text from empty.
- **Provider rewrites are marked, not appended.** `publishDelta` sets
  `replace: true` when a provider's partial is not an extension of the
  previous one (`internal/harnessext/turns.go` `Partial`, forwarded by
  `internal/harnessapi/partials.go`). Without the flag the client would render
  `draftcorrected full`.
- **Reconnect resumes from a committed snapshot.** The partial hub keeps the
  session's current assistant text under the same lock as its subscribers,
  bound to the `assistant.message` seq that committed it (the runner reports
  every commit, with its answer text, through `agent.Runner.MessageCommitted`).
  The SSE handler subscribes only after the complete backlog through a
  watermark is written, and the snapshot is served as text only when that
  boundary is at or below the client's watermark; an uncommitted draft (or a
  newer boundary) is answered with an id-less empty `replace`, and the boundary
  event replays the body. A late callback binds only the snapshot that still
  equals its committed text, so the next message's draft is never labeled with
  the previous boundary. The snapshot has no SSE id, never moves the cursor,
  and is cleared by the runner's settled hook after the loop exits — not by
  the stream decorator, whose end races the buffered `MessageEnd` the runner
  still commits — so a settled turn never reappears as a live preview while
  the last commit always sees it.
  **Known limitation:** the snapshot is process memory only. A reconnect that
  lands on another replica, or after a process restart, gets no resume frame:
  the preview then starts from the next live delta (or stays empty) until the
  committed message arrives. This is a preview-only gap; the committed stream
  is unaffected.
- **A run ending without a message clears the displayed partial.** The engine
  clears `latestPartial` on every applied boundary — `assistant.message`,
  `run.finished`, `run.failed` — including ones applied by a resync page or
  flushed from the gap buffer (the projection reports every applied event)
  (`packages/chat-surface/src/engine.ts`).
- `frame()` now parses and forwards the server's frame as-is; it no longer
  renames `delta` to `text`.
- Regression tests: `web/src/data/partial-stream.test.ts` drives the real SSE
  parser with real frame bytes — monotonic accumulation, rewrite, resume,
  committed boundary, cross-read framing, every subscription cancelled;
  `packages/chat-surface/test/resume.test.ts` covers a finish without a
  message; Go tests cover the server wire and SSE resume. The first client
  assertion fails on the v0.12.0 mapping (it sees only
  `第一行说明。\nsecond line\n\n`).
- Evidence: mid-stream and completed frames at 390/1280, a before/after pair
  from the real v0.12.0 bundle, raw frame traces and a reproducible mock
  upstream at `evidence/tools/mock-upstream.cjs`.

## Impact

- **Web transport, partial wire shape, SSE order and engine lifecycle.** SSE
  event names and cursor semantics are unchanged: the snapshot is an id-less
  partial frame and committed events still drive `Last-Event-ID`. A reconnect
  may now open with that partial-shaped frame (after its first backlog page)
  rather than with a committed event, which is the resume itself. The new
  `replace` field is additive (alpha zero-compat). The spec
  (`specs/chat-markdown/spec.md`) gains the partial-frame requirements.
- The renderer keeps its one-component path: the same `MessageResponse`
  renders the accumulated text while streaming and the committed text after,
  so nothing re-wraps at commit.
- Not in this change: the per-frame full-document re-parse cost. nsh 0.9's
  `MarkdownStream` (parallel `task/nsh-0.9`) is the intended incremental
  parser; it consumes exactly the cumulative text this change produces. The
  nsh pin/lock is untouched here.

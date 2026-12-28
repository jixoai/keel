# Design: keel-streaming-pipeline

## Architecture: DB query → pipe → HTTP body; HTTP response → pipe → DB

```
events table ──page cursor──▶ incremental decoder ──▶ message
                                                      │
                                                      ├── checkpoint summary
                                                      ▼
                                          incremental JSON encoder
                                                      │
                                                     pipe / chunked body
                                                      ▼
                                             provider HTTP request

provider SSE ──decoder──▶ stream events ──▶ (a) committed assistant.message → DB
                                              (b) draft chunks → draft table (bounded)
```

Nothing on this path builds the full event slice or the full request body.
Bounded memory = one DB page (≤ 500 events / one page of payloads) + one
message (or one content block) + one encoder buffer (≤ 32 KiB).

## 1. Kernel bounded read seam (`internal/kernel`)

New additive methods on `LogStore` (and `Reader`, implemented by `Kernel`,
`SQLiteStore`, `PGStore`, `MemStore`):

- `EventRangePage(ctx, tenant, session, fromSeq, toSeq, limit)` — keyset page
  over `seq >= fromSeq AND seq < toSeq` (checkpoint tail stream; fromSeq=1,
  toSeq=0 streams whole log in pages).
- `LatestEventSeq` — indexed `MAX(seq)`.
- `EventExistsKind(ctx, ..., seq, kind)` — exists probe for checkpoint
  validation (compaction event at `upto_seq`, tail anchor kind at
  `kept_from_seq`).
- `LastEventOfKind(ctx, ..., kind, beforeSeq)` — newest row of one kind (with
  payload) for `config.rotated` / `skill.loaded` / `resume.attempt` /
  `user.message` selection facts.
- `NewestAssistantFacts(ctx, ..., afterSeq)` — the newest `assistant.message`
  payload (stopReason/inputSeqs/tool calls) used by `owedTurn` /
  `unreadInputs` / `generationBase`; `CountAssistantAfter` /
  `LastUserMessage` for generation identity.
- `UnreadUserInputs(ctx, ..., readWatermark, ...)` — SQL fold of unread-input
  state (or bounded reverse walk over user/assistant rows with a LIMIT and
  early stop, matching existing semantics).
- `WithdrawnRequestIDs(ctx, ...)` — input.withdraw request ids (small set of
  ids, not payloads of every event).

SQL implementations use the existing indexes:
`events(tenant_id, session_id, seq)` PK, partial `events_assistant_scan`,
`events_task_seq`, plus new partial indexes where useful:
`events_user_seq (tenant_id, session_id, seq) WHERE kind='user.message'`,
`events_compaction_seq ...`, or SQLite `json_valid`/`json_extract` predicates
matching the existing `sqliteUnreadInput`.

`Reader` stays backward-compatible: the bounded methods are a separate
optional interface (e.g. `kernel.BoundedReader`) that `*kernel.Kernel`
implements; runner helpers accept either and the existing test fakes that
implement only the three original `Reader` methods keep compiling. Where a
fake is used on the run path, the fallback loads in bounded pages and keeps
the old slice only for the tiny logs of unit tests. (The memory gate tests use
the real SQLite kernel.)

## 2. Runner per-attempt load (`internal/agent`)

`run()` flow:

1. `cursor := LatestEventSeq(scope)` (read high-water mark; one indexed
   query).
2. `cp, found := Checkpoints.LoadCheckpoint(scope)` (newest anchored row;
   one indexed query).
3. Validate `cp` against the committed log via indexed probes: compaction row
   at `upto_seq` (payload summaryHash), row at `kept_from_seq` (kind must be
   user/assistant), summary hash, non-empty summary, `0 < kept_from_seq <
   upto_seq`, plus unread-below-tail guard (`UnreadUserInputs` restricted to
   `< kept_from_seq`). If any check fails → fail closed and stream from seq 1.
4. Build the model view by streaming `EventRangePage`:
   - with a valid checkpoint: pages from `kept_from_seq` (skipping compaction
     events ≤ `upto_seq`), prepending the checkpoint summary message.
   - without a valid checkpoint: pages from seq 1.
   Decode each page into `agentcore.MessageList` incrementally (page buffer
   released after decode; tool result payload copies dropped once decoded).
5. Facts computed by bounded queries (no scan over the message list):
   - `owedTurn`: newest assistant row (payload only) + unread-input predicate
     + newest assistant terminal/tool-call flags; legacy watermark fallback
     via `UnreadUserInputs`/latest kind queries.
   - `unreadInputs`: SQL/watermark fact for `presentUnreadInputLast`.
   - `generationBase`: last `user.message` seq + count of assistant messages
     after it (indexed count).
   - `lastEventSeq`: `cursor`.
   - `selection`: newest `user.message`/`resume.attempt` with non-null
     selection (`LastEventOfKind` reverse walk bounded by count of inputs, not
     payloads of all events).
   - `runSnapshotAnchor`: newest `config.rotated` (indexed `LastEventOfKind`)
     or `cursor`.
   - `pendingLoadedSkills`: newest successful `assistant.message` seq then
     `skill.loaded` rows after it (kind index page).
   - `recoverAutomaticCompactions`: for each task requestId, `EventExistsKind`
     / indexed compaction lookup instead of full scan.
   - `modelViewForAttempt`/`loadModelView` replaced by the streaming
     `buildModelView`; `loadEvents` removed from the run path (only kept in a
     migration/test helper with a comment, per acceptance criterion).
6. `checkpointAnchor` resolves without loading the whole log: it needs the
   pre-compaction model view (checkpoint + events `< uptoSeq`) mapped to seqs.
   Stream those pages, decode to `(msgs, seqs)` (already the model view
   construction), and index `firstKeptIndex`; `messageBoundaryEvent` becomes
   an indexed `EventExistsKind` check.
7. `manual_compact.go`, `steering.go`, `fork_prefix.go` use the same bounded
   reader (`EventRangePage` for prefix/tail, indexed facts for selection).

`steering.go` already pages only events above `readThrough`; keep it but
decode/iterate per page rather than accumulating all pages in a slice when
the page count is large; guide inputs are returned one at a time (already
the loop's contract).

`fork_prefix.go`: stream parent pages up to `OriginSeq` and decode per page
into the prefix `MessageList` (the prefix is inherently part of the model
context, so its decoded messages are retained; raw event copies are not).

## 3. Streaming provider request body (`internal/provider`)

Introduce an incremental JSON writer:

- `openAIRequestBody(req) (io.ReadCloser, error)` / `anthropicRequestBody(req)`
  return a pipe whose writer goroutine encodes the JSON envelope, then each
  message (and each content block for large tool results) with
  `json.Encoder` into a bounded `bufio.Writer` → `pipeWriter`; the returned
  reader is handed to `http.NewRequestWithContext` (ContentLength unknown →
  chunked; the transport already supports chunked request bodies). For
  providers expecting a body reshaped by `applyRequestExtra`, encode the
  envelope fields and overlay keys without materialising `messages`.
- Keep `encodeOpenAIRequest`/`encodeAnthropicRequest` for existing tests and
  small requests; assert byte-identical output between the streaming writer
  and the slice encoder for representative requests (including tools,
  thinking, attachments, prompt cache, request extras) so no wire regression.
- `responses.go` SDK path: keep SDK but document residual (SDK builds
  `ResponseNewParams` which holds the message list; the request body is
  marshalled by the SDK). Add a test documenting the bound / residual.
- `transport.go`: `connect` retries must rebuild the request; with a pipe
  body, `NewRequest` must be called once per attempt and the pipe is created
  per request (each `NewRequest` gets a fresh pipe), matching the existing
  contract ("never replay a consumed body — the caller owns idempotent
  request construction").

For provider decoders (`OpenAIDecoder`/`AnthropicDecoder`): the accumulated
strings are the model's output, necessarily retained for the message; no
change to their behavior, but ensure `strings.Builder` growth is bounded by
the message size and no duplicate copies are created per delta where
avoidable (existing `partial()` rebuilds a `ContentList` each delta; keep for
correctness, note residual).

## 4. Streaming HTTP JSON responses (`internal/httpapi`)

- `writeJSON` writes `{"..."}` using `json.NewEncoder` into an `io.Pipe` /
  `bufio.Writer` flushed in chunks instead of pre-marshalling the whole body.
  Error paths (marshal failure after headers) abort the response and log;
  handlers that need a status code compute it before writing.
- `listEvents` streams `{"events":[` then each event object as
  `{"seq":..,"kind":..,"payload":..}` directly from the page iterator
  (`Events.LoadEvents` page by page → encoder → response writer), then `]}`.
  No `[]store.Event`/`map[string]any` for the whole response.
- Large static responses (`run status` etc.) stay on `writeJSON`; streaming
  covers them automatically.
- SSE `streamEvents` already pages keyset and writes frames per event; leave
  behavior unchanged (add memory gate note).

## 5. Durable incremental streaming write

Problem: a long model stream (multi-MB text/thinking/tool output) accumulates
in memory until `MessageEndEvent` commits `assistant.message`. Owners want
partial output durable/recoverable too, without breaking "committed only is
visible".

Design (minimal correct version implemented in this change):

- New table `assistant_drafts` (PG + SQLite tenant schema):
  `(tenant_id, session_id, attempt_id, seq, kind, payload, created_at)` with
  PK `(tenant_id, session_id, attempt_id, seq)` and an index by
  `(tenant_id, session_id, created_at)`; rows are bounded chunks (≤ 64 KiB
  text or JSON event fragments) carrying the delta kind (`text`, `thinking`,
  `tool`) and its monotonic `seq` (chunk index).
- Writer: the runner, on `MessageUpdateEvent` / `ToolExecutionUpdateEvent`,
  appends a chunk row through a store seam (`DraftStore`) with a detached,
  bounded context (never blocks the loop; failure is logged and the run
  continues — drafts are advisory/recovery state, never model truth).
- Finalize: on `MessageEndEvent`, the runner commits `assistant.message`
  (same kernel commit, same generationId/idempotency) and deletes the draft
  rows in the same attempt cleanup (best-effort; also pruned by age on run
  start). Crash recovery: draft rows carry attempt identity; a successor
  attempt (new attemptId) ignores/deletes stale drafts, and the committed
  `assistant.message` remains the only replayed fact (never partial text in
  the transcript). Optionally expose a `GET /v1/sessions/{id}/drafts` or SSE
  preview? Not in this change — drafts are internal recovery state only.
- "Committed only is visible" preserved: transcripts, checkpoints, model
  requests and SSE event replay read only `assistant.message`; drafts are
  never read into model context.
- Bounded: total draft bytes per session capped (e.g. 4 MiB, oldest rows
  dropped), cleanup on commit/abandon/age.

This gives a concrete durable design and a minimal implemented write+cleanup
path; follow-ups (resuming partial preview after crash, exposing drafts to
UI) are documented as residuals.

## 6. Memory gates

- `TestRunAttemptHeapBoundedByCheckpointTail` (SQLite temp db): seed ~10k
  events / ~200MB payloads with an anchored checkpoint early; run
  `Runner.RunAttempt`; measure `runtime.ReadMemStats` HeapAlloc delta and
  assert it is far below total log bytes (e.g. < 32 MiB).
- `TestLoadEventsNotCalledOnRunPath`: wrap the `Reader` passed to the runner
  (or instrument `loadEvents` with a test hook) and fail if a full-log
  `loadEvents` / whole-log `LoadEvents` page loop happens on the run path.
- `BenchmarkRunAttemptStreaming` reporting heap for 10k events.
- Provider: `TestOpenAIRequestBodyStreamsBoundedHeap` encodes a many-MB
  transcript, measures heap/bytes copied (counting writer / `ReadMemStats`)
  and asserts bounded relative to body size.
- `TestWriteJSONStreamsEventList` asserts `listEvents` writes incrementally
  (writer flush counts / response not materialized).

## 7. Compatibility & risks

- Unread-input, generation dedupe, retry idempotence and checkpoint
  unread-guard semantics must remain identical; the SQL predicates copy the
  existing `sqliteUnreadInput` / runner logic. Port existing fold tests plus
  new SQL tests against the same fixture cases.
- SQLite tenant schema version bumps by one additive migration (new draft
  table + event kind indexes); existing files upgrade in place and keep rows.
- PG path: additive methods implemented on `PGStore` (`db.Query` pages,
  indexed exists/count queries); PG suite tests guarded by `KEEL_TEST_DSN`
  compile and run unchanged.
- `writeJSON` error semantics: responses computed after status are rare; for
  streaming handlers any error aborts the connection (client sees truncated
  response), whereas previously it wrote 500. Keep `writeJSON` for small
  bodies and use a dedicated streaming writer where the body is large.

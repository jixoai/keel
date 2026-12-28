# Proposal: keel-streaming-pipeline

## Why

Issue #680 (Owner 2026-12-28, T0 architecture requirement): Keel targets
decades-long sessions, so process memory MUST NOT grow with total session log
size. Today it does, on every run attempt:

- `internal/agent/runner.go` `run()` calls `r.loadEvents()` which pages the
  entire session log into a `[]store.Event` (payload copies) before
  `modelViewForAttempt` trims it to the newest anchored checkpoint + retained
  tail. Measured heap ≈ log JSON bytes (2000 turns / 10k events / 90KB tool
  results → 207 MiB; 50k events / 4KB tools → 107 MiB).
- Every per-attempt fact decision (`owedTurn`, `generationBase`,
  `unreadInputs`, `runSelection`, `runSnapshotAnchor`, `pendingLoadedSkills`,
  `lastEventSeq`, `recoverAutomaticCompactions`) linearly scans that full
  slice; `manual_compact.go`, `steering.go`, `fork_prefix.go` and several
  product-layer tools do full-log scans as well.
- Provider request bodies are fully marshalled: `encodeOpenAIRequest` /
  `encodeAnthropicRequest` build `map[string]any` for the whole transcript and
  `json.Marshal` the complete body into `[]byte`, then `bytes.NewReader`.
- `writeJSON` in `internal/httpapi/server.go` marshals every response body in
  memory, including the session event list endpoint.
- Streaming assistant output is not durable: text/thinking deltas live only in
  process memory until `MessageEndEvent` commits the whole `assistant.message`.

## What changes

- **Kernel bounded reads** (`internal/kernel`): new `LogStore` / `Kernel` /
  `Reader` read methods implemented for SQLite, PostgreSQL and MemStore:
  - streaming event pages read by cursor (`StreamEvents`/bounded tail reads) —
    decode-by-page, never accumulate raw events;
  - single-row / indexed fact queries: latest event seq, newest event of a
    kind, newest assistant facts (inputSeqs consumption, stop reason, tool
    calls), newest config rotation, newest selection fact, newest skill pin,
    checkpoint validation probes (compaction event at `upto_seq`, kind at
    `kept_from_seq`), input-withdraw list, unread-input predicate.
- **Runner reads newest anchored checkpoint first and streams only the
  retained tail** through an incremental decoder (`DB page → message →
  encoder`): no `[]store.Event` for the whole session, no full-log scan on the
  run path. Fail-closed when the checkpoint is missing/corrupt/unread-unsafe:
  fall back to a bounded, page-by-page stream of the whole log (still
  incremental, not one giant slice).
- **Provider request bodies stream** incrementally: a chunked
  `io.Pipe`/`io.Reader` body encodes the envelope and one message (or content
  block) at a time instead of materialising the full `[]byte` body
  (`encodeOpenAIRequest`/`encodeAnthropicRequest` gain streaming writers; the
  byte-identical encoder stays for tests/small requests).
- **HTTP JSON responses stream** for large bodies (event list and any large
  JSON): `writeJSON` uses a streaming `json.Encoder` behind a pipe/chunked
  writer; SSE stays as is.
- **Durable incremental streaming write**: draft assistant frames (text,
  thinking, tool output) are persisted as bounded incremental chunks in a
  session-scoped draft table (part rows keyed by attempt/ordinal, sequenced,
  finalize-on-commit, crash recovery discards or resumes), while the
  visible-committed rule stays intact: only the final `assistant.message`
  commit is visible/replayed in transcripts and SSE. Bounded retention and
  prune on commit/abandon.
- **Memory gates**: benchmark/test with a large synthetic log (10k+ events /
  hundreds of MB) asserting per-attempt heap is bounded relative to the
  retained tail, plus a regression guard failing if the run path calls the
  whole-log `loadEvents`.
- **Docs & specs**: "decades-long session, memory independent of total log
  size" written into `docs/ARCHITECTURE.md`, `docs/KERNEL.md`,
  `docs/CHAT-SURFACE.md`, and spec deltas.

## Non-goals

- No wire/event-kind contract break for clients: SSE, `last-event-id`,
  event payload shapes and durable semantics stay identical.
- No change to compaction policy, checkpoint hash rules, or unread-input
  semantics; the same decisions are computed from bounded/indexed queries.
- No backend swap or PG removal (lane #679's own work); additive methods on
  both SQLite and PG stores.
- No frontend window work; another lane owns the web window and the HTTP
  before-cursor route, so API additions remain additive.

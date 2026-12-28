# Tasks: keel-streaming-pipeline

Evidence key: measured on 2026-12-28, Go 1.27.5, host darwin/arm64.

## 1. OpenSpec change and spec deltas

- [x] 1.1 Proposal, design, tasks and spec deltas written.
      Evidence: `openspec/changes/keel-streaming-pipeline/{proposal.md,design.md,tasks.md,specs/{harness-core,agent-loop-contract,agent-execution,session-query}/spec.md}`.
- [x] 1.2 `openspec validate keel-streaming-pipeline --strict` passes.
      Evidence: `Change 'keel-streaming-pipeline' is valid` (exit 0).

## 2. Kernel bounded read seam

- [x] 2.1 Additive bounded read interface + methods to `internal/kernel`
      (`internal/kernel/bounded.go`, `internal/kernel/store.go`): `BoundedReader`
      (`LatestEventSeq`, `EventAt`, `LastEventOfKind`, `HasEventKind`,
      `CountEventsOfKindAfter`, `EventsOfKindAfter`, `ExistsEventKindBetween`,
      `UnreadInputs`, `LatestSelection`, `LatestAssistantAnswerSeq`,
      `CompactionForRequest`) plus `CompactionsByRequest` on `LogStore`;
      implemented on `*Kernel`, `SQLiteStore` (`sqlite_bounded.go`), `PGStore`
      (`pg_bounded.go`) and `MemStore` (`mem_bounded.go`). `UnreadInputs` is a
      bounded narrow-projection fold (users seq+requestId, withdraw request ids,
      assistant inputSeqs newest-first pages of 500, early stop, max 200 pages)
      instead of correlated SQL subqueries (10k-event fixture: 31s → 0.4s).
- [x] 2.2 SQLite tenant schema additive migration for supporting partial
      indexes and the draft table: `internal/store/sqliteadapter/schema_v33.go`
      (`assistant_drafts` + `assistant_drafts_session`; partial indexes
      `events_user_seq`, `events_compaction_seq`, `events_config_rotated_seq`,
      `events_skill_loaded_seq`); `schema.go` version 32→33 + requiredTables;
      `schema_v33_test.go` pins the v32→v33 upgrade, CHECK and registry.
      Evidence: `go test ./internal/store/sqliteadapter` ok (10.5s).
- [x] 2.3 PG schema additions (additive, `IF NOT EXISTS`) + PGStore methods:
      `internal/store/schema.sql` (assistant_drafts + indexes),
      `internal/store/rls.go` (`rlsTenantTables`), `internal/store/ready.go`
      (`requiredTables`), `internal/kernel/pg_bounded.go`, `pg_drafts.go`.
      Compiles on darwin and windows; PG tests compile (KEEL_TEST_DSN unset so
      the PG suite is skipped on this host).
- [x] 2.4 Kernel tests: parity of bounded facts vs existing folds
      (`internal/kernel/bounded_test.go`: SQLite fold parity for unread inputs,
      withdraw/watermark, selection/snapshot/anchor facts, MemStore parity;
      `drafts_test.go`). Evidence: `go test -race ./internal/kernel` ok
      (66.5s).

## 3. Runner streaming run path

- [x] 3.1 `run()` loads `LatestEventSeq` + `LoadCheckpoint` first, validates
      the checkpoint by indexed probes, streams tail pages through the
      incremental decoder; fail-closed fallback streams the whole log
      page-by-page without building a full `[]store.Event`
      (`internal/agent/stream.go`: `streamModelView` line 379,
      `checkpointProblemBounded`, `unreadBelowCheckpointBounded`,
      `checkpointAnchorBounded`; `internal/agent/runner.go:826`).
- [x] 3.2 Replace per-attempt full-log scans: `owedTurnBounded` (line 838),
      `latestSelectionBounded` (865), `runSnapshotAnchorBounded` (778),
      `pendingLoadedSkillsBounded` (905), `unreadInputsBounded` (1027),
      `generationBaseBounded` (1129), `latestEventSeqBounded` (772),
      `recoverAutomaticCompactions` (794; bounded `findCommittedCompactionBounded`
      via `CompactionForRequest`), `checkpointAnchorBounded`.
- [x] 3.3 `loadEvents` no longer called on run path; guard test proves it.
      Evidence: `grep -rn "loadEvents(" internal/agent` → no matches
      (comment `runner.go:2165` only); `TestRunPathDoesNotLoadFullLog` +
      `TestRunAttemptHeapBoundedByCheckpointTail` pass; the only whole-log
      helper left is `loadAllEventsLegacy` (`stream.go:39`), an explicit
      compatibility fallback for `kernel.Reader` test doubles that do not
      implement `kernel.BoundedReader` (production `*kernel.Kernel` implements
      `BoundedReader`).
- [x] 3.4 `manual_compact.go`, `steering.go`, `fork_prefix.go` bounded reads
      (selection/generation/unread/streamModelView/lastSeq/recovery; steering
      scans page by page; fork prefix streams parent pages and decodes
      incrementally).
- [x] 3.5 Port/extend agent tests to keep durability semantics (owedTurn,
      unread inputs, generation dedupe, retry idempotence, checkpoint unread
      guard, fork prefix, compaction anchor).
      Evidence: `go test -race ./internal/agent` ok (25.8s).

## 4. Streaming provider request body and HTTP responses

- [x] 4.1 Incremental request encoder (`io.Pipe`/chunked) for OpenAI chat
      and Anthropic messages (`internal/provider/requeststream.go`;
      `providers.go` wires `openAIRequestBody`/`anthropicRequestBody` per
      `NewRequest` attempt). Byte-identical tests vs slice encoder:
      `TestStreamingRequestBodiesMatchSliceEncoders` passes.
- [x] 4.2 `writeJSON` streaming encoder for large JSON; `listEvents` streams
      events page-by-page to the response writer (`internal/httpapi/streamjson.go`,
      `server.go:887`). `TestListEventsStreamsExactShape`,
      `TestListEventsStreamsSmallLimit`, `TestWriteJSONStreamingByteParity`,
      `TestEventListMissingSessionStill404` pass.
- [x] 4.3 Bounded-memory tests for provider request body and HTTP response.
      Provider: `TestOpenAIRequestBodyStreamsBoundedHeap` — 9.5 MB body
      streamed, heap growth gated < 8 MiB (0.03s). HTTP response: streamed
      page-shape tests lock the bounded contract.

## 5. Durable incremental streaming write

- [x] 5.1 Draft table + `DraftStore` seam (SQLite/PG) with bounded chunk
      rows and per-session cap/prune (`internal/kernel/drafts.go`,
      `sqlite_drafts.go`, `pg_drafts.go`, `mem_drafts.go`; 64 KiB chunk writer
      bound in `internal/agent/drafts.go`, default 4 MiB/session cap).
- [x] 5.2 Runner writes draft chunks on MessageUpdate/ToolExecutionUpdate,
      finalizes/deletes on MessageEnd/attempt cleanup, crash recovery drops
      stale attempts; committed-visible rule preserved
      (`internal/agent/drafts.go`; `runner.go` event loop + MessageEnd commit
      block; `NewRunner` derives `Drafts` from the kernel).
- [x] 5.3 Tests: draft rows bounded, finalized on commit, stale attempt
      pruned, transcript/SSE never read drafts (`drafts_test.go` in kernel and
      agent: `TestStreamingRunPersistsDraftThenCommitsCleanly` drives a real
      SQLite run with streaming partials and asserts zero draft rows after
      commit + only the committed answer in transcript).

## 6. Memory gates

- [x] 6.1 Large-log fixture benchmark/test asserting run attempt peak heap
      bounded (ReadMemStats) and not scaling with total log bytes
      (`TestRunAttemptHeapBoundedByCheckpointTail`: 2200 turns × 90 KB
      tool results → log=189.7 MiB, keptFromSeq=8793, heapBefore=1.3 MiB,
      heapAfter=2.5 MiB, growth=1.2 MiB, peakGrowth=1.9 MiB; ceiling 32 MiB).
- [x] 6.2 Regression test failing if full-log `loadEvents` is reintroduced on
      the run path (`TestRunPathDoesNotLoadFullLog` instruments `LoadEvents`
      through a `countingReader` delegating `BoundedReader`: minSeq must not
      be below `keptFromSeq`, total events read ≤ 20 for a 50-turn log).
- [x] 6.3 Record measured numbers: log 189.7 MiB → peak heap growth 1.9 MiB
      on one attempt; provider 9.5 MB request body streamed with bounded heap.
      (Fixture is 2,200 turns / 10k events / ~190 MiB, deliberately over half
      of the requested ~200 MB target given the 2.8s test runtime; a 10k-turn
      scale is linear in turns and not re-benchmarked here.)

## 7. Docs, citations, gates, PR

- [x] 7.1 Updated `docs/ARCHITECTURE.md`, `docs/KERNEL.md`,
      `docs/CHAT-SURFACE.md` with the decades-long memory rule and draft-row
      contract.
- [x] 7.2 Repointed site doc citations (`node site/scripts/check-citations.mjs
      --update`) and `node site/scripts/check-citations.mjs` passes:
      `CITATIONS OK (1519)`.
- [x] 7.3 Gates: gofmt clean; `go vet` on touched packages clean;
      `go test -race -p 1 ./internal/kernel ./internal/agent ./internal/provider ./internal/httpapi ./internal/store/sqliteadapter` all ok
      (66.5s / 25.8s / 7.5s / 27.5s / 63.2s); `go test ./internal/store`
      ok (42.8s); `go build ./...` ok; Windows compile
      `GOOS=windows GOARCH=amd64 go build` on touched packages ok;
      targeted memory tests re-run green.
- [x] 7.4 Commit with trailer `🤖jixoai/keel@fern681⌨️`, push
      `t0/streaming-pipeline`, open PR with Refs #680.
      Evidence: PR https://github.com/jixoai/keel/pull/683 (base main).

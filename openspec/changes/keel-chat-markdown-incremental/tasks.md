# Tasks: keel-chat-markdown-incremental

## 1. Reproduction (issue #117)

- [x] 1.1 Trace SSE `partial` → store → `AssistantText`: the server sends
      `{type, delta}` suffixes (`internal/harnessext/streamtee.go`,
      `internal/harnessapi/partials.go`), the renderer expects
      `PartialFrame.text` = whole text (`packages/chat-surface/src/types.ts`),
      and v0.12.0's `web/src/data/http.ts` `frame()` copied `delta` into
      `text`.
- [x] 1.2 Frame-by-frame reproduction with the canonical fixture
      (`web/src/screens/chat-markdown-fixture.ts`) through a scripted
      OpenAI-compatible upstream: 4 `thinking.delta` + 68 `assistant.delta`
      frames, no empty deltas, no SSE ids
      (`evidence/delta-sequence.json`, `evidence/evidence-mock-frames.sse`).
- [x] 1.3 Real upstream (Magpie `group/free`, credentials from the account's
      env file only), ONE redacted trace
      (`evidence/real-magpie-sequence.json`): one `user.message`, two
      upstream-error attempts that committed no text and streamed no partials,
      then one successful attempt with 22 `thinking.delta` + 96
      `assistant.delta` frames, deltas 1–33 characters, committed
      `assistant.message` 1,183 characters. The advisory stream reconstructed
      983 characters and diverged from the commit after a 137-character
      prefix: the commit is authoritative (recorded in the trace).
- [x] 1.4 UI before/after at 390: v0.12.0 shows one fragment (`目`, `sh`) and
      the full document only at completion; the fix shows the earlier blocks
      plus the new delta.

## 2. Fix

- [x] 2.1 `web/src/data/partial-stream.ts`: `PartialAccumulator` — append
      `assistant.delta`, replace on a cumulative `text`, ignore
      `thinking.delta` / `mcp.progress`.
- [x] 2.2 `HttpEventSource.stream()`: one accumulator per subscription
      (survives reconnects), reset on `assistant.message` / `run.finished` /
      `run.failed`; `frame()` forwards the parsed payload instead of renaming
      `delta` to `text`.
- [x] 2.3 The renderer is unchanged: the same `MessageResponse` renders the
      accumulated partial and the committed text, so the commit does not
      re-wrap. The chat core gains only the lifecycle fix: the engine clears
      its displayed partial on every applied boundary, including resync pages
      and gap-buffer flushes (`onApplied` hook in the projection).
- [x] 2.4 Server: `publishDelta` marks rewrites (and the empty rewrite) with
      `replace: true`; the SSE handler fixes a committed-seq watermark and
      subscribes to partials only after the COMPLETE backlog through it is
      written, so the resume snapshot cannot precede a boundary (single or
      multi-page); an active-but-empty snapshot is resumed as an empty
      `replace` frame.
- [x] 2.5 Ordering the snapshot against the committed cursor: the hub keeps a
      per-session publish generation, sampled with the watermark; the snapshot
      is served only while the generation is unchanged
      (`SubscribeResumeAt`), so a boundary committed while the backlog is
      written cannot be seeded into it. A failed watermark read retries
      instead of falling back to an unversioned snapshot, and the generation
      is re-fixed (bounded) so the newer boundary is written first.
- [x] 2.6 Binding the snapshot to its committed boundary (review P1): every
      resume snapshot carries the `assistant.message` seq that committed its
      text (`PartialHub.CommitMessage`, fed by the runner's
      `MessageCommitted` observer through `servicehost`/`serve`). Text is sent
      only when that boundary is at or below the client's watermark; an
      uncommitted draft or a newer boundary is answered with an id-less empty
      `replace`, and the boundary event replays the body. The boundary commit
      advances the generation exactly once, so a snapshot sampled before it is
      never paired with the old watermark.
      The commit callback carries the committed answer text and binds only a
      snapshot that still equals it (review P1b): the loop's event buffer lets
      A's callback arrive after the next message's first draft replaced the
      snapshot, and that draft must not be labeled with A's boundary. A
      mismatch is ignored and the safe empty replacement applies.
- [x] 2.7 Preview lifecycle (review P1): the stream decorator no longer clears
      the snapshot (its end races the buffered `MessageEnd` the runner still
      commits). The runner's `StreamSettled` hook runs once after the loop
      exits, so `ClearSnapshot` always follows every possible commit; a run
      that errors or is cancelled before a commit still clears its draft.
- [x] 2.8 Generation lifecycle (review P2): `ReleaseSession` closes every
      subscriber channel under the hub lock (a pump observes the close and
      exits), drops the session's text and generation entry, and records a
      bounded released tombstone so a cancelled producer's trailing frames
      cannot re-create the archived state. A legitimate new stream clears the
      tombstone (`BeginStream`). The session archive path cancels the active
      run first (`ArchiveSessionState`), then archives and releases. The
      generation comes from a process-wide monotonic counter, so a stale
      reader that sampled a released value sees "no generation" and can never
      resume into a re-created incarnation of the same session id.

## 3. Tests

- [x] 3.1 `web/src/data/partial-stream.test.ts` — real SSE bytes through the
      real transport: monotonic accumulation across a multi-block fixture,
      provider rewrite (`replace`), the empty rewrite, resume snapshot after
      a disconnect, `run.failed` reset,
      thinking/progress isolation, reset at the committed boundary,
      frame split across network reads, and the engine-level
      `partialText()` = whole reply. Every stream/attach is cancelled in a
      `finally` block so no reconnect timer leaks.
- [x] 3.2 `packages/chat-surface/test/resume.test.ts` covers a run that ends
      with `run.finished` and no `assistant.message`, a boundary applied
      through a resync page (`applyMany`, then the stream copy is a
      duplicate), and a boundary flushed from the gap buffer: the displayed
      partial is cleared on each path.
- [x] 3.3 Go tests: `internal/harnessext/partials_resume_test.go` covers the
      rewrite flag, the empty rewrite, snapshot/resume partition and teardown,
      the boundary/watermark pairing (live draft → empty, below the boundary →
      empty, at the boundary → the committed text, stale generation → nothing)
      and the release/stale-generation case; `internal/harnessapi/partials_sse_test.go`
      asserts the id-less resume frame over the real SSE endpoint and that
      committed events still drive the cursor, including the empty replacement
      before the boundary commits; `internal/harnessapi/partials_order_test.go`
      pins the subscribe-after-complete-backlog order over two 200-event pages
      with a boundary as the last event (it fails on the pre-fix order), a
      watermark-read failure that must retry and still write the whole backlog
      instead of subscribing unversioned, and a publish during the watermark
      read that withholds the snapshot from the moved generation.
- [x] 3.5 `internal/httpapi/resume_watermark_test.go` is the discriminating
      interleaving test: the watermark read races the boundary commit, the
      stream must write the boundary before any replacement carrying the
      draft's text, the failed read keeps the client's old cursor, the
      boundary commit advances the generation exactly once, and the resume at
      the boundary is exactly the published deltas. The recorded
      `SubscribePartialsAt` pairs assert no snapshot text ever rides a
      watermark below its boundary.
- [x] 3.6 Production lifecycle tests: `internal/harnessext/partials_production_test.go`
      drives the real `StreamTee` + `agent.Runner`: inside `MessageCommitted`
      the live snapshot must still resume with the full body (it fails when
      the decorator clears first), and after `Run` returns the settled hook
      has left no snapshot; a cancelled run with no commit clears its draft
      too. `TestPartialCommitBindsOnlyTheCommittedMessage` pins the late
      callback: `CommitMessage(seqA, textA)` against a newer draft must not
      bind or advance the generation.
- [x] 3.7 Release/archive tests: `TestPartialHubReleaseClosesSubscribersAndBlocksDyingProducers`
      and `TestArchiveSessionStateCancelsBeforeRelease` assert the subscriber
      channel closes, `Stats()` drops to zero, the cancel runs before the
      archive/release, trailing publishes cannot resurrect state, and a new
      stream clears the tombstone. `internal/harnessapi/partials_release_test.go`
      proves the transport pump exits when the hub closes the channel.
- [x] 3.4 `nsh check` clean on the pinned nsh 0.8.1; `partial-stream.test.ts`
      green (see §5.3 for the exact count). The full-suite numbers recorded in
      the first revision (804/825) predate this round's new tests and are not
      re-claimed here; the changed-area suites are the gate.

## 4. Evidence

- [x] 4.1 Mid-stream and completed shots at 390 and 1280 on the canonical
      fixture (`evidence/shots/web/after-390-*`, `after-1280-*`).
- [x] 4.2 v0.12.0 before shots at 390 (`before-390-delta*`,
      `before-390-complete`).
- [x] 4.3 Scripted upstream frames (`evidence-mock-frames.sse`, 3-char pieces)
      with a committed reproducible script at
      `evidence/tools/mock-upstream.cjs`; ONE redacted real capture
      (`evidence/real-magpie-sequence.json`) with committed seqs, per-type
      counts and the streamed-vs-committed comparison;
      `evidence/delta-sequence.json` holds only the scripted row.
- [x] 4.4 `web/evidence/chat-markdown-incremental.template.tsx` reproduces
      the before/after matrix on the harness; the 1280 before capture through
      the live v0.12.0 bundle was blocked by that build's renderer wedging
      the browser capture path (documented in `evidence/README.md`).

## 5. Gates

- [x] 5.1 SSE event names and cursor semantics unchanged: every partial,
      including the resume snapshot, is id-less and cannot move
      `Last-Event-ID`. A reconnect may now open with that partial-shaped frame
      before the committed backlog, which is the intended resume. The
      `replace` field is additive (alpha zero-compat); nsh pin/lock untouched.
- [x] 5.3 Gates run on this head: Go `harnessext` + `harnessapi` (with
      `KEEL_TEST_DSN`), `partial-stream.test.ts` 9/9 on pinned nsh 0.8.1,
      `bun test` in `packages/chat-surface` 70/70, `openspec validate --strict`
      valid.
- [x] 5.2 Servers, mock upstream and browser tabs recycled with `lsof`
      evidence.

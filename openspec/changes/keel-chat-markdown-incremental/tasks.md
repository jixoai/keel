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
      (`SubscribeResumeIf`), so a boundary committed while the backlog is
      written cannot be seeded into it. A failed watermark read retries
      instead of falling back to an unversioned snapshot, and the generation
      is re-fixed (bounded) so the newer boundary is written first.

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
      rewrite flag, the empty rewrite, snapshot/resume partition and teardown;
      `internal/harnessapi/partials_sse_test.go` asserts the id-less resume
      frame over the real SSE endpoint and that committed events still drive
      the cursor; `internal/harnessapi/partials_order_test.go` pins the
      subscribe-after-complete-backlog order over two 200-event pages with a
      boundary as the last event (it fails on the pre-fix order), a
      watermark-read failure that must retry and still write the whole backlog
      instead of subscribing unversioned, and a publish during the watermark
      read that withholds the snapshot from the moved generation.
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

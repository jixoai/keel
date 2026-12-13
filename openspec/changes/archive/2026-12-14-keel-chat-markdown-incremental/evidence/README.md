# Evidence: keel-chat-markdown-incremental (issue #117)

## What was measured

One canonical reply — `web/src/screens/chat-markdown-fixture.ts` `RICH`
(heading, hard-break paragraph, table, ts fence, nested list, quote, link,
zh/en mix) — streamed through **keel's own pipeline** to the **real web app**:

```
scripted OpenAI-compatible upstream (:13731)
  → provider decoder → harnessext.StreamTee → PartialHub
  → harnessapi.PartialSource → SSE `event: partial` (:13730)
  → web/src/data/http.ts (transport) → @keel/chat-surface engine
  → store.partial → messages.tsx AssistantText → MessageResponse
```

The scripted upstream sends the same frame shape a real gateway sends
(`choices[0].delta.content`), and the real Magpie `group/free` run below uses
the actual gateway. Nothing in the app was patched for the capture.

## Frame shape — exactly what is scripted and what is real

**Scripted:** `evidence-mock-frames.sse` is the raw SSE capture of the scripted
upstream (`tools/mock-upstream.cjs`, committed beside this README) streaming
the canonical fixture through keel's pipeline. `delta-sequence.json` summarises
that capture (frame counts, type split, delta-length bounds, samples) — it is
**scripted only**, not a real-gateway capture, and it holds exactly one row.

**Real:** `real-magpie-sequence.json` is the one redacted capture of a live
Magpie `group/free` request through keel's SSE route. It records the ordered
committed frames with their seqs and stop reasons, per-frame types, delta
lengths and the streamed-vs-committed comparison; it omits the answer's prose
and any credential material. The account's `KEEL_AITEST_*` variables were read
into the server process from the env file; no key value appears in the trace or
logs. That request produced six attempt events plus one user event: `user.message`
#1, then two upstream-error attempts (`assistant.message` #2/#4 + `run.finished`
#3/#5, no text and no partials), then one successful attempt (`assistant.message`
# with 1,183 characters + `run.finished` #7), which is where all 118 partials
belong.

| capture | partial frames | types | empty deltas | delta length | SSE id on partials |
|---|---|---|---|---|---|
| scripted fixture, 120 ms | 72 | 4 `thinking.delta`, 68 `assistant.delta` | 0 | 1–6 chars | no |
| real Magpie `group/free`, successful attempt | 118 | 22 `thinking.delta`, 96 `assistant.delta` | 0 | 1–33 chars | no |

Every `assistant.delta` in the captures is a **suffix** (`## `, `发布检`,
`查\n\n`, …), and the committed `assistant.message` carries the whole text
(203 scripted / 1,183 real). That is the shape the v0.12.0 transport mistook
for `PartialFrame.text`. A provider rewrite in that shape would be marked
`replace: true` by this change; neither capture triggered one, so
`web/src/data/partial-stream.test.ts` drives the rewrite frame explicitly,
including the empty rewrite.

The real capture is also a recorded **limitation**: its advisory delta stream
reconstructs 983 characters against the committed 1,183, matching the committed
text only for the first 137 characters and then diverging. Partials are
best-effort; the commit is authoritative (`streamedVsCommitted` in the trace).

## Shots (same fixture, real app)

| file | what it shows |
|---|---|
| `shots/web/before-390-delta.png` | v0.12.0, streaming: the answer area holds only the newest delta `目` |
| `shots/web/before-390-delta-2.png` | v0.12.0, streaming: only `sh` — the earlier paragraph and heading are gone |
| `shots/web/before-390-complete.png` | v0.12.0, completed: the whole document appears at once |
| `shots/web/after-390-mid-paragraph.png` | fixed, streaming: heading + `第一行说明。` + the growing `secol` |
| `shots/web/after-390-mid-table.png` | fixed, streaming: heading, both lines, table header + `构建` row building |
| `shots/web/after-390-complete.png` | fixed, completed: full answer, `完成 · 9.6s` |
| `shots/web/after-1280-mid-paragraph.png` | fixed, streaming at 1280: heading + first line + partial second line |
| `shots/web/after-1280-mid-table.png` | fixed, 1280: table complete, open fence rendered as a code block, list starting |
| `shots/web/after-1280-complete.png` | fixed, 1280, completed: table, code, nested list, quote, link |

The before shots come from the **v0.12.0 bundle** (built from `386eae2a`,
v0.12.0's head — this branch is now rebased onto `66b4eb21`) served on :13732
against the same scripted upstream; the after shots come from this head on
:13730. Same fixture, same 120 ms cadence. Viewports differ by platform: the
live shots are 390×844 and 1280×800 (the app's browser host), the harness
shots are 390×844 and 1280×844 (the harness's window).

Runtime note: the local `nsh` CLI self-updated 0.8.1 → 0.9.0 during this
session. The after bundle (built 15:29) used nsh-extra 0.8.1; the before
bundle (built 15:52) resolved nsh-extra 0.9.0. The defect under test is
`web/src/data/http.ts` and reproduces under both runtimes; `web/nsh.lock` is
restored to 0.8.1 and is not part of this change.

**Live 1280 before gap:** the 1280 *before* frame could not be captured from
the running v0.12.0 page: during a run it stops answering the browser capture
path (`screenshot` and `domSnapshot` time out for 30 s; the page answers again
after the run). The data-level before/after is in
`web/src/data/partial-stream.test.ts` (red on the v0.12.0 mapping, green on
this head). The harness template below renders the before/after matrix on the
production `TurnRow` at **both widths**; its committed shots
(`shots/web/harness-1280-before-delta.png`,
`harness-1280-after-open-fence.png`, `harness-1280-after-complete.png`,
`harness-390-before-delta.png`, `harness-390-after-accumulated-table.png`,
`harness-390-after-open-fence.png`) supply the 1280 before/after pair that the
live run could not. The template was re-run on this head with pinned nsh 0.8.1
and passed 1/1:

```bash
# from the repository root; web build needs llvm-ar + wasm-bindgen 0.2.129 on PATH
sed 's#__REPORT_DIR__#<this directory>#g' \
  web/evidence/chat-markdown-incremental.template.tsx > \
  web/chat-markdown-incremental.test.tsx
cd web && nsh test --target web chat-markdown-incremental.test.tsx
```

## Reproduce the live capture

From the repository root:

```bash
CHANGES=openspec/changes/keel-chat-markdown-incremental/evidence

# 1. scripted upstream (fixture split into 3-char deltas, 120 ms apart)
MOCK_DELAY_MS=120 MOCK_CHUNK=3 node "$CHANGES/tools/mock-upstream.cjs"   # :13731

# 2. keel serve hosting the web build (auth local-only, SQLite)
KEEL_HOME=<fresh> KEEL_SECRET_KEY=<32 bytes> \
KEEL_MODEL=md-fixture KEEL_PROTOCOL=openai \
KEEL_BASE_URL=http://127.0.0.1:13731/v1 KEEL_API_KEY=local-dummy \
  keel serve --project <dir with keel.toml> --web-dir web/dist/web/keel   # :13730

# 3. point the seeded owner bot at the model, open a session, send
curl -X PATCH :13730/v1/bots/owner -d '{"defaultModel":{"providerId":"openai","modelId":"md-fixture"}}'
curl -X POST :13730/v1/sessions -d '{"botId":"owner"}'
# then type a prompt in the app and screenshot mid-run
```

The real-upstream run used the same `keel serve` with
`KEEL_MODEL=group/free` and the account's `KEEL_AITEST_*` variables mapped to
`KEEL_BASE_URL` / `KEEL_API_KEY` (values read from the env file, never
printed); the frames were captured with
`curl -N '.../events/stream?after=0&partials=1'` while submitting one prompt,
then reduced to `real-magpie-sequence.json` (no prose or key values).

## Notes

- The scripted upstream also emits a short `thinking.delta` phase before the
  answer; on v0.12.0 those frames replaced the answer text, and an
  `mcp.progress` frame (no `delta`) blanked it. The fixed transport keeps
  them out of the answer.
- Per-frame cost: nsh 0.8.1's `TextView` re-parses the whole document each
  frame. With the scripted 120 ms cadence the page stayed responsive
  (evaluate round-trips 3–13 ms); with a long real answer the page was slow
  to answer automation during the run and fine afterwards. That cost is what
  nsh 0.9's `MarkdownStream` (parallel `task/nsh-0.9`) targets; it consumes
  the cumulative text this change produces. The nsh pin/lock is unchanged
  here.
- SSE event names, ordering, id rules and cursor semantics are unchanged: a
  partial (including the resume snapshot) still carries no SSE id and never
  moves `Last-Event-ID`; a reconnect replays committed events from the cursor
  and the snapshot restores the in-flight preview beside them.

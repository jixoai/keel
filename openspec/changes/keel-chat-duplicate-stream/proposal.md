# Proposal: keel-chat-duplicate-stream

> Issue: jixoai/keel#759 (Owner 2026-12-31 screenshot report: 「你看，出现了
> 双重复制按钮，而且出现了两同样的消息体」).
> Branch `task/owner-759-duplicate-stream`, base `origin/main` @ `983849172`.
> Amends the resume contract introduced by `keel-chat-markdown-incremental`
> (#117/#123; archived) and the turn/action rendering from `keel-ai-elements-adoption`.

## Why

The Owner's screenshot of a running turn (#3, 「运行中」) shows three defects
that compound:

1. **The same paragraph rendered twice.** A tool card caption
   (「工作中 3 分 17 秒 / 我来把这条视频交给 `video-knowledge-miner`，让它按
   skill 中的 S1–S7 流程处理。」) sits above the **same paragraph** rendered
   first plain (settled) and then again with a green streaming caret. Root
   causes:
   - The server's partial resume snapshot serves the **committed** body. After
     `CommitMessage(seq, text)` the hub kept the text and marked it
     `committed = seq`; `SubscribeResumeAt` served that text (`Replace: true`)
     to any reconnect whose watermark covered the boundary. The client adopts
     the replacement as `latestPartial`, so a committed `assistant.message`
     **and** an equal partial preview are on screen together; `TurnRow` rendered
     the committed `segment.assistantText` (plain) and the partial preview
     (with caret) side by side — the duplicate paragraph pair in the report.
   - `TurnRow` renders both unconditionally (`<AssistantText text={segment.assistantText}>
     {streamInSegment() && <AssistantText text={partialText} streaming>}`); there
     is no equality/extension check, so even a preview that equals or extends
     the committed text paints a second copy.
   - The last segment's closed fold caption previews `firstLineOf(assistantText)`
     — the very paragraph the fold's answer renders just below it outside the
     fold — so the tool-card caption repeats the body (the screenshot's
     「工作中 3 分 17 秒 / 我来把…」 above the paragraph).
2. **Two copy buttons at once.** `ActionLine` reveals on
   `hoveredTurn() === props.turnId`; the user message row and the assistant
   reply of the same turn share the turn id, and the running turn's action line
   is `pinned` (always visible). Hovering the reply revealed the user message's
   isolated 「复制」 above the Keel header together with the bottom
   「复制回答」. (On touch/terminal every action line is always visible, so the
   active turn showed both copies permanently.)
3. **A stale preview sits beside the running turn.** The duplicate partial also
   had a live caret for text that was already committed; the running turn's
   bottom row carried both the loading status and a copy answer for the same
   body.

## What changes

- **Server: the partial resume snapshot is the live UNCOMMITTED draft only.**
  - `PartialHub.CommitMessage(tenant, session, seq, text)` now **drops** the
    draft when the message that produced it commits (text equal, or the draft
    came from a provider stream that already ended: `StreamTee` calls
    `BeginStream`/`EndStream` per provider request and tags its frames with the
    stream token). The committed body is owned by the `assistant.message`
    event; it is never replayed as a partial preview. A next message's live
    draft (active stream, different text) survives a late callback (the #123
    P1b race is preserved). A new stream's first frame starts a fresh draft
    instead of gluing onto the previous one.
  - `SubscribeResumeAt(tenant, session, watermark, epoch)` serves the draft
    (whole text, `Replace: true`) only while the generation is unchanged; it
    never serves committed text. A commit drops the draft and advances the
    generation once (only when a draft was dropped), so a subscription that
    sampled the pre-commit generation is live-only and the replayed event owns
    the body. `StreamTee` releases its stream token BEFORE forwarding the
    terminal `StreamDoneEvent`/`StreamErrorEvent` (review P2-1), giving the
    runner's commit a strict happens-before so a provider-rewritten final
    answer still drops its draft on commit (the deferred release covers the
    cancel/cancel-error exits).
  - The SSE handler still subscribes only after the complete backlog through
    its watermark is on the wire (unchanged contract for ordering); the
    watermark no longer selects snapshot text.
- **UI: the live preview overlays the committed answer, never duplicates it.**
  - New pure helper `turnStreamPreview(partialText, committedText)` in
    `web/src/weights/workspace-chat/turn-row.machine.ts`:
    `none` (no/whitespace partial), `duplicate` (partial equals committed OR is
    a strict prefix of it — the committed paragraph renders once and the partial
    is hidden), `extend` (the partial strictly continues the committed text —
    only the streaming preview renders), `preview` (a new step's text after
    committed steps). `TurnRow` consumes it: the committed `AssistantText`
    renders unless the preview extends it; the preview renders only for
    `extend`/`preview`. A strict-prefix partial MUST NOT replace the longer
    committed paragraph (review P1-1).
  - New pure helper `segmentHintKind(...)` in
    `web/src/weights/workspace-chat/messages.machine.ts`: the last segment's
    closed fold header hints at its evidence (thinking, then tool count) — its
    answer is rendered outside the fold, so the caption no longer repeats the
    body; earlier segments keep the text preview.
- **UI: one copy action per message, revealed per message.**
  - `ActionLine` reveals on the **message's own hover key** (`user:<requestId>`
    for the user line, `turn:<turnId>` for the assistant line): hovering the
    reply reveals the reply's line only; hovering the user bubble reveals the
    user copy only. The `pinned` override (running turn's bottom row) still
    keeps `复制回答` / status visible. (Known pre-existing limitation: the
    shared `hoveredTurn` key is session-unscoped, so two sessions with the same
    turn id can share hover state while both are mounted; recorded, not changed
    here.)
  - While the running turn's pinned bottom row carries the copyable answer
    (`copyText()` non-empty), the user message's own copy button is suppressed
    (its action line keeps time and place), so the running turn shows **one**
    copy action. When the turn settles the user copy returns; a turn with no
    answer yet shows the user copy only.
- **Tests (non-vacuous).**
  - Go: `partials_resume_test.go` (live draft resume, commit drops the draft,
    late commit spares the next draft, finished-stream draft dropped even when
    the provider rewrote the final text), `partials_production_test.go` (the
    real StreamTee + runner: the draft resumes inside `MessageCommitted`, then
    the commit drops it and no preview follows), `partials_sse_test.go` (a
    reconnect at the boundary replays no partial), `resume_watermark_test.go`
    (no committed body as a partial preview; the next live draft resumes as
    the whole draft).
  - Web: `message-markdown.test.tsx` adds `streaming-committed` (committed text
    + equal partial + tool card) and `streaming-extend` phases asserting the
    paragraph renders once, the tool card stays, and one copy action is on
    screen; `conversation.web.test.tsx` adds browser cases for the running
    harness (one paragraph, one `复制回答`, no `复制`), the settled harness
    (one paragraph, one copy per message), and hover reveal isolation at 1280
    (hovering the reply leaves the user line at opacity 0 and vice versa);
    `per-weight.machine.test.ts` pins `turnStreamPreview` and
    `segmentHintKind`.
  - Before/after: the new TUI/web cases fail on base (`message-markdown` base
    prints the paragraph twice and shows both 复制 and 复制回答; the web hover
    case fails when hover keys are shared; the prefix case reproduces the
    truncated-partial defect of the old prefix classification), then pass on
    head. `StreamTee`'s pre-Emit token release is pinned by a happens-before
    test that fails when only the deferred release exists (review P2-1).

## Impact

- Affected specs: `chat-markdown` (resume snapshot = live draft only; a
  committed body is never replayed as a preview), `app-shell` (对话面: one
  copy action per message, per-message hover reveal, the fold caption does not
  repeat the body).
- Affected code: `internal/harnessext/turns.go`,
  `internal/harnessext/streamtee.go`,
  `web/src/weights/workspace-chat/{turn-row.machine.ts,messages.machine.ts,messages-weight.tsx}`,
  tests (`internal/harnessext/partials_resume_test.go`,
  `internal/harnessext/partials_production_test.go`,
  `internal/harnessapi/partials_sse_test.go`,
  `internal/httpapi/resume_watermark_test.go`,
  `web/src/screens/{message-markdown.harness.tsx,message-markdown.test.tsx,conversation.web.test.tsx}`,
  `web/src/weights/workspace-chat/per-weight.machine.test.ts`) and
  `site/docs/{,zh/}harness/streaming-and-partial.md` + `site/citations.lock.json`
  (the `Stats` citation line moved).
- Wire shape unchanged: partial frames stay id-less, `Replace` semantics
  unchanged; `Partial.stream` is hub-internal (not serialized). No event-kind,
  schema, or cursor change. No `nsh.lock` change.

## Known notes

- The Owner's screenshot shows a Windows desktop session; the evidence is the
  packaged web build (`nsh package --target web`) at 1280 dark/light and 390
  with the production `messages.harness.tsx` running/settled/prefix states (the
  same components the native shell mounts); macOS-native capture is not claimed.
- A turn whose committed answer arrives while a *new* stream is already
  streaming (a fast multi-step turn) keeps the new draft; the settled body and
  the new preview render per `turnStreamPreview` (`extend`/`preview`/`duplicate`).
- Late-commit + new-stream reconnect transient: if a client reconnects in the
  window between an old message's late commit callback and the new stream's
  next delta, the snapshot can hold the new stream's draft at the old epoch
  boundary; the new draft's first delta after reconnect is an id-less plain
  suffix that appends to the resumed draft (normal accumulation) — recorded as
  a transient, not a defect (the commit does not advance the generation when no
  draft matched).
- `hoveredTurn` is unscoped by session (pre-existing); per-message keys
  (`user:<requestId>` / `turn:<turnId>`) fix the Owner #759 coupling within a
  conversation; the cross-session collision is recorded for a later change.

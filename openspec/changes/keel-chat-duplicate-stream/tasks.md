# Tasks: keel-chat-duplicate-stream

## 1. Root-cause reproduction (issue #759)

- [x] 1.1 Reproduce the duplicate paragraph on the production `TurnRow`
      harness: the turn carries the committed segment text and a partial equal
      to it (the server's resume snapshot replayed the committed body); base
      prints the paragraph twice (plain + caret) and shows both the user's
      `复制` and the turn's `复制回答` on the running turn.
- [x] 1.2 Reproduce the hover coupling on the packaged web app at 1280: the
      user message's and the assistant reply's `ActionLine` share the turn id,
      so hovering the reply (or the always-visible running row) reveals both
      copy buttons at once.

## 2. Server: resume snapshot is the live draft only

- [x] 2.1 `PartialHub.CommitMessage` drops the draft when the committing
      model stream finished (`StreamTee`'s `BeginStream`/`EndStream` token,
      `Partial.stream` hub-internal) or the draft text equals the committed
      body; a newer active stream's draft survives a late callback.
- [x] 2.2 `PartialHub.SubscribeResumeAt` serves only the live uncommitted
      draft (unordered with respect to the watermark; the handler still
      subscribes after the complete backlog). Committed text is never served.
- [x] 2.3 `trackLocked` starts a fresh draft for a new stream token so a new
      answer never glues onto the previous step's draft.
- [x] 2.4 Update Go tests: `partials_resume_test.go` (live-draft resume,
      commit-drops-draft, late commit spares the next draft, divergent
      finished stream dropped), `partials_production_test.go` (resume inside
      `MessageCommitted`, no preview after the commit),
      `partials_sse_test.go` (no partial after the boundary),
      `resume_watermark_test.go` (no committed body as a preview; next live
      draft resumes whole).
- [x] 2.5 `gofmt`, `go test ./internal/harnessext ./internal/harnessapi
      ./internal/httpapi` targeted suites green.

## 3. Web UI: one body, one copy action per message

- [x] 3.1 `turnStreamPreview(partialText, committedText)` in `turn-row.machine.ts`
      (none/duplicate/extend/preview) and `TurnRow` consumes it: committed
      text renders once; a duplicate partial is suppressed; an extending
      partial replaces the committed block; a new step's preview follows it.
- [x] 3.2 `segmentHintKind(...)` in `messages.machine.ts`: the last segment's
      closed fold header hints at evidence (thinking, then tools), never at the
      text its answer renders outside the fold; earlier segments keep the text
      preview.
- [x] 3.3 `ActionLine` reveals on the message's own hover key
      (`user:<requestId>` / `turn:<turnId>`); `UserInputRow` and the assistant
      message wrapper set the per-message hover state.
- [x] 3.4 While the running turn's pinned bottom row carries the answer copy
      (`copyText()`), the user message's own copy button is suppressed (time
      and reserved row kept); it returns when the turn settles.
- [x] 3.5 `web/src/screens/message-markdown.harness.tsx` gains the
      `streaming-committed` (committed + equal partial + tool card) and
      `streaming-extend` phases.

## 4. Tests

- [x] 4.1 `web/src/screens/message-markdown.test.tsx`: `streaming-committed`
      renders the paragraph once, keeps the tool card, shows `复制回答` and no
      `复制`; `streaming-extend` renders the continued preview once without the
      committed prefix.
- [x] 4.2 `web/src/screens/conversation.web.test.tsx` (web target): running
      harness — one paragraph, one `复制回答`, no `复制`, tool card kept;
      settled harness — one paragraph, one `复制回答`, one `复制`; hover
      reveal isolation on the settled fixture at 1280 (hover reply → user line
      opacity 0; hover user → reply line opacity 0).
- [x] 4.3 `web/src/weights/workspace-chat/per-weight.machine.test.ts`:
      `turnStreamPreview` and `segmentHintKind` cases.
- [x] 4.4 Non-vacuous proof: with base `turn-row.machine.ts` /
      `messages-weight.tsx` the new TUI cases fail (`expected 2 to be 1`,
      `复制回答` absent on base? recorded in evidence/README.md); with the
      shared hover key the web hover case fails (`expected 1 to be 0`); with
      the dedupe removed the web streaming case fails (`expected 2 to be 1`).

## 5. OpenSpec and docs

- [x] 5.1 `specs/chat-markdown/spec.md` delta: the resume snapshot is the live
      draft, a commit drops it, committed bodies are never previews.
- [x] 5.2 `specs/app-shell/spec.md` delta: one copy action per message
      (per-message hover reveal; the running turn suppresses the user copy
      while the answer copy is pinned); the fold caption does not repeat the
      body.
- [x] 5.3 Repoint the `Stats` citation (`turns.go:1124` → `:1158`) and
      `node site/scripts/check-citations.mjs --update` → `CITATIONS OK (1660)`.

## 5b. Review fixes (PR #768 NO-MERGE, head 426ad2937)

- [x] R1 P1-1 `turnStreamPreview`: `extend` only when
      `partial.startsWith(committed)`; a strict-prefix partial is `duplicate`
      (committed text renders once, partial hidden). Updated spec scenarios,
      `per-weight.machine.test.ts`, new `streaming-prefix` harness phase, TUI
      and web tests; the new TUI/web prefix cases fail on the old
      classification.
- [x] R2 P1-2 chat-markdown delta: the existing
      `Accumulation boundaries clear the displayed partial` requirement is
      MODIFIED (reconnect / watermark / late-commit scenarios rewritten to the
      live-draft-only semantics); ADDED requirements state the new contract.
- [x] R3 P1-3 app-shell delta split: `对话面` trimmed under 500 chars and the
      copy/fold rules moved to a second ADDED requirement; official
      `openspec validate keel-chat-duplicate-stream --strict` (2.4.1 / 2.5.0)
      exits 0.
- [x] R4 P2-1 `StreamTee` releases its stream token before forwarding the
      terminal event (`StreamDoneEvent`/`StreamErrorEvent`), deferred release
      kept for cancel paths; `TestStreamTeeEndsStreamBeforeForwardingTerminalEvent`
      fails without the pre-Emit release.
- [x] R5 P2-2 stale contract comments updated (`httpapi/partials.go`,
      `harnessapi/partials.go`, `harnessext/turns.go`, `agent/runner.go`,
      `servicehost/host.go`, `httpapi/server.go`,
      `harnessext/partials_resume_test.go`); `Stats` citation line kept at
      `turns.go:1158`, `CITATIONS OK (1660)`.
- [x] R6 P3: dead `UserInputRow.turnId` prop removed; stale TUI test comment
      fixed; late-commit/new-stream transient and unscoped `hoveredTurn`
      recorded in the proposal's Known notes.

## 6. Gates and evidence

- [x] 6.1 `cd web && nsh check`; targeted TUI tests (message-markdown,
      transcript-ai-elements, workspace-chat weights/per-weight/manifest);
      `nsh test --target web src/screens/conversation.web.test.tsx
      --filter "Owner #759"`.
- [x] 6.2 Node lints: ui-composition-lint `--self-test` + `--web web`,
      ui-doctrine-lint, kit-size/icon/imports, ui-alignment, table-columns,
      i18n-lint `--web web` + test, gen-weight-registry `--check`,
      gen-weight-renderers `--check`, pages-coverage `--check`,
      check-citations, web-tests-shards `--check`,
      `third_party/nsh-solid-glass/scripts/check-test-practice.mjs --root .`,
      `git diff --check`.
- [x] 6.3 Evidence: packaged `nsh package --target web` builds (before =
      `origin/main` `983849172`, after = branch head), `messages.harness.tsx`
      running `streaming-committed` + `streaming-prefix` + settled `completed`
      at 1280 dark/light and 390 dark/light; `report.json` (codeCommit bound,
      clean tree), `report.html`, `README.md`. Recaptured after review R1.
- [ ] 6.4 Independent review and merge are owned by the coordinator (not
      claimed here).

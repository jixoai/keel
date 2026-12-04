# Tasks: keel-chat-markdown-streaming

## 1. Streaming-safe Markdown normalization

- [x] 1.1 Add `web/src/screens/chat-markdown.ts` with `chatMarkdown(text,
      { streaming })`: single newlines become hard breaks outside fences,
      tables and list markers; complete tables keep plain newlines; an
      unclosed fence stays byte-exact code.
- [x] 1.2 Stabilize the streaming edge frames: a trailing opening-fence line
      or bare list/quote marker gets a synthetic newline so the document is
      never empty and the caret/height do not collapse.
- [x] 1.3 Keep the committed path identical to the streaming path: the same
      function runs on the final text (no streaming-only repair), so the
      partial → committed swap cannot change the parse.

## 2. Response renderer and code block

- [x] 2.1 Add `MessageResponse` (`web/src/screens/message-markdown.tsx`):
      `TextView` with `options={{ streaming, math: false, html: true }}`,
      kit typography, selectable text, the streaming caret, and external link
      opening (`openUrl` for `http(s)`/`mailto`, anchors stay reported).
- [x] 2.2 Add the built-in code-block copy action (`codeBlockActions:
      [{ id: "copy", label: "复制代码" }]`); no clipboard code of our own.
- [x] 2.3 Route `AssistantText`'s graphical branch in
      `web/src/screens/messages.tsx` through `MessageResponse`, so both call
      sites (committed segment and live partial) share one Markdown path; the
      terminal keeps its plain-text row.

## 3. Reasoning

- [x] 3.1 Keep the folded streaming summary and settled duration; render the
      reasoning body through the same Markdown path when expanded.
- [x] 3.2 Rename the reasoning component to `ReasoningBlock` and key it by
      `segmentId` (not `turnId`), so two reasoning blocks in one turn fold
      independently.

## 4. Fixtures and evidence

- [x] 4.1 Add `chat-markdown.test.ts`: hard breaks, table protection,
      nested list, long link, mixed zh/en, unclosed fence code integrity, and
      prefix-by-prefix block stability (table/list/quote/fence never regress;
      no empty document after the first block).
- [x] 4.2 Add `message-markdown.harness.tsx` + `message-markdown.test.tsx`:
      streaming prefixes render text, the completed block gains the copy
      action, the code action writes the exact code to the clipboard, and
      reasoning is folded while streaming and expandable after completion.
- [x] 4.3 Capture before/after screenshots of the same scripted streaming turn
      at the same prefixes (web target), plus TUI cells; record them in
      `openspec/changes/keel-chat-markdown-streaming/evidence/`.

## 5. Verification and hand-off

- [x] 5.1 `cd web && nsh check`; run `nsh test --target tui` for the new
      fixtures and the existing conversation/realtime tests.
- [x] 5.2 `openspec validate keel-chat-markdown-streaming --strict`.
- [ ] 5.3 Commit with 🤖, push `feat/chat-markdown-streaming`, open a PR
      referencing issue #26, and comment the issue with what landed, evidence,
      remaining components and any Owner decision. Keep the PR open for
      independent review (no Codex).
- [ ] 5.4 Owner request: upgrade nsh 0.8.0 → 0.8.1 (`nsh update`), bump
      `nsh-extra` in `web/nsh.lock`, update `web/README.md`, and re-run
      `nsh check`, the new fixtures, the conversation/realtime/App TUI tests
      and the web target on 0.8.1.

## Follow-ups (not in this PR)

- [ ] F1 `Tool`: one card per tool call with input/output/status, reusing
      `workSegments` and the existing `ToolGroup` family grouping.
- [ ] F2 `Sources`: cited-sources list and inline markers (needs a wire shape
      or plugin slot; no server contract change is assumed here).
- [ ] F3 `Message Actions`: a unified copy/retry/timestamp/status bar across
      user and assistant rows.
- [ ] F4 `Conversation/Auto-scroll`: tail-follow vs. reader-detached tuning
      during token arrival.
- [ ] F5 macOS-native before/after capture of the same streaming fixture.

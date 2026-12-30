# Tasks: keel-chat-markdown-font-alignment

## 1. Spec delta

- [x] 1.1 Add `specs/chat-markdown/spec.md` delta pinning the conversation
      Markdown body to `typeScale.base` (15) with `lineHeight.normal` (24),
      compact reasoning at `typeScale.caption` (13), and heading/table/code
      hierarchy unchanged.
- [x] 1.2 Validate with `openspec validate keel-chat-markdown-font-alignment --strict`.

## 2. Implementation

- [x] 2.1 Export a pure `messageMarkdownTypography(compact)` helper from
      `web/src/weights/workspace-chat/message-markdown-weight.tsx` returning
      `{ fontSize, lineHeight }` (non-compact `typeScale.base` / rounded
      `lineHeight.normal`; compact `typeScale.caption` / rounded relaxed).
- [x] 2.2 Use that helper for `root` and `paragraph` styles; keep headings,
      table cells, inline code and code block tokens unchanged.
- [x] 2.3 Update the Weight comment that described the body as `prose`.

## 3. Tests

- [x] 3.1 Pure unit test in `web/src/weights/workspace-chat/per-weight.machine.test.ts`:
      `messageMarkdownTypography(false)` equals `{ fontSize: 15, lineHeight: 24 }`,
      compact equals `{ fontSize: 13, lineHeight: 22 }`, and a negative control
      proves a `prose` (17) revert fails.
- [x] 3.2 TUI DOM-style assertion in `web/src/weights/workspace-chat/weights.tui.test.tsx`:
      the settled MessageResponse body paragraph span reports fontSize 15 /
      lineHeight 24. (Streaming and settled behave the same; use the paragraph
      text that exists in both.)
- [x] 3.3 Run targeted TUI suites: message-markdown, chat-markdown,
      workspace-chat weights, per-weight machine, manifest, conversation.

## 4. Gates and evidence

- [x] 4.1 `cd web && nsh check`; kit-size/icon/imports/alignment/doctrine/
      composition i18n lints; `site/scripts/check-citations.mjs`;
      `git diff --check`.
- [x] 4.2 Before/after screenshots at 1280 dark/light and 390 (preview-app
      Conversation page) + DOM fontSize measurement; report under
      `evidence/`.
- [ ] 4.3 Independent A/B/C review (separate lane) and PR merge (not claimed
      by this lane).

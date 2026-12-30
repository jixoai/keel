# Tasks: keel-chat-markdown-font-alignment

## 1. Spec delta

- [x] 1.1 Add `specs/chat-markdown/spec.md` delta pinning the conversation
      Markdown body to `typeScale.base` (15) with `lineHeight.normal` (24),
      compact reasoning at `typeScale.caption` (13); state honestly that the
      other block styles are unchanged from base (headings keep the existing
      ladder 28/20/18/15/15/13 — h4/h5 equal the body, h6 below — table cells
      and fenced code blocks stay 13, inline code stays 13px mono).
- [x] 1.2 Validate with `openspec validate keel-chat-markdown-font-alignment --strict`.

## 2. Implementation

- [x] 2.1 Define the pure `messageMarkdownTypography(compact)` helper in
      `web/src/weights/workspace-chat/message-markdown-typography.ts` returning
      `{ fontSize, lineHeight }` (non-compact `typeScale.base` / rounded
      `lineHeight.normal`; compact `typeScale.caption` / rounded relaxed);
      `message-markdown-weight.tsx` imports and consumes it.
- [x] 2.2 Use that helper for `root` and `paragraph` styles; keep headings,
      table cells, inline code and code block tokens unchanged.
- [x] 2.3 Update the Weight comment that described the body as `prose`; update
      the `typeScale.prose` token comment and `design/DESIGN-LANGUAGE-V2.md`
      (assistant body = body 15/24, prose 17/29 reserved for editorial column
      titles / welcome description) per review P2-4.

## 3. Tests

- [x] 3.1 Pure unit test in `web/src/weights/workspace-chat/per-weight.machine.test.ts`:
      `messageMarkdownTypography(false)` equals `{ fontSize: 15, lineHeight: 24 }`,
      compact equals `{ fontSize: 13, lineHeight: 22 }`, and a negative control
      proves a `prose` (17) revert fails.
- [x] 3.2 TUI DOM-style assertion in `web/src/weights/workspace-chat/weights.tui.test.tsx`:
      the settled MessageResponse body paragraph span reports fontSize 15 /
      lineHeight 24 in streaming and settled states.
- [x] 3.3 TUI block-rank assertion in `weights.tui.test.tsx`: rendered h2 20/24,
      paragraph 15/24, inline code 13, fenced code 13/21, table cell 13/21
      through the production harness (h1/h3/h4/h5/h6 remain pinned by the
      unchanged style block, not by a rendered span assertion).
- [x] 3.4 Run targeted TUI suites: message-markdown, chat-markdown,
      workspace-chat weights, per-weight machine, manifest, conversation.

## 4. Gates and evidence

- [x] 4.1 `cd web && nsh check`; kit-size/icon/imports/alignment/doctrine/
      composition i18n lints; `site/scripts/check-citations.mjs`;
      `git diff --check`.
- [x] 4.2 Before/after screenshots at 1280 dark/light and 390 (preview-app
      Conversation page) + DOM fontSize measurement; report under `evidence/`
      with provenance (`baseCommit`, `codeCommit`, `sourceCommit`,
      `sourceDirtyAtCapture`, package `indexSha256`).
- [ ] 4.3 Independent A/B/C review (separate lane) and PR merge (not claimed
      by this lane).

## 5. Residual (deferred, review P2-3)

- `typeScale.prose` remains at `web/src/screens/work-navigation.tsx:1634`
  (column title) and `web/src/weights/workspace-chat/messages-weight.tsx:2548`
  (welcome description). Outside the conversation Markdown body; recorded in
  `evidence/README.md` ("Deferred") and `report.json.followUps`; no follow-up
  issue filed.

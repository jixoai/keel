# Evidence — keel-chat-markdown-font-alignment (issue #743)

## What was captured

- `capture.mjs` serves the two packaged `web/preview-app.tsx` builds (before:
  `origin/main` `ba7283af6`; after: this branch) and drives the real
  `Conversation` page preview in headless Chrome over CDP.
- Variants: 1280×900 dark/light and 390×844 dark/light; each shot is clipped to
  the `preview-page-conversation` frame with the transcript scrolled to the
  settled assistant answer.
- Shots: `shots/{before,after}-conversation-{1280,390}-{dark,light}.png`.
- Measured computed style of the assistant Markdown body paragraph:
  - before (all 4 variants): `17px / 29px` (`typeScale.prose` × `lineHeight.prose`)
  - after (all 4 variants): `15px / 24px` (`typeScale.base` × `lineHeight.normal`)
  - user bubble (unchanged): `15px / 24px`; inline code: mono `13px`/`24px`.
- `report.json` holds every measurement and the 8/8 checks; `report.html` is the
  pair table.

## Not covered

- The packaged preview fixture's active session's settled answer is short
  (`工作区干净，HEAD 是 9f2c1ab。`); headings/tables/code blocks are covered by
  the token mapping in `message-markdown-weight.tsx` and the TUI
  `message-markdown` suite, not by a screenshot pixel diff.
- Native macOS/Windows hosts and the live service are not captured; the web
  target is the evidence channel (same as the project's other typography
  changes).
- The TUI `chat-markdown.test.ts` has 3 pre-existing failures on
  `ba7283af6` (fence-run edge prefixes), unrelated to this change; recorded in
  the PR as pre-existing.

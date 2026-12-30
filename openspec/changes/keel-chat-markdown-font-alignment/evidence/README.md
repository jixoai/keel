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
  - user bubble (unchanged): `15px / 24px`; inline code: mono `13px` whose
    line box inherits the body leading (`29px` before → `24px` after).
- `report.json` holds every measurement, the provenance fields
  (`baseCommit`, `codeCommit`, `sourceCommit`, `sourceDirtyAtCapture`,
  `worktreeDirtyAtReport`, `builtFromWorkingTree`, `rebuiltCleanFrom`,
  `rebuiltCleanSha256Match`, `packages.{before,after}.indexSha256`,
  `followUps`) and the 8/8 checks; `report.html` is the pair table.
- Provenance (all derived in `capture.mjs` from git and the packaged files, not
  hardcoded): `baseCommit` `ba7283af6`, `codeCommit` `6d6dc844e` (the commit
  that introduced `message-markdown-typography.ts`, the package's code input),
  `sourceCommit` = `git rev-parse HEAD` at report time, `sourceDirtyAtCapture`
  = `git status --porcelain` at report time. The `before` package was built
  from the clean `origin/main` tree; the `after` package was built from the
  uncommitted working tree before `6d6dc844e` existed
  (`builtFromWorkingTree: true` — its `index.html` mtime 03:40:14+0800 precedes
  the commit 03:46:57+0800). Content is hash-identical to a clean rebuild from
  the recorded head: `rebuiltCleanSha256Match: true` (same `index.html`
  sha256 `7110f610…`, `rebuiltCleanFrom` = the commit rebuilt).

## Not covered

- The packaged preview fixture's active session's settled answer is short
  (`工作区干净，HEAD 是 9f2c1ab。`); headings/tables/code blocks are NOT
  screenshot-diffed. Their style block (`heading1`–`heading6`, `code`,
  `codeBlockCode`, `tableCell`) is unchanged from base — no line of it is in
  this PR's diff — and the per-block ranks are now asserted in
  `web/src/weights/workspace-chat/weights.tui.test.tsx`
  ("TUI: MessageResponse keeps heading, table and code ranks (issue #743)"):
  h2 20/24, paragraph 15/24, inline code 13, fenced code 13/21, table cell
  13/21. Headings h1/h3/h4/h5/h6 are pinned by the unchanged style block
  (h1 28, h3 18, h4/h5 15, h6 13 in `message-markdown-weight.tsx`), not by a
  rendered span assertion.
- Native macOS/Windows hosts and the live service are not captured; the web
  target is the evidence channel (same as the project's other typography
  changes).
- The TUI `chat-markdown.test.ts` has 3 pre-existing failures on
  `ba7283af6` (fence-run edge prefixes), unrelated to this change; recorded in
  the PR as pre-existing.

## Deferred (review P2-3)

- `typeScale.prose` remains at `web/src/screens/work-navigation.tsx:1634`
  (work column title) and `web/src/weights/workspace-chat/messages-weight.tsx:2548`
  (welcome/empty-conversation description). Both are outside the conversation
  Markdown body and were intentionally not changed in issue #743 (no Owner
  ruling for those surfaces); no follow-up issue was filed. Recorded here and
  in `report.json`'s `followUps`.

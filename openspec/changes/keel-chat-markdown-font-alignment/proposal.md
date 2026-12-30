# Proposal: keel-chat-markdown-font-alignment

> Issue: jixoai/keel#743 (Owner 2026-12-29: 「主体对话面板的 markdown 字体太大，
> 和我们的标准字体大小没有对齐」).
> Branch `task/owner-743-markdown-font`, base `origin/main` @ `ba7283af6`.

## Why

On `ba7283af6` the conversation's assistant Markdown body renders at
`typeScale.prose` (17px / 29px leading) while the product's standard Chinese
body is `typeScale.base` (15px / 24px leading):
`web/src/weights/workspace-chat/message-markdown-weight.tsx:81-82` picks
`props.compact ? typeScale.caption : typeScale.prose`, so every settled or
streaming assistant answer is one step larger than every other body surface
(session rows, user message, composer). The Owner sees the main conversation
panel as "字体太大" and not aligned with the standard type scale.

The design language's `prose 17/29` role (Editorial Workshop) was the source of
that choice, but the Owner's ruling on 2026-12-29 supersedes it for the
conversation body: the conversation markdown MUST align to the standard body
15px rather than raise every other surface to 17px.

## What changes

- `MessageResponse` (non-compact conversation Markdown) body uses
  `typeScale.base` (15px) with `Math.round(15 * lineHeight.normal)` (24px)
  leading — the same pairing as the user message and composer body. `compact`
  (reasoning) stays `typeScale.caption` (13px).
- The computed body scale/leading lives in an exported pure helper
  `messageMarkdownTypography(compact)` (`web/src/weights/workspace-chat/message-markdown-typography.ts`),
  consumed by both `root` and `paragraph` styles and asserted by tests
  (`spanStyle` in the TUI suite and a pure unit test), so a revert to `prose`
  fails a test.
- Other Markdown block styles are untouched: headings keep the existing ladder
  (h1 2xl 28, h2 xl 20, h3 lg 18, h4/h5 base 15 — equal to the body, h6
  caption 13 — below the body; hierarchy is carried by h1–h3), table cells and
  fenced code blocks remain `caption` 13, and inline code stays 13px monospace
  (nsh `CODE_SIZE`, the weight sets no fontSize). The style block for these is
  unchanged from `ba7283af6`.
- `work-navigation.tsx`'s column title and `messages-weight.tsx`'s welcome
  description also read `typeScale.prose` today. They are outside the
  conversation markdown body; this change records the deferral in
  `evidence/README.md` ("Deferred") and `report.json.followUps` rather than
  altering unrelated surfaces (the issue asks to align the markdown body, and
  changing the welcome description or column header would alter unrelated
  screens' hierarchy without an Owner ruling). No follow-up issue was filed.
- A `chat-markdown` spec delta pins the conversation Markdown body to
  `typeScale.base` (15) with `lineHeight.normal` (24) on non-compact and
  `typeScale.caption` on compact.

## Non-goals

- No change to `typeScale`/`lineHeight` token values, no new tokens, no raw px
  constants.
- No change to the streaming parser (`chat-markdown.ts`), code block copy
  bytes, tables, links, or the TUI plain-text row (`typeScale.base` already).
- No change to `work-navigation.tsx:1634` / `messages-weight.tsx:2548` prose
  uses in this change; the deferral is recorded in
  `evidence/README.md` ("Deferred") and `report.json.followUps` (no follow-up
  issue filed).
- No change to the top veil constant (`conversation-weight.tsx:449`): the
  tallest line box remains h1 34px, so `TRANSCRIPT_MAX_LINE_BOX = 34` still
  bounds every rendered line box (body shrinks, headings unchanged).

## Acceptance (issue #743)

- DOM/TUI measured computed style: conversation markdown body paragraph font
  size == `typeScale.base` (15) and line height == 24 (rounded
  `typeScale.base * lineHeight.normal`), for both streaming and settled.
- Reasoning (`compact`) remains `typeScale.caption` 13.
- Headings remain 28/20/18/15/15/13 (h4/h5 equal the body, h6 below it); table
  cells, fenced code blocks and inline code remain 13px (inline code inherits
  the 24px body line height, line box 29→24).
- No i18n or layout regression in conversation/message TUI suites.

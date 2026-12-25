# Proposal: keel-chat-markdown-streaming

## Why

The conversation panel renders every assistant answer through one bare
`TextView` (`web/src/screens/messages.tsx`, `AssistantText`). Markdown is
parsed, but the rendering path is not safe for a reply that is still arriving:

- A single newline in a chat message is a CommonMark soft break, so lines the
  model wrote as separate lines collapse into one paragraph. Chinese/English
  mixed replies lose their layout.
- `TextView`'s streaming mode hides syntax that is still open. A reply whose
  first token is an opening fence (`` ``` `` / ```` ```ts ````) or a list/quote
  marker renders an **empty document** for a frame: the body collapses, the
  caret disappears, and the next token makes the whole message jump.
- The current renderer passes the raw text straight through. An unclosed fence
  is left to the parser, and any client-side normalization (the reference
  implementation adds hard breaks) would corrupt code because it cannot tell a
  closed fence from an open one.
- Code blocks have no copy control, and links have no press handler. The
  message structure stops at one `TextView`; there is no reasoning header,
  tool card, sources list or message action line beyond the existing copy/retry
  row.

This is the first milestone of issue #26. The reference for the Markdown
pipeline is `huacnlee/noop@b0b46c7` (MIT): `parseHubMarkdown` / `hubMarkdown`
(hard breaks, table protection, link repair) and the `Rich` /
`SelectableMessageMarkdown` renderer (`document` + `renderCustom` + link
handling + code/table styles). The component vocabulary follows shadcn AI
Elements (`Response`, `Reasoning`, and later `Tool`, `Sources`, `Actions`);
only structure and interaction are ported, not React or the AI SDK.

## What Changes

- Add `chatMarkdown(text, { streaming })`: a pure, streaming-safe Markdown
  normalization ported from noop's `hubMarkdown`:
  - single newlines become hard breaks (`  \n`) outside fences, tables and
    list markers;
  - complete GFM tables keep their plain newlines (no hard breaks inside a
    table, and the newline before a table header stays plain);
  - an unclosed fence is recognized as code and is **not** normalized, so
    streamed code keeps byte-exact code (no injected trailing spaces);
  - code detection follows CommonMark's containers: fences inside blockquotes
    (including nested `> > `), inside list items (`1. ` + indented fence, and
    `> - ` combinations), and four-space indented code blocks are all kept
    byte-exact. A closing fence must carry no info string, so a ` ```ts ` line
    inside an outer ` ```md ` fence stays code;
  - while streaming, a trailing opening-fence line or bare list/quote marker
    gets a synthetic newline so `TextView` renders an empty block instead of
    an empty document (the caret and the block height stay stable).
- Add `MessageMarkdown`/`MessageResponse`: one renderer for both the live
  partial and the committed segment, using `TextView` with
  `options={{ streaming, html: true }}` (math stays at `TextView`'s default,
  as before this change), the kit's type/color tokens, code-block copy
  (`codeBlockActions`), external-link opening, and the existing streaming
  caret. The partial and the committed text stay on the same component path,
  so the commit does not restyle or re-wrap the answer.
- Keep `Reasoning` folded while streaming (one live summary line), expandable
  after completion, and key each segment's fold by `segmentId` so two
  reasoning blocks in one turn no longer share state.
- Add fixture tests for partial Markdown: unclosed fence, half table, nested
  list, long link, mixed zh/en, fences in blockquotes/lists and indented code
  blocks, and prefix-by-prefix stability (no block regression, no empty
  document after the first block, no code corruption). The container tests
  compare `TextView.parse(...).code` and the real clipboard, not only the
  normalized string.
- Add a harness and before/after screenshots of a scripted streaming turn at
  the same prefixes, on the web target (TUI cells captured as the terminal
  face). macOS-native capture stays a follow-up task.
- Owner request in issue #26: upgrade nsh 0.8.0 → 0.8.1 in the same PR. It is
  a patch release with no public API or breaking changes; it includes the
  `TextView` table-streaming invariant fix, which this change depends on.
  `nsh.lock` (`nsh-extra`) follows, and the gates run again on 0.8.1.

Out of scope for this PR (tracked in `tasks.md`): `Tool` card composition,
`Sources`, the full `Message Actions` bar (copy/retry/timestamp already exist
as the turn action line), `Conversation` auto-scroll tuning, and native macOS
evidence.

## Impact

- Affected specs: new `chat-markdown` capability.
- Affected code: `web/src/screens/chat-markdown.ts` (new pure module),
  `web/src/screens/message-markdown.tsx` (new renderer),
  `web/src/screens/messages.tsx` (`AssistantText` → `MessageResponse`,
  `ThinkingBlock` key/segment id), `web/src/screens/chat-markdown.test.ts`
  (new), `web/src/screens/message-markdown.harness.tsx` +
  `message-markdown.test.tsx` (new), `web/evidence/*` and the change's
  `evidence/`.
- No server, SSE/event, storage or message-state change. `TextView` is already
  the renderer; no new dependency is added.
- Attribution: noop (MIT) for the Markdown normalization; shadcn AI Elements
  for the component structure. No source code is copied from the AI SDK.

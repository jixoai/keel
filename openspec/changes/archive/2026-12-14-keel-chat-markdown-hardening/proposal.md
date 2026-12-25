# Proposal: keel-chat-markdown-hardening

## Why

Issue #38 tracks the P2 edge cases the `keel-chat-markdown-streaming` review
left open in the chat Markdown pipeline (all independent of the Sources/Tool
work):

- **HTML `<pre>` blocks are rewritten.** `chatMarkdown` only knows fenced and
  indented code, so `hardBreaks` appends its two-space chat break to every
  line of an HTML `<pre>` block. `TextView` parses that block as a
  `codeBlock`, so the injected spaces are visible in the code and are what
  the 复制代码 action copies (`"const a = 1;  \nconst b = 2;"`), not the
  source bytes.
- **CRLF sources break the scanner.** `scanLines` splits on `\n` and leaves
  the `\r`, so a closing fence line with a trailing CR is not recognized, the
  rest of the reply is classified as code, and `hardBreaks` turns each `\r\n`
  into `\r  \n`. `TextView` normalizes line endings before parsing, so the
  scanner must see the same lines the renderer will.
- **A shorter fence run at a frame's end loses the document.** When a
  streamed frame ends on a fence run shorter than the open fence (for
  example, a four-backtick fence with an info string then a three-backtick
  line, or a standard three-backtick fence then one or two backticks),
  `TextView`'s streaming repair takes the last line for a closing fence still
  being typed, holds it back and reparses the text before it; the recursively
  reparsed opening fence is held too, so the whole reply becomes an empty
  document for that frame.
- **HTML `<pre>` handling missed parser forms.** The line scanner only knew a
  line-start CommonMark type-1 `<pre>` block, so a self-closing `<pre/>`, a
  `<div><pre>` or `<details>…<pre>` on the same line kept getting chat hard
  breaks; and `</pre/>` / line-end `</pre` were not recognized as closes, so
  the prose after them lost its chat breaks.
- **The prefix tests are weaker than their description.** The per-prefix
  container loop only checks that a code block exists and that no line ends
  in two spaces; full `code` equality is asserted once, on the complete
  fixtures, and the long-outer loop still used that old strength.

## What Changes

- Normalize `\r\n` and lone `\r` to `\n` at the entry of `chatMarkdown`,
  matching `TextView.parse`'s own normalization, so fence/table/streaming
  scanning sees the same lines the document will. Code meaning and bytes are
  unchanged (a line ending is a line ending), and a `\r` can no longer hide
  a closing fence or leak a hard break into code.
- Teach the line scanner every HTML `<pre>` form `TextView` parses as code:
  the CommonMark type-1 line-start block (after containers, case-insensitive,
  through its closing tag or the end of the reply), a self-closing `<pre/>`
  (type 7), and a `<pre>` embedded on the same line or later in a type-6/7
  HTML block (`<div><pre>`, `<details>…<pre>`). Follow the parser's block
  end — blank line for type 6/7, and `</pre>`, `</pre/>`, `</pre />`,
  `</pre\t>` or a line ending after `</pre` for the element — so following
  prose keeps chat line breaks. Text in attributes, comments, CDATA,
  declarations, raw-text elements and paragraph-inline `<pre>` is not marked.
- While streaming, pad a frame that ends on a shorter fence run of any open
  fence (three or more characters, in any container/indentation), but only
  while the fence has no non-blank content. That keeps the block and caret
  instead of an empty document; once content exists no padding is needed and
  the frame parses exactly as written. Committed text is never padded, so the
  final code bytes cannot change.
- Replace the remaining per-prefix heuristic with a differential assertion:
  for every prefix where the raw parser recognizes a code block, the
  normalized parse's complete `code` array MUST equal the raw parse's; code
  content must also be an exact prefix of the fixture's final code. Add
  fixtures for HTML `<pre>` (top level, embedded forms, closing forms, inside
  quote/list, blank lines), CRLF (prose and fences), and a long outer fence
  holding a short inner fence.

Out of scope: `Tool`, `Sources`, message actions, auto-scroll and other issue
#38 items; no React/AI SDK, no SSE/event or ledger change, no Sources/Actions
edits.

## Impact

- Affected specs: `chat-markdown` (new requirements added while the parent
  `keel-chat-markdown-streaming` change is still active; the base capability
  is not archived yet).
- Affected code: `web/src/screens/chat-markdown.ts`,
  `web/src/screens/chat-markdown.test.ts` and the clipboard fixtures in
  `web/src/screens/message-markdown.test.tsx`; the renderer
  (`message-markdown.tsx`) consumes the same pure function and needs no
  change.
- No dependency, protocol, storage or message-state change.

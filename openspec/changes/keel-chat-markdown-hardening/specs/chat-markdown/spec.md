# chat-markdown delta (keel-chat-markdown-hardening)

<!--
The parent capability (chat-markdown) still lives in the active
keel-chat-markdown-streaming change, so it is not in openspec/specs yet:
this delta adds the hardening requirements instead of modifying the parent's
text. Both changes describe the same pipeline and can archive in order.
-->

## ADDED Requirements

### Requirement: HTML `<pre>` blocks keep their code bytes

An HTML `<pre>` block MUST be treated as code by chat normalization, wherever
`TextView` parses one: a line-start type-1 `<pre>` block (top level,
blockquote, list item, nested containers), a self-closing `<pre/>` (a type-7
complete tag), and a `<pre>` element on the same line as another block tag
(`<div><pre>`, `<details>…<pre>`) or later in a type-6/7 HTML block. No line of
it MUST receive a chat hard break's trailing spaces, including the opening
line, blank lines, and the line before the closing tag. The block's text as
`TextView` parses it MUST equal the source's text for that block, and the
built-in copy action MUST copy exactly those bytes.

The code range MUST follow the parser: a type-1 `<pre>` runs across blank lines
to `</pre>` or the end of the reply; a type-6/7 HTML block stops at its next
blank line; and the element ends at any closing form HTML5 reads —
`</pre>`, `</pre/>`, `</pre />`, `</pre\t>`, or a line ending right after
`</pre`. Lines after the element MUST keep chat normalization, so following
prose still reads single newlines as line breaks.

Text that is not inside an HTML `<pre>` element MUST keep chat normalization:
ordinary HTML containers and inline content SHOULD still read single newlines
as line breaks, and a `<pre>` that is not an element (in an attribute value, a
comment, CDATA, a declaration or instruction, or a raw-text element such as
`script`, `style` or `textarea`) MUST NOT turn surrounding prose into code. A
type-7 `<pre/>` cannot interrupt a paragraph, so a `<pre/>` line directly after
a paragraph line without a blank line is not a code block.

#### Scenario: top-level `<pre>`

- **WHEN** the reply contains `<pre>\nconst a = 1;\nconst b = 2;\n</pre>`
- **THEN** `chatMarkdown` leaves the block unchanged
- **AND** `TextView` parses one code block whose `code` is
  `const a = 1;\nconst b = 2;`
- **AND** the copy action writes those bytes

#### Scenario: `<pre>` with blank lines and indentation

- **WHEN** the `<pre>` block contains a blank line and an indented line
- **THEN** every blank and indented line keeps its bytes (no hard-break
  spaces are added)

#### Scenario: `<pre>` inside a container

- **WHEN** the `<pre>` block lives in a blockquote (`> <pre>`) or a list
  item (`- <pre>`)
- **THEN** its code is byte-exact and no chat hard break is injected

#### Scenario: embedded `<pre>` forms

- **WHEN** the reply contains `<pre/>\nconst a = 1;\nconst b = 2;`, a line
  `<div><pre>` or `<details><summary>x</summary><pre>` followed by code and a
  closing tag
- **THEN** every code line keeps its bytes and `TextView`'s `code` equals the
  source's code
- **AND** the copy action writes exactly those bytes

#### Scenario: blank line inside an embedded HTML block

- **WHEN** a type-6 `<div><pre>` block contains a blank line before more text
- **THEN** the code range stops at the blank line (where `TextView` ends the
  HTML block), and the lines after it are Markdown prose with chat breaks

#### Scenario: closing forms and following prose

- **WHEN** the element closes with `</pre/>`, `</pre />`, `</PRE/>`,
  `</pre\t>` or a line ending after `</pre`
- **THEN** the element ends and the following prose lines keep their chat
  line breaks

#### Scenario: ordinary HTML and inline `<pre>` content

- **WHEN** the reply contains a non-`pre` HTML block with single newlines or
  an inline `<pre>` inside a paragraph
- **THEN** chat hard breaks still apply to the surrounding prose
- **AND** the new `<pre>` scanner does not turn it into a separate code block

#### Scenario: `<pre>` text that is not an element

- **WHEN** `<pre>` appears in an attribute value, a comment, CDATA, a
  declaration or instruction, raw-text element content, or inline after a
  paragraph without a blank line
- **THEN** no code block is created and the surrounding text still gets chat
  line breaks

### Requirement: Line endings are normalized before scanning

`chatMarkdown` MUST read `\r\n` and a lone `\r` as `\n` before it scans or
normalizes the text, matching `TextView.parse`'s own line-ending
normalization. A closing fence in CRLF text MUST be recognized, code MUST NOT
receive hard-break spaces or stray `\r` bytes, and prose MUST still gain chat
line breaks. The normalization is display-only and does not change code
semantics: `TextView` copies the same line breaks it would copy from the raw
source.

#### Scenario: CRLF prose

- **WHEN** the streamed text is `第一行\r\nsecond line`
- **THEN** the conversation shows two lines
- **AND** the normalized text contains no `\r`

#### Scenario: CRLF fenced code

- **WHEN** a fenced code block's lines end in `\r\n`
- **THEN** the closing fence is recognized
- **AND** the code block's `code` is exactly
  `const a = 1;\nconst b = 2;`
- **AND** the committed and streaming parses agree

### Requirement: A short fence run at a frame's end keeps a block

While streaming, a frame whose last line is a run of the open fence's
character shorter than the opening run — three backticks, a normal fence, or
one or two backticks inside it; a tilde fence's shorter run; in any container
or indentation — MUST NOT render an empty document. `TextView`'s repair holds
that line back as a closing fence still being typed and then holds the opening
fence too; the scanner MUST pad such a frame with one synthetic newline while
streaming, but only while the open fence has no non-blank content yet.

When the fence already has non-blank content, holding the last line leaves the
code block and caret intact, so the frame MUST NOT be padded: it parses exactly
as written and its raw and normalized `code` arrays are equal. Committed text
MUST NOT be padded in any case, so the final code bytes and the parsed block
are unchanged.

#### Scenario: standard fence, partial closer

- **WHEN** the stream has produced a three-backtick opening fence and then
  exactly one or two backticks on the last line, with no earlier code content
- **THEN** the reply still has a code block (the partial run is its code) and
  a caret
- **AND** the document is not empty
- **AND** the committed form of the same text is byte-identical to the source
  and parses to the same code

#### Scenario: longer fence, shorter run

- **WHEN** the stream has produced a four-backtick opening fence with an
  info string, then a three-backtick line, and no trailing newline
- **THEN** the reply still has a code block and a caret
- **AND** the committed form of the same text is byte-identical to the source
  and parses to the same code

#### Scenario: fence already has content

- **WHEN** a shorter fence run arrives after non-blank code lines
- **THEN** the frame is not padded and parses exactly as written
- **AND** the raw and normalized complete `code` arrays are equal

### Requirement: Every streamed prefix preserves the parsed code

For every prefix of a code fixture, when the raw prefix already parses to a
code block, the normalized streaming parse MUST produce exactly the same
complete `code` values, in order. Each value MUST be an exact prefix of the
fixture's final code (no injected spaces, no dropped bytes). This MUST hold
for fenced code in every supported container, indented code, HTML `<pre>`
blocks (including embedded and closing forms), CRLF sources, and a long outer
fence holding a short inner fence. A prefix where the raw parse has no code
block (a synthetic-newline edge frame) is outside the equality, but the
normalized prefix MUST still keep a visible document once it has one.

#### Scenario: container prefix comparison

- **WHEN** a list, blockquote, nested blockquote, `> -` fence or indented code
  fixture is cut at any prefix
- **THEN** `TextView.parse(prefix).code` and
  `TextView.parse(chatMarkdown(prefix, { streaming: true })).code` are equal
  whenever the raw parse has a code block
- **AND** each normalized code value is a prefix of the fixture's final code

#### Scenario: HTML and long-outer prefix comparison

- **WHEN** a `<pre>` fixture (`<pre/>`, `<div><pre>`, `<details>…<pre>`,
  closing forms), a CRLF fence, or the long outer fence is cut at any prefix
- **THEN** the complete raw and normalized `code` arrays are equal whenever
  the raw parse has a code block
- **AND** no streamed value is longer than, or diverges from, the fixture's
  final code

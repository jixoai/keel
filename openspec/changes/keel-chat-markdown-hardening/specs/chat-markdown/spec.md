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
CommonMark allows it (top level, blockquote, list item, nested containers). No
line of it MUST receive a chat hard break's trailing spaces, including the
opening line, blank lines, and the line before `</pre>`. The block's text as
`TextView` parses it MUST equal the source's text for that block, and the
built-in copy action MUST copy exactly those bytes.

Text that is not inside an HTML `<pre>` block MUST keep chat normalization:
ordinary HTML containers and inline content SHOULD still read single newlines
as line breaks, and an inline `<pre>` that CommonMark does not start as an
HTML block MUST NOT turn surrounding prose into code.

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

#### Scenario: ordinary HTML and inline `<pre>` content

- **WHEN** the reply contains a non-`pre` HTML block with single newlines or
  an inline `<pre>` inside a paragraph
- **THEN** chat hard breaks still apply to the surrounding prose
- **AND** the new `<pre>` scanner does not turn it into a separate code block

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

### Requirement: A shorter fence inside a longer fence keeps a block

While streaming, a frame whose last line is a fence run shorter than the open
fence's run (four or more characters: a three-backtick run inside a
four-backtick fence, and so on) MUST keep a code block and the streaming
caret, and MUST NOT render an empty document. The same synthetic-newline rule
as the other incomplete-block frames MUST apply, and committed text MUST NOT
be padded, so the final code bytes and the parsed block are unchanged.

#### Scenario: frame ends on the inner fence

- **WHEN** the stream has produced a four-backtick opening fence with an
  info string, then a three-backtick line, and no trailing newline
- **THEN** the reply still has a code block (the inner fence line is its
  code) and a caret
- **AND** the document is not empty
- **AND** the committed form of the same text is byte-identical to the source
  and parses to the same code

### Requirement: Every streamed prefix preserves the parsed code

For every prefix of a code fixture, when the raw prefix already parses to a
code block, the normalized streaming parse MUST produce exactly the same
complete `code` values, in order. Each value MUST be an exact prefix of the
fixture's final code (no injected spaces, no dropped bytes). This MUST hold
for fenced code in every supported container and for indented code.

#### Scenario: container prefix comparison

- **WHEN** a list, blockquote, nested blockquote, `> -` fence or indented code
  fixture is cut at any prefix
- **THEN** `TextView.parse(prefix).code` and
  `TextView.parse(chatMarkdown(prefix, { streaming: true })).code` are equal
  whenever the raw parse has a code block
- **AND** each normalized code value is a prefix of the fixture's final code

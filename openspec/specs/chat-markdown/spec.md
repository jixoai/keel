# chat-markdown Specification

## Purpose
The assistant answer's Markdown surface: one renderer for the live stream and
the committed segment, streaming-safe normalization, code blocks, links and
reasoning. It consumes the existing turn/message projection; it does not
change the SSE/event protocol or message state ownership.

## Requirements

### Requirement: HTML `<pre>` blocks keep their code bytes

An HTML `<pre>` block MUST be treated as code by chat normalization, wherever
`TextView` parses one, and no line of it MUST receive a chat hard break's
trailing spaces, including the opening line, blank lines, and the line before
the closing tag. The block's text as `TextView` parses it MUST equal the
source's text for that block, and the built-in copy action MUST copy exactly
those bytes.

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
  closing tag, a `<pre>` on the same line as another block tag, or a
  line-start type-1 `<pre>` inside nested containers
- **THEN** every code line keeps its bytes and `TextView`'s `code` equals the
  source's code
- **AND** the copy action writes exactly those bytes

### Requirement: The `<pre>` code range follows the parser

The code range MUST follow the parser: a type-1 `<pre>` runs across blank lines
to `</pre>` or the end of the reply; a type-6/7 HTML block stops at its next
blank line; and the element ends at any closing form HTML5 reads. Lines after
the element MUST keep chat normalization, so following prose still reads single
newlines as line breaks.

#### Scenario: blank line inside an embedded HTML block

- **WHEN** a type-6 `<div><pre>` block contains a blank line before more text
- **THEN** the code range stops at the blank line (where `TextView` ends the
  HTML block), and the lines after it are Markdown prose with chat breaks

#### Scenario: closing forms and following prose

- **WHEN** the element closes with `</pre/>`, `</pre />`, `</PRE/>`,
  `</pre\t>` or a line ending after `</pre`
- **THEN** the element ends and the following prose lines keep their chat
  line breaks

### Requirement: Text outside an HTML `<pre>` keeps chat normalization

Text that is not inside an HTML `<pre>` element MUST keep chat normalization:
ordinary HTML containers and inline content SHOULD still read single newlines
as line breaks, and a `<pre>` that is not an element MUST NOT turn surrounding
prose into code. A type-7 `<pre/>` cannot interrupt a paragraph, so a `<pre/>`
line directly after a paragraph line without a blank line is not a code block.

#### Scenario: ordinary HTML and inline `<pre>` content

- **WHEN** the reply contains a non-`pre` HTML block with single newlines or
  an inline `<pre>` inside a paragraph
- **THEN** chat hard breaks still apply to the surrounding prose
- **AND** the new `<pre>` scanner does not turn it into a separate code block

#### Scenario: `<pre>` text that is not an element

- **WHEN** `<pre>` appears in an attribute value, a comment, CDATA, a
  declaration or instruction, raw-text element content such as `script`,
  `style` or `textarea`, or inline after a paragraph without a blank line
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
character shorter than the opening run MUST NOT render an empty document.
`TextView`'s repair holds that line back as a closing fence still being typed
and then holds the opening fence too; the scanner MUST pad such a frame with
one synthetic newline while streaming, but only while the open fence has no
non-blank content yet.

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
  info string, then a three-backtick line, and no trailing newline; or a tilde
  fence's shorter run inside a container or indentation
- **THEN** the reply still has a code block and a caret
- **AND** the committed form of the same text is byte-identical to the source
  and parses to the same code

### Requirement: A fence with content is not padded

When the fence already has non-blank content, holding the last line leaves the
code block and caret intact, so the frame MUST NOT be padded: it parses exactly
as written and its raw and normalized `code` arrays are equal. Committed text
MUST NOT be padded in any case, so the final code bytes and the parsed block
are unchanged.

#### Scenario: fence already has content

- **WHEN** a shorter fence run arrives after non-blank code lines
- **THEN** the frame is not padded and parses exactly as written
- **AND** the raw and normalized complete `code` arrays are equal

### Requirement: Every streamed prefix preserves the parsed code

For every prefix of a code fixture that already parses to a code block in the
raw form, the normalized streaming parse MUST produce exactly the same complete
`code` values, in order; each MUST be an exact prefix of the fixture's final
code. This MUST hold for every supported fixture (container and indented code,
HTML `<pre>`, CRLF, nested fences). A prefix whose raw parse has no code block
is outside the equality, but the normalized prefix MUST still keep a visible
document once it has one.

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

### Requirement: Incremental partial frames accumulate whole text

The assistant text MUST grow incrementally while tokens arrive. The transport
that consumes the server's partial side channel MUST hand the renderer the
**whole text received so far**, never a single token suffix as if it were the
document: each frame MUST equal the concatenation of every `assistant.delta`
suffix since the last committed boundary, and each frame MUST be a prefix of
the next.

#### Scenario: multi-block reply while streaming

- **WHEN** the stream has produced `## 发布检查`, a paragraph, a list and an
  opening fence, and the next delta adds one character
- **THEN** the rendered frame contains the heading, the paragraph, the list
  and the open fence, plus the new character
- **AND** the earlier blocks do not disappear between frames
- **AND** the committed answer replaces the same document in the same place

### Requirement: Whole-text frames replace the accumulation

A frame whose payload already carries the whole text (a BFF or a test fixture)
MUST be treated as authoritative and replace the accumulation. A server frame
marked `"replace": true` also carries the whole current text and MUST replace
the accumulation rather than append to it. Frames that are not assistant text
MUST NOT replace, blank or shorten the answer text.

#### Scenario: provider rewrite

- **WHEN** a provider rewrites a partial so the new text is not an extension
  of the previous one (`draft` → `corrected full`)
- **THEN** the server emits the new text with `replace: true`
- **AND** the rendered text becomes `corrected full`, not `draftcorrected full`
- **AND** the next plain delta appends to the rewritten text

#### Scenario: thinking and progress frames

- **WHEN** `thinking.delta` or `mcp.progress` frames arrive between
  `assistant.delta` frames
- **THEN** the answer text is unchanged by them
- **AND** the next `assistant.delta` appends to the same answer

### Requirement: Accumulation boundaries clear the displayed partial

The accumulation MUST survive a stream reconnect within the same turn, and
MUST start empty after a committed boundary (`assistant.message`,
`run.finished` or `run.failed`), so a multi-step tool turn's next text does
not inherit the previous step's and a run that ends without a message leaves
no stale preview. At the engine level, every one of those boundaries MUST
clear the displayed partial (`packages/chat-surface/src/engine.ts`), not just
`assistant.message`.

#### Scenario: multi-step tool turn

- **WHEN** an `assistant.message` commits the first step's text and the run
  then streams a second step
- **THEN** the second step's first frame starts from its own text
- **AND** the committed first step stays visible above it

#### Scenario: reconnect mid-turn

- **WHEN** the event stream reconnects while tokens are arriving
- **THEN** the server's first partial frame on the new connection is a resume
  snapshot taken only after the COMPLETE committed backlog through a watermark
  fixed before the subscription is written (any backlog size)
- **AND** the snapshot carries text with `replace: true` only when the
  assistant.message that committed that text is at or below the client's
  watermark: every boundary the snapshot was built on is then already through
  the client's cursor, so adopting it duplicates nothing and loses no tail
- **AND** a live (uncommitted) draft, or a text whose boundary is newer than the
  watermark, is answered with an id-less `replace: true` empty frame instead:
  the client clears its stale draft and the boundary event replays the body
- **AND** an active-but-empty text is sent as an empty `replace` frame too: a
  provider rewrite to nothing must clear the client's earlier draft on
  reconnect, not leave it for the next delta to append to
- **AND** the client adopts that snapshot and appends only the following live
  deltas: no duplicated or missing block appears
- **AND** the snapshot has no SSE id and does not move the resume cursor; the
  committed event still arrives with its id
- **AND** the snapshot is process memory only: a reconnect to another replica
  or after a restart gets no resume frame, and the preview resumes from the
  next live delta or stays empty until the committed message

#### Scenario: reconnect when the watermark is unknown or the step moved

- **WHEN** the watermark read fails, or the assistant text or a message
  boundary changes between the watermark sample and the subscription
- **THEN** the server sends no resume snapshot: the watermark is retried until
  it is known, and the snapshot is served only while the hub's generation
  still matches the one sampled with the watermark
- **AND** the hub advances that generation exactly once when an assistant
  message boundary commits (the run's commit observer), so a snapshot built
  before the boundary can never be paired with a watermark that predates it
- **AND** the subscription re-fixes its watermark (bounded) so the newer
  boundary is written before the snapshot, then falls back to live-only rather
  than delay the committed backlog
- **AND** a transient watermark failure never degrades into a first-page
  subscription: the backlog is still written to the fixed watermark before any
  partial frame

#### Scenario: run ends without a message

- **WHEN** a run ends with `run.finished` (or `run.failed`) and no committed
  `assistant.message`, for example an error, an interrupt or a cancel
- **THEN** the engine's displayed partial is cleared
- **AND** the next run's first partial starts from its own text, not the
  ended run's stale draft

#### Scenario: late commit callback after the next draft started

- **WHEN** a buffered `MessageEnd` lets message A's commit callback arrive
  after the producer has already published message B's first draft
- **THEN** the callback binds only the snapshot that still equals A's
  committed answer text: a newer draft is left uncommitted and resumes as the
  id-less empty replacement, never as B's text under A's boundary
- **AND** the generation advances for A's boundary only when the binding
  actually happened

#### Scenario: session archived while a run is live

- **WHEN** a session with a live run and an attached partial subscriber is
  archived
- **THEN** the active run is cancelled first (best effort, logged on failure),
  and the row is archived and the partial state released after it
- **AND** every subscriber channel is closed, so the transport pump exits and
  reports zero subscribers
- **AND** a frame a cancelled producer still publishes is dropped by the
  bounded released tombstone instead of re-creating the snapshot; a
  legitimate new stream for the id clears the tombstone

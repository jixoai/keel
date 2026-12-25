# chat-markdown Specification

## Purpose

The assistant answer's Markdown surface: one renderer for the live stream and
the committed segment, streaming-safe normalization, code blocks, links and
reasoning. It consumes the existing turn/message projection; it does not
change the SSE/event protocol or message state ownership.

## ADDED Requirements

### Requirement: Streaming-stable message Markdown

Assistant text MUST be rendered through one Markdown pipeline that is safe
while tokens are arriving. Single newlines written by the model MUST read as
line breaks in the conversation (not collapse into one paragraph). Complete
GFM tables MUST keep their structure. An unclosed fence MUST be treated as
code and MUST NOT be altered by chat normalization. The same normalization
MUST run on committed text, so the partial → committed swap cannot change the
parse, re-wrap or restyle the answer.

An incomplete reply MUST NOT render raw Markdown punctuation as ordinary text
for the structures this requirement covers (fences, tables, lists, quotes and
links) when the parser can already recognize the block, and a reply that has
begun MUST NOT render an empty document for a frame (which would drop its
height and caret). Concretely, streaming text that ends at an opening fence
line or at a bare list/quote marker MUST keep a block in the document.

#### Scenario: single newlines in a Chinese/English reply
- **WHEN** the model streams `第一行\nsecond line`
- **THEN** the conversation shows two lines, not one joined paragraph
- **AND** code fences and table rows in the same reply keep their plain
  newlines

#### Scenario: unclosed code fence
- **WHEN** the stream has produced `说明\n\n```ts\nconst a = 1;` and no closing
  fence yet
- **THEN** the reply shows a code block containing exactly `const a = 1;`
- **AND** no trailing chat hard-break spaces are inserted into the code

#### Scenario: fenced or indented code inside a container
- **WHEN** the stream is inside code that lives in a blockquote (`> ```ts`),
  a list item (`1. run` followed by an indented fence, including `> - ```ts`),
  or a four-space indented code block
- **THEN** the code block contains exactly the source code lines, with no chat
  hard-break space appended to any line
- **AND** the copy action writes those same bytes
- **AND** a fence line carrying an info string (` ```ts `) inside an outer
  fence does not close it
- **AND** an opening fence line at the end of such a container keeps an empty
  code block and the caret while streaming

#### Scenario: half table
- **WHEN** the stream has produced a header row and a partial delimiter or a
  partial body row
- **THEN** the table block renders as soon as the delimiter is recognizable
- **AND** later rows append without the block regressing to a paragraph

#### Scenario: list, quote and long link
- **WHEN** the stream is inside a nested list, a blockquote, or a long URL
- **THEN** the text stays visible and the block type does not oscillate
- **AND** a completed external link is pressable and opens outside the app

#### Scenario: first token is an opening fence
- **WHEN** the first tokens are ` ``` ` or ` ```ts ` with no newline yet
- **THEN** the reply keeps a visible empty code block (height and caret do
  not collapse)
- **AND** the next token fills the same block

### Requirement: Code block copy

Every fenced code block MUST offer a copy action that copies the block's code
verbatim, and MUST confirm the copy without changing the code or the message
state. The action MUST come from the renderer's built-in code-block actions,
not a second clipboard implementation.

#### Scenario: copy a streamed block
- **WHEN** the reader presses 复制代码 on a code block
- **THEN** the clipboard holds exactly the block's code (no fence markers, no
  injected whitespace)
- **AND** the control reports the copy and the message does not re-render

### Requirement: Reasoning fold

A reasoning/thinking segment MUST be folded while streaming and show exactly
one live summary line. After the turn settles it MUST remain available and be
expandable, titled with its duration when the ledger provides one. Two
reasoning segments in one turn MUST fold independently.

#### Scenario: reasoning while streaming
- **WHEN** a thinking segment is arriving and no answer text exists yet
- **THEN** the reasoning row shows one summary line and a running indicator
- **AND** the full reasoning text is not expanded by default

#### Scenario: reasoning after completion
- **WHEN** the turn completes
- **THEN** the reasoning row stays in the transcript and can be expanded
- **AND** expanding one segment does not expand another segment of the same
  turn

### Requirement: No protocol or state-ownership change

The renderer MUST consume the existing `WorkSegment`/`TurnView` projection
and partial text accessor. It MUST NOT change SSE/event names or ordering,
MUST NOT write back to the ledger, and MUST NOT introduce a second source of
truth for streaming text.

#### Scenario: partial and committed text
- **WHEN** the server commits the assistant message after streaming partials
- **THEN** the partial text is replaced by the committed text in the same
  visual position
- **AND** there is still exactly one assistant answer row

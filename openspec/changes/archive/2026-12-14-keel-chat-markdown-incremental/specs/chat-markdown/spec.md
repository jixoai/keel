# chat-markdown delta (keel-chat-markdown-incremental)

<!--
The parent capability (chat-markdown) still lives in the active
keel-chat-markdown-streaming / keel-chat-markdown-hardening changes, so it is
not in openspec/specs yet: this delta adds the partial-frame requirement
instead of modifying the parent's text. All three describe the same pipeline
and can archive in order.
-->

## Purpose

The assistant answer's Markdown surface: one renderer for the live stream and
the committed segment, streaming-safe normalization, code blocks, links and
reasoning. It consumes the existing turn/message projection; it does not
change the SSE/event protocol or message state ownership.

## ADDED Requirements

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

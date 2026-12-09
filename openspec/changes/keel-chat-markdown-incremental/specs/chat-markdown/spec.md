# chat-markdown delta (keel-chat-markdown-incremental)

<!--
The parent capability (chat-markdown) still lives in the active
keel-chat-markdown-streaming / keel-chat-markdown-hardening changes, so it is
not in openspec/specs yet: this delta adds the partial-frame requirement
instead of modifying the parent's text. All three describe the same pipeline
and can archive in order.
-->

## ADDED Requirements

### Requirement: Incremental partial frames

The assistant text MUST grow incrementally while tokens arrive. The
transport that consumes the server's partial side channel MUST hand the
renderer the **whole text received so far**, never a single token suffix as
if it were the document. Concretely, for a server frame

```json
{"type":"assistant.delta","delta":"<suffix>","at":"…"}
```

the frame the renderer receives MUST equal the concatenation of every
`assistant.delta` suffix since the last committed boundary, and each frame
MUST be a prefix of the next.

A frame whose payload already carries the whole text (a BFF or a test
fixture) MUST be treated as authoritative and replace the accumulation. A
server frame marked `"replace": true` also carries the whole current text —
a provider that rewrote its partial instead of extending it emits one
(`internal/harnessext/streamtee.go` `publishDelta`) — and MUST replace the
accumulation rather than append to it.

Frames that are not assistant text MUST NOT replace, blank or shorten the
answer text: `thinking.delta` belongs to the reasoning segment, and
`mcp.progress` carries no answer text.

The accumulation MUST survive a stream reconnect within the same turn, and
MUST start empty after a committed boundary (`assistant.message`,
`run.finished` or `run.failed`), so a multi-step tool turn's next text does
not inherit the previous step's and a run that ends without a message leaves
no stale preview. At the engine level, every one of those boundaries MUST
clear the displayed partial (`packages/chat-surface/src/engine.ts`), not just
`assistant.message`.

#### Scenario: provider rewrite

- **WHEN** a provider rewrites a partial so the new text is not an extension
  of the previous one (`draft` → `corrected full`)
- **THEN** the server emits the new text with `replace: true`
- **AND** the rendered text becomes `corrected full`, not `draftcorrected full`
- **AND** the next plain delta appends to the rewritten text

#### Scenario: multi-block reply while streaming

- **WHEN** the stream has produced `## 发布检查`, a paragraph, a list and an
  opening fence, and the next delta adds one character
- **THEN** the rendered frame contains the heading, the paragraph, the list
  and the open fence, plus the new character
- **AND** the earlier blocks do not disappear between frames
- **AND** the committed answer replaces the same document in the same place

#### Scenario: thinking and progress frames

- **WHEN** `thinking.delta` or `mcp.progress` frames arrive between
  `assistant.delta` frames
- **THEN** the answer text is unchanged by them
- **AND** the next `assistant.delta` appends to the same answer

#### Scenario: multi-step tool turn

- **WHEN** an `assistant.message` commits the first step's text and the run
  then streams a second step
- **THEN** the second step's first frame starts from its own text
- **AND** the committed first step stays visible above it

#### Scenario: reconnect mid-turn

- **WHEN** the event stream reconnects while tokens are arriving
- **THEN** the server's first partial frame on the new connection carries the
  whole current assistant text with `replace: true` (a resume snapshot), taken
  only after the COMPLETE committed backlog through a watermark fixed before
  the subscription is written, so a delta published while the client was
  disconnected is reflected in the preview and the snapshot cannot precede a
  boundary the backlog still has to deliver (any backlog size)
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

- **WHEN** the watermark read fails, or the assistant text changes between the
  watermark read and the subscription (a new step's boundary plus deltas land
  while the backlog is written)
- **THEN** the server sends no resume snapshot: the watermark is retried until
  it is known, and the snapshot is served only while the hub's publish
  generation still matches the one sampled with the watermark
- **AND** the subscription is live-only in the meantime, so the committed
  backlog and the queued live deltas carry the preview without seeding text
  from a step whose boundary the client has not received
- **AND** a transient watermark failure never degrades into a first-page
  subscription: the backlog is still written to the fixed watermark before any
  partial frame

#### Scenario: run ends without a message

- **WHEN** a run ends with `run.finished` (or `run.failed`) and no committed
  `assistant.message`, for example an error, an interrupt or a cancel
- **THEN** the engine's displayed partial is cleared
- **AND** the next run's first partial starts from its own text, not the
  ended run's stale draft

# chat-markdown delta (keel-chat-duplicate-stream)

## MODIFIED Requirements

### Requirement: Accumulation boundaries clear the displayed partial

The accumulation MUST survive a stream reconnect within the same turn, and
MUST start empty after a committed boundary (`assistant.message`,
`run.finished` or `run.failed`). At the engine level, every one of those
boundaries MUST clear the displayed partial (`packages/chat-surface/src/engine.ts`).
The server resume snapshot MUST carry only the live, uncommitted draft of the
streaming step, never a committed `assistant.message` body.

#### Scenario: multi-step tool turn

- **WHEN** an `assistant.message` commits the first step's text and the run
  then streams a second step
- **THEN** the second step's first frame starts from its own text
- **AND** the committed first step stays visible above it

#### Scenario: reconnect mid-turn

- **WHEN** the event stream reconnects while tokens are arriving
- **THEN** the server's first partial frame on the new connection is the
  session's live UNCOMMITTED draft, served only after the COMPLETE committed
  backlog through a watermark fixed before the subscription is written (any
  backlog size)
- **AND** a live draft is served as an id-less `replace: true` frame carrying
  the WHOLE draft; a committed `assistant.message` body is never served as a
  resume snapshot (the committed event stream owns the body)
- **AND** an active-but-empty draft is sent as an empty `replace` frame too: a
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

- **WHEN** the watermark read fails, or the live draft or a message boundary
  changes between the watermark sample and the subscription
- **THEN** the server sends no resume snapshot: the watermark is retried until
  it is known, and the snapshot is served only while the hub's generation
  still matches the one sampled with the watermark
- **AND** the hub advances that generation on every live-draft change and once
  when a committing message drops its draft, so a snapshot built before the
  change can never be paired with a stale draft
- **AND** the subscription re-fixes its watermark (bounded) so newer events
  are written before the snapshot, then falls back to live-only rather than
  delay the committed backlog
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
  after the producer has already published message B's first draft on a new
  provider stream
- **THEN** the commit drops A's draft only when that draft equals A's
  committed text or came from a provider stream that already ended; a newer
  active stream's draft is left untouched and resumes as the live draft with
  `replace: true`
- **AND** the generation does not advance for A's boundary when no draft was
  dropped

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

## ADDED Requirements

### Requirement: The resume snapshot is the live uncommitted draft only

A partial resume snapshot MUST carry only the live, uncommitted assistant
draft of the streaming step, never a committed `assistant.message` body. When
that message commits, the hub MUST drop its draft and advance the snapshot
generation once; a subscription sampling the pre-commit generation is
live-only.

#### Scenario: live draft resumes

- **WHEN** a session is streaming an uncommitted draft (`Hel` + `lo` published)
  and a client reconnects
- **THEN** the first partial frame is id-less and carries the whole draft
  (`Hello`) with `replace: true`

#### Scenario: commit drops the draft

- **WHEN** the draft's `assistant.message` commits (`CommitMessage(seq, "Hello")`)
- **THEN** the hub holds no draft for the session, the generation advances
  once, and a reconnect at the boundary gets no partial frame carrying `Hello`
  (only the committed event stream does)

#### Scenario: a new step starts from its own text

- **WHEN** the next step publishes `next` after the previous step committed
- **THEN** the snapshot is `next` (the committed body is not glued onto it) and
  a fresh resume carries `next` with `replace: true`

#### Scenario: a finished stream whose final text diverged

- **WHEN** a provider rewrite makes the committed body differ from the
  streamed draft, and that provider stream has ended before the commit
- **THEN** the finished stream's draft is dropped by the commit and is never
  served as a preview beside the committed paragraph

### Requirement: A late commit never touches the next stream's draft

A draft produced by a NEW, still-active provider stream MUST survive a late
commit callback from the previous message (the buffered-loop race), and the
first frame of a new provider stream MUST start a fresh draft rather than
append to the previous step's draft.

#### Scenario: late commit callback with a newer stream's draft

- **WHEN** message A's commit callback arrives after message B's first draft
  was published on a new provider stream
- **THEN** the commit neither drops nor relabels B's draft, B's draft resumes
  with `replace: true`, and the generation does not advance for A

### Requirement: The streamed preview never duplicates the committed text

When a turn's last segment already has committed `assistantText` and a live
partial preview is also present, the transcript MUST render the answer once.
The partial MUST be classified against the committed text by a pure helper
(`turnStreamPreview`) consumed by the turn renderer.

#### Scenario: classification

- **WHEN** the partial is empty or whitespace
- **THEN** the class is `none` and only the committed text renders
- **WHEN** the partial equals the committed text (trimmed) or is a strict
  prefix of it (the draft has not caught up with the committed paragraph)
- **THEN** the class is `duplicate` and only the committed text renders
- **WHEN** the partial starts with the committed text and is longer
- **THEN** the class is `extend` and only the streaming preview renders
- **WHEN** the partial text differs from the committed steps in a non-prefix
  way (a new step after committed steps)
- **THEN** the class is `preview` and the committed text renders first, then
  the preview after it

#### Scenario: resumed snapshot equals the committed text

- **WHEN** a running turn carries committed segment text and a partial preview
  equal to it (the resume snapshot replaying the committed body)
- **THEN** the paragraph is rendered exactly once in the transcript
- **AND** the tool card of the same segment stays in the turn

#### Scenario: partial is a strict prefix of the committed text

- **WHEN** a running turn carries committed segment text and a partial preview
  that is only a strict prefix of it (a new step's first tokens sharing the old
  prefix)
- **THEN** the committed paragraph renders complete and exactly once
- **AND** the truncated partial is hidden (it MUST NOT replace the longer
  committed body)

#### Scenario: preview extends the committed text

- **WHEN** the partial preview continues the committed segment's text
- **THEN** only the extended streaming preview renders; the committed prefix is
  not painted a second time

#### Scenario: settled turn

- **WHEN** the turn completes
- **THEN** the committed answer renders once and no partial preview remains

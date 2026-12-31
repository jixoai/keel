# chat-markdown delta (keel-chat-duplicate-stream)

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
- **WHEN** the partial equals the committed text (trimmed)
- **THEN** the class is `duplicate` and only the committed text renders
- **WHEN** one of the two is a prefix of the other
- **THEN** the class is `extend` and only the streaming preview renders
- **WHEN** the partial text differs from the committed steps
- **THEN** the class is `preview` and the committed text renders first, then
  the preview after it

#### Scenario: resumed snapshot equals the committed text

- **WHEN** a running turn carries committed segment text and a partial preview
  equal to it (the resume snapshot replaying the committed body)
- **THEN** the paragraph is rendered exactly once in the transcript
- **AND** the tool card of the same segment stays in the turn

#### Scenario: preview extends the committed text

- **WHEN** the partial preview continues the committed segment's text
- **THEN** only the extended streaming preview renders; the committed prefix is
  not painted a second time

#### Scenario: settled turn

- **WHEN** the turn completes
- **THEN** the committed answer renders once and no partial preview remains

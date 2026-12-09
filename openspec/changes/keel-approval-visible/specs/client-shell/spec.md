# client-shell delta (keel-approval-visible)

## ADDED Requirements

### Requirement: A parked run’s approval card is drawn without a reload

Decisions are product-layer state, not kernel event kinds: the session event
stream MUST NOT be assumed to carry them, and the client MUST project the
durable decision journal (`GET /v1/sessions/{id}/decisions`) itself.

WHILE the open conversation’s newest turn is inside a tool call with no result
yet — the window in which the `approve` tool and the MCP approval gate open a
durable question and block the run — or an open decision is already known, the
client MUST re-read that session’s decision journal at least once a second and
MUST apply new or moved rows to the open conversation. The first read after
entering that window SHOULD be immediate. An idle conversation MUST NOT poll.

The projection MUST be keyed by `decisionId` so a repeated open row does not
re-render, and a row whose status or journal seq moved (answered, timeout,
cancelled) MUST apply. The row’s position MUST be anchored at the session’s
current ledger tail (or an equivalent position where the parked activity is),
never at the decision journal’s own per-decision seq, which is not a session
sequence and would sort a late question to the top of the transcript. The read
MUST be guarded by the open session identity (a late answer for another
session MUST NOT draw a card), and the timer MUST stop when the turn settles,
the session closes, or the transport offers no journal read.

#### Scenario: approval opened while the turn is running

- **WHEN** the model calls `approve` (or a destructive MCP tool) and the tool
  opens a decision while the turn is already running in the open conversation
- **THEN** the approval card appears in that conversation within one journal
  interval, without a reload or a session switch
- **AND** the surface reads 等待确认 instead of 工作中
- **AND** answering the card settles the parked tool call

#### Scenario: answered from another client

- **WHEN** the open conversation shows an open approval card and another client
  answers the same decision
- **THEN** the card moves to its answered state without a reload

#### Scenario: settled turn stops the read

- **WHEN** the parked tool call settles and `run.finished` is applied
- **THEN** the client stops reading the decision journal
- **AND** no timer or pending read is left behind

#### Scenario: no cross-session card

- **WHEN** the reader switches sessions while a journal read is in flight
- **THEN** the late answer MUST NOT draw a card into the new session

### Requirement: One approval surface for web and native clients

The web client, the macOS NSH app and the Windows NSH app MUST render the same
approval surface: they package the same `web/` bundle, and the approval card
MUST be implemented once (the conversation row + `ApprovalCard`), not
reimplemented per platform. A platform-specific dialog MAY sit beside it only
as an additional affordance, never as the only way to answer.

#### Scenario: Windows native window

- **WHEN** a Windows native client (the packaged `web/` bundle) opens a session
  whose run is parked on an approval
- **THEN** the same card renders in the conversation, at the same 390/1280
  layouts as the browser

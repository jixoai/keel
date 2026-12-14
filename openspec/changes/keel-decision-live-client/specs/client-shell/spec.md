# client-shell delta (keel-decision-live-client)

## ADDED Requirements

### Requirement: The client follows the live decision stream

The client MUST subscribe to the active session's
`GET /v1/sessions/{id}/decisions/stream` when the deployment advertises
`decisions.stream` (or the capability is unknown, for compatibility with older
deployments) and the transport offers it. A subscription MUST be started only
after the conversation's history has hydrated, because a decision projected
before `hydrate()` is reset by it.

A fresh connection's `decisions.snapshot` MUST be treated as replacement state:
the client MUST rebuild its decision deadline map from it and apply every row
once. Stream frames MUST be projected into the same `decision` payloads the
journal projection already builds, including:

- `decision.opened` → an open row (announce it once, as the journal path does);
- `decision.answered` → `answered` with its answer;
- `decision.timed_out` → the chat status `timeout`;
- `decision.cancelled` → `cancelled`;
- `decision.paused` → still `open`, with `paused: true` and `pausedAt`; the
  durable `deadline` MUST NOT change;
- `decision.resumed`/`decision.extended` → still `open`, with the server's new
  `deadline` and `paused: false`.

An `id: <epoch>:<seq>` cursor MUST be accepted verbatim and sent back as
`Last-Event-ID` on reconnect. A numeric id from a legacy stream MUST still be
delivered; it is not a named-epoch cursor. An epoch change, an evicted cursor,
or a reconnect that answers a fresh snapshot MUST replace the projection's
decision state from that snapshot, never leave a stale open card behind.

A 401/403 or an unsupported route (404/501) MUST stop the stream and keep the
journal fallback. A 503 (the per-session 8-subscriber budget or a closed broker)
MUST drain its response body, be reported as unavailable, and be retried with
its `Retry-After` (or the stream's own `retry:` hint, capped); the journal
fallback MUST cover the gap. The client MUST NOT drop a decision because the
push channel is saturated.

A half-open socket MUST NOT stay `live` forever: when no frame — not even the
server's comment heartbeat — arrives inside the expected idle window, the client
MUST report non-live (which re-arms the journal poll), abort the connection and
reconnect for a replacement snapshot. A server `retry:` hint MUST be honored on
reconnects within a bounded cap.

The subscription is per opening: it MUST be fenced by the opening token and the
active session id (a late frame for a previous session MUST NOT draw a card),
and it MUST be stopped on session close, switch, logout and transport
replacement. A transport replacement MUST stop the old stream and resubscribe
the still-open session through the replacement transport; the new snapshot
replaces the projection. The replacement's connecting window MUST arm the
parked-window journal poll from the open conversation's view and stop it once
the replacement stream reports `live`, so a replacement fetch that stalls
before headers (or a deployment that cannot serve the stream) still surfaces a
new approval through the fallback.

A decision row's journal `seq` MUST be monotonic per decision on the apply path:
an older row from a slow journal read MUST be ignored rather than rolling a
paused/answered card back to an armed/open state. A `decisions.snapshot` is the
one exception — it is replacement state and resets the per-decision watermark.

#### Scenario: approval opened while a run is parked

- **WHEN** a tool opens a decision while the reader has the session open and the
  stream is live
- **THEN** the card appears from `decision.opened` (or the reconnect snapshot)
  without reading the journal
- **AND** the whole surface reads 等待确认

#### Scenario: terminal state arrives without a poll

- **WHEN** the decision times out on the server, is cancelled with the session,
  or is answered by another client while the stream is live
- **THEN** the matching frame moves the card to 已超时 / 已取消 / 已确认
- **AND** no journal read is needed to observe the terminal state

#### Scenario: reconnect replaces state

- **WHEN** the stream reconnects and the server answers a fresh
  `decisions.snapshot` (epoch change, process restart, or evicted cursor)
- **THEN** the client rebuilds the deadline map from that snapshot
- **AND** a decision that moved to a terminal state while disconnected is
  settled, not left open

#### Scenario: saturated stream falls back

- **WHEN** the session already has 8 decision-stream subscribers and the route
  answers 503 with `Retry-After`
- **THEN** the client reports the stream unavailable and keeps the parked-window
  journal read
- **AND** the approval card still appears and still settles
- **AND** the stream is retried after the advertised delay

#### Scenario: half-open socket re-arms the fallback

- **WHEN** a live connection stops delivering frames and heartbeats
- **THEN** the idle watchdog reports non-live, the journal poll re-arms, and the
  client reconnects
- **AND** a terminal transition during the outage is delivered by the reconnect
  snapshot

#### Scenario: transport replacement resubscribes

- **WHEN** a host installs a replacement chat transport while a session is open
- **THEN** the old decision stream is stopped and the session resubscribes
  through the replacement
- **AND** a terminal frame from the replacement still settles the card

#### Scenario: replacement connecting window keeps the fallback armed

- **WHEN** the replacement transport's decision stream stalls before headers
  (or the deployment says `decisions.stream=false`) and a new approval opens
- **THEN** the parked-window journal poll already runs for the replacement so
  the approval card appears
- **AND** the poll stops when the replacement stream reports `live`

#### Scenario: a slow journal read cannot roll back a decision

- **WHEN** a journal read started before a pause/answer lands afterwards with the
  older row (a lower journal seq)
- **THEN** the client ignores the older row
- **AND** the paused/answered state and its deadline stay current

### Requirement: The approval countdown is server-controlled and pausable

The visible approval countdown MUST be driven by the server's deadline. While
the reader is editing the free-text answer, the client MUST pause the server
countdown on the first edit (`mode: "pause"`); submitting MUST resume it when
the decision is still open (a refused answer MUST NOT leave the decision frozen
forever). Pressing the explicit countdown control MUST send the server
`pause`/`resume` mode and MUST NOT cancel the decision.

A typing-triggered pause MUST self-heal: an input blur, the card unmounting, or
the app moving to the background MUST resume the countdown. The
`pausedByTyping` fact MUST remain set until a resume write is accepted; if a
resume is attempted while another countdown write is in flight, it MUST be
retried after that write settles instead of being silently dropped. An explicit
user pause MUST NOT be auto-resumed by those events. The unmount cleanup retry
MUST recheck on every tick that the typing pause is still owed and the decision
is still open before writing — an accepted blur/background resume clears the
flag and a settled decision is terminal, so the retry must neither send a
duplicate resume nor a 409. A transient failure of a resume write (a network
failure or a 408/5xx) MUST be retried once with the same idempotency
`requestId`; a deterministic refusal (403/404/409/...) is never retried, and a
decision that settles during the retry window is not sent a stray resume.

A paused decision MUST keep `status: "open"` and the server's durable `deadline`;
the visible remaining time MUST be `deadline - pausedAt` and MUST stop changing.
`resume`/`extend` MUST use the server's answered deadline. Every adjustment MUST
send an idempotency `requestId` (pause/resume are naturally idempotent; extend
relies on it). The card MUST show honest labels: `暂停倒计时` while running and
`继续倒计时` while paused, and it MUST NOT claim the decision is cancelled. The
control's label MUST use the kit's ink token (readable in both appearances), not
a hardcoded color.

The card MUST expose submitting, conflict (404/409: the decision closed or the
adjustment cap was reached) and timeout states. A conflict MUST trigger a journal
reconciliation so a card answered in another window does not stay actionable.
The countdown control MUST be gated on the `decisions.deadline` capability when
the deployment reports one.

#### Scenario: typing freezes the countdown

- **WHEN** the reader types into a free-text approval input
- **THEN** the client sends `pause` on the first edit
- **AND** the badge reads 已暂停 with a remaining time that no longer ticks
- **AND** the server's durable deadline is unchanged

#### Scenario: submit while still open resumes

- **WHEN** the answer write is refused and the decision remains open
- **THEN** the client resumes the countdown so the decision can still time out
- **AND** the refusal is visible on the card

#### Scenario: a typing pause never outlives the reader's attention

- **WHEN** a typing-triggered pause is active and the input blurs, the card
  unmounts, or the app moves to the background
- **THEN** the client resumes that decision's countdown (on the decision's own
  session, even after a session switch)
- **AND** the `pausedByTyping` fact is cleared only when the resume is accepted
- **AND** a resume that collides with an in-flight countdown write is retried
  when that write settles
- **AND** an unmount retry that waits out an in-flight write rechecks the flag
  and the decision's open state so it never duplicates an accepted resume or
  writes after the decision settled

#### Scenario: transient resume failure is retried once

- **WHEN** a resume write fails with a transient network/5xx error while the
  decision is still open and paused
- **THEN** the client retries the resume once after a bounded delay with the
  same `requestId`
- **AND** the card leaves the paused state without waiting for the next
  blur/unmount/background event
- **WHEN** the decision settles during the retry window (or the failure is a
  4xx refusal)
- **THEN** no second resume is sent

#### Scenario: explicit pause is not auto-resumed

- **WHEN** the reader presses 暂停倒计时 explicitly
- **THEN** a later blur/background/unmount does not resume it
- **AND** only 继续倒计时 (or a terminal answer) settles that pause

#### Scenario: explicit stop and continue

- **WHEN** the reader presses 暂停倒计时
- **THEN** the server pauses the countdown, the decision stays open, and the
  control becomes 继续倒计时
- **WHEN** the reader presses 继续倒计时
- **THEN** the server re-arms the countdown from the remaining time and the
  visible countdown uses the new deadline

#### Scenario: timeout while paused is refused

- **WHEN** the countdown is paused and the reader answers
- **THEN** the answer is accepted (pausing never blocks answering)
- **AND** the card moves to its answered state

### Requirement: Decision polling is a fallback, not the live path

While the active session's decision stream is `live`, the client MUST NOT run
the parked-window 1s journal poll. The poll MAY run only while the stream is
connecting, reconnecting, unavailable/unsupported, or the transport does not
offer it. This fallback is required so a saturated or unavailable push channel
never hides an approval.

The pending destructive command's own journal poll (one read per second per
outstanding command) MUST remain: it watches decisions for sessions the reader
is not viewing, which the active-session decision stream does not cover. It is
bounded to the decision window, stops at terminal state, and is the only path
that can replay the command's arguments after an approval.

#### Scenario: live stream removes the parked poll

- **WHEN** the active session's stream reports live
- **THEN** the parked-window journal timer is stopped
- **AND** a `decision.timed_out` frame settles the card with no further journal
  read

#### Scenario: background pending command still settles

- **WHEN** a destructive command issued on session A waits on a decision while
  the reader is viewing session B
- **THEN** its journal poll observes the terminal state and replays the same
  requestId exactly once
- **AND** this path does not require a decision stream on session A

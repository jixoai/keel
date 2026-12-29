# session-freeze Specification

## Purpose
Define how a session is frozen into a durable read-only state, how every write
path is refused through one guard, and how reads, realtime clients and the chat
surface behave while the session is frozen.

## Requirements

### Requirement: Freeze is an owner-scoped high-risk capability

`session.freeze` MUST be a resource-scoped permission key with risk `high` and
the `owner` relation. Freeze and unfreeze MUST require that key at a scope that
reaches the session and the session's owner relation. `session.write` or a
tenant-wide scope alone MUST NOT imply freeze authority.

#### Scenario: owner with the key freezes

- **WHEN** the session owner holds `session.freeze` at `own` scope
- **THEN** the freeze action is authorized

#### Scenario: tenant scope without ownership is refused

- **WHEN** a caller holds `session.freeze` at `tenant` scope but has no owner
  relation on the session
- **THEN** the request is refused with 403 and the session stays writable

### Requirement: Freeze is durable session state and an audit fact

The session record MUST persist `frozen_at`, `frozen_by_account_id`,
`frozen_by_scope` and `freeze_reason`; a non-null `frozen_at` means frozen.
Freeze and unfreeze MUST atomically update that record and append a
`session.frozen` or `session.unfrozen` event carrying actor, reason, scope and
time. The same action MUST be written to the existing audit stream.

#### Scenario: restart keeps the lock

- **WHEN** a frozen session is read after a process restart
- **THEN** it is still frozen with the original actor, reason, scope and time

#### Scenario: row and event commit together

- **WHEN** the event append fails
- **THEN** the session record is not changed and no partial freeze is observable

### Requirement: Freeze and unfreeze are explicit idempotent actions

Freeze and unfreeze MUST be separate POST actions and MUST require a non-empty
reason. Repeating the state already in force MUST return that state without a
new event. Unfreeze MUST NOT happen implicitly through reads, writes, restart,
archive, share changes or permission changes.

#### Scenario: repeated freeze is a no-op

- **WHEN** a frozen session receives a second freeze request
- **THEN** the current freeze state is returned and no second event is appended

#### Scenario: archive does not unfreeze

- **WHEN** a frozen session is archived
- **THEN** it remains frozen and its freeze event history is unchanged

### Requirement: Unfreeze authority matches the freeze authority

The freeze record MUST retain the grant scope used by the freezer. Another
principal MUST unfreeze only with `session.freeze` at an equal or wider scope
and the owner relation. A lower scope MUST be refused with 403 and code
`freeze_authority_insufficient`. The original freezer at the same scope MAY
unfreeze.

#### Scenario: owner cannot undo a higher-scope lock

- **WHEN** a super administrator froze a session at `all` scope
- **THEN** the owner holding `session.freeze` at `own` scope cannot unfreeze it

#### Scenario: peer at the same scope can recover

- **WHEN** the freezer and another owner-relation principal hold the same
  `session.freeze` scope
- **THEN** either may unfreeze with an explicit reason

### Requirement: One guard enforces every session write

All session content and execution writes MUST pass through one shared guard
that owns both archived and frozen decisions. The guard MUST return 404 for a
missing session, 409 `session_archived` for an archived session, and 409
`session_frozen` for a frozen one. Handlers MUST NOT implement ad-hoc freeze
checks. Route coverage tests MUST fail when a session write route is not marked
as guarded.

#### Scenario: a write path bypasses nothing

- **WHEN** any guarded write route is called on a frozen session
- **THEN** the shared guard refuses it before any state is written

#### Scenario: a new write route is added

- **WHEN** a new session write route is registered without a guard declaration
- **THEN** the coverage test fails

### Requirement: The guard covers the complete write surface

The guard MUST cover input, retry, run, events, cancel/stop, compact,
checkpoint-policy, commands, decisions open/answer, task writes, subagent
spawn/fork/resume/cancel, pending-input edit/withdraw, session-scoped MCP writes,
and external session message/cancel/close. Archive, share, freeze and unfreeze
remain metadata actions and MUST NOT be refused by the frozen state.

#### Scenario: command and MCP body writes are covered

- **WHEN** a frozen session is targeted by `commands/{name}` or by an MCP
  `ui/message` whose body names the session
- **THEN** both are refused by the same guard

#### Scenario: lifecycle metadata stays available

- **WHEN** a caller archives, shares, freezes or unfreezes a frozen session
- **THEN** the action is evaluated by its own permission, not by the freeze

### Requirement: Frozen refusal is distinct and leaves no write

A frozen write refusal MUST be HTTP 409 with code `session_frozen` and MUST NOT
append events, runs, submissions, approvals, tasks or audit rows. It MUST be
distinguishable from a 403 permission denial. `session_archived` MUST take
precedence when both states apply.

#### Scenario: refused input leaves no trace

- **WHEN** a client sends input to a frozen session
- **THEN** the response is 409 `session_frozen` and the ledger, run queue and
  submissions are unchanged

#### Scenario: archived and frozen

- **WHEN** a session is both archived and frozen
- **THEN** a content write reports `session_archived`

### Requirement: Freeze never blocks reads

List, open, search, export, copy, attachment reads, run status and realtime
subscription MUST remain available on a frozen session. The session MUST stay
in the list, and read projections MUST expose `frozen` plus actor, reason and
time metadata.

#### Scenario: export and copy still work

- **WHEN** a reader exports or copies messages from a frozen session
- **THEN** the same content is returned as before the freeze

#### Scenario: list shows a frozen session

- **WHEN** the session list is read
- **THEN** the frozen session is present with its frozen metadata and is not
  filtered out as archived

### Requirement: Pending inputs and approvals are retained

Freeze MUST NOT delete, cancel, expire or consume pending inputs or open
approvals. They MUST remain visible in projections but edit, withdraw, answer,
retry and stop MUST be refused while frozen. Unfreeze MUST restore their normal
actions without replay or loss. Freeze itself MUST NOT fire their timeout or
cancel paths.

#### Scenario: pending cards survive

- **WHEN** a session with pending inputs and an open approval is frozen
- **THEN** both remain visible and unchanged, and neither can be acted on

#### Scenario: unfreeze restores actionability

- **WHEN** the same session is unfrozen
- **THEN** the pending inputs and still-open approval become actionable again

### Requirement: An in-flight provider call finishes once

Freeze MUST NOT cancel an already-running provider call. Its terminal result
(success or failure) MUST be recorded once as history; the only later write is
the terminal run settlement. No new provider call, tool call, pending-input
consumption or run enqueue may occur while frozen. Freeze MUST NOT kill OS
processes or undo external side effects.

#### Scenario: result is retained

- **WHEN** a provider call is in flight at freeze time and later returns
- **THEN** its result is committed once as an ordinary history card

#### Scenario: no further run step

- **WHEN** that result has been committed
- **THEN** no further provider or tool call and no queued-input consumption
  occurs until the session is unfrozen

### Requirement: Archive and freeze are independent

Archive MUST remain "out of the list" and freeze MUST remain "read-only in the
list". Archive MAY apply to a frozen session and MUST NOT clear its freeze.
Freeze and unfreeze MAY apply to an archived session, but archive's write
denial remains authoritative. A frozen session MUST stay visible with a
read-only affordance.

#### Scenario: archive a frozen session

- **WHEN** a frozen session is archived
- **THEN** it leaves the list, stays frozen in the record, and its writes are
  still refused

#### Scenario: freeze does not hide

- **WHEN** a session is frozen but not archived
- **THEN** it remains in the list with a read-only affordance

### Requirement: Freeze propagates on existing realtime channels

Committed `session.frozen` and `session.unfrozen` events MUST be published on
the existing session event stream (`GET /v1/sessions/{id}/events/stream`) and
consumed as control facts, never rendered as user/assistant messages. Session
SSE wakeups MUST flow through the liustack cdc/queue watcher
(`SubscribeSessionEvents` unchanged). The server MUST also emit
`IdentityEventSessions` on `/v1/identity/events` and a second client MUST flip to
read-only or writable within seconds without a reload.

#### Scenario: second open client flips

- **WHEN** another client freezes the open session
- **THEN** the already-open client receives `session.frozen` and becomes
  read-only without reloading

#### Scenario: list refreshes

- **WHEN** a freeze or unfreeze commits
- **THEN** the identity stream emits `sessions` and the list re-reads the
  frozen metadata

### Requirement: The chat surface has a frozen read-only variant

The five-state contract (loading, empty, error, permission-insufficient,
success) MUST remain exhaustive. Within a loaded session, frozen MUST hide the
composer card input, keep history scrollable and copyable, show a lock
affordance with actor and reason, and render pending cards and approvals
read-only. The freeze/unfreeze affordance MUST be gated by
`can("session.freeze")` plus ownership. Loading, empty, error and permission
states MUST still apply.

#### Scenario: frozen success state

- **WHEN** a frozen session with history is opened
- **THEN** the transcript scrolls and copies, the composer card input is absent,
  and a lock affordance names who froze it and why

#### Scenario: frozen empty state

- **WHEN** a frozen session has no messages
- **THEN** the empty state is shown without a composer and with the same lock
  affordance

### Requirement: Frozen denial is not permission-insufficient

The UI MUST distinguish 409 `session_frozen` from 403 permission denial.
Freeze MUST use the read-only lock/banner with actor and reason, while missing
read access MUST use the permission-insufficient state. A failed unfreeze for
lower authority MUST be an action-level 403 and MUST NOT replace the readable
frozen view.

#### Scenario: write denied by freeze

- **WHEN** a reader attempts an action that returns `session_frozen`
- **THEN** the surface shows the frozen lock/banner, not the
  permission-insufficient page

#### Scenario: unfreeze denied by authority

- **WHEN** the owner lacks the scope to unfreeze an administrator's lock
- **THEN** the action shows an inline 403 and the frozen transcript stays
  readable

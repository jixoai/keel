# session-freeze delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: Freeze propagates on existing realtime channels

Committed `session.frozen` and `session.unfrozen` events MUST be published on
the existing session event stream (`GET /v1/sessions/{id}/events/stream`), and
MUST be consumed as control facts, never rendered as user/assistant messages.
Session SSE wakeups MUST flow through the liustack cdc/queue watcher
(`SubscribeSessionEvents` unchanged signature), not an in-process commit bus.
The server MUST also emit `IdentityEventSessions` on `/v1/identity/events`. A
second client MUST flip to read-only or writable within seconds without a
reload.

#### Scenario: second open client flips

- **WHEN** another client freezes the open session
- **THEN** the already-open client receives `session.frozen` and becomes
  read-only without reloading

#### Scenario: list refreshes

- **WHEN** a freeze or unfreeze commits
- **THEN** the identity stream emits `sessions` and the list re-reads the
  frozen metadata

# approval delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Answers are single-writer per session

The decision primitive MUST be served by exactly one process per session at a time. Its waiters, timeout timers and per-question locks are in-process state; the durable row exists for crash-restart recovery of the same process, not for concurrent answering across processes. One process owns a session (every SQLite file has one writer); concurrent answers to one decision from two processes are out of scope.

#### Scenario: one replica per session

- **GIVEN** an alpha single-process deployment
- **WHEN** a session is served
- **THEN** exactly one process serves its decisions at a time
- **AND** a restart of that process can continue a partially-answered decision from the durable row
- **AND** concurrent answering of one decision from two processes is not a supported mode

### Requirement: Partial answers are durable and session-scoped

A partially-answered decision MUST be persisted so `kill -9` or a restart finds the same locked answers and can continue answering the remaining questions; SQLite is the only engine and MUST keep this semantic. Decision state MUST stay scoped to its tenant, session and decision id so another session or tenant cannot answer a question.

#### Scenario: process kill and restart can continue

- **GIVEN** a multi-question decision with one question locked in durable storage
- **WHEN** the process is killed with `kill -9` and restarted
- **THEN** the unanswered decision and its locked answer are still present
- **AND** answering the remaining question settles the decision

#### Scenario: another session or tenant cannot answer

- **WHEN** a client addresses the decision id from another session or tenant
- **THEN** the server answers 404 and the original decision is unchanged

# realtime-entity-events Specification

## Purpose

Define how identity SSE subscribers in a SQLite-backed Keel process are woken
by identity writes committed by another connection or process on the same
tenant database, without changing the board's head-poll or the session SSE
contract.

## ADDED Requirements

### Requirement: Cross-process identity wakeup

A SQLite-backed process MUST wake its identity-event subscribers when another
connection or process commits a change to the same tenant database file. The
wakeup MUST be a coalescing signal, never the delivery itself: the stream
MUST emit the coarse `all` invalidation fact and the client MUST re-read the
projections it already loaded through its ordinary authorized routes. A missed
signal MAY only delay a refresh; it MUST NOT lose a durable change.

#### Scenario: another process writes a TeamBot

- **WHEN** process A's `/v1/identity/events` stream is subscribed and process B
  commits a TeamBot row to the same tenant file
- **THEN** process A emits one `{"kind":"all"}` frame in about one second plus
  the probe interval
- **AND** A's next authorized `/v1/team-bots` read returns B's row

#### Scenario: a rolled-back identity write does not wake

- **WHEN** a transaction updates an identity row in the tenant file and rolls
  back instead of committing
- **THEN** subscribers receive no wakeup from that attempt

### Requirement: One tenant file has one probe shared by both surfaces

The cross-process probe MUST be reference-counted per tenant file across
session and identity subscribers: the first subscriber of either kind starts at
most one probe, additional subscribers share it, and only the last cancel stops
it. The probe MUST hold a tenant-handle reference while it runs so the LRU
cannot evict the file mid-subscription.

#### Scenario: identity and session subscribers overlap

- **WHEN** an identity subscriber and a session subscriber for the same tenant
  are both live
- **THEN** exactly one probe runs
- **WHEN** the identity subscriber cancels while the session subscriber remains
- **THEN** the probe keeps running
- **WHEN** the last subscriber cancels
- **THEN** the probe stops and releases its tenant-handle reference

### Requirement: The `all` fact is coarse and client-driven

`all` MUST be a member of the closed identity-event vocabulary. It MUST carry
no ids, rows or credentials. The client MUST expand it to every projection it
already loaded and MUST coalesce a burst into one re-read window; a
single-kind fact MUST keep re-reading only its own projection.

#### Scenario: a burst of control writes

- **WHEN** several identity writes commit inside one client coalescing window
- **THEN** the client re-reads the loaded projections once per window, not once
  per frame
- **AND** the server emits at most one `all` frame per second per connection

#### Scenario: an untouched chapter stays quiet

- **WHEN** an `all` fact arrives and a projection was never loaded
- **THEN** the client does not request that projection

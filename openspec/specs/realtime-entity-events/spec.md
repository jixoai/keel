# realtime-entity-events Specification

## Purpose
Define how identity SSE subscribers in a SQLite-backed Keel process are woken
by identity writes committed by another connection or process on the same
tenant database, without changing the board's head-poll or the session SSE
contract.

## Requirements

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

### Requirement: The identity probe is per tenant file and independent of session SSE

The cross-process identity probe MUST be reference-counted per tenant file for identity
subscribers only: the first identity subscriber starts at most one probe, additional
identity subscribers MUST share it, and only the last identity cancel stops it. The probe
MUST hold a tenant-handle reference while it runs so the LRU cannot evict the file
mid-subscription. Session SSE uses the independent liustack
cdc/queue Follow watcher (`internal/store/cdc_watch.go`) instead of this probe.

#### Scenario: identity and session subscribers overlap

- **WHEN** an identity subscriber and a session subscriber for the same tenant
  are both live
- **THEN** exactly one identity data_version probe and one session cdc/queue watcher run
- **WHEN** the identity subscriber cancels while the session subscriber remains
- **THEN** the identity probe stops while the session cdc/queue watcher keeps running
- **WHEN** the last subscriber cancels
- **THEN** both watches stop and release their tenant-handle references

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

### Requirement: A coarse fact re-reads only loaded, permitted projections

An `all` fact MUST expand only to projections the client already loaded and
that the signed-in principal may read. It MUST NOT issue a request the
capability gate (`can(key)`) would reject, including a session-list fetch by a
principal without `session.read` or by a client that never opened the list.

#### Scenario: an `all` fact with an unloaded sessions projection

- **WHEN** an `all` fact arrives and the reader never loaded the session list
- **THEN** the client issues no `/v1/sessions` request and other loaded
  projections still refresh

#### Scenario: a revocation precedes the coarse fact

- **WHEN** the reader loaded the session list and then lost `session.read`
  before an `all` fact arrives
- **THEN** the client issues no `/v1/sessions` request that the server would
  refuse

#### Scenario: the fact lands during the initial session read

- **WHEN** an `all` fact arrives while the first session-list read is still in
  flight
- **THEN** the store queues one trailing read after the in-flight one settles,
  so the invalidation is not dropped before `sessionsLoaded`

### Requirement: A live `all` refresh never discards unsaved input

When an `all` fact reaches a Bot or TeamBot detail editor whose draft differs
from the last saved state, the client MUST update the list projections, MUST
NOT overwrite the open detail's draft, and MUST surface a non-blocking
affordance that lets the reader apply the server detail or keep the draft. An
editor without a dirty draft MUST still be re-read. A detail read already in
flight when the reader starts typing MUST re-check the draft before applying,
so typing during the request is not lost.

#### Scenario: a coarse frame arrives while a Bot draft is dirty

- **WHEN** the reader has typed an unsaved Bot instruction and an `all` frame
  arrives
- **THEN** the Bot list re-reads and shows the server's rows
- **AND** the editor keeps the typed draft and shows the stale affordance
- **WHEN** the reader chooses 应用服务端
- **THEN** the detail re-reads and the draft becomes the server's state

#### Scenario: the reader types while the detail refresh is pending

- **WHEN** an `all` refresh starts a Bot/TeamBot detail read and the reader
  types before the response lands
- **THEN** the response updates the detail and the list but keeps the newer
  draft and shows the stale affordance, so the input is never overwritten

#### Scenario: a TeamBot mission draft survives a coarse frame

- **WHEN** an unsaved TeamBot mission is open and an `all` frame arrives
- **THEN** the TeamBot list re-reads and the mission/roster draft is kept until
  the reader applies the server detail or keeps editing

### Requirement: A dead probe is replaced, not shared

A cross-process probe can exit without an explicit stop. The store MUST drop
that tenant's probe entry so no later subscriber shares a watcher that will
never fire again. While subscribers remain registered, the store MUST start a
fresh probe for them so their existing wake channels recover without a
reconnect; a later subscriber MUST likewise start a working probe.

#### Scenario: the probe dies under a live subscriber

- **WHEN** a tenant probe exits on its own while an identity subscriber is
  still registered (a failed `data_version` read or a closed pool)
- **THEN** the store starts a replacement probe and the next commit made by
  another process wakes that subscriber
- **AND** a subscription created after the death starts a working probe of
  its own

### Requirement: A failed probe start is retried, then dropped

A probe whose start fails MUST NOT leave an entry that later subscribers share
as if it were live. The store MUST retry the start with bounded backoff while
subscribers remain; when an attempt finally succeeds it MUST publish one coarse
invalidation, because the new probe baselines at the current `data_version` and
a commit made during the outage would otherwise wake no one. When the bounded
retries are exhausted the entry MUST be dropped, so a later subscriber starts
a fresh probe.

#### Scenario: the probe's start fails transiently

- **WHEN** the first start attempt fails while a subscriber is registered
- **THEN** the store retries with bounded backoff and the probe eventually runs
- **AND** the successful retry publishes one coarse wake that covers writes
  committed during the outage
- **WHEN** every bounded attempt fails
- **THEN** the entry is dropped and a later subscription starts a fresh probe

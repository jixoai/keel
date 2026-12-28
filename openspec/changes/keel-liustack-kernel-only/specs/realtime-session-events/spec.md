# realtime-session-events delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: Cross-process session event wakeup

A SQLite-backed process MUST wake its session-event subscribers when another
connection or process commits a change to the same tenant database, using
`github.com/liustack/sqlite/cdc` `Watch` on the tenant file's `events` table and
`queue.Follow` (not `Consume`, whose fan-out gives each change to one reader).
The wakeup MUST be a coalescing signal, never the delivery itself: the SSE
handler MUST resume from its own cursor and re-read the events table, so a
missed signal can only delay delivery, never lose an event. `cdc.ErrChangesLost`
and `queue.ErrGap` MUST produce a coarse wake for all subscribers of the tenant.
The 30s fallback scan MUST remain as the safety net when a watcher cannot start
or a notification is missed.

#### Scenario: another process appends an event

- **WHEN** process A's SSE stream is subscribed to a session and process B
  commits an event for the same tenant database
- **THEN** process A's stream re-reads and delivers the event through the queue
  Follow path without waiting for the 30s fallback scan

#### Scenario: a rolled-back write does not wake

- **WHEN** a transaction inserts an event into the tenant database and rolls
  back instead of committing
- **THEN** subscribers receive no wakeup from that attempt

### Requirement: The probe lifecycle follows the subscribers

The cross-process session watcher MUST be reference-counted per tenant: the
first session subscriber starts at most one cdc/queue watcher per tenant file,
additional subscribers share it, and the last cancel stops it. While the watcher
runs it MUST hold a tenant-handle reference so the LRU cannot evict the file
mid-subscription. A watcher that cannot start (for example, the tenant file
cannot be opened) MUST leave the subscription working through the 30s fallback
scan and MUST retry with bounded backoff, not once per subscriber.

#### Scenario: first and last subscriber

- **WHEN** the first session subscriber for a tenant registers
- **THEN** one cdc/queue watcher starts and holds a tenant-handle reference
- **WHEN** the last subscriber for that tenant cancels
- **THEN** the watcher stops and releases its tenant-handle reference

#### Scenario: another tenant's subscription is not blocked by a cold open

- **WHEN** tenant A's watcher is starting and its tenant file has not been opened
  yet (a cold open, including migration and bounded busy retries)
- **THEN** subscribing or canceling a session under tenant B does not wait for
  A's open
- **AND** tenant A's subscription starts normally once its open completes

#### Scenario: probe startup failure

- **WHEN** the tenant database cannot be opened when the first subscriber
  registers
- **THEN** the subscription still works and the SSE stream continues to deliver
  through the 30s fallback scan
- **AND** the failure is logged once, not once per subscriber

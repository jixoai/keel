# agent-execution delta: keel-message-cards

## ADDED Requirements

### Requirement: Unconsumed input is first-class durable state

The event ledger MUST keep every submitted but not-yet-consumed user input queryable by `requestId`
with its text, attachments, delivery and an optional editing marker. `PATCH`/`DELETE` on such an input
MUST be idempotent and MUST fail with `409 input_consumed` once the input has entered a run. Freezing
MUST be derived from the editing marker in seq order, and the server MUST refuse a send that would
consume a frozen input.

#### Scenario: edit is idempotent
- **WHEN** the same `PATCH` with the same requestId and body is applied twice
- **THEN** both succeed and the stored input is identical

#### Scenario: consumed input refuses edit
- **WHEN** a client edits an input that a run already consumed
- **THEN** the request fails with `409 input_consumed` and the ledger is unchanged

#### Scenario: frozen input cannot be consumed
- **WHEN** an earlier pending input is marked editing and a later one would be enqueued
- **THEN** the server refuses the consumption until the edit is committed or cancelled

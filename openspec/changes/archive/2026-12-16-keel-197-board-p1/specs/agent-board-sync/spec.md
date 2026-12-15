# agent-board-sync Specification

## MODIFIED Requirements

### Requirement: Sync status exposes real targets and ages

The board sync read API SHALL expose per-entry targets, oldest pending age and 24h failure count when available; missing fields MUST be omitted/null, never zero. `lag.inbox`/`lag.outbox` report oldest pending age (null = no outstanding row). `GET /v1/board/sync/status` MUST stay readable while `board.sync.enabled` is off, returning 200 `syncEnabled:false` without fabricating entry/target/lag/failure facts; entry/inbox/source reads stay 404 `sync_disabled`.

#### Scenario: backend has targets

- **WHEN** a sync entry has targets and pending rows and the tenant switch is on
- **THEN** `targets`, measured `lag` (with `ageSeconds`) and `failures24h` are returned and the UI shows them

#### Scenario: backend lacks a field

- **WHEN** a field is unavailable
- **THEN** the API omits/null it and the UI shows one honest gap note, not a fabricated value

#### Scenario: no outstanding row is null

- **WHEN** both queues have no pending or leased row
- **THEN** `lag.inbox` and `lag.outbox` are null and the derived `oldestPendingAgeSeconds` is null, never 0

#### Scenario: status while the switch is off

- **WHEN** the tenant switch is off and a `board.manage` caller reads `/v1/board/sync/status`
- **THEN** the response is 200 with `syncEnabled:false` and no invented entry/target/lag/failure facts
- **AND** entry, inbox and source reads still answer 404 `sync_disabled`

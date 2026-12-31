# account-api-keys delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Alpha zero compatibility

This change MAY add the `account_api_keys` table and the `keel_svc_` shape without a migration shim for earlier builds. It MUST NOT change the meaning of existing `keel_bot_` rows, routes or permissions. SQLite MUST carry the new table and identical credential invariants (PostgreSQL was removed in issue #749).

#### Scenario: old bot key keeps working
- **WHEN** an existing deployment upgrades
- **THEN** every live `keel_bot_` key authenticates exactly as before
- **AND** its Bot Harness narrowing still applies

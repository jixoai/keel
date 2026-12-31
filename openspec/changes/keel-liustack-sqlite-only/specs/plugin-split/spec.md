# plugin-split delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: No compatibility bridge

The old `superagentboard` mirror/bridge and any board ⇄ superagent direct table access MUST be removed. The new dependency is through the board plugin's public service interface only.

#### Scenario: dependency isolation
- **WHEN** superagent reads or writes a board task
- **THEN** it calls the board plugin service, not board storage tables

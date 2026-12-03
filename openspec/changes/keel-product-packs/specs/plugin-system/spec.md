# plugin-system delta (keel-product-packs)

## ADDED Requirements

### Requirement: Pack-owned plugin lifecycle

`uninstall` MUST continue to reject an enabled plugin (disable first). When a plugin is
owned by an applied product pack, a standalone `uninstall` MUST be refused with the typed
`pack_owned` error; `disable` remains allowed and MUST appear as pack degradation. Removing
the whole pack goes through the pack approval and ordering and does not require a
per-plugin approval. Trigger definitions are database-owned by the trigger change; this
requirement does not create, rewrite, stop or delete them.

#### Scenario: pack-owned plugin cannot be uninstalled alone
- **GIVEN** plugin P is owned by an applied pack and is currently disabled
- **WHEN** an operator calls `POST /v1/plugins/P/uninstall`
- **THEN** the typed `pack_owned` error is returned and neither plugin nor pack changes

#### Scenario: disable degrades the pack
- **WHEN** a pack-owned plugin is disabled without uninstalling the pack
- **THEN** the plugin is disabled and the pack status reports degradation; no trigger
  definition is changed

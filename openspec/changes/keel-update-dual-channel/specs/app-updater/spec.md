# app-updater delta (keel-update-dual-channel)

## ADDED Requirements

### Requirement: The channel choice is visible in the update card

The 更新 card MUST show the active update channel and a Stable/Alpha choice in
the card body without expanding the advanced disclosure. A holder of
`update.manage` MUST be able to switch channels; switching MUST persist
`channel` and immediately re-check the new lane. A read-only account MUST see
the active channel without a switchable control. The native adapter MUST pass
the channel to its check instead of assuming stable.

#### Scenario: switch channel from the card body

- **WHEN** an `update.manage` holder picks Alpha in the visible channel control
- **THEN** `PUT /v1/settings/update/settings` sends `channel: "alpha"`
- **AND** the card re-checks and shows the alpha lane's version line, prerelease badge and install action
- **AND** the advanced close-disclosure is not required to be open

#### Scenario: read-only account sees the channel

- **WHEN** an account holds `update.read` but not `update.manage`
- **THEN** the card names the active channel (Stable or Alpha)
- **AND** no channel switch is offered

#### Scenario: native adapter forwards the channel

- **WHEN** the native NSH updater path runs with Alpha selected
- **THEN** `checkForUpdate` receives `channel: "alpha"`
- **AND** the reported status carries `channel: "alpha"`, not a hardcoded stable

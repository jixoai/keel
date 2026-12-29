# owner-bot delta (keel-owner-bot-model-converge)

## MODIFIED Requirements

### Requirement: The local desktop always has an Owner Bot

On a local-only/off deployment with no complete default model, `keel start` MUST still seed the Owner Bot with the zero-config placeholder model (`fake/fake`), visible in the bot list, and reconcile it to a real default once configured. A stored and applied models settings write or reset MUST converge a seeded placeholder/incomplete Owner Bot to the serving default without a restart, leaving an operator-chosen complete model, an operator-managed row and an archived row untouched.

#### Scenario: fresh local install

- **WHEN** `keel start` runs on a fresh `KEEL_HOME` with no provider configured
- **THEN** `GET /v1/bots` includes the Owner Bot
- **AND** its default model is the placeholder, not an absent model

#### Scenario: model configured later

- **WHEN** a complete default model is configured and the kernel restarts
- **THEN** the deterministic Owner Bot's default model becomes the real model

#### Scenario: model configured through Settings

- **WHEN** `PUT /v1/settings/models` stores and applies a document whose
  default selection is executable
- **THEN** a seeded Owner Bot still carrying `fake/fake` immediately has that
  executable default as its model, without a restart
- **AND** a run committed afterwards resolves that model
- **AND** a process restarted on the stored override serves the same model

#### Scenario: reset to a model-less document

- **WHEN** `DELETE /v1/settings/models` applies a deployment document that
  names no complete default model
- **THEN** the seeded Owner Bot's stored model is left unchanged
- **AND** the reset answers 200 with source `deployment`

#### Scenario: operator-managed or archived owner

- **WHEN** a Bot with handle `owner` has a non-deterministic Profile, is
  archived, or carries a complete operator-chosen model
- **THEN** a settings write or reset leaves its default model unchanged

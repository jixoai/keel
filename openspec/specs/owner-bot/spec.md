# owner-bot Specification

## Purpose
TBD - created by archiving change keel-owner-bot-zero-config. Update Purpose after archive.

## Requirements

### Requirement: The local desktop always has an Owner Bot

On a local-only/off deployment with no complete default model, `keel start`
MUST still seed the Owner Bot using the documented zero-config placeholder
model (`fake/fake`). The bot MUST be visible in the normal bot list and MUST be
reconciled to a real default model once one is configured.

#### Scenario: fresh local install

- **WHEN** `keel start` runs on a fresh `KEEL_HOME` with no provider configured
- **THEN** `GET /v1/bots` includes the Owner Bot
- **AND** its default model is the placeholder, not an absent model

#### Scenario: model configured later

- **WHEN** a complete default model is configured and the kernel restarts
- **THEN** the deterministic Owner Bot's default model becomes the real model

### Requirement: Required-auth deployments keep deferring

An `auth=required` deployment without a complete default model MUST NOT create
an Owner Bot with a placeholder; it defers until an operator selects a model.

#### Scenario: production bootstrap without model

- **WHEN** `keel serve` runs with `auth=required` and no complete default model
- **THEN** no Owner Bot is created
- **AND** the admin surface still starts

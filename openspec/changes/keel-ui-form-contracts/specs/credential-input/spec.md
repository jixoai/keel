# credential-input Specification

## Purpose

Defines the single credential control for provider configuration: a mode switch
between a service key stored by Keel and an explicit `env:`/`secret:` reference,
with inline kind selection, autocomplete and availability-aware states.

## ADDED Requirements

### Requirement: One credential mode is active at a time

The provider editor MUST present one credential control with two modes:
**服务密钥** (paste a key once; Keel stores it as a tenant secret) and
**凭据引用** (`env:NAME` or `secret:NAME`). It MUST NOT show both editable
credential fields simultaneously. The default mode for a new provider MUST be
service-key when tenant secret storage is available, otherwise reference.

#### Scenario: new provider with secret storage
- **WHEN** the reader opens a new provider form and secret storage is enabled
- **THEN** the service-key mode is active
- **AND** the reference field is not shown as a second editable input

#### Scenario: existing reference credential
- **WHEN** a provider already stores `env:S2API_KEY`
- **THEN** the reference mode is active with kind `env` and name `S2API_KEY`

### Requirement: Reference input has an inline kind and completion

In reference mode the input MUST have an inline-start control to choose `env`
or `secret`, and MUST offer completion for known names. Choosing a suggestion
MUST store exactly one canonical reference (`env:NAME` or `secret:NAME`). The
reader MUST still be able to type an env name that cannot be enumerated.

#### Scenario: choose a secret
- **WHEN** the reader selects the stored secret `s2api` in reference mode
- **THEN** the field commits `secret:s2api`
- **AND** reopening the provider shows kind `secret`, name `s2api`

### Requirement: Secret-storage availability is explicit

When tenant secret storage is disabled, the service-key mode MUST be disabled
and explained before interaction. The control MUST default to reference mode.
A server rejection naming `KEEL_SECRET_KEY` MUST be mapped to setup guidance
(enable the key and restart) and MUST NOT be rendered as a save failure under
the reference input.

#### Scenario: no KEEL_SECRET_KEY
- **WHEN** the provider editor opens without `KEEL_SECRET_KEY`
- **THEN** service-key mode is disabled with a neutral explanation
- **AND** the reference mode is active with no red error until the reader acts

#### Scenario: save while unavailable
- **WHEN** a save reaches the server with service-key mode unavailable
- **THEN** the error is shown once in the credential block as setup guidance
- **AND** it is not attached to the reference field

### Requirement: A pasted key is stored once and referenced

Saving a service key MUST write it to the tenant secret store first and MUST
store only `secret:provider_<id>` in the provider document. The input MUST clear
after success and show a masked preview. A blank field MUST NOT delete an
existing stored key.

#### Scenario: paste and save
- **WHEN** the reader pastes a key and presses 保存密钥
- **THEN** the stored document contains `secret:provider_<id>`
- **AND** the field clears and the masked preview remains

### Requirement: One error slot

Validation and save errors MUST render once, inside the credential block, with
field-level copy. Switching modes MUST clear stale errors from the other mode.

#### Scenario: missing reference name
- **WHEN** reference mode is active with an empty name and the reader saves
- **THEN** one error appears under the credential block
- **AND** the service-key field shows no error

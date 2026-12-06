# provider-add-flow Specification

## Purpose

Defines the dedicated Add Provider surface and its step flow: browse a
searchable preset catalog or start a custom provider, choose a region and
endpoint, enter a credential without echoing it, probe the upstream through the
existing server contract, choose models, save, and recover cleanly when the
reader leaves. It also defines duplicate validation, copy/add-another, the five
states and accessibility. The stored document and wire contracts are unchanged.

## ADDED Requirements

### Requirement: Adding is a separate surface with two tool entries

The provider list MUST open a dedicated Add Provider dialog from its header and
its empty state. The dialog's first screen MUST be the browse step: a search
field, the grouped preset grid, and the tools 自定义 Provider and 导入…. The
dialog MUST use the kit's fixed header / scrollable body / fixed footer frame
and MUST close on Escape/backdrop through the native dialog policy.

#### Scenario: open from the list
- **WHEN** the reader presses 添加 Provider on the provider list
- **THEN** the Add Provider dialog opens on the browse step
- **AND** the search field has keyboard focus

#### Scenario: custom entry
- **WHEN** the reader presses 自定义 Provider
- **THEN** the endpoint step opens with an empty endpoint and a protocol choice
- **AND** no preset is required to continue

### Requirement: Preset selection starts a step flow

Selecting a preset MUST open the endpoint step for that preset (region/endpoint
and protocol), then the credential step, then the probe/models step, then the
success step. A custom provider MUST follow the same steps without preset
regions. Each step MUST keep a visible back action to the previous step and a
cancel/close action that abandons the flow. Selecting a preset already present
in the document MUST open that provider's existing configuration instead of
starting a duplicate flow.

#### Scenario: preset flow order
- **WHEN** the reader picks a preset, accepts its endpoint and supplies a
  credential
- **THEN** the next action runs the connection test
- **AND** the following step lists the upstream models for selection before the
  final save

#### Scenario: already added
- **WHEN** the reader selects a preset whose id already exists in the document
- **THEN** the sheet closes and that provider's configuration dialog opens
- **AND** no second provider with that id is created

### Requirement: Credentials are write-only in the add flow

The credential step MUST accept either a service key (stored through
`PUT /v1/settings/providers/{id}/credential`) or an explicit `env:NAME` /
`secret:NAME` reference. A typed key MUST be cleared after a successful write,
MUST never be rendered again, and MUST be represented only by the masked
preview the server returns. The step MUST link to the preset's `keysUrl` when
one exists. When tenant secret storage is unavailable, the service-key mode
MUST be disabled with the server's reason and the reference mode MUST remain
usable.

#### Scenario: paste and continue
- **WHEN** the reader pastes a key and continues
- **THEN** the key is stored once and the document will carry only the returned
  `secret:provider_<id>` reference
- **AND** the field is empty and the masked preview is shown

#### Scenario: key storage unavailable
- **WHEN** the secret store is unavailable
- **THEN** the service-key mode is disabled and explained before interaction
- **AND** the reader can continue with an `env:` or `secret:` reference

### Requirement: The probe uses the existing contract and leaves a draft

`POST /v1/providers/{id}/test` only probes a saved, executable provider. The
flow therefore MUST save a draft provider (endpoint, credential and a seed model
id) before the first probe, MUST explain that temporary save, and MUST replace
the seed with the reader's selected models in the final save. Leaving the flow
before success MUST remove the draft provider and any secret this flow created,
or MUST tell the reader the cleanup failed. No server endpoint or payload is
added by this change.

#### Scenario: probe succeeds
- **WHEN** the draft is saved and the probe answers `ready`
- **THEN** the model step lists the returned model ids with the measured
  latency/count
- **AND** the final save writes the selected ids instead of the seed

#### Scenario: probe fails
- **WHEN** the probe answers `needs_auth`, `unreachable` or `invalid_config`
- **THEN** the step shows the measured status and reason
- **AND** offers retry and a manual model-id path
- **AND** does not fabricate a successful model list

#### Scenario: cancel before success
- **WHEN** the reader closes the flow after the draft save but before success
- **THEN** the draft provider and this flow's newly written secret are removed
- **AND** the provider list is back to its pre-flow state

### Requirement: The model step requires a deliberate selection

The model step MUST allow searching the probe's line-up, selecting and
deselecting all, and adding a manual model id. The final save MUST require at
least one selected model. Preset-recommended models MUST be preselected only
when they are present in the probe answer or the preset is the only source; the
reader can clear them. A probe with no models MUST show an empty state and the
manual path, not a fabricated list.

#### Scenario: no models from upstream
- **WHEN** the probe answers `ready` with an empty model list
- **THEN** the step shows an empty state
- **AND** the reader can add a model id manually before saving

#### Scenario: finish without a model
- **WHEN** the reader tries to finish with no selected model
- **THEN** the save is refused with an inline reason
- **AND** the sheet stays open with the selection intact

### Requirement: Duplicate ids and endpoints are validated in place

Before the draft save or final save, the flow MUST validate the provider id
(format and uniqueness against every other provider, excluding the current
draft) and the endpoint (normalized comparison against every other provider,
excluding the current draft). A collision MUST name the other provider and MUST
block the next action until the reader changes the value or explicitly
acknowledges an intentional same-address provider. Copy mode MUST acknowledge
the copied endpoint by default.

#### Scenario: duplicate id
- **WHEN** the reader types an id already used by another provider
- **THEN** an inline error names the conflict and the next action is blocked

#### Scenario: duplicate endpoint
- **WHEN** the endpoint belongs to another provider and is not acknowledged
- **THEN** the step shows the other provider's name
- **AND** the reader can either change the endpoint or tick the explicit
  same-address acknowledgement

### Requirement: Copy and add-another are part of the flow

Each provider card MUST offer 复制. Copy mode MUST open the add sheet with a
unique id, the copied display name, endpoint, protocol and credential
reference; it MUST NOT copy a service-key value and MUST require a credential
for the new provider when the source used a value that cannot be read. The
success step MUST offer 完成, 再添加一个 and 查看配置.

#### Scenario: copy a provider
- **WHEN** the reader presses 复制 on a provider card
- **THEN** the add sheet opens in copy mode with a non-colliding id
- **AND** the same endpoint is allowed without a second acknowledgement
- **AND** the copied credential is only a reference, never a value

#### Scenario: add another
- **WHEN** the reader presses 再添加一个 on the success step
- **THEN** the sheet returns to the browse step with a cleared draft
- **AND** the provider just saved remains in the document

### Requirement: Import accepts pasted provider JSON in this slice

The 导入… entry MUST open an import step that accepts one provider object, an
array of provider objects, or a document with a `providers` array. It MUST
validate each row's id/format/access and duplicates, show a preview, and append
the rows in one document save. File import is delivered by the
`keel-provider-file-import` change; importing another application's
configuration MUST remain follow-up, not a working action.

#### Scenario: paste two providers
- **WHEN** the reader pastes an array of two valid provider objects
- **THEN** the preview lists both
- **AND** one save appends both to the document

#### Scenario: invalid row
- **WHEN** a pasted row has no id, a duplicate id or no access reference
- **THEN** the step lists the row's field error
- **AND** no document write occurs

### Requirement: Five states and accessible controls

The add flow MUST render loading, empty, error, denied and success states.
Loading MUST cover an unreadable settings document; empty MUST cover a search
with no match and a probe with no models; error MUST offer retry and preserve
typed values; denied MUST state the missing permission/setup reason and offer a
retry; success MUST summarize the saved provider without a raw credential.
Every input MUST have an accessible label, every action an accessible name, and
the layout MUST not overflow horizontally at 390 px.

#### Scenario: settings cannot be read
- **WHEN** the settings document fails to load
- **THEN** the sheet shows the error/denied state with a retry
- **AND** the add actions are unavailable until it succeeds

#### Scenario: success
- **WHEN** the final save is accepted
- **THEN** the success step names the provider, endpoint and selected model
  count
- **AND** the reader can finish, add another or open the configuration

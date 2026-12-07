# provider-bootstrap Specification

## Purpose

Defines the models-document write path before a tenant has a default selection (a fresh
deployment) and its interaction with the Add Provider flow: a provider-only draft must be
saveable and probe-able, the first completed save establishes the default, and an existing
default is never silently cleared.

## ADDED Requirements

### Requirement: A provider-only draft is legal before any default exists

The models write path (`PUT /v1/settings/models`) MUST accept a candidate document that names
no default selection when the document currently serving also names none. It MUST return the
zero `Selection` in the write summary instead of inventing a default or failing on
`resolveActive(nil)`. It MUST still publish the candidate's executable provider count,
selectable model count and served provider ids, and MUST still apply the same product-layer
validation the generation would run.

#### Scenario: fresh deployment saves its first provider

- **WHEN** the serving models document names providers but no default selection
- **AND** a provider-only candidate (one new provider, a seed model, no `selection`) is saved
- **THEN** the write answers 200 with a zero-value `selection` summary
- **AND** the candidate is applied without a restart

#### Scenario: the applied document serves explicit selections

- **WHEN** a provider-only draft has been applied
- **THEN** a run that carries its own `{providerId, modelId}` selection resolves to that model
- **AND** a run that carries no selection still fails, because the document names no default

#### Scenario: the probe runs after the draft

- **WHEN** the draft save succeeded and the client calls `POST /v1/providers/{id}/test`
- **THEN** the probe runs against the applied generation and answers its measured result
- **AND** it is not rejected by a models-document validation error

### Requirement: An existing default selection MUST NOT be silently cleared

When the serving document names a default selection (non-empty `modelId`), the write path MUST
refuse a candidate that names no default selection with a field-level issue at
`selection.modelId`, using the existing message, and MUST NOT apply or store the candidate.

#### Scenario: candidate drops the default

- **WHEN** the serving document names tenant-gw/deepseek-v4.1-flash
- **AND** a candidate keeps the providers but omits `selection`
- **THEN** `PUT /v1/settings/models` answers 400 with issue field `selection.modelId`
- **AND** the serving generation and its default selection are unchanged

### Requirement: The first completed save establishes the default

The Add Provider flow's final save MUST write the first selected model as the tenant default
selection when the document has no valid default. Cancelling after a probe draft MUST remove
the draft and leave the document without a default selection if that is how it started.

#### Scenario: finishing the flow sets the default

- **WHEN** a fresh deployment probes a provider, selects models and presses 保存并完成
- **THEN** the stored document's `selection` points at the new provider's first selected model

#### Scenario: cancelling restores the default-less document

- **WHEN** a fresh deployment cancels after the probe draft was written
- **THEN** the draft provider row is removed
- **AND** the document again names no default selection

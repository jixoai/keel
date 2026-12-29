# provider-bootstrap delta (keel-owner-bot-model-converge)

## ADDED Requirements

### Requirement: Applying a default selection converges seeded model owners

After `PUT /v1/settings/models` or a non-idempotent `DELETE
/v1/settings/models` has been stored and applied to the serving runtime, the
deployment MUST run its post-apply convergence hook exactly once. A rejected
document, a reload failure that compensated the store and an idempotent reset
with no stored override MUST NOT run it. The hook MUST NOT change the accepted
settings response or its stored revision.

#### Scenario: accepted write fires the hook once

- **WHEN** `PUT /v1/settings/models` stores and applies a validated document
- **THEN** the post-apply hook runs once for the request tenant

#### Scenario: rejected writes fire nothing

- **WHEN** a write is refused with validation issues or a reload error
- **THEN** the post-apply hook does not run

### Requirement: The placeholder Bot default is never a model selection

A Bot whose stored default model is the zero-config placeholder (`fake/fake`,
matched trimmed and case-insensitively) MUST be treated by the run binding as
having no model binding, so an input carrying no model falls back to the
tenant default selection. Any other complete model reference MUST keep its
existing fail-closed resolution: an unknown provider or model still fails the
attempt instead of falling back.

#### Scenario: placeholder falls back to tenant default

- **WHEN** a session's Bot default is `fake/fake` and the tenant document names
  an executable default selection
- **THEN** a run that names no model resolves the tenant default

#### Scenario: real unknown model still fails

- **WHEN** a Bot or input names a complete model whose provider is unknown
- **THEN** the attempt fails closed with the resolver's error

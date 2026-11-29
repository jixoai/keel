# plugin-trusted-context Specification

## ADDED Requirements

### Requirement: Sidecar calls carry a host-signed invocation envelope

Every sidecar `tools/call` MUST carry a `keel.invocation` object in MCP
`_meta`, added by the host after `toolauth` resolves the session principal. The
envelope MUST include tenant, Bot, account, session, run, tool-call/request id,
plugin/tool identity, effective permission keys/scopes, expiry, nonce and a
signature. The model MUST NOT be able to supply or override any envelope field
through tool arguments.

#### Scenario: trusted identity reaches the sidecar
- **WHEN** a Bot session invokes a sidecar tool
- **THEN** the sidecar receives the real tenant/Bot/account/session ids and the
  tool-call id in `_meta`
- **AND** the signature verifies with the host key

#### Scenario: model cannot forge identity
- **WHEN** the model puts `botId`, `accountId` or `_meta` in tool arguments
- **THEN** the host does not promote those values into the envelope
- **AND** the sidecar's trusted identity is still the session principal

### Requirement: Trusted context is a negotiated capability

A sidecar MUST declare `trusted_context` in its handshake capabilities to serve
tools marked as requiring trusted context. A sidecar that does not declare it
MAY serve legacy argument-only tools, but a trusted-context tool MUST fail
closed with a typed error; there MUST be no silent downgrade to args-only.

#### Scenario: old sidecar refuses a trusted tool
- **WHEN** a sidecar without `trusted_context` is asked to serve a
  trusted-context tool
- **THEN** activation is refused with a typed unsupported-capability error
- **AND** no tool call is sent without an envelope

### Requirement: Plugin ACLs stay in the plugin; host keys stay closed

Keel MUST provide the trusted principal and host-enforced keys only from the
registered permission catalog and install-approved plugin declarations. A plugin
MUST NOT register arbitrary global permission keys at runtime. Domain ACLs
(for example a Lens `SourceAccount`) MUST be evaluated inside the plugin using
the trusted principal; the plugin MUST NOT trust model-supplied account ids.

#### Scenario: cross-account SourceAccount call
- **WHEN** a Bot whose account is not allowed for a Lens SourceAccount calls the
  Lens tool
- **THEN** Lens rejects the call using the trusted account id
- **AND** the model cannot make it pass by changing `accountId` in arguments

### Requirement: Verification callback is short-lived and audited

When a sidecar uses the optional host verification callback, the host MUST
accept only a short-lived token bound to the plugin, tool call and principal.
The callback MUST return the same principal the host signed, MUST reject an
expired/replayed/foreign token, and MUST write an audit row.

#### Scenario: replay is refused
- **WHEN** a sidecar verifies the same token twice
- **THEN** the second verification fails
- **AND** the refusal is audited

### Requirement: Every sidecar call is attributable

The host MUST record an audit row for every sidecar tool call and refusal with
tenant, Bot, account, session, tool call id and plugin/tool. A sidecar denial
MUST reach the host as a typed error with the same correlation ids.

#### Scenario: audit answers who used a profile
- **WHEN** a BU tool uses a profile through a sidecar
- **THEN** the audit can answer which tenant/Bot/account/session made the call
- **AND** the plugin/tool and profile id are recorded without secrets

# plugin-trusted-context Specification

## Purpose
Define how a sidecar tool receives the host-authenticated session principal: a
short-lived HMAC-signed `keel.invocation` envelope in MCP `_meta`, model-argument
sanitization, a negotiated `trusted_context` capability, plugin-owned domain ACLs,
and auditable verification without exposing the envelope or signature to the model.

## Requirements

### Requirement: Trusted sidecar calls carry a host-signed invocation envelope

Every sidecar `tools/call` for a tool declared in the plugin's
`trusted_context.tools` MUST carry a `keel.invocation` object in MCP `_meta`,
added by the host after `toolauth` resolves the session principal. The envelope
MUST include tenant, Bot, account, session, run, tool-call/request id,
plugin/tool identity, effective permission keys/scopes, expiry, nonce and a
signature. A legacy tool that is not declared as requiring trusted context MAY
be called without an envelope. The model MUST NOT be able to supply or override
any envelope field through tool arguments.

#### Scenario: trusted identity reaches the sidecar
- **WHEN** a Bot session invokes a sidecar tool declared as requiring trusted context
- **THEN** the sidecar receives the real tenant/Bot/account/session ids and the
  tool-call id in `_meta`
- **AND** the signature verifies with the host key

#### Scenario: legacy tool call
- **WHEN** a sidecar tool is not declared in `trusted_context.tools`
- **THEN** the host may call it without an envelope
- **AND** identity-looking arguments are still stripped and the call is still
  audited

#### Scenario: model cannot forge identity
- **WHEN** the model puts `botId`, `accountId`, `_meta` (case variants) or
  `keel.invocation` (separator variants) in tool arguments at any depth
- **THEN** protocol metadata is refused and identity keys are removed before
  dispatch
- **AND** the sidecar's trusted identity is still the session principal
- **AND** a bare `meta` key is not protocol metadata: it is preserved in
  arguments and results like any other tool field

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
expired/replayed/foreign token, and MUST write an audit row. Refusals that occur
before a plugin is verified (non-loopback peer, wrong service secret, malformed
body/token, replay) MUST still be persisted under a reserved host subject; the
audit row MUST NOT attribute them to a plugin chosen by the caller or by an
unverified token.

#### Scenario: replay is refused
- **WHEN** a sidecar verifies the same token twice
- **THEN** the second verification fails
- **AND** the refusal is audited

#### Scenario: pre-auth refusal is persisted
- **WHEN** a callback request presents the wrong service secret or a malformed body
- **THEN** the request fails before any plugin is verified
- **AND** the audit row is written under the reserved `keel.plugin-context`
  subject with a typed reason

### Requirement: Every sidecar tool call is attributable

The host MUST record an audit row for every sidecar tool call and refusal made
through the sidecar loader with tenant, Bot, account, session, tool call id and
plugin/tool. A sidecar denial MUST reach the host as a typed error with the same
correlation ids; the host overwrites any sidecar-supplied plugin/tool/tool-call
ids with the call it actually made.

#### Scenario: audit answers who used a plugin resource
- **WHEN** a BU tool uses a plugin-owned resource through a sidecar
- **THEN** the audit can answer which tenant/Bot/account/session made the call
- **AND** the plugin/tool is recorded without secrets; domain resource ids stay
  in the plugin's own audit

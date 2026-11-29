# Proposal: plugin-trusted-context

## Why

Lens and BU/MCP sidecars need to know who is calling a tool: tenant, Bot,
account, session and tool call. Today a sidecar receives only `arguments`;
the model can put a forged `botId` or `accountId` in those arguments, and the
sidecar has no trustworthy way to reject a cross-account call. The host's
`toolauth` principal never crosses the sidecar boundary.

This is a prerequisite for Lens `SourceAccount` ACL, BU profile isolation and
any plugin that must attribute a side effect to a real caller.

## What Changes

- **BREAKING**: sidecar `tools/call` for a tool declared in
  `trusted_context.tools` carries a host-signed `keel.invocation` envelope in
  MCP `_meta`. The model never supplies it. Legacy tools that do not require
  context may be called without an envelope (identity arguments are still
  stripped).
- Envelope fields: tenant, Bot, account, session, run, tool call/request id,
  plugin id/tool, effective permission keys/scopes, expiry, nonce and signature.
- The host strips identity-looking fields from model arguments (or refuses
  them) and adds the envelope only after `toolauth` resolves the principal.
- Sidecars declare a `trusted_context` handshake capability; a sidecar without
  it may still serve legacy argument-only tools but cannot serve tools marked
  as requiring trusted context. No silent downgrade.
- Provide an optional host verification callback for sidecars that prefer not
  to verify signatures locally; it returns the principal for one short-lived
  token and is audited.
- Plugin permissions remain host-registered. Plugins MUST NOT register
  arbitrary global permission keys at runtime. Domain ACLs (for example Lens
  `SourceAccount`) stay inside the plugin and use the trusted principal;
  host-enforced permissions only use declared, install-approved keys.
- Every sidecar call/denial is auditable with tenant/Bot/account/session/
  tool-call correlation.

## Capabilities

### New Capabilities

- `plugin-trusted-context`: the signed invocation envelope, host-controlled
  identity, protocol capability, verification callback, plugin ACL boundary
  and audit correlation.

### Modified Capabilities

None.

## Impact

- `internal/harnessext/plugin_sidecar.go`, sidecar handshake and tool call.
- `internal/gateway` / MCP client call options for `_meta`.
- `internal/toolauth` / `accesswire` principal resolution at the sidecar seam.
- `internal/pluginpkg` manifest/handshake capability declaration.
- `internal/harnessapi` audit/verification route.
- Lens, BU/CU and future sidecar plugins; mock sidecar conformance test.
- No compatibility shim: the sidecar protocol revision changes and old
  argument-only identity conventions are not trusted.

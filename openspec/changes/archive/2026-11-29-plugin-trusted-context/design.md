# Design: plugin-trusted-context

## 1. Boundary

The model controls tool arguments. The host controls `_meta`. The envelope is
therefore assembled only in `plugin_sidecar` from the session principal that
`toolauth` already resolved, and any identity-looking keys in model arguments
are removed at any object depth (case/separator variants included); protocol
metadata is rejected. A sidecar must never derive identity from arguments.

## 2. Envelope

```json
{
  "keel.invocation": {
    "v": 1,
    "tenantId": "...",
    "botId": "...",
    "accountId": "...",
    "sessionId": "...",
    "runId": "...",
    "toolCallId": "...",
    "requestId": "...",
    "pluginId": "...",
    "tool": "...",
    "permissions": ["session.read", "..."],
    "scopes": {"session.read": "team"},
    "issuedAt": 176...,
    "exp": 176...,
    "nonce": "...",
    "sig": "base64url..."
  }
}
```

- Signature: HMAC-SHA256 over a canonical JSON form, using a host key derived
  from the deployment secret; the sidecar receives only the signature and
  callback URL/secret, never the host key. An Ed25519 public-key mode is a
  possible follow-up but not required for the first slice.
- TTL: one tool call (default 30s, bounded by the call deadline).
- Replay: host keeps a bounded nonce registry for the TTL; callback verification
  rejects a reused nonce.
- The envelope is never logged, persisted in audit, or returned to the model.

## 3. Protocol capability

The sidecar `initialize` result advertises `capabilities.trusted_context`.
The host records it. A tool that declares `requires_trusted_context` cannot be
registered on a sidecar without the capability; activation fails closed.
Legacy sidecars can still serve tools that do not require context, but a
trusted tool is never sent args-only.

## 4. Permissions

- Host-enforced permission keys remain the closed `access` registry. Plugin
  manifests may declare a mapping from a plugin action to an existing key, but
  cannot add keys at runtime.
- Lens `SourceAccount` and BU profile ownership are **plugin domain ACLs**.
  Keel supplies the trusted tenant/Bot/account/session; the plugin decides.
- Effective permission keys/scopes are included for diagnostics and plugin
  policy, not as a substitute for the plugin's own resource ACL.

## 5. Audit

- Host audit: one row per sidecar call/refusal with session/toolCallId/plugin/
  tool/principal and the result code. It never stores the envelope signature.
- Sidecar denial: typed error with the same toolCallId; the host records it.
- Callback: audited separately (token id, plugin, tool, result).

## 6. Compatibility and rollout

- Sidecar protocol revision bumps; old binaries that do not advertise
  `trusted_context` cannot activate a trusted tool.
- The host strips `_meta` and identity keys from model arguments; a sidecar
  never sees a model-supplied identity it could mistakenly trust.
- BU/CU and Lens adapters adopt the envelope in the same change family; no
  argument-only fallback for their trusted tools.

## 7. Risks

- Key custody: a leaked signing key lets a local attacker mint context; the key
  stays in the host environment and is rotated with deployment secrets.
- TTL/replay: too long a TTL weakens replay protection; too short breaks slow
  tools. The tool call deadline is the upper bound.
- Plugin compromise: a trusted sidecar can read all context for its calls; it
  is trusted-by-installation, not sandboxed.
- Audit volume: one row per tool call; retention must be bounded.

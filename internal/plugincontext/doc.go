// Package plugincontext defines the host-signed `keel.invocation` envelope a
// sidecar tool call carries in MCP `_meta` (change plugin-trusted-context).
//
// The boundary this package enforces is deliberately narrow and absolute:
//
//	model     controls tools/call arguments. It can put anything in them,
//	          including `_meta`, `botId` or `accountId`. None of it is identity.
//	host      controls `_meta`. Only the host may assemble and sign the
//	          envelope, and only after the session principal is resolved.
//	sidecar   verifies (locally, when it holds no key it uses the callback) and
//	          treats the envelope's tenant/Bot/account/session as the caller.
//
// The envelope is signed with HMAC-SHA256 over a canonical JSON form, using a
// key derived (HKDF-SHA256, domain-separated) from the deployment secret. It
// carries a short TTL (default 30s, bounded by the tool call deadline), a nonce
// and an audience (plugin id + tool). The host keeps a bounded nonce registry:
// signing adds the nonce, verification consumes it, so a callback token is
// single-use. VerifyReadOnly checks every other authority factor (structure,
// signature, window, audience, permissions) for idempotent read surfaces whose
// authority does not depend on nonce liveness; it never consumes the nonce.
//
// Nothing here logs, returns to the model, or persists the envelope or its
// signature. Audit records carry only correlation ids.
//
// Host-enforced permission keys are a closed registry (KeyRegistry). This
// package exposes no registration API: a plugin manifest may narrow the keys it
// receives, but it can never add a key at runtime.
package plugincontext

# Tasks: plugin-trusted-context

## 1. Envelope and signing

- [ ] 1.1 Define the `keel.invocation` envelope and canonical signing form.
- [ ] 1.2 Add the host signer/verifier and bounded nonce registry; rotate with
      deployment secrets.
- [ ] 1.3 Strip/reject model-supplied `_meta`/identity keys from sidecar args.

## 2. Sidecar protocol

- [ ] 2.1 Add `trusted_context` to the sidecar handshake capabilities.
- [ ] 2.2 Pass `_meta` through `gateway.CallTool`/MCP call options; add the
      envelope only after toolauth resolves the principal.
- [ ] 2.3 Refuse activation/registration of trusted tools on sidecars without
      the capability; no args-only fallback.

## 3. Permissions and audit

- [ ] 3.1 Declare the plugin-permission boundary: existing host keys only,
      plugin-owned domain ACL; no runtime global key registration.
- [ ] 3.2 Audit every sidecar call/refusal with tenant/Bot/account/session/
      toolCallId/plugin/tool; never log the envelope/signature.
- [ ] 3.3 Optional verification callback: short-lived token, replay refusal,
      audit.

## 4. Tests and docs

- [ ] 4.1 Unit tests for signing/canonicalization, expiry, replay, foreign
      plugin/tool, model-forged args and missing capability.
- [ ] 4.2 Integration test with a mock sidecar that rejects a forged account
      and accepts the trusted one.
- [ ] 4.3 Document the envelope, handshake capability, plugin ACL pattern and
      audit fields; update BU/Lens integration notes.
- [ ] 4.4 `go test` affected packages, `go vet`, `openspec validate
      plugin-trusted-context --strict`; independent review P0/P1=0.

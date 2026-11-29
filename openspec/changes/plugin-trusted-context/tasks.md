# Tasks: plugin-trusted-context

## 1. Envelope and signing

- [x] 1.1 Define the `keel.invocation` envelope and canonical signing form.
- [x] 1.2 Add the host signer/verifier and bounded nonce registry; rotate with
      deployment secrets.
- [x] 1.3 Strip/reject model-supplied `_meta`/identity keys from sidecar args.

## 2. Sidecar protocol

- [x] 2.1 Add `trusted_context` to the sidecar handshake capabilities.
- [x] 2.2 Pass `_meta` through `gateway.CallTool`/MCP call options; add the
      envelope only after toolauth resolves the principal.
- [x] 2.3 Refuse activation/registration of trusted tools on sidecars without
      the capability; no args-only fallback.

## 3. Permissions and audit

- [x] 3.1 Declare the plugin-permission boundary: existing host keys only,
      plugin-owned domain ACL; no runtime global key registration.
- [x] 3.2 Audit every sidecar call/refusal with tenant/Bot/account/session/
      toolCallId/plugin/tool; never log the envelope/signature.
- [x] 3.3 Optional verification callback: short-lived token, replay refusal,
      audit.
- [x] 3.4 Mount the callback on a dedicated loopback listener before plugin
      Boot, inject its URL/service secret into manifest-declared sidecar env,
      and write its audit to the real `plugin_audit` store.

## 4. Tests and docs

- [x] 4.1 Unit tests for signing/canonicalization, expiry, replay, foreign
      plugin/tool, model-forged args and missing capability.
- [x] 4.2 Integration test with a mock sidecar that rejects a forged account
      and accepts the trusted one.
- [x] 4.2b Production-ish callback test: real loopback listener + real sidecar
      process verifies via callback and receives the principal; replay,
      expired and foreign-plugin calls are refused and audited (plus a
      `KEEL_TEST_DSN` case that asserts the real `plugin_audit` row).
- [x] 4.3 Document the envelope, handshake capability, plugin ACL pattern and
      audit fields; update BU/Lens integration notes.
- [ ] 4.4 `go test` affected packages, `go vet`, `openspec validate
      plugin-trusted-context --strict`; independent review P0/P1=0.
      (Automated half recorded in evidence §4; independent review is a
      separate pass.)

## Evidence

### 1. Implementation map

| Task | Code |
|---|---|
| 1.1 | `internal/plugincontext/envelope.go` — fixed v1 member set, canonical form (`keel.invocation.v1\n` + compact fixed-order JSON, sorted permissions/scopes), `Meta`/`DecodeMeta`/`Token`/`ParseToken` |
| 1.2 | `internal/plugincontext/sign.go` (HKDF-SHA256 from the deployment secret, default 30s TTL clamped by the tool-call deadline, max TTL), `verify.go` (constant-time HMAC, skew, audience, TTL, closed-registry check), `keys.go` (immutable `KeyRegistry`, bounded `ReplayRegistry`: 8192, prune + fail-closed capacity) |
| 1.3 | `internal/plugincontext/arguments.go` — `_meta`/`keel.invocation` rejected at any depth; `tenantId/botId/accountId/sessionId/runId/toolCallId/requestId/...` stripped; called from `harnessext` sidecar dispatch |
| 2.1 | `internal/gateway/initialize.go` — `capabilities.trusted_context {envelope, verify}` only on `tool_provider`; unknown envelope / agent backend rejected; legacy `2026-11-07` still activates |
| 2.2 | `internal/gateway/tools.go` — `CallToolWithMeta` sends `_meta`; `internal/harnessext/plugin_sidecar.go` signs after `TrustedCallerResolver`/`toolauth` principal resolution; ctx scope + toolCallId from `agentcore` |
| 2.3 | `internal/harnessext/plugin_trusted_context.go` `checkTrustedActivation` + `Load` (fail before `tools/list`), typed `ErrPluginTrustedContext` → 409 |
| 3.1 | `internal/pluginpkg/manifest.go` `trusted_context` install-approved declaration (tools must exist in `provides.tools`; permission keys checked against `access.Keys()` via `Environment.KnownPermissionKey`); `plugincontext.KeyRegistry` has no register API |
| 3.2 | `invoke` audit rows (`internal/harnessext/plugin_permissions.go` `recordInvocation`, manager wiring `SetInvocationSink`): tenant/Bot/account/session/toolCallId/plugin/tool/trusted/reason/stripped keys; no envelope/signature |
| 3.3 | `internal/plugincontext/service.go` — internal `Verify` seam + `http.Handler` (`POST /v1/plugin-context/verify`, loopback-only, bearer service secret, 64 KiB body), nonce consumed once, every decision audited by token-hash id |
| 3.4 | `cmd/keel/plugin_context_callback.go` — dedicated `127.0.0.1:0` listener started before `manager.Boot`, shut down last by `productLayer.close`; `pluginContextAuditSink` writes `store.PluginAuditEntry{action:verify}` to the real store; `hostEnv` passes `KEEL_PLUGIN_CONTEXT_URL`/`KEEL_PLUGIN_CONTEXT_SECRET` and `harnessext.SidecarOptions.HostEnv` injects them only for manifest-declared `entry.env` names |

### 2. Commands (run 2026-11-29)

```text
$ gofmt -l .            # (no output)
$ go vet ./internal/plugincontext ./internal/gateway ./internal/pluginpkg \
        ./internal/harnessext ./internal/harnessapi ./cmd/keel
(no output, exit 0)

$ go test ./internal/plugincontext ./internal/gateway ./internal/pluginpkg \
          ./internal/harnessext ./internal/harnessapi ./internal/architecture \
          ./cmd/keel -count=1
ok  github.com/jixoai/keel/internal/plugincontext  0.363s
ok  github.com/jixoai/keel/internal/gateway        1.471s
ok  github.com/jixoai/keel/internal/pluginpkg      0.454s
ok  github.com/jixoai/keel/internal/harnessext     9.431s
ok  github.com/jixoai/keel/internal/harnessapi     5.178s
ok  github.com/jixoai/keel/internal/architecture   12.598s
ok  github.com/jixoai/keel/cmd/keel                4.681s

$ go test ./... -count=1
(all packages ok; no FAIL lines)

$ go test -race ./cmd/keel -run 'TestPluginContextCallback' -count=1
ok  github.com/jixoai/keel/cmd/keel  5.331s

$ go test -race ./internal/plugincontext -count=1
ok  github.com/jixoai/keel/internal/plugincontext  1.174s

$ go test -race ./internal/harnessext -run 'TestSidecar|TestManagerRecordsInvocation' -count=1
ok  github.com/jixoai/keel/internal/harnessext  17.623s

$ KEEL_TEST_DSN="host=/tmp port=13741 user=keel dbname=keel_callback_test sslmode=disable" \
  go test ./cmd/keel -run TestPluginContextCallbackAuditPersistsToRealStore -count=1
ok  github.com/jixoai/keel/cmd/keel  0.637s
# against the local dev PostgreSQL cluster (dedicated DB created/dropped by hand)

$ openspec validate plugin-trusted-context --strict
Change 'plugin-trusted-context' is valid
```

### 3. Test coverage map

| Requirement | Test |
|---|---|
| canonical form / signature | `plugincontext.TestCanonicalFormIsPinned`, `TestCanonicalFormIgnoresPermissionOrder`, `TestSignVerifyRoundTrip`, `TestSignatureMismatchOnTamperedField` |
| expiry / deadline | `TestExpiryIsRefused`, `TestTTLBoundedByToolDeadline`, `TestExpiredDeadlineIsRefused` |
| replay / bounded registry | `TestReplayIsRefusedAfterConsume`, `TestReplayRegistryIsBounded`, `TestVerificationRefusesReplayAndAuditsIt` |
| audience / foreign plugin-tool | `TestAudienceMismatchIsRefused`, `TestVerificationRefusesForeignPluginAndTool` |
| closed registry / no runtime key | `TestUnknownPermissionIsRefused`, `TestScopesMustBeInPermissions`, `pluginpkg.TestTrustedContextRejectsUnknownPermissionKey` |
| model-forged args | `TestSanitizeArguments*`, `TestSidecarTrustedContextCarriesTheSessionPrincipal` (forged `botId/accountId/sessionId` never reach the sidecar), `TestSidecarTrustedContextRefusesModelMeta` |
| missing capability | `gateway.TestHandshake*`, `TestSidecarTrustedToolRefusesASidecarWithoutCapability`, `TestSidecarTrustedToolRefusesWithoutDeploymentSigner`, `TestLegacySidecarToolStillWorksWithoutContext` |
| sidecar denial | `TestSidecarTrustedDenialIsTypedAndAudited` (mock sidecar denies by envelope account; model-supplied account cannot pass) |
| audit fields / no secrets | `TestSidecarTrustedContextCarriesTheSessionPrincipal` (row fields, no sig/nonce), `TestManagerRecordsInvocationAudit` |
| callback | `TestVerificationReturnsTheSignedPrincipal`, `TestVerificationRefusesExpiredToken`, `TestVerificationRequiresAudience`, `TestVerificationHTTPHandler` (loopback/secret/replay/status) |
| production callback | `cmd/keel.TestPluginContextCallbackSidecarReceivesPrincipal` (real listener + real sidecar process → callback → same principal), `TestPluginContextCallbackRefusesReplayExpiryAndForeignPlugin`, `TestPluginContextCallbackCloseStopsListener`, `TestPluginContextCallbackAuditPersistsToRealStore` (`KEEL_TEST_DSN`: real `plugin_audit` row), `harnessext.TestSidecarLoaderInjectsHostEnvOnlyForDeclaredNames` |

### 4. Deliberate boundaries / follow-ups

- The callback listener is real production wiring: `keel serve` binds
  `127.0.0.1:0` before `manager.Boot`, injects `KEEL_PLUGIN_CONTEXT_URL` and
  `KEEL_PLUGIN_CONTEXT_SECRET` only into sidecars whose manifest declares those
  names, writes `plugin_audit` (`action=verify`) through the real store, and
  closes the listener last in the product-layer shutdown walk. It is not mounted
  on the product mux because that surface requires an edge user principal.
- The global protocol revision moves to `2026-11-29`; `2026-11-07` stays in
  `SupportedProtocolVersions` so an old sidecar keeps activating for legacy
  tools. A trusted tool requires the negotiated capability, not the revision.
- The envelope carries effective permission keys/scopes (narrowed by the
  plugin's install-approved `trusted_context.permissions`). Domain ACLs (Lens
  `SourceAccount`, BU profile ownership) remain plugin-side.

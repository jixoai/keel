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
- [x] 4.4 `go test` affected packages, `go vet`, `openspec validate
      plugin-trusted-context --strict`; independent review P0/P1=0.
      (Automated half recorded in evidence §4; independent review passed after
      the third/fourth hardening rounds, with P0/P1=0.)

## Evidence

### 1. Implementation map

| Task | Code |
|---|---|
| 1.1 | `internal/plugincontext/envelope.go` — fixed v1 member set, canonical form (`keel.invocation.v1\n` + compact fixed-order JSON, sorted permissions/scopes), `Meta`/`DecodeMeta`/`Token`/`ParseToken` |
| 1.2 | `internal/plugincontext/sign.go` (HKDF-SHA256 from the deployment secret, default 30s TTL clamped by the tool-call deadline, max TTL), `verify.go` (constant-time HMAC, skew, audience, TTL, closed-registry check), `keys.go` (immutable `KeyRegistry`, bounded `ReplayRegistry`: 8192, prune + fail-closed capacity) |
| 1.3 | `internal/plugincontext/arguments.go` — protocol metadata rejected at any depth with case/separator normalization; identity keys removed at any object/array depth (paths audited); structures deeper than 32 levels fail closed; called from `harnessext` sidecar dispatch |
| 2.1 | `internal/gateway/initialize.go` — `capabilities.trusted_context {envelope, verify}` only on `tool_provider`; unknown envelope / agent backend rejected; legacy `2026-11-07` still activates |
| 2.2 | `internal/gateway/tools.go` — `CallToolWithMeta` sends `_meta`; `internal/harnessext/plugin_sidecar.go` signs after `TrustedCallerResolver`/`toolauth` principal resolution; ctx scope + toolCallId from `agentcore` |
| 2.3 | `internal/harnessext/plugin_trusted_context.go` `checkTrustedActivation` + `Load` (fail before `tools/list`), typed `ErrPluginTrustedContext` → 409 |
| 3.1 | `internal/pluginpkg/manifest.go` `trusted_context` install-approved declaration (tools must exist in `provides.tools`; permission keys checked against `access.Keys()` via `Environment.KnownPermissionKey`); `plugincontext.KeyRegistry` has no register API |
| 3.2 | `invoke` audit rows (`internal/harnessext/plugin_permissions.go` `recordInvocation`, manager wiring `SetInvocationSink`): tenant/Bot/account/session/toolCallId/plugin/tool/trusted/reason/stripped paths; sidecar denial ids are overwritten with the host call; sidecar result envelope/signature/nonce is redacted before the model sees it |
| 3.3 | `internal/plugincontext/service.go` — internal `Verify` seam + `http.Handler` (`POST /v1/plugin-context/verify`, loopback-only, bearer service secret, 64 KiB body), nonce consumed once; verified audience is attributed only after signature/audience checks, token/request claims are recorded separately |
| 3.4 | `cmd/keel/plugin_context_callback.go` — dedicated `127.0.0.1:0` listener started before `manager.Boot`, shut down last by `productLayer.close`; `pluginContextAuditSink` writes `store.PluginAuditEntry{action:verify}` to the real store (reserved `keel.plugin-context` subject for pre-auth refusals); `HostEnv` injects URL/secret only for manifest-declared `entry.env` names of a package that declares `trusted_context.tools` |

### 2. Commands (run 2026-11-29)

```text
$ gofmt -l .            # (no output)
$ go vet ./internal/plugincontext ./internal/gateway ./internal/pluginpkg \
        ./internal/harnessext ./internal/harnessapi ./cmd/keel
(no output, exit 0)

$ go test ./internal/plugincontext ./internal/gateway ./internal/pluginpkg \
          ./internal/harnessext ./internal/harnessapi ./internal/architecture \
          ./cmd/keel -count=1
ok  github.com/jixoai/keel/internal/plugincontext  0.373s
ok  github.com/jixoai/keel/internal/gateway        1.576s
ok  github.com/jixoai/keel/internal/pluginpkg      0.244s
ok  github.com/jixoai/keel/internal/harnessext     8.164s
ok  github.com/jixoai/keel/internal/harnessapi     3.626s
ok  github.com/jixoai/keel/internal/architecture   6.462s
ok  github.com/jixoai/keel/cmd/keel                3.418s

$ go test ./... -count=1
(all packages ok; no FAIL lines)

$ go test -race ./cmd/keel -run 'TestPluginContextCallback|TestNewPluginSurfaceArms' -count=1
ok  github.com/jixoai/keel/cmd/keel  6.563s

$ go test -race ./internal/plugincontext -count=1
ok  github.com/jixoai/keel/internal/plugincontext  1.311s

$ go test -race ./internal/harnessext -run 'TestSidecar|TestManagerRecords|TestSidecarDenial' -count=1
ok  github.com/jixoai/keel/internal/harnessext  15.884s

$ KEEL_TEST_DSN="host=/tmp port=13741 user=keel dbname=keel_callback_test sslmode=disable" \
  go test ./cmd/keel -run TestPluginContextCallbackAuditPersistsToRealStore -count=1
ok  github.com/jixoai/keel/cmd/keel  0.768s
# against the local dev PostgreSQL cluster (dedicated DB created/dropped by hand);
# covers the success row and wrong-secret/malformed refusal rows.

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
| model-forged args | `TestSanitizeArguments*` (case/separator variants, nested identity, depth-9 `_Meta`, over-depth fail closed), `TestSidecarTrustedContextCarriesTheSessionPrincipal` (forged `BotID/TenantID/accountId` and nested `ACCOUNTID` never reach the sidecar), `TestSidecarTrustedContextRefusesModelMeta` (`_meta` and nested `_Meta`) |
| missing capability | `gateway.TestHandshake*`, `TestSidecarTrustedToolRefusesASidecarWithoutCapability`, `TestSidecarTrustedToolRefusesWithoutDeploymentSigner`, `TestLegacySidecarToolStillWorksWithoutContext` |
| sidecar denial | `TestSidecarTrustedDenialIsTypedAndAudited` (mock sidecar denies by envelope account; model-supplied account cannot pass), `TestSidecarDenialOverwritesMismatchedCorrelationIDs` |
| audit fields / no secrets | `TestSidecarTrustedContextCarriesTheSessionPrincipal` (row fields, redacted sig/nonce), `TestManagerRecordsInvocationAudit`, `TestVerificationRefusesForeignPluginAndTool` (unverified plugin id empty; claims separate) |
| callback | `TestVerificationReturnsTheSignedPrincipal`, `TestVerificationRefusesExpiredToken`, `TestVerificationRequiresAudience`, `TestVerificationHTTPHandler` (loopback/secret/replay/status) |
| production callback | `cmd/keel.TestPluginContextCallbackSidecarReceivesPrincipal` (real listener + real sidecar process → callback → same principal), `TestPluginContextCallbackRefusesReplayExpiryAndForeignPlugin`, `TestPluginContextCallbackCloseStopsListener`, `TestNewPluginSurfaceArmsMountsInjectsAndClosesCallback` (production constructor: arm/mount/inject/audit/close), `TestPluginContextCallbackAuditPersistsToRealStore` (`KEEL_TEST_DSN`: real success + wrong-secret/malformed refusal rows), `harnessext.TestSidecarLoaderInjectsHostEnvOnlyForDeclaredNames` |

### 4. Review fixes (2026-11-29 second pass)

- **P1-1 sanitization bypass** — `SanitizeArguments` now case/`_`/`-`/`.`-folds
  identity keys, rejects `_meta` case-insensitively and `keel.invocation`
  separator variants at any depth, removes identity keys at any object/array
  depth with paths in the audit, and fails closed beyond 32 nesting levels.
  Tests cover `TenantID`, `BotID`, `_Meta`, case/separator variants, nested
  `options.ACCOUNTID`, depth-9 `_keel_invocation`/`_meta`, and over-depth
  structures.
- **P1-2 pre-auth audit loss** — pre-auth/malformed/replay callback refusals are
  written under the reserved `keel.plugin-context` subject; the verified plugin
  id is set only after signature/audience checks, with token claims
  (`Claimed*`) and request claims (`Requested*`) recorded separately. The real
  store test now asserts wrong-secret and malformed-body refusal rows.
- **P1-3 bare `meta` overreach** — `IsProtocolMetaKey` now reserves only `_meta`
  (case-insensitive) and `keel.invocation` separator variants. A bare `meta`
  is a normal tool field: arguments pass through and result fields survive,
  including legacy sidecar calls. `TestSanitizeArgumentsKeepsBareMeta` and
  `TestRedactSidecarResultKeepsBareMetaAndScrubsEveryBlock` pin both directions;
  docs/spec state the distinction explicitly.
- **P2 callback secret scope** — `HostEnv` is injected only when the manifest
  declares `trusted_context.tools`; legacy sidecars never receive the shared
  callback secret.
- **P2 denial correlation** — sidecar-supplied plugin/tool/tool-call ids are
  overwritten with the host call; test asserts mismatched ids cannot win. The
  `Denial` doc now describes host authority instead of the old "uncorrelated"
  behavior.
- **P2 result redaction** — every content block field (text/data/mime/uri/name)
  and structured content is scrubbed of protocol members and known
  sig/nonce/envelope values; image/audio data is base64-decoded, scrubbed and
  re-encoded. Redaction is bounded at depth 32 and 4 MiB (fail closed).
- **P2 reserved audit subject** — `keel.plugin-context` is now a reserved
  plugin id, so a real package cannot collide with pre-auth callback audit rows.
- **P2 callback bounds** — callback plugin/tool/toolCallId claims over 256 bytes
  are refused before they reach an audit row; non-POST and missing-secret
  probes now write refusal rows too.
- **P2 typed-nil bridge** — `newTrustedContextWiring` refuses a typed-nil access
  bridge as well as a nil interface.
- **P2 audit assertion** — the token-id test now serializes the audit row and
  rejects any row containing the token (the previous containment check was
  backwards).
- **P2 production wiring test** — `TestNewPluginSurfaceArmsMountsInjectsAndClosesCallback`
  drives the real constructor: listener armed, loopback URL mounted, callback
  env injected into a trusted sidecar, pre-auth refusal persisted through the
  manager's persistence, and Close stops the listener.
- **P2 model path** — docs/comment state trusted tools are model-run-only until
  a UI/command caller stamps `ToolRunScope`.

### 4b. Third-pass evidence (2026-11-29)

```text
$ gofmt -l internal/plugincontext internal/harnessext internal/pluginpkg cmd/keel
(no output)
$ go test -count=1 ./internal/plugincontext ./internal/pluginpkg ./internal/harnessext ./cmd/keel
ok  github.com/jixoai/keel/internal/plugincontext  0.355s
ok  github.com/jixoai/keel/internal/pluginpkg      0.521s
ok  github.com/jixoai/keel/internal/harnessext     7.689s
ok  github.com/jixoai/keel/cmd/keel                2.862s
```

Residual P2s not changed in this pass: the callback bearer is one
process-global service secret (all trusted packages share it), the trusted
integration test still proves transport/identity rather than re-verifying the
signature in-process, and the production wiring test exercises the legacy tool
path for env injection (the callback test covers a real trusted call). These
are documented boundaries, not correctness gates.

### 4c. Fourth-pass hardening (2026-11-29)

After the third-pass PASS (P0/P1=0), residual P2s that could still expose
envelope material were closed:

- Redaction now replaces a whole decoded object that directly carries the
  signature issued for this call (regardless of key spelling) even when a
  sidecar hides it under an arbitrary field; it scrubs map keys and
  content-block `Type`, and replaces the full serialized envelope before
  per-field sig/nonce replacement. A legacy call has no signature, so an
  envelope-shaped object in its result is ordinary data and is preserved.
- Image/audio data is decoded with padded/raw standard and URL base64 alphabets;
  a matching payload is scrubbed and re-encoded in the same spelling.
- Callback audit rows bound every requested/claimed/verified correlation id to
  256 bytes; the verification path no longer copies a 64 KiB claim into audit.
- The callback mux registers the path without a method so the service handler
  can audit a non-POST probe before returning 405.
- Reserved-id errors are generic (`reserved by the host`); HARNESS and
  PLUGIN-EXTENSIBILITY state `_meta` case variants vs `keel.invocation`
  separator variants and the bare-`meta` exception.
- New tests: signature-gated whole-object/block-Type redaction, legacy
  envelope-shaped data preservation, four base64 alphabets with distinct URL
  spellings, oversized-claim audit bound, non-POST audit.

```text
$ go test -count=1 ./internal/plugincontext ./internal/harnessext ./cmd/keel
ok  github.com/jixoai/keel/internal/plugincontext  0.173s
ok  github.com/jixoai/keel/internal/harnessext     7.636s
ok  github.com/jixoai/keel/cmd/keel                3.146s
```

Still open (P2): the shared callback bearer and the in-process signature
assertion noted above.

### 5. Deliberate boundaries / follow-ups
- The callback listener is real production wiring: `keel serve` binds
  `127.0.0.1:0` before `manager.Boot`, injects `KEEL_PLUGIN_CONTEXT_URL` and
  `KEEL_PLUGIN_CONTEXT_SECRET` only into a package that declares
  `trusted_context.tools` and those names, writes `plugin_audit`
  (`action=verify`) through the real store, and closes the listener last in the
  product-layer shutdown walk. It is not mounted on the product mux because that
  surface requires an edge user principal.
- Trusted tools are model-run-only: the runner stamps `agentcore.ToolRunScope`.
  Plugin UI-bridge and chat-command paths (`Manager.InvokePluginTool`) do not
  stamp it and refuse a trusted tool with `no_principal`; legacy tools keep
  working there.
- The global protocol revision moves to `2026-11-29`; `2026-11-07` stays in
  `SupportedProtocolVersions` so an old sidecar keeps activating for legacy
  tools. A trusted tool requires the negotiated capability, not the revision.
- The envelope carries effective permission keys/scopes (narrowed by the
  plugin's install-approved `trusted_context.permissions`). Domain ACLs (Lens
  `SourceAccount`, BU profile ownership) remain plugin-side.

# Tasks: keel-model-browser-tool

Issue jixoai/keel#565 (Void confirmed on jixoai/fde2e-void#50 that its V1 story
needs a Keel-side model-facing `browser` tool with a closed schema, default
profile binding and permission key). This change started as **planning only**
(section 0 below records that history). **Current state: S1 landed dark and
S2 (tool surface, `browser.use` key, model backend), S3 tests/evidence and S4
docs are implemented on `feat/565-s2-browser-tool`; S5 (BU adapter, UI) remains
out of scope and unshipped; the journal HTTP read routes were delivered
separately by `keel-browser-port` task 3.6.** Nothing is merged
and #565 is not closed.

## 0. Planning (this change; historical)

- [x] 0.1 Read jixoai/keel#565, `openspec/changes/keel-browser-port/`
  (proposal/design/tasks/specs), `internal/browserport/`, the toolsurface and
  access contracts, `docs/PLUGIN-EXTENSIBILITY.md`,
  `site/docs/harness/browser-port.md`, `docs/LENS-BROWSER-INTEGRATION.md`, and
  the unmerged `origin/feat/fde2e-bu-cu-plugins` `keel.browser-use` plugin.
- [x] 0.2 Created isolated worktree `/private/tmp/keel-browser-tool-plan` on
  branch `docs/model-browser-tool-plan` from `origin/main` `775d816c`; main
  checkout untouched.
- [x] 0.3 Verified the entry options against file:line facts: eleven builtin
  contract (`internal/toolsurface/surface.go:1-40`, `builtins.go:36-60`),
  product extras (`owner`/`sandbox`: `owner.go:10-20,106-131`, `sandbox.go:10-23,58-77`,
  `cmd/keel/serve.go:1517-1519`), Harness whitelist (`internal/agent/runner.go:391-421`),
  permission catalog (`permissions.go:1-15,140-176,180-197,199-226,271-302`),
  presets (`access/builtin.go:64-174`), coverage (`access/coverage.go:138`),
  BrowserPort closed command/outcome/error vocabulary (`errors.go:10-30,73-87,111-124`),
  identity/refs (`identity.go:5-20,56-87,89-104`), lease (`lease.go:13-17,30-38,166-200,272-288`),
  wire/args matrix (`wire.go:22-37,172-205,427-454,504-626`), journal
  (`journal.go:3-20,291-378,385-450`), audit (`audit.go:18-24,212-260,376-445`),
  host wiring (`cmd/keel/serve.go:1974-1976,2695-2709,3441-3459,3730-3765`,
  `cmd/keel/browser_port.go:179-195,274-288`), plugin tool naming
  (`pluginpkg/manifest.go:795-804,818-843`, `harnessext/plugin_sidecar.go:513-550`),
  and the unmerged `keel.browser-use` `plugin.yaml`/`EXTENSIBILITY.md`.
- [x] 0.4 Wrote `proposal.md`, `design.md` (recommendation option (a) product-extra
  `browser`; rejected (b) existing aggregate action, (c) static plugin
  `keel.browser-use`, (d) MCP), this `tasks.md` and
  `specs/model-browser-tool/spec.md` with closed schema, default binding,
  `needs_human`/`resume`, `unknown_outcome`/`journalId`, fail-closed adapter
  behavior, `browser.use` permissions, dependency ordering, slices, tests and
  out-of-scope.
- [x] 0.5 Ran `openspec validate keel-model-browser-tool --strict` (valid) and
  `git diff --check` (clean).
- [x] 0.6 Committed only `openspec/changes/keel-model-browser-tool/`, pushed
  `docs/model-browser-tool-plan`, opened PR with
  `🤖jixoai/keel@wedge1⌨️` title marker and `Refs #565` body; not merged;
  issue #565 not edited.

## S1. Host BrowserPort runtime, executor and default binding

Implementation prerequisites: keel-browser-port 1.x–4.x are shipped, including
the journal HTTP read routes (task 3.6); the BU adapter 5.1/5.2 is not (see
S5). S1 can land dark (model tool not yet wired) with the mock adapter for
tests and production fail-closed.

- [x] S1.1 Factor the execute -> normalize -> journal -> audit -> lease-audit
      pipeline out of `internal/browserport/wire.go:172-326` into a shared
      host executor (`internal/browserport/executor.go` or equivalent) used by
      both the wire handler and the model path, preserving exact semantics:
      `normalizeWireResult` (`wire.go:674-711`), `unknown_outcome` journal
      before release (`wire.go:267-318`), command audit row
      (`audit.go:212-260`), lease acquire/release/close rows
      (`wire.go:328-383`), expiry/lost drain (`wire.go:384-415`), detached
      bounded audit context (`audit.go:92-110`), audit/journal failure
      withholding the result as non-retryable `adapter_unavailable`. The
      shared executor takes the host-derived `requestId` as an input, validates
      it as a journal token (`journal.go:302-304,612-614`, <=128 chars) and
      uses the same value for the command audit row and any unknown-outcome
      journal row.
      Evidence: `internal/browserport/executor.go` (`Executor.Execute`,
      `Executor.ExecuteModel`, `Executor.Heartbeat`, `SweepLeaseAudits`); the
      wire delegates through `WireOptions.Executor` while keeping its
      secret/envelope/loopback/request validation; `internal/browserport`
      tests green.
- [x] S1.2 Build a host BrowserPort runtime in `cmd/keel` (`browser_port.go`
      or a new `browser_tool.go`) from the core store's auditor + journal +
      adapter, independent of the sidecar wire audience/secret. Keep adapter
      selection fail-closed/mock-dev-only (`cmd/keel/browser_port.go:179-195`);
      production is `adapter_unavailable` until a real adapter is bound; never
      bind mock outside `KEEL_BROWSER_PORT_MOCK` dev/test. Run the 30 s lease
      audit sweep for the model path as well as the wire path
      (`browser_port.go:234-263`). Add narrow host-side lease renewal using
      `Port.Heartbeat` (`contract.go:297-299`): only while a `needs_human`
      continuation is pending, run a bounded 30 s ticker and renew while the
      lease is under the 60 min maximum; stop on `resume`, `release`/`close`,
      `lease_lost`, or run/session termination. Do not heartbeat ordinary
      successful commands or idle leases, so an abandoned `open` expires at
      the 5 min idle TTL. Do not rely on adapter page-command `Touch` renewal
      (`conformance.go:512-514,553-558` does not guarantee it); if the host
      cannot renew before expiry, let the call return `lease_lost`. Keep the
      existing wire route/auth/secret behavior unchanged.
      Evidence: `browserPortRuntime` in `cmd/keel/browser_port.go` (built in
      `newPluginSurface` whenever `BrowserPortAudit` is wired; shares the one
      selected adapter and executor with the wire via
      `newBrowserPortWiringWithExecutor`; the single
      `startBrowserPortLeaseSweep` covers both surfaces); default 30 s
      `needs_human` renewal ticker in `internal/browserport/executor.go` with
      `StopRenewal`/`StopSessionRenewals`/`Close` and stop on
      resume/release/close, `lease_lost`/`policy_denied`, timeout/cancel, the
      60 min bound and host close; production without mock returns typed
      `adapter_unavailable` for all 15 commands. Production run/session cancel
      stops pending renewal through `newSessionCancelFunc` (`cancelFn` in
      `cmd/keel/serve.go`) after a successful `CancelSubtree`; durable stop
      routes (`Stops`/`StopLocal`) did not go through `cancelFn` in S1 and
      were left for S2 — S2 wired them through the harnessapi `StopRenewals`
      seam (see S2.6 evidence; historical S1 note kept).
- [x] S1.3 Add a `BrowserBindingResolver` seam with the canonical default:
      profile key `default`, `accountRef = "keel-account:" +
      accountId`, `profileRef = "keel-profile:" + accountId + ":default"`.
      Resolution reads only the trusted principal (never model args, headers
      or query parameters). Adapter owns the opaque-ref-to-profile mapping.
      Evidence: `internal/browserport/binding.go` (`BindingPrincipal`,
      `BrowserBinding`, `BrowserBindingResolver`,
      `DefaultBrowserBindingResolver`) and `browserPortRuntime.ResolveBinding`;
      tests in `internal/browserport/executor_test.go` and
      `cmd/keel/browser_port_runtime_test.go`.
- [x] S1.4 Regression tests: existing wire auth/loopback/secret/envelope/
      lease/audit tests stay green against the shared executor; a wire call and
      a model-path call produce equivalent audit/journal rows; unarmed host
      still leaves the wire route on the normal edge (fail closed).
      Evidence: `internal/browserport/executor_test.go`
      (`TestWireAndModelPathProduceEquivalentAuditAndJournalRows`,
      `TestExecutorValidatesRequestIDBeforeDispatch`,
      `TestExecutorRenewsPendingNeedsHumanLeaseThroughHeartbeat`, stop cases for
      release/close/lease_lost, `policy_denied`, timeout, cancelled, run
      termination (`StopSessionRenewals`), the executor wall-clock 60-minute
      bound, pending-resume preserving that bound, and goroutine-leak
      assertions after each stop; `TestExecutorDoesNotRenewOrdinaryOrIdleLease`);
      existing wire tests green, with `wire_persist_test.go` updated to
      construct the shared Executor (its drain test is renamed
      `TestExecutorLeaseDrainKeepsEventsAfterFailure`); `cmd/keel/browser_port_runtime_test.go`
      (`TestBrowserPortHostRuntimeIsIndependentOfTheWire` pins the unarmed
      edge, `TestBrowserPortHostRuntimeFailsClosedWithoutMock` over all
      commands, binding test, renewal Close test with goroutine check, and
      `TestBrowserPortSessionCancelStopsPendingRenewal` which drives the
      production `newSessionCancelFunc` seam). The production session-cancel
      seam (`cancelFn`, built by `newSessionCancelFunc` in `cmd/keel/serve.go`)
      calls `browserPortHost.StopSessionRenewals` after a successful subtree
      cancel; durable stop routes (`Stops`/`StopLocal`) are a separate
      harnessapi path and were not wired to renewal stop in S1 — wired in S2
      through the harnessapi `StopRenewals` seam (`executeStop` + subagent
      cancel; test `TestBrowserPortDurableStopStopsPendingRenewal`).
      Also isolated the existing `TestStorageBindFlagsKeepWorking` fixture with
      `t.Chdir`/`KEEL_HOME` so `go test ./cmd/keel/...` never writes
      `.keel/storage-identity.json` into the source tree.

## S2. Tool surface, permission key and model backend

- [x] S2.1 Add `KeyBrowserUse = "browser.use"` in `internal/access/keys.go`
      (`key(KeyBrowserUse, "Use the browser", RiskHigh, RelationNone,
      tenantScopes...)`) and `{Key: KeyBrowserUse, Scope: ScopeTenant}` to the
      `bot-operator` preset in `internal/access/builtin.go`; keep `viewer`/
      `auditor` default-deny; `super-admin`/`tenant-admin` inherit through
      `allKeysAt` (`builtin.go:66-73,165-174`). Tests: key exists with
      `RiskHigh` and tenant/all scopes; group membership expected;
      `SelfCheck` passes. Also extend the mandatory acceptance list in
      `internal/access/keys_test.go:59-95` and change
      `const wantCatalogSize = 78` to `79` (`keys_test.go:117-122`), and add
      the display entry to `web/src/data/permission-catalog.ts` plus its
      `web/locales/en.json` and `web/locales/zh-CN.json` labels, and the
      `web/src/data/fixture-identity.ts:484-530,1682-1687` known-key fixture;
      keep the TUI catalogue test green
      (`web/src/screens/books/books.tui.test.tsx:206` derives the count from
      `CAPABILITIES.length`, so no hard-coded count edit is needed).
  - Evidence: `internal/access/keys.go` (`KeyBrowserUse`, high-risk tenant-level key), `internal/access/builtin.go` (`bot-operator` tenant grant; `super-admin`/`tenant-admin` inherit via `allKeysAt`), `internal/access/keys_test.go` (acceptance list + `wantCatalogSize = 79`), `internal/access/builtin_test.go` (`TestBrowserUseKeyAndPresetGrants`); web `permission-catalog.ts` (`spec("browser.use", "使用浏览器", "high", TENANT_SCOPES)` + `DOMAIN_ORDER` browser row), `web/locales/{en,zh-CN}.json` (`identity.domain.browser` / `identity.capability.browser_use`), `web/src/data/fixture-identity.ts` (`"browser.use": "tenant"`); `nsh check` pass, `fixture-identity.test.ts` 7/7, `permissions.test.ts` 7/7, `books.tui.test.tsx` 39/39 (count derived from `CAPABILITIES.length` = 79).
- [x] S2.2 Add `internal/toolsurface/browser.go`: `const Browser = "browser"`
      (product extra, not in `BuiltinNames`), `browserActions` = the 15
      BrowserPort commands in contract order (`open`, `read`, `snapshot`,
      `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`,
      `screenshot`, `getState`, `resume`, `release`, `close`; no `heartbeat`),
      `BrowserBackend` interface, `NewBrowserTool(backend)` using `actionTool`:
      `schemaWithActions` advertised enum + open `validationSchema` (like
      `owner.go:100-104`), `sequential: true`, `unknownToRun: false`, nil
      backend -> `not_wired`, description stating closed actions, trusted
      identity/refs, `needs_human`+`resume`, terminal `unknown_outcome`.
  - Evidence: `internal/toolsurface/browser.go` (`Browser`, `BrowserActions`, `BrowserBackend`, `NewBrowserTool`, `browserSchema`/`browserValidationSchema`, `sequential: true`, `unknownToRun: false`, nil backend -> `not_wired`); `internal/toolsurface/browser_test.go` (`TestBrowserToolSurfaceClosedContract`, `TestBrowserToolDescriptionAndActionsAreExact`).
- [x] S2.3 Add the closed argument schema: per-command fields exactly equal to
      the BrowserPort args matrix (`wire.go:590-626`) plus `leaseId`; identity
      and ref fields (`accountRef`, `profileRef`, `tenantId`, `botId`,
      `accountId`, `sessionId`, `toolCallId`, `pluginId`) absent and rejected;
      `authMethod` absent; `upload` allows only `selector`, `fileRef` and
      `timeoutMs` (no `ref`, `wire.go:615-616`); bounds (url 2048, selector
      512, value 16 KiB, key 64, text 2048, leaseId 128, `timeoutMs`
      1000–300000 as a stricter model-side bound clamped to the host deadline;
      the wire only rejects negative values, `wire.go` upload/validation,
      `contract.go` deadline, dx/dy ±100000); `fileRef` is an adapter-local
      opaque token with a conservative non-path/shape check (no `/`, `\`,
      drive/UNC prefix), resolved by the adapter, never a host path. Supplying
      identity/ref keys or an out-of-matrix field is refused with the
      toolsurface `invalid_arguments` envelope before dispatch.
  - Evidence: `internal/toolsurface/browser.go` (`ParseBrowserArgs`, `browserArgsAllowedFields`, `browserForbiddenFields`, bounds, `validBrowserFileRef`); `internal/toolsurface/browser_test.go` (`TestBrowserArgsClosedMatrix`, `TestBrowserArgsParsesTypedFields`).
- [x] S2.4 Add permission rows: `Browser` in `knownToolActions()` with all 15
      actions and 15 `{Tool: Browser, Action: ..., Key: access.KeyBrowserUse}`
      rows in `toolPermissionCatalog` (`permissions.go:140-176`). Update
      `TestPermissionCatalogIsComplete` (`permissions_test.go:16-30`) to include
      `Browser`; add browser key mapping tests; coverage gate over
      `PermissionEndpoints()` stays green. Do not add `browser` to botteam's
      builtin-only domain catalog (`botteam/coherence.go:130-161`); owner edits
      with a product extra require an explicit grant
      (`cmd/keel/owner_tool.go:608-614,1420-1428`).
  - Evidence: `internal/toolsurface/permissions.go` (15 browser rows + `knownToolActions()` browser entry); `internal/toolsurface/permissions_test.go` (`TestPermissionCatalogIsComplete`, `TestRequiredKeyMapping` browser cases); `internal/toolauth/authorizer_test.go` (`TestBrowserToolRequiresBrowserUse`); botteam builtin-only catalog unchanged.
- [x] S2.5 Add `cmd/keel/browser_tool.go`: resolve run scope + session
      principal + tool call id (`owner_tool.go:147-167`,
      `sandbox_tool.go:85-103`, `agentcore.ToolCallIDFromContext`); build
      `browserport.Invocation` (PluginID empty, Bot required); reject any
      model-supplied identity/ref key and unknown/out-of-matrix fields before
      dispatch with `invalid_arguments`; derive `requestId` from the trusted
      tool call id when it is a valid journal token, otherwise generate
      `browser-req-<32 hex>`; reject a model-supplied `requestId`; keep it
      stable across retries within one call and identical in audit/journal
      (correlation only, not idempotency); resolve default
      `accountRef`/`profileRef`; build `browserport.Request`; call the shared
      executor; project the result with the fixed model tuple (outcome, error,
      journalId, page identity, evidence, human, resume hint) and never echo
      `accountRef`, `profileRef`, `tenantId`, `botId`, `accountId`,
      `sessionId` or `pluginId`; map `needs_human` to a non-error result with
      hint/next_action, and `unknown_outcome`/`timeout`/`cancelled`/`failed`/
      pre-dispatch refusals to the toolsurface error envelope with hints
      (`permission_denied` for port `policy_denied`, `conflict` for
      `profile_busy`/`lease_lost`); fail closed (`not_wired` /
      `adapter_unavailable`) when runtime/audit/journal/adapter is absent; do
      not expose a journal-read action.
  - Evidence: `cmd/keel/browser_tool.go` (`browserToolBackend.Invoke`, `deriveRequestID`, `validBrowserCallToken`, `browserportArgs`, `browserProjection`, `browserToolErrorCode`, `browserErrorResult`); `cmd/keel/browser_tool_test.go` (`TestBrowserToolInvalidArgumentsRefusedBeforeDispatch`, `TestBrowserToolMissingExecutionContextFailsClosed`, `TestBrowserToolDefaultBindingAndLeaseLifecycle`, `TestBrowserToolAdapterUnavailableFailsClosed`, `TestBrowserToolNeedsHumanResumeAndProjection`, `TestBrowserToolUnknownOutcomeJournalledAndTerminal`, `TestBrowserToolWithholdsResultOnAuditFailure`, `TestBrowserToolWithholdsUnknownOutcomeWhenJournalCannotPersist`, `TestBrowserToolUnsafeToolCallIDFallsBackToGeneratedRequestID`, `TestBrowserToolAllFifteenActionsHappyPath`, `TestBrowserToolConformanceViaBackend`).
- [x] S2.6 Register `toolsurface.NewBrowserTool(browserToolBackend)` in
      `cmd/keel/serve.go` `ExtraTools` beside `NewOwnerTool`/`NewSandboxTool`
      (`serve.go:1530-1533`), with lazy runtime resolution because `ExtraTools`
      is assembled before the plugin surface runtime exists (`serve.go:2772-2777`).
      Reserve `browser` as the product-extra name: an in-process plugin
      publishing `browser` is rejected at assembly as a duplicate
      (`pluginpkg/manifest.go:838-839`, `agenttool/registry.go:70-79`).
      `BuiltinNames()`/`BuiltinTools()` unchanged (11 builtins); manifest hash
      of the builtin set unchanged.
  - Evidence: `cmd/keel/serve.go` (`opts.browserRuntime` holder at 1283-1286, `ExtraTools` registration at 1530-1533, runtime hand-off at 2783-2784; termination wiring at 2531, 2699, 2956); `cmd/keel/browser_tool.go` (`browserRuntimeHolder`); `cmd/keel/browser_port.go` (`browserPortStopRenewals`); `internal/harnessapi/stops.go` (`executeStop` StopRenewals seam) and `internal/harnessapi/stops_test.go` (`TestStopRenewalsSeamNotifiesUniqueTargetSessions`, `TestStopRenewalsSeamNotifiesTerminalTargetSessions`); `internal/harnessext/{subagent.go,fork.go}` (`SessionStopped`) and `internal/harnessext/subagent_depth_test.go` (`TestSubagentCancelStopsSessionRenewalOncePerStoppedSession`); `cmd/keel/browser_tool_stop_test.go` (`TestBrowserPortDurableStopStopsPendingRenewal` real durable stop -> no heartbeats, lease expires at TTL; `TestBrowserServeAssemblesBrowserRuntimeHolder` runServe fills the holder); `cmd/keel/superagent_test.go` (`TestSuperagentCancelTreeStopsSessionRenewal`); `cmd/keel/browser_tool_test.go` (`TestBrowserToolNotWiredWhenRuntimeAbsent`, `TestBrowserToolExtraRegistrationRejectsPluginBrowserTool` — duplicate `browser` plugin tool fails registry registration, builtin manifest hash unchanged, adding the extra changes it, 11 builtins).

## S3. Tests and evidence

- [x] S3.1 Surface/contract tests: `BuiltinNames` still 11; advertised enum is
      exactly the 15 actions; unknown action returns `unknown_action` with
      `availableActions` and never calls the backend; fields outside an
      action's matrix return `invalid_arguments`; nil backend returns
      `not_wired`; sequential execution mode set; description names the closed
      set and human/unknown rules.
  - Evidence: `internal/toolsurface/browser_test.go` (`TestBrowserToolSurfaceClosedContract`, `TestBrowserToolDescriptionAndActionsAreExact`).
- [x] S3.2 Denial tests: model args with `accountRef`/`profileRef`/`tenantId`/
      `botId`/`accountId`/`sessionId`/`toolCallId`/`pluginId` return typed
      `invalid_arguments`, open no profile, write no adapter call; missing run
      scope/principal returns typed refusal; missing
      `browser.use` and Harness narrowing deny at toolauth before the backend
      (no adapter execution); `viewer`/`auditor` do not hold the key;
      super-admin/tenant-admin/bot-operator do.
  - Evidence: `cmd/keel/browser_tool_test.go` (`TestBrowserToolInvalidArgumentsRefusedBeforeDispatch`, `TestBrowserToolMissingExecutionContextFailsClosed`); `internal/toolauth/authorizer_test.go` (`TestBrowserToolRequiresBrowserUse`); `internal/access/builtin_test.go` (`TestBrowserUseKeyAndPresetGrants`).
- [x] S3.3 Default binding and lease tests: derived invocation carries
      tenant/Bot/account/session/tool-call; default refs are exactly
      `keel-account:<accountId>` and `keel-profile:<accountId>:default`; two
      accounts derive distinct bindings; second open on same profile returns
      `profile_busy` with `retryAfterMs`; stale/foreign lease returns
      `lease_lost`/`policy_denied`; a model-supplied `leaseId` cannot cross
      bindings; `requestId` is the tool call id when valid, otherwise matches
      `browser-req-[0-9a-f]{32}`, is stable for a call and identical in audit
      and journal, and a model-supplied `requestId` is refused. Because
      `DefaultMockConfig` uses static `acct-alpha`/`profile-alpha` refs
      (`mock.go`), construct a test mock config/binding table whose refs match
      `keel-account:<accountId>` / `keel-profile:<accountId>:default` (or
      resolve the canonical refs to those fixtures) instead of relying on the
      default config.
  - Evidence: `cmd/keel/browser_tool_test.go` (`TestBrowserToolDefaultBindingAndLeaseLifecycle` — foreign unknown lease is exactly `conflict`/`lease_lost`, stale lease `conflict`; `TestBrowserToolTwoAccountsDeriveDistinctBindings` — cross-account lease is exactly `permission_denied`/`policy_denied`; test mock `Bindings` use canonical `keel-account:<uuid>`/`keel-profile:<uuid>:default` refs; `TestBrowserToolUnsafeToolCallIDFallsBackToGeneratedRequestID` covers control-char and overlong tool call ids); `cmd/keel/browser_port.go` runtime binding seam (`ResolveBinding`).
- [x] S3.4 Adapter-unavailable fail-closed test: with
      `BrowserPortMock=false` every action returns `outcome:"failed"`,
      `error.code:"adapter_unavailable"`, non-retryable, no evidence or lease,
      and writes the failed `browser_port.command` audit row; with
      `KEEL_BROWSER_PORT_MOCK=1` only dev/test fixtures succeed; production
      wiring never selects mock.
  - Evidence: `cmd/keel/browser_tool_test.go` (`TestBrowserToolAdapterUnavailableFailsClosed`); `cmd/keel/browser_port_runtime_test.go` (`TestBrowserPortHostRuntimeFailsClosedWithoutMock`).
- [x] S3.5 BrowserPort outcome/evidence tests (mock + exported
      `browserporttest` conformance suite): happy paths for all 15 actions;
      evidence bounds/hashes/refs and fail-closed redaction (password, CSRF,
      cookie, bearer-shaped values absent; fill value not echoed; screenshot/
      download bytes never inlined); `needs_human` (login/2FA/captcha/consent)
      + pending/after-human `resume`; `timeout` phase/attempted; `cancelled`;
      `unknown_outcome` with host `journalId`, unknown-only journal row, no
      page body/form value/cookie, no automatic retry, result withheld as
      non-retryable `adapter_unavailable` when journal or audit write fails;
      a pending `needs_human` period is kept alive by host `Port.Heartbeat`
      (no `lease_lost` from relying on mock page-command `Touch`), renewal
      stops on `resume`/release/close/run termination, and an ordinary `open`
      abandoned without a human step expires at the 5 min idle TTL and frees
      the profile; heartbeat audit and lease expiry are covered.
  - Evidence: `cmd/keel/browser_tool_test.go` (`TestBrowserToolAllFifteenActionsHappyPath`, `TestBrowserToolEvidenceRedactionAndBounds`, `TestBrowserToolNeedsHumanResumeAndProjection`, `TestBrowserToolTimeoutAndCancelledMapToEnvelope`, `TestBrowserToolUnknownOutcomeJournalledAndTerminal`, `TestBrowserToolWithholdsUnknownOutcomeWhenJournalCannotPersist`, `TestBrowserToolNeedsHumanHeartbeatRenewalAndIdleExpiry`, `TestBrowserToolNeedsHumanRenewalStopsOnReleaseAndClose`, `TestBrowserToolNeedsHumanRenewalStopsOnSessionTermination`, `TestBrowserToolConformanceViaBackend`); `cmd/keel/browser_tool_stop_test.go` (`TestBrowserPortDurableStopStopsPendingRenewal`); S1 executor tests cover heartbeat audit/expiry and lease drain.
- [x] S3.6 Audit tests: one `browser_port.command` row per call with all five
      identity fields, refs, command, outcome, error code, phase/attempted,
      duration, leaseId/journalId/requestId and the five evidence SHA-256
      digests; lease acquire/release/close rows; expiry sweep/drain; audit
      failure withholds the result; no page body/HTML/text/form value/blob ref/
      cookie/credential in any row.
  - Evidence: `cmd/keel/browser_tool_test.go` (`TestBrowserToolAuditRowsAreIdentifierOnly`, `TestBrowserToolWithholdsResultOnAuditFailure`, `TestBrowserToolWithholdsUnknownOutcomeWhenJournalCannotPersist`, `TestBrowserToolUnknownOutcomeJournalledAndTerminal`, `TestBrowserToolUnsafeToolCallIDFallsBackToGeneratedRequestID`); browserport audit/executor/wire audit tests.
- [x] S3.7 Verification commands: `go test` on affected packages
      (`internal/browserport`, `internal/toolsurface`, `internal/access`,
      `internal/toolauth`, `cmd/keel`), `go vet` on those packages,
      `openspec validate keel-model-browser-tool --strict`, `git diff --check`,
      and the web display checks required by S2.1 (`pnpm test` or the targeted
      permission-catalogue/TUI assertions for `permission-catalog.ts`,
      `fixture-identity.ts`, locales and `books.tui.test.tsx`). Record output
      in the implementation PR.
  - Evidence: exact commands and output recorded in PR #581 body (Gates section); the gates marked pass there are the ones verified.

## S4. Documentation

- [x] S4.1 Update `site/docs/harness/browser-port.md` and the `zh` mirror
      (`site/docs/zh/harness/browser-port.md`) with the model-facing `browser`
      tool (closed schema, default profile binding, `browser.use`, fail-closed
      adapter note) while keeping BU adapter/journal-route limits accurate.
  - Evidence: `site/docs/harness/browser-port.md` §10 (status/limitations updated), `site/docs/zh/harness/browser-port.md` §10 mirror; `node site/scripts/check-citations.mjs` OK (1506), `node site/scripts/parity.mjs` OK.
- [x] S4.2 Update `docs/LENS-BROWSER-INTEGRATION.md` §10 limits (model tool
      status) and `docs/PLUGIN-EXTENSIBILITY.md` §4.2 (the model tool is a
      host runtime product extra, not a sidecar; `keel.browser-use` remains
      unmerged/not the model surface).
  - Evidence: `docs/LENS-BROWSER-INTEGRATION.md` §10 item 3 + §11 `browser_tool.go` reference; `docs/PLUGIN-EXTENSIBILITY.md` §4.2 bullet (product extra, `browser` name reserved, `keel.browser-use` unmerged).
- [x] S4.3 Keep the harness docs index/sidebar links valid (EN and zh) and the
      citation pins current if the implementation changes cited lines.
  - Evidence: `site/docs/harness/index.md` + `site/docs/zh/harness/index.md` rows updated; `cmd/keel/serve.go` line-number citations refreshed across `site/docs` and `site/citations.lock.json` rewritten (`--update` after verifying each moved line semantics); `parity.mjs` OK, `check-citations.mjs` OK (1506).

## S5. External follow-ups (not this change; do not claim delivered)

- [ ] S5.1 keel-browser-port tasks 5.1/5.2: bind a real BrowserPort adapter
      (BU adapter or another) statically and pass the exported conformance
      suite; production browser tool stays `adapter_unavailable` until then.
- [x] S5.2 keel-browser-port journal HTTP read routes: caller
      `GET /v1/browser-port/v1/journal/{journalId}` and operator
      `GET /v1/admin/browser-port/journal/{journalId}`. Delivered by
      `keel-browser-port` task 3.6 (PR #614), not by this change; the model
      tool itself still only returns `journalId` and uses `getState`.
- [ ] S5.3 Any browser UI/CLI/admin surface: separate change with its own
      `browser.use` endpoint declarations. This change only updates the
      existing permission display set (S2.1); it does not touch
      `web/src/screens/board/*` or
      `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx`.
- [ ] S5.4 Decide whether the unmerged `plugins/keel.browser-use` branch is
      retired or kept as a non-BrowserPort reference; this change does not
      merge or revive it and does not edit `keel.plugin-market` catalog.json.

## Acceptance criteria

- Planning PR: contains only `openspec/changes/keel-model-browser-tool/`
  files; `openspec validate keel-model-browser-tool --strict` passes;
  `git diff --check` is clean; no product code, no issue edit, no merge.
- Implementation (S1–S4): the model-facing tool is exactly `browser`
  (product extra; eleven builtins unchanged); its action set is the 15
  BrowserPort commands and its argument matrix is the BrowserPort matrix with
  identity/refs refused; the default binding is derived only from the trusted
  principal (`keel-account:<accountId>` / `keel-profile:<accountId>:default`);
  every action requires `browser.use` and audit rows exist for every call;
  `needs_human`/`resume` and `unknown_outcome`/`journalId` behave as
  specified; model results omit refs/identity echo and `requestId` is
  host-derived; host renewal uses `Port.Heartbeat` only while `needs_human` is
  pending, so idle/abandoned non-human leases expire at the 5 min TTL;
  production without a real adapter fails closed with typed
  `adapter_unavailable`; mock succeeds only under `KEEL_BROWSER_PORT_MOCK` in
  dev/test; all S3 tests and gates pass; no
  board/form or kit `web/` file change (only the S2.1 permission display set).

## Out of scope

- Product implementation in the planning phase (historical); S1 is now
  implemented dark; S2 (tool surface, `browser.use` key, model backend), S3 tests and S4 docs are implemented on `feat/565-s2-browser-tool` (PR #581); S5 (BU adapter, UI) remains unimplemented, while the journal HTTP read routes were delivered separately by `keel-browser-port` task 3.6.
- BrowserPort v1 contract/wire/auth/secret changes; new commands; a model
  journal-read tool; new HTTP/CLI/UI routes.
- BU adapter 5.1/5.2 implementation (journal HTTP read routes are wired by
  `keel-browser-port` task 3.6, not this change).
- Reviving/merging `keel.browser-use` or its Omni/Node bridge; plugin-market
  catalog updates; any plugin install.
- Model-selected profile/account/tenant; multiple profiles per account;
  tenant-document config changes.
- CA certificate/USB key flows, CAPTCHA solving, credential/cookie capture,
  offline work queue, platform/selector-change detection, automatic retry of
  side-effecting commands.
- Board/form UI or kit component changes (`web/src/screens/board/*`,
  `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx`); the
  S2.1 permission display catalogue/locales/fixture updates are the only
  `web/` edits.

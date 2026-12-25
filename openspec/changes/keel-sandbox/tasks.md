# Tasks: keel-sandbox

> Slice markers are explicit. A task is checked only when its evidence exists in the
> tree and the gates named on it were run. Unchecked tasks are not implemented and must
> not be claimed in the PR or a status report.

## 1. Slice 1 — primitives and rule language (this change)

> The security review of the first draft split this slice into four reviewable
> commits. The checks below reflect the fixed behavior, not the draft.

### A. Definition model and rule evaluator

- [x] A.1 `internal/sandbox`: definition model (`name`, `kind`, `owner`, `mounts`,
      `files`, `commands`, `env`, `quota`, `guardianTimeoutMs`), validation and the
      rule evaluator (allow/deny/guardian, aliases, precedence).
      Evidence: `internal/sandbox/definition.go`, `rules.go`, package tests.
- [x] A.2 Command aliases are refused on deny AND guardian rules; a guardian rule
      covers the command identity, never one name of it.
      Evidence: `validateCommands`, `TestGuardianAliasCannotBypass`,
      `TestGuardianAliasResolutionAtTheGate`.
- [x] A.3 File aliases are refused when the aliased subtree overlaps a deny or
      guardian rule, when the alias point nests with a declared mount or another
      alias (equal, ancestor or descendant), and the evaluator translates an alias
      path back to its source subtree before matching rules (second line of defence)
      while treating a declared mount as authoritative.
      Evidence: `validateFiles`, `aliasSourceFor`,
      `TestFileAliasCannotBypassGuardianPath`,
      `TestAliasCannotNestWithADeclaredMount`,
      `TestAliasCannotNestWithAnotherAlias`,
      `TestFileAliasWithDenyDefault`.
- [x] A.4 Blacklist mode (`commands.default=allow`) needs
      `defaultAllowAcknowledged`; the risk (bash/sh/tar/dd/chmod/kill in the
      registry) is documented in the field and refusal message.
      Evidence: `TestBlacklistRequiresAcknowledgement`.
- [x] A.5 Run-time device root re-validation: every mount (declared or alias) is
      canonicalized with `EvalSymlinks` and re-checked against `HostRoots` /
      `ForbiddenRoots` before the shell is built, so a directory swapped for a
      symlink after create is refused. The ephemeral `os.TempDir()/keel-layerfs`
      root joins the forbidden set in `cmd/keel`.
      Evidence: `ResolveDeviceRoot`, `TestHostPathSymlinkSwapRefusedAtRunTime`,
      `TestAliasRootCannotPromoteAForbiddenRoot`.
- [x] A.6b Delete or replace cannot shed protection: a delete of a definition with
      guardian/deny rules (the deny DEFAULT is not a protection) needs an operator approval, and a
      recreate UNDER THE SAME NAME in the same tenant is compared against the
      deleted definition, so delete-and-recreate cannot weaken it. A recreate
      under a NEW name is not compared; it is the sibling-scope limit documented
      below, not a gap in this gate. The model-facing tool supplies no
      token, so both paths fail closed.
      Evidence: `DescribeProtections`, `DeleteWithRequest`, the tombstone in
      `rememberDeleted`, `TestDeleteCannotShedProtections`,
      `TestDeleteReachableForStandardSandboxes`.
      **Slice-1 scope limit (closed by slice 1d, #179):** protection was per
      definition NAME. An owner holding `sandbox.manage` could create a SIBLING
      sandbox over the same host root with weaker rules and read the same files.
      The delete/recreate gate closes the same-name path only. Slice 1d (2c below)
      now derives a tenant host-protection index from the live definitions and
      binds deny/guardian rules to their canonical host subtrees, so a sibling
      inherits the declaring definition's restriction. The A.6b gate remains the
      same-name defence.
- [x] A.6 Update refuses a loosening (removing or weakening a guardian/deny rule,
      changing either default to allow, adding/moving a device or exposing a new
      alias) unless an operator-controlled `Approver` verifies a consent handle (with none wired, every loosening is refused; a token the model supplies itself is not consent); the refusal and the
      approved loosening are audited with actor, token and reason.
      Evidence: `loosening.go`, `TestOwnerCannotSelfElevateViaUpdate`,
      `TestUpdateCannotStripGuardianRules`, `TestDescribeLooseningPinsTheWeakeningSet`.

### B. bashbridge seam

- [x] B.1 Per-session seam: extra mounts, host-mount constructor (read-only
      `HostFS`, canonicalized root), command view and policy hook.
- [x] B.2 The command view is enforced at the policy gate (full registry installed),
      so a refused name yields a structural `policy.denied` trace event, not a text
      "command not found". `OnTrace` forwards only policy denials.
      Evidence: `hookPolicy`, `SessionOptions.OnTrace`,
      `TestCommandViewIsTheAllowlist`, `TestCommandViewRefusalIsNotForgeable`.
- [x] B.4 Builtins are gated too: `AllowBuiltin` routes through the session policy
      and the sandbox installs a CLOSED builtin set, so `source`/`.` (which execute
      a file), `eval`/`exec`/`builtin`/`command` (dispatch escapes) and
      `mapfile`/`readarray` do not exist; a deny rule removes a builtin and a
      guardian rule intercepts one.
      Evidence: `hookPolicy.AllowBuiltin`, `sandboxBuiltins`,
      `TestBuiltinsAreConfined`, `TestGuardianBuiltinIsIntercepted`,
      `TestBuiltinDenyRuleWins`.
- [x] B.3 Windows/js: `HostMount` returns the typed `ErrHostUnsupported` up front;
      `HostDevicesSupported()` (and the `KEEL_HOST_DEVICES_DISABLED` switch) make the
      branch assertable on any host. The suite skips host-device tests only after
      asserting the typed unsupported answer.
      Evidence: `TestUnsupportedPlatformIsTyped`, `requireHostDevices`.

### C. Service and runner

- [x] C.1 Process-local `Definitions` registry and the service
      (`list/create/update/delete/run`) with typed errors.
- [x] C.2 Guardian interception consults the injected `Guardian`, denies on
      nil/timeout/deny, records the denial and audits both allow and deny decisions.
      Evidence: guardian timeout/unavailable tests, `TestAuditRecordsFileDenialsAndGuardianAllows`.
- [x] C.3 Denials are derived only from the shell's structural `policy.denied`
      channel plus this package's own policy decisions (commands, builtins and
      paths). Stderr text is never evidence: forged text creates no denial, and a
      stderr flood cannot lose one.
      Evidence: `denialLog.recordTrace`, `AllowBuiltin`,
      `TestRunTimeDenialChannelIsStructural`, `TestBuiltinsAreConfined`.
- [x] C.4 Output quota is enforced: the combined stdout+stderr volume is capped, the
      run is terminated (ctx cancel) at `maxOutputBytes`, and the result carries
      `quota_exceeded`. CPU/memory/disk remain declarations only.
      Evidence: `outputBudget`, `TestOutputBudgetTerminatesARun`.
- [x] C.5 Audit truth: `sandbox.denied` for file denials, `sandbox.guardian` with
      decision=allow for guardian allows, `sandbox.update_refused` for refused
      loosenings.
      Evidence: audit tests.

### D. HTTP, tool, access and wiring

- [x] D.1 `sandbox` product extra tool (`list|create|update|delete|run`) with closed
      action set, typed error documents, a typed `sandbox_unsupported` answer for
      host devices, and NO approval token on any action: the model-facing tool
      cannot mint its own consent, so a loosening update, a delete of a protected
      definition and a weaker replacement all fail closed through the service.
- [x] D.2 Permission keys `sandbox.read` / `sandbox.manage` / `sandbox.run` in
      `internal/access/keys.go`, the tool permission map, the builtin preset tests
      and the web display catalogue.
- [x] D.3 HTTP read surface `GET /v1/sandboxes` (permission-gated by `sandbox.read`),
      one row in the accessgate matrix, route declared at boot. The `Summary`
      projection publishes mount points and never absolute host paths.
      Evidence: handler tests, `TestSummaryDoesNotPublishHostPaths`.
- [x] D.4 Wiring in `cmd/keel`: build the service from deployment options, register
      the tool and the read route, forbid the ephemeral layerfs root.
- [x] D.5 Gates: `gofmt -l` empty, `go vet ./...`, `go test -race -p 1` on every
      affected package, Windows cross-compile/vet plus the unsupported-branch tests,
      `openspec validate keel-sandbox --strict`, citations.

### 1b. Transfer primitive (next; not this PR)

- [ ] 1b.1 `sandbox cp` (both directions) with `maxFileBytes`/`maxFiles`/byte budget,
      page/offset form and sha256 verification.
- [ ] 1b.2 Copy events: `fs.write` on the workspace side, `sandbox.transfer` audit
      event with direction/path/size/hash/caller.
- [ ] 1b.3 Durable, node-affine sandbox definitions (PG + SQLite parity) and the
      restart story; the definition must declare affinity or the store must be
      node-local by construction.

## 2. Slice 2 — guardian decision loop

- [x] 2.1 Deliver the guardian request to the owning (parent) Bot as a real pending
      decision on that Bot's session: the request walks the sub-agent parent chain to
      the highest session owned by the sandbox owner (bot handle, else owning account)
      and opens a `sandbox.guardian` decision there. Delivery is the existing decision
      row plus the `decision.opened` SSE/list surface; no UI is added in this slice.
      Evidence: `internal/sandboxguardian/guardian.go`, `sessions.go`,
      `TestGuardianDecisionAllowExecutesAndAudits`,
      `TestGuardianOnlyTheParentSessionCanDecide`.
- [x] 2.2 `sandbox decide {requestId, decision, reason}` tool action; idempotent by
      request id; only the owning Bot/account in the exact parent session may decide.
      Evidence: `cmd/keel/sandbox_tool.go` (`ActionDecide`),
      `internal/toolsurface/sandbox.go`, `internal/toolsurface/permissions.go`,
      `TestGuardianOnlyTheParentSessionCanDecide`, `TestGuardianFreeTextAnswerIsDenied`,
      `TestGuardianHTTPAnswerRequiresOwner` (the HTTP route's session.write gate is
      not an owner gate).
- [x] 2.3 Durable guardian records: the harnessext decision row (prompt, options,
      deadline, answer, answeredBy), the approval provenance row (`sandbox.guardian`,
      mode confirm, actor/channel/context) and the structured `sandbox.guardian` audit
      row (requester, rule, resolved command/path, decision, decider). No schema
      migration: the decision reuses the tasks projection and provenance reuses
      `approval_provenance`.
      Evidence: `TestGuardianDecisionAllowExecutesAndAudits`,
      `TestGuardianDecisionSurvivesBrokerRestart` (SQLite + `KEEL_TEST_DSN` PG),
      `TestGuardianDecisionIsExposedAndAuditedOverHTTP`,
      `TestGuardianHTTPAnswerRequiresOwner` (the HTTP answer records the owner as
      `answeredBy`, so the audit row has `decided_by`).
- [x] 2.4 Guardian tests: allow path executes, deny path refuses without side effects,
      timeout denies, a late decision after timeout is refused as stale, an alias and a
      builtin are intercepted with their resolved identity, a free-text answer is a
      denial, and a session-less run or an unwired transport is `guardian_unavailable`.
      Evidence: `internal/sandbox/guardian_test.go`,
      `internal/sandboxguardian/guardian_test.go`,
      `internal/harnessapi/guardian_decisions_test.go`.

## 2b. Slice 1c — host capability mapping and operator run (this PR)

- [x] 1c.1 CommandRule `executable`: explicit mapped host executables with absolute,
      canonical, regular/executable and deployment-root containment; denied on deny
      rules and virtual sandboxes; create/run re-canonicalization refuses a symlink
      swap. Evidence: `internal/sandbox/definition.go` (`ResolveExecutable`,
      `validateCommands`), `commandExecutable` loosening, `hostcap_more_test.go`
      (`TestHostCommandMappingValidationAndSymlinkSwap`).
- [x] 1c.2 Host command execution bridge: sanitized ENV, mapped cwd and every
      path-denoting argv token (absolute, bare relative, `./`/`../`, attached short
      option `-f<path>`, comma-joined/bundled option paths, `--flag=<path>`, operands
      after `--`) translated through the file rules; a path-like attached value with
      no target is a typed denial; numbers are checked when a same-named cwd file
      exists and stay verbatim otherwise; the complete comma value and leading-dash
      segments/suffixes are checked; translation and child cwd use one normalized
      cwd; process-group kill on timeout/cancel/output budget; exit code and bounded
      streams; `sandbox.host_command` audit.
      Evidence: `internal/sandbox/hostexec.go`, `hostproc_unix.go`,
      `hostcap_test.go`, `hostcap_exec_test.go`, `hostcap_argv_test.go`
      (`TestHostCommandRelativeAndAttachedPathBypassesAreDenied`,
      `TestHostCommandAllowedRelativePathIsTranslated`,
      `TestHostCommandNumericArgsAreCheckedWhenTheyNameFiles`,
      `TestHostCommandCommaAndBundledPathsAreChecked`,
      `TestHostCommandCommaFullValueIsChecked`,
      `TestHostCommandLeadingDashAttachedPathsAreChecked`,
      `TestHostCommandCwdWhitespaceIsNormalizedBeforeTranslation`,
      `TestHostCommandLeavesPureFlagsNumbersAndOptionListsAlone`);
      mutations: skipping attached relative paths, numeric file checks,
      comma/bundled path checks, the full comma value, the bundle suffix scan or
      cwd normalization each make the corresponding test fail.
- [x] 1c.3 `kind:"root"` derives the deployment host mapping (configured host roots
      read-only at `/host`, resolved host command allow rules), requires the name
      `root`, refuses caller-supplied mounts/rules, and fails typed when the
      deployment has no host roots/commands. Evidence: `prepareRoot`,
      `TestRootSandboxDerivesMappingsAndRefusesIncompleteDeployment`.
- [x] 1c.4 Deployment wiring: `KEEL_SANDBOX_HOST_PATH` (default process PATH) and
      `KEEL_SANDBOX_HOST_COMMANDS` (default browser/git; shells and language
      interpreters are explicit opt-ins);
      `GET /v1/sandboxes` publishes `policy.hostCommands`.
      Evidence: `cmd/keel/sandbox_tool.go` (`sandboxHostPathDirs`,
      `sandboxHostCommandNames`), `cmd/keel/serve.go`, `internal/harnessapi/sandboxes.go`,
      `cmd/keel/sandbox_tool_test.go` (default template excludes interpreters).
- [x] 1c.5 `POST /v1/sandboxes/{ref}/runs` under the existing `sandbox.run` key:
      principal-derived caller, typed error mapping, 501 when unwired, route matrix row.
      Evidence: `internal/harnessapi/sandbox_runs_test.go`,
      `internal/accessgate/matrix.go`, `cmd/keel/sandbox_routes_test.go`.
- [x] 1c.6 Tool contract/schema exposes `kind:"root"` and `commands[].executable`;
      the mapped-process boundary is documented in the design §3.1 and the tool
      description. Evidence: `internal/toolsurface/sandbox.go`, design §3.1.
- [ ] 1c.7 OS-level syscall containment of a mapped binary (allow/deny/guardian file
      rules inside a host process) remains open; §3.1 states the limitation, so the
      mapped executable is a trusted deployment capability. This is the follow-up
      hardening slice, not a claim of the current code.
- [x] 1c.8 Gates: focused `go test -race` on touched packages, `go vet`, `gofmt -l`,
      `go build ./...`, `openspec validate keel-sandbox --strict`, citation and race
      shard checks (recorded in the PR).
- [x] 1c.9 Shell/interpreter mapping is an explicit operator capability, not a
      defaulted generic shell: the root template excludes shells, and the trusted
      syscall boundary is documented in design §3.1, the spec and
      `docs/GBASH-CONTRACT.md`; `TestHostCommandShellMappingIsExplicitAndBashShaped`
      pins that mapping `sh` is allowed only as an explicit allow rule. The
      bashbridge `go list -deps` no-`os/exec` contract now has a matching architecture
      test (`TestBashbridgeAdapterDoesNotImportHostExec`).

## 2c. Slice 1d — host-root protection binding (#179)

- [x] 1d.1 The relation: derive the tenant's protection index from the live
      definitions, keyed by canonical host subtree → explicit deny/guardian rule +
      declaring definition; no stored tuple copy. A file default is not a
      protection (same rule as the delete/recreate gate), and command rules are
      not inherited. Evidence: `internal/sandbox/protection.go` (`hostProtection`,
      `protectionsFromDefinitions`).
- [x] 1d.2 Stored mount roots are canonical (`EvalSymlinks` + catalog containment
      at create); every run maps a sandbox path (declared mount or alias) to the
      canonical host path before matching, so differently mounted siblings and
      aliases are covered. Evidence: `validateHostPath`, `validateMounts`,
      `resolveHostPath`, `TestCreateStoresCanonicalMountHostPath`,
      `TestHostProtectionBindsCanonicalHostPathsNotNames`,
      `TestHostProtectionCoversAliasReach`.
- [x] 1d.3 Run-time precedence is deny > guardian > allow across the running
      definition and every declaration; an inherited guardian asks the declaring
      definition's owner and every matching declaration must allow. Evidence:
      `execPolicy.AllowPath`, `askInheritedGuardian`, `guardianPrompt`,
      `TestInheritedGuardianAsksTheDeclaringDefinitionsOwner`.
- [x] 1d.4 Sibling and lifecycle coverage: a create over a covered root inherits
      the restriction (the #179 "inherit" branch); order independence, update,
      delete and recreate are derived from the live definitions. Evidence:
      `TestSiblingDefinitionCannotBypassGuardianHostProtection`,
      `TestSiblingDefinitionCannotBypassDenyHostProtection`,
      `TestHostProtectionIsOrderIndependent`,
      `TestHostProtectionFollowsADeclaringUpdate`.
- [x] 1d.5 Fail closed: an unevaluable protection set refuses the run
      (`sandbox_protection_unavailable`); the host-protection index never silently
      drops a declaration. Evidence:
      `TestHostProtectionFailsClosedWhenTheIndexCannotBeDerived`,
      `CodeProtectionUnavailable`.
- [x] 1d.6 Mapped host commands: the inherited check runs on the translated argv
      and cwd before exec; it does not constrain a binary's own syscalls (design
      §3.1/§8.1). Evidence:
      `TestInheritedHostProtectionGatesMappedCommandArgv`.
- [x] 1d.7 Tenant scope and residual: the relation is per tenant; cross-tenant
      shared host roots, hard links and OS-level syscall containment are not
      claimed. Reference passing (viewer/editor/owner tuples, granted subsets,
      resource-scoped keys) remains slice 3. Evidence: design §8.1/§13,
      `TestHostProtectionDoesNotCrossTenantBoundary`.
- [x] 1d.8 Gates: `go test ./internal/sandbox ./internal/sandboxguardian` (and the
      touched harness/cmd packages), targeted `-race`, `go vet ./...`,
      `go build ./...`, `gofmt -l`, `openspec validate keel-sandbox --strict`,
      citations, race-shards check. Evidence: PR body.

## 3. Slice 3 — multi-device and reference passing

- [ ] 3.1 Several devices per Bot (multiple mounts) and per-device rule subsets.
- [ ] 3.2 Reference passing: `sandbox` relation tuples (viewer/editor/owner) and
      granted rule subsets (intersection with the definition's rules); resource-scoped
      `sandbox.*` keys (breaking scope change). The host-protection relation (#179)
      landed in 1d as a derived per-tenant index; this task is the general relation
      store and granted subsets, not a re-do of 1d.
- [ ] 3.3 Tests: a recipient cannot exceed the granted subset; a revoked reference
      fails on the next call; credentials never travel.

## 4. Slice 4 — settings

- [ ] 4.1 `GET/POST/PATCH/DELETE /v1/sandboxes` write surface + the settings page with
      the five states (loading, empty, error, permission-denied, success).
- [ ] 4.2 "Add this machine" one-click entry (creates a `root`-named definition only
      when a host root is configured), never on by default.

## 5. OS containment for mapped host commands (separate decision, not implemented)

- [ ] 5.1 Decision record: OS-level syscall containment (file read/write policy inside
      the mapped process), credentials, host write policy, process lifecycle, network
      policy. Until it lands, a mapped host executable is an explicit trusted
      deployment capability (design §3.1), not an OS sandbox; `gbash` stays the shell.

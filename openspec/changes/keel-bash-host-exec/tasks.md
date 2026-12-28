# Tasks: keel-bash-host-exec (#621)

> Design-only change (Owner decision 2026-12-23 on #599, comment `8012351918`;
> issue #621). A task is checked only when its evidence exists in the tree and
> the gates named on it were run. Unchecked tasks are not implemented and MUST
> NOT be claimed in a PR, status report or demo. Slices are independent PRs;
> each carries the changed-file coverage manifest and its own evidence
> directory under
> `openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/`.
> **No `sudo`/temporary-elevation task exists here; it is explicitly out of
> scope (separate future design).**

## 0. Planning and contract freeze (this change)

- [x] 0.1 Read issue #621, #599 (body + comment `8012351918` — the Owner
      ruling), and #159; recorded baseline `origin/main` `8d1056988`, branch
      `docs/621-bash-host-exec-design`, worktree
      `/private/tmp/keel-599-bash-host`.
      Evidence: `proposal.md` header, `design.md` §1–§2.
- [x] 0.2 Verified code facts: `internal/bashbridge/{bridge.go,sandbox.go,commands.go}`
      (`bridge.go:145`, `sandbox.go:127-170,296,388`), `internal/jobqueue/manager.go:425-464,507-645`,
      `cmd/keel/serve.go:865-901,1288-1323`; `internal/store/rls.go:66-125` (`rlsTenantTables`, permission tables at `:121-124`), `internal/sandbox/{definition.go,rules.go,guardian.go,hostexec.go}` (guardian `Approver` at `guardian.go:76-81`)
      (`CommandPolicy` `definition.go:93-99`, `ResolveExecutable` `:709-721`,
      `runHostProcess` `hostexec.go:557`), `cmd/keel/sandbox_tool.go:267-330`,
      `internal/access/{keys.go:130,408,grants.go:13-15,authorize.go:80-148,builtin.go:67-73}`,
      `internal/toolsurface/{permissions.go:86-87,bash.go:33}`,
      `internal/botteam/coherence.go:45-46`, `internal/harnessext/shell.go:163-235`,
      `internal/approval/approval.go:65-71`; `internal/harnessapi/decisions.go:403-448` (guardian answer gate at `:411` / `:433-436`); `internal/architecture/bashbridge_boundary_test.go:17-30`, `internal/store/schema.sql:1717-1793`, `internal/store/sqliteadapter/schema.go:89-110`,
      `openspec/changes/keel-sandbox/{proposal,design}.md` and
      `specs/sandbox/spec.md:197`, `openspec/changes/keel-bash-modules/tasks.md:243`,
      `openspec/changes/keel-task-workspace-link/design.md:397-416`,
      `openspec/specs/identity-access/spec.md:226-249` and
      `openspec/specs/tool-surface/spec.md:58-104`.
      Evidence: `design.md` §1 (each fact with `file:line`).
- [x] 0.3 Write the breaking data model decision and alternatives: typed
      `PermissionPolicy` document (`shell.host_exec`) with `tenant|account|bot|session`
      inheritance and all-open default; `shell.exec` stays the execution gate and
      `shell.exec.policy` gates policy documents; shared evaluator package with
      sandbox `CommandPolicy`; one host command package outside
      `internal/bashbridge`; no env-var openness; sudo explicitly excluded.
      Evidence: `design.md` §§3–7, `proposal.md` §§1–4.
- [x] 0.4 Spec deltas written as ADDED + MODIFIED requirements with scenarios
      under `specs/shell-host-exec/spec.md`, `specs/identity-access/spec.md`,
      `specs/tool-surface/spec.md`, `specs/sandbox/spec.md`; validate with
      `openspec validate keel-bash-host-exec --strict` -> `Change 'keel-bash-host-exec' is valid`, exit 0 (only INFO: sandbox
      archive prerequisite; see PR report).
      Archive only after all slices are delivered.
- [x] 0.5 Planning docs committed on branch
      `docs/621-bash-host-exec-design` and PR opened docs-only with `Refs #621`;
      no product code, no `internal/` change, no merge/tag.

## 1. Slice S1 — permission model and shared evaluator (breaking schema)

### A. Shared evaluator

- [x] 1.1 Add pure package `internal/execpolicy`: `RuleMode`
      (`allow|deny|guardian`), `Rule{Mode, Name, Pattern, Alias, Executable}`,
      `Policy{Default, Rules}`, validation (name token/pattern bounds; alias
      allowed only on `allow`, refused on deny and guardian, matching
      `sandbox/definition.go:948-952`; executable containment shape; tenant
      guardian refused), precedence `deny > guardian > allow > default`, alias
      resolution to target identity, bounded shell-glob pattern matching, and a
      deterministic `Evaluate(policies, commandName)` over a scope chain. Stdlib only; no gbash/store/sandbox imports.
      Evidence: `internal/execpolicy/*_test.go` table tests for every mode,
      precedence, alias, pattern, chain.
- [x] 1.2 Make `internal/sandbox` delegate its command rule language to
      `internal/execpolicy`: `definition.go` `commandView`/`builtinView`/
      `commandAliases`/`hostExecutables`/`guardianCommands`, `validateCommands`,
      and `runner.go` `execPolicy.AllowCommand`/`AllowBuiltin`/`AllowPath`
      produce identical results. No second rule engine and no behavior change:
      the existing `internal/sandbox` test suite passes unchanged; add an
      equivalence test that runs the same rule fixtures through both the old and
      new paths.
      Evidence: `go test -race -p 1 ./internal/sandbox/...`, equivalence test.
- [x] 1.3 Hoist host executable resolution/containment (`ResolveExecutable`,
      forbidden roots, `HostCommandsSupported`) into a shared seam
      (`internal/hostcmd` or a small `internal/execpolicy`-adjacent catalog) so
      sandbox and session share one resolver; `internal/sandbox.Catalog` keeps
      its API and delegates. Tests: outside-root refusal, symlink swap refusal,
      forbidden-root refusal, platform typed unsupported.
      Evidence: `internal/sandbox/definition_test.go`, new resolver tests.

### B. Permission data structure and store

- [x] 1.4 `internal/access`: add `KeyShellExecPolicy = "shell.exec.policy"`
      (RiskHigh, `RelationNone`, tenant scopes) to `keyCatalog`; update
      `internal/access/keys_test.go` catalog-size pin,
      `web/src/data/permission-catalog.ts`, and the TUI catalogue assertion
      together (`keys_test.go:111-122`). `tenant-admin` holds it via
      `allKeysAt`; `bot-operator` does not. Verify `OwnerBot` seed picks it up
      (`cmd/keel/owner_bot.go:66-77`).
      Evidence: `TestRegistrySelfCheck`, catalog pin tests, `go test ./internal/access`.
- [x] 1.5 `internal/access/policy.go`: `PolicySubject{Kind, ID}`,
      `PermissionPolicy{Kind, Subject, Default, Rules, Revision, CreatedBy,
      UpdatedBy, UpdatedReason}`, validation (`execpolicy.Validate`; guardian
      alias refused per `sandbox/definition.go:948-952`; tenant-scope guardian
      rule refused), `LoadEffectivePolicies` over a `PolicySource` seam
      resolving each scope in `session → bot → account → tenant` (strictest
      decision wins; deployment default all-open only when no scope has a
      policy), and `DescribeLoosening` comparing the subject's before/after
      effective chain over resolvable names. Tests for each scope, inheritance,
      strictest-wins, default fallback, alias refusal, tenant guardian refusal,
      and loosening detection.
      Evidence: `internal/access/policy_test.go`.
- [x] 1.6 Store `permission_policies`: PG `schema.sql` table AND add
      `permission_policies` to `rlsTenantTables` in `internal/store/rls.go:66-125`
      (the permission tables sit at `:121-124`; PG RLS applies the
      `permission_grants` row policy to it); SQLite tenant migration v32
      (`internal/store/sqliteadapter/schema_v32.go`, bump `tenantSpec.version`
      to 32) plus schema test; store API create/get/list/update/delete with
      revision increment and audit (`permission_policy.write`), `created_by`/
      `updated_by`/`updated_reason` columns. PG + SQLite parity tests (same
      results, tenant isolation, unique subject+kind conflict, RLS/tenant
      guard).
      Evidence: `internal/store/permission_policies*.go`,
      `internal/store/sqliteadapter/schema_v32_test.go`, PG parity test.
- [x] 1.7 Policy read/write HTTP route rows and endpoint catalog entries:
      `GET /v1/permission-policies`, `GET /v1/permission-policies/{id}`,
      `PUT /v1/permission-policies`, `DELETE /v1/permission-policies/{id}` —
      all `ModeKey` + `shell.exec.policy`; matrix + endpoint catalog coverage;
      missing declaration fails boot. Handler maps store errors to the identity
      error vocabulary. (Route/service implementation can land here or in S3;
      if deferred to S3, the matrix rows and tests land with S3.)
      Evidence: `internal/accessgate/matrix.go`, route matrix test.
- [x] 1.8 Gate: `gofmt -l .` empty, `go vet ./...`, `go test -race -p 1` on
      `internal/execpolicy`, `internal/access`, `internal/sandbox`,
      `internal/store`, `internal/accessgate`; architecture boundary tests
      (`internal/architecture/...`) green (bashbridge still no `os/exec`);
      `openspec validate keel-bash-host-exec --strict`; `git diff --check`.
      Policy loosening consent seams: where a looser write requires approval,
      tests pin the refusal and the approved path.
      S1 scope note: the loosening consent seam is pinned as the typed refusal
      (`403 policy_not_approved`, no un-approved loosening); the operator-bound
      consent handle and approved path are deferred to S3 task 3.1 (design §5.2).
      S1 evidence: `internal/execpolicy/*_test.go`,
      `internal/hostcmd/*_test.go`, `internal/sandbox/equivalence_test.go`,
      `internal/access/policy_test.go`,
      `internal/access/shell_exec_policy_key_test.go`,
      `internal/store/permission_policies_test.go` (SQLite),
      `internal/store/permission_policies_pg_test.go` (PG; verified against a
      disposable PostgreSQL 18), `internal/store/sqliteadapter/schema_v32_test.go`,
      `internal/harnessapi/permission_policies_test.go`; gates run on
      `feat/621-host-exec-s1` PR (S1).

## 2. Slice S2 — default-open session bash, enforcement, guardian, audit

### A. Session construction seam (shared with keel-bash-modules 1b)

- [x] 2.1 Add one per-session build seam to `internal/jobqueue` +
      `internal/bashbridge`: `jobqueue.Options` gains a session builder (e.g.
      `SessionOptions func(ctx, tenant, session) bashbridge.SessionOptions`)
      used by both `runSync` (`manager.go:464`) and `runJob` (`:645`), replacing
      bare `NewSession` with `NewSessionWithOptions`; zero value reproduces
      today's behavior. The builder produces one `bashbridge.SessionOptions`
      carrying the `ExtraCommands` seam (the injected `keel` command from slice
      1b plus the host wrappers built by the assembly layer),
      `AllowedCommands`, `CommandAliases` and `Policy` together so neither
      change introduces a second construction path.
      Evidence: `internal/jobqueue/session_options_test.go`
      (`TestSessionOptionsSeamCallsBothPaths` (platform-independent: seam invoked
      for sync + job paths with session/job identity), `TestSessionOptionsSeamBuildsBothPaths`,
      `TestSessionOptionsSeamDenyAppliesToBothPaths` (POSIX-gated host execution
      assertions), `TestSessionOptionsSeamErrorFailsClosed`,
      `TestHostCommandTimeoutMovesToBackgroundAndExplicitKillStopsIt`),
      `internal/bashbridge/sandbox_test.go` (`TestInjectedCommandStreamsWorkspaceFS`);
      seam owned by S2 (`jobqueue.Options.SessionOptions` → `bashbridge.SessionOptions`).
      `keel-bash-modules` slice 1b (not landed in tree) rebases onto it: its `keel`
      command rides in `SessionOptions.Commands` / `ExtraCommands` and its name is
      reserved in the view; no second construction path.
- [x] 2.2 `internal/bashbridge`: keep `internal/bashbridge` free of `os/exec`
      AND free of any transitive import of `internal/hostcmd` (the architecture
      test at `bashbridge_boundary_test.go:17-30` checks the dependency graph);
      extend `SessionOptions` with the host-exec policy hook and structural
      denial channel (reuse `hookPolicy` + `OnTrace`); host command wrappers
      are constructed by the assembly layer (`cmd/keel/serve.go` / `jobqueue`
      session builder, mirroring `internal/sandbox/runner.go:206-214`) from a
      host-exec runner and injected as `SessionOptions.Commands`; `bashbridge`
      only invokes the opaque `Command.Run`; preserve virtual/`jobs`/`keel`
      precedence over host names. Unit tests: command view truthfulness
      (`command -v`), precedence, structural denial trace, no stderr-text
      inference; architecture test proves no `os/exec` (including via
      `internal/hostcmd`) in `internal/bashbridge` deps.
      Evidence: `internal/bashbridge/sandbox_test.go` +
      `internal/hostexec/hostexec_test.go` (boundary, precedence, structural denial,
      forged text); `internal/architecture/bashbridge_boundary_test.go` grown to
      forbid `internal/hostcmd` in the bashbridge `go list -deps` graph; bashbridge
      `SandboxFS` streaming seam (`OpenRead`/`WriteStream`) keeps the assembly layer
      free of bashbridge internals.

### B. Host command execution package

- [x] 2.3 Add `internal/hostcmd` (new `os/exec` owner): resolve command name
      against deployment host executable roots in PATH order, canonicalize +
      forbidden-root/containment check at every start (reuse S1 resolver);
      constructed env (`PATH` roots, scratch `HOME`/`TMPDIR`, loader/shell
      vars stripped, `hostEnvBlocked` rules); unix process group (`Setpgid` +
      kill `-pid`) and platform stub; bounded output via provided writers
      (truncate/flag on bound, never kill); exit code / cancel (`130`) mapping;
      **foreground timeout MUST NOT kill the process**: it continues as a
      background job per the existing bash contract
      (`internal/jobqueue/manager.go:9-13,421-424`), inheriting the job context;
      audit hook. Tests: containment, symlink swap, env sanitization,
      cancel-time process-group kill proving no surviving child, timeout keeps
      the process alive and returns a job id, platform typed unsupported.
      Evidence: `internal/hostcmd/exec_test.go` (`TestRunnerRunsCommandCapturesExitAndAudit`,
      `TestRunnerRechecksContainmentAtStart`, `TestRunnerEnvironmentIsConstructed`,
      `TestRunnerCancelKillsProcessGroupAndLeavesNoChild`,
      `TestRunnerTimeoutDoesNotKillWhenCallerKeepsContextAlive`,
      `TestRunnerBoundedOutputTruncatesAndNeverKills`,
      `TestRunnerUnsupportedPlatformIsTyped`, `TestRunnerLaunchFailureIsTypedAndPathFree`
      (POSIX-gated launch failure), `TestRunnerConcurrentRunsAreIsolated`),
      `internal/hostcmd/proc_unix.go` / `proc_other.go`; orphan proof: `os` pid file +
      `syscall.Kill(pid, 0)` gone in the cancel test, `pgrep` clean after the suite.
- [x] 2.4 Workspace materialization: copy the session's `gbashfs.Workspace`
      (`Snapshot`, `internal/layerfs/gbashfs/workspace.go:585`) into a
      short-lived host temp root for the host process, refuse symlinks inside
      it, reconcile changed/created/deleted paths back into layerfs
      (`Seed`/`WriteFile`/`RemoveFile`, `workspace.go:610-700`) after exit, and
      remove the temp root on every path (success, cancel, kill, error; a
      timed-out command keeps its temp root until its background job settles).
      Tests: visible file read/write, diff-back into the next gbash command and
      the session capture, large/binary file, cleanup on failure, concurrent
      job isolation.
      Evidence: `internal/hostcmd/materialize_test.go`
      (`TestMaterializeVisibleReadWriteAndReconcile`, `TestMaterializeArgvTranslationAndCwd`,
      `TestMaterializeLargeAndBinaryFiles`, `TestMaterializeCleanupOnEveryPath`,
      `TestMaterializeRefusesSymlinkInWorkspace` (typed `workspace_materialize_failed`),
      `TestMaterializeRefusesSymlinkCreatedByHostProcess`, `TestMaterializeConcurrentRunsAreIsolated`,
      `TestMaterializeReconcileSkipsUnchangedFiles`, `TestMaterializeNullWorkspaceStillCleansUp`);
      end-to-end next-command visibility: `internal/hostexec/hostexec_test.go`
      `TestHostCommandSeesWorkspaceAndWriteIsVisibleToNextCommand`. Materialization
      seam is `bashbridge.Invocation.FS` (`SandboxFS` streaming read/write), so
      `internal/bashbridge` never imports `internal/hostcmd`.
- [x] 2.5 Default-open wiring in `cmd/keel/serve.go`: build the session
      builder from the existing sandbox catalog (`HostExecutableRoots`,
      `ForbiddenRoots`; `serve.go:1306-1312`) and the policy source, and
      construct the host-exec runner in the assembly layer (injected as
      `SessionOptions.Commands` wrappers; `bashbridge` never imports the
      runner); **no new `KEEL_BASH_HOST_*` env var**; the session principal's
      policy chain is loaded live at session build and at each command start;
      the command view is fixed at build, so a live change can narrow the next
      command but a widening that adds a new host name applies at the next
      session build; all-open is the default when no policy row exists.
      Windows/js typed unsupported.
      Evidence: `cmd/keel/hostexec.go` (builder seam holder, policy source adapter,
      ownership principals, audit sink, composite answer gate) + `cmd/keel/serve.go`
      diff; `cmd/keel/hostexec_test.go`
      (`TestHostExecDefaultInstallAcceptance`,
      `TestHostExecStorePolicyEnforcedPerSessionOwnership`,
      `TestHostExecGuardianDecideActionEndToEnd`,
      `TestHostExecGuardianAnswerGateDispatch`,
      `TestHostExecBackgroundNohupUsesSamePolicy`);
      unsupported platform: `internal/hostcmd/exec_test.go`
      (`TestRunnerUnsupportedPlatformIsTyped` forced gate) and
      `internal/hostexec/hostexec_test.go` (`TestUnsupportedPlatformAnswersTypedUnsupported`);
      no `KEEL_BASH_HOST_*` env var exists (grep).
- [x] 2.6 Enforcement: evaluate the effective policy in the session policy
      hook before any host wrapper starts: blacklist (deny name/pattern),
      whitelist (default deny + allow/alias), guardian (deny > guardian > allow
      > default); refusal is a structural `policy.denied` trace / typed
      `host_exec_denied`; gbash builtins and injected commands are gated by the
      same hook; `shell.exec` is still required by the tool authorizer before
      the session is built. Tests per mode + bypass attempts (alias to guardian,
      pattern vs name, `command`/`builtin` wrappers, `source`, explicit path
      `/usr/bin/node`, `./node`, symlink into roots).
      Evidence: `internal/hostexec/hostexec_test.go`
      (`TestDefaultOpenRunsHostNodeAndGitAndKeepsVirtualLs`,
      `TestBlacklistDeniesNameAndPatternStructurally`,
      `TestWhitelistWithAliasAllowsOnlyNamed`, `TestAliasToGuardianAndGuardianOnBuiltin`,
      `TestGuardianTimeoutAndUnavailableFailClosed`,
      `TestSessionPolicyNarrowsChainAndLiveUpdate`,
      `TestSessionPolicyGuardianRequiresConcreteScopeAndRejectsForgedText`,
      `TestPolicySourceErrorFailsClosed`, `TestBypassAttemptsAreCoveredByTheSameHook`,
      `TestSourceBuiltinAndRelativePathAreCoveredByTheHook`,
      `TestSymlinkSwapInHostRootRefusedBeforeStart`,
      `TestBuildViewIncludesOnlyResolvablePermittedHostNames`); `cmd/keel/hostexec_test.go`;
      `shell.exec` tool-authorizer gate remains in `internal/toolauth` (unchanged tests).
- [x] 2.7 Guardian wiring for session host commands: reuse the
      `sandboxguardian` transport pattern (parent-chain resolver, decision
      broker, Allow/Deny, deadline default 5000 ms bounded 50..60000,
      deny-on-timeout/unavailable, stale answer); authority derives from the
      policy subject (`bot`: that bot's principal in highest parent-chain
      session; `account`: that account's principal; `session`: that session's
      principal in the exact bound parent session; tenant guardian refused at
      write) through a shared pending/answer authorizer that extends the
      `GuardianAnswers` hook (`internal/harnessapi/decisions.go:403-448`; note
      `:411` / `:433-436` currently route every `approval.KindGuardian` to `sandboxService`)
      by kind+scope; add a dedicated `bash.host_exec.guardian` kind to
      `approval.IsApprovalKind` (`internal/approval/approval.go:67-71`) and map
      it to `approval.ModeConfirm` in `approval.Mode`
      (`internal/approval/approval.go:182-187`); add the
      `bash` `decide` action end-to-end: closed action table
      (`internal/toolsurface/bash.go:33`), permission row
      `{Bash, decide, shell.exec}` in `internal/toolsurface/permissions.go`,
      the mirror row in `internal/botteam/coherence.go` (coherence test), schema/
      description in `internal/toolsurface/bash.go`, and dispatch in
      `internal/harnessext/shell.go:135-160` (`shellInvoke` + schema). Tests:
      timeout, unavailable (session-less), allow, deny, stale, unauthorized
      decider, bot/account/session authority, audit fields.
      Evidence: `internal/hostexecguardian/guardian_test.go`
      (`TestGuardianAllowRunsTheHostProcessAndAudits`, `TestGuardianDenyAndFreeTextPreventExecution`,
      `TestGuardianTimeoutDeniesAndLateAnswerIsStale`,
      `TestGuardianUnavailableWhenSessionLessOrUnbound`,
      `TestGuardianAccountAndSessionAuthority`, `TestGuardianAuthorityResolutionStore`,
      `TestGuardianKindIsApprovalProvenance`, `TestHostExecGuardianAnswerGateKindDispatch`),
      `internal/harnessapi/guardian_decisions_test.go` (`TestBashHostExecGuardianAnswerDispatchesByKind`),
      `internal/harnessext/shell_test.go` (decide action tests),
      `internal/toolsurface` + `internal/botteam` catalog parity tests,
      `cmd/keel/hostexec_test.go` (`TestHostExecGuardianDecideActionEndToEnd`,
      `TestHostExecGuardianAnswerGateDispatch`).
      Note: the task text names `internal/sandboxguardian` tests; the host-exec
      transport lives in its own package (`internal/hostexecguardian`) mirroring the
      sandbox one.
- [x] 2.8 Audit: `session.host_command` and `session.host_exec_denied`
      structured events (command, resolved identity, matched scope+rule, mode,
      exit/duration/canceled/denial reason; timed_out is reserved/false at the
      command level because a foreground timeout becomes a background job
      whose row carries the timeout); tenant-facing fields
      never include absolute host paths or ENV values; operator logs follow the
      sandbox convention. Tests: forbidden path never appears in tenant audit.
      Evidence: `internal/hostexec/hostexec_test.go`
      (`TestAuditNeverCarriesAbsoluteHostPath`,
      `TestDefaultOpenRunsHostNodeAndGitAndKeepsVirtualLs` audit assertions),
      `internal/hostcmd/exec_test.go` (`TestRunnerRunsCommandCapturesExitAndAudit`,
      `TestRunnerCancelKillsProcessGroupAndLeavesNoChild` audit assertions,
      `TestRunnerLaunchFailureIsTypedAndPathFree` path-free error code),
      `cmd/keel/hostexec_test.go` (`TestHostExecDefaultInstallAcceptance`: tenant
      `session audit` lines never contain the absolute host root; operator
      `session hostcmd operator` line carries `host_path`).
- [x] 2.9 Background jobs: timeout-to-background and `nohup` jobs build the
      same session/policy/hook; a denied command cannot run as a job; job
      output/settlement semantics unchanged; audit attributes job id. Tests:
      foreground vs background policy equivalence, `nohup` denied path, a
      timed-out foreground host command keeps running as a job and is killed
      only by explicit kill/cancel, no orphan processes.
      Evidence: `internal/jobqueue/session_options_test.go`
      (`TestHostCommandTimeoutMovesToBackgroundAndExplicitKillStopsIt`,
      `TestSessionOptionsSeamDenyAppliesToBothPaths`), `cmd/keel/hostexec_test.go`
      (`TestHostExecBackgroundNohupUsesSamePolicy`); orphan proof: hosted sleep/loop
      pid file + `syscall.Kill(pid, 0)` gone after explicit `Kill`, `pgrep` clean
      after the suite.
- [x] 2.10 Gates: `gofmt -l .` empty, `go vet ./...`, `go test -race -p 1`
      touched packages (`internal/hostcmd`, `internal/bashbridge`,
      `internal/jobqueue`, `internal/sandbox`, `internal/harnessext`,
      `internal/toolsurface`, `cmd/keel`), architecture boundary tests,
      `openspec validate keel-bash-host-exec --strict`, `git diff --check`,
      `node site/scripts/check-citations.mjs`; release-note text authored
      before merge (default-open is a behavior change).
      Evidence: gate transcript in the S2 PR body (`## S2 evidence`): gofmt empty,
      `go vet ./...` clean, `go test -race -p 1` touched packages all `ok`,
      `go test ./internal/architecture/...` ok, `bunx @fission-ai/openspec@2.4.2 validate --strict keel-bash-host-exec` ->
      `Change 'keel-bash-host-exec' is valid`, exit 0 (only INFO: sandbox archive
      prerequisite; no warnings; not a `--changes --strict` claim), `git diff --check` clean,
      `node site/scripts/check-citations.mjs` `CITATIONS OK (1508)` after
      repointing the docs files shifted by `cmd/keel/serve.go`, `GOOS=windows go
      vet` touched packages exit 0; release-note draft in the PR body (no
      `docs/releases/v*.md` written in S2).
      Review-fix evidence (A/B/C round): `TestRunnerWaitDelayIsCompletedNotLaunchFailure`,
      `TestRunnerCleanupErrorIsTyped`, `TestRunnerRejectsWorkspaceArgEscapeBeforeStart`,
      `TestMaterializeReconcileCreatesNestedParentsBeforeFiles`,
      `TestMaterializeReconcileDirFileSwap`, `TestCommandVIsTruthfulForDeniedNames`,
      `TestMatchedRuleExecutableIsLaunched`, `TestAllowToGuardianRaceFailsClosed`,
      `TestDeniedDefaultIsAttributedToItsScope`, `TestCrossScopeAliasWorksUnderTenantWhitelist`,
      `TestPolicyWideningTakesEffectAtNextSessionBuild`,
      `TestHostExecWriteIsVisibleAndCapturedOverLayerfs`,
      `TestRealNodeAndGitAcceptance`, `TestGuardianDeadlineControlRequiresGuardianAuthority`,
      `TestCancelSessionHostJobsCallsManagerAndFailsClosed`,
      `TestCancelSessionKillsBackgroundHostJobPromptly`,
      `TestProductArchiveSessionCancelsBeforeArchive`,
      `TestGuardianPermitCannotReplayAfterWrapperAllow`,
      `TestResolutionCoversWhichSlashAndDeniedVirtual`,
      `TestWindowsExtensionlessNameAnswersTypedUnsupported`,
      `TestRecordTraceAuditsEachStructuralDenial`,
      `TestCommandNonResolutionArgumentsAreNotTargets`,
      `TestCommandNonResolutionArgsUnderWhitelistAndDenyAll`,
      `TestResolutionRefusalIsScriptStatusAndAudited`,
      `TestResolutionRefusalDoesNotBreakListing`,
      `TestResolutionTruthIsFixedAtSessionBuild`,
      `TestSequentialResolutionDoesNotLeakIntoTestBuiltin`,
      `TestConcurrentResolutionDoesNotCrossTalk`,
      `TestPlainCommandWrapperIsNotResolution`,
      `TestResolutionAuditOnlyOnRefusal`,
      `TestMultiTargetResolutionAuditsPerDeniedTarget`,
      `TestHashAcceptedLimitation`,
      `TestResolutionCustomEnvPATH`,
      `TestResolutionAuditPerTargetToken`,
      `TestHostExecResolutionRootAndNestedPATH`,
      `TestResolutionStubSignatureIsAuthoritative`,
      `TestResolutionRelativeSlashAuditTokens`,
      `TestResolutionProbeSkipsNonRegularFiles`,
      `TestVirtualCommandStubProbeSwapIsBounded`,
      `TestValidateRefusals/executable-only_allow_rule_is_refused`,
      `TestValidateRefusals/executable-only_guardian_rule_is_refused`,
      `TestValidatePermissionPolicyRefusesExecutableOnly`.

## 3. Slice S3 — policy configuration surface (HTTP/CLI/OwnerBot)

- [x] 3.1 HTTP handlers for `GET/PUT/DELETE /v1/permission-policies` over the
      store/service: validation, subject scoping, revision increment, audit,
      consent handle on loosening (reuse the `sandbox.Approver`/consent
      pattern; self-minted token refused; refusal audited). Tests: CRUD,
      loosening refusal/approval, unknown key, invalid document, tenant
      isolation.
      Evidence: `internal/harnessapi/permission_policies_test.go`,
      `internal/harnessapi/permission_policy_consent_test.go`
      (`TestPermissionPolicyLooseningConsentApprovalFlow`,
      `TestPermissionPolicyLooseningDenialAndMachineAnswer`,
      `TestPolicyDecisionNamespaceIsReservedOnGenericRoutes`).
- [x] 3.2 CLI: `keel permission policy list|show|set|delete` (operator host,
      HTTP client, `--json`/human tables, exit contract) and the
      `internal/modulecli` table row(s) for the agent-side `keel` command when
      the dispatcher serves it; per-subcommand `shell.exec.policy` check.
      Tests: CLI golden output, forbidden without key, loosening exit 3 with
      consent required.
      Evidence: `cmd/keel/permission_cli_test.go`
      (`TestPermissionPolicyCLICRUDAndLooseningConsent`,
      `TestPermissionPolicyCLIForbiddenWithoutKey`), `internal/modulecli/permission_policy_test.go`
      (`TestPermissionPolicyListFlagsAndGolden`,
      `TestPermissionPolicyShowAndDelete`,
      `TestPermissionPolicySetLooseningExit3AndConsentReplay`,
      `TestPermissionPolicyForbiddenAndUsage`,
      `TestPermissionPolicyAuthorizeHookPerSubcommand`) + `testdata/permission_policy_list.{json,txt}`.
- [x] 3.3 OwnerBot tool: `create_bot`/`update_bot` accept an optional
      `hostExec` policy object (`internal/toolsurface/owner.go` schema/description,
      `cmd/keel/owner_tool.go`). Real semantics: `create_bot` creates an
      independent Bot account (`owner_tool.go:895-928`), so an omitted policy
      writes no bot-scope row and the new Bot/account inherits the tenant
      default (all-open) — not the creator's policy; a requested policy is a
      bot-scope row and MUST be narrower-or-equal per executable name than the
      caller's own effective policy (a caller whose effective policy denies
      `node` cannot grant a child policy allowing `node`), validated by the
      shared validator; policy write is audited (actor, bot id, revision) and
      returned. Tests: create omitted -> tenant default; create with
      blacklist/whitelist; escalation refused; update tightens directly /
      loosens only with consent.
      Evidence: `cmd/keel/owner_tool_test.go`
      (`TestOwnerToolHostExecPolicyCreateAndUpdate`).
- [x] 3.4 Session-owned policy action/route: manual set of session scope
      through the HTTP/CLI policy surface (subject `session`), inheritance live
      re-evaluation, and the parent-session guardian answer route binding for
      session-scope policies through the shared authorizer (§2.7). Tests:
      session override narrows; removing it re-inherits; child cannot loosen
      itself; a non-owner with `session.write` cannot answer.
      Evidence: `internal/harnessapi/permission_policy_session_test.go`
      (`TestPermissionPolicySessionSubjectNarrowsAndLooseningConsent`,
      `TestPermissionPolicySessionSubjectChainResolvesAncestors`,
      `TestPermissionPolicySessionChildCannotLoosenItself`,
      `TestPermissionPolicySessionTenantIsolation`,
      `TestPermissionPolicySessionSurfaceValidationAndForbiddenKey`),
      `cmd/keel/hostexec_session_test.go`
      (`TestHostExecSessionScopeGuardianAnswerRouteAuthority`,
      `TestHostExecSessionOverrideViaHTTPPolicySurfaceLiveReinherit`),
      `cmd/keel/permission_cli_test.go`
      (`TestPermissionPolicyCLISessionSubjectSetDeleteAndReinherit`).
- [x] 3.5 Web display catalog: `shell.exec.policy` entry in
      `web/src/data/permission-catalog.ts` (zh-CN label + risk + `TENANT_SCOPES`),
      parity test.
      Evidence: catalog parity test `internal/access/permission_catalog_parity_test.go`
      (`TestPermissionCatalogWebParity`).
- [x] 3.6 Gates: `gofmt -l .`, `go vet ./...`, `go test -race -p 1` touched
      packages, `internal/architecture/...`, `openspec validate
      keel-bash-host-exec --strict`, `git diff --check`, `check-citations`.
      Evidence: S3 gate transcript (fix round included): `gofmt -l .` empty;
      `git diff --check` clean; `go vet ./...` clean; `go test -race -p 1`
      touched packages (`internal/harnessapi`, `internal/access`,
      `internal/accessgate`, `internal/modulecli`, `internal/store`,
      `internal/toolsurface`, `internal/harnessext`, `internal/policyconsent`,
      `cmd/keel`) all `ok`; `go test ./internal/architecture/...` `ok`;
      `TMPDIR=/private/tmp go test ./cmd/keel` `ok`; `bunx
      @fission-ai/openspec@2.4.2 validate --strict keel-bash-host-exec` ->
      `Change 'keel-bash-host-exec' is valid`, exit 0 (only INFO: sandbox
      archive prerequisite; no warnings); `node
      site/scripts/check-citations.mjs` -> `CITATIONS OK (1508)` after
      repointing shifted docs in `site/docs/**` and updating
      `site/citations.lock.json`; `GOOS=windows go vet` + `go test -c` touched
      packages exit 0. Review-fix evidence (Axis A/B/C round): A1/B-P1-4
      (`TestOwnerToolHostExecPolicyCreateAndUpdate` key-removed create/update
      refusal + no residue + refused update leaves name unchanged), A2
      (`TestDescribeLooseningExecutableRemapIsLoosening`,
      `TestPermissionPolicyExecutableRemapRequiresConsent`), A3/B-P1-2
      (`TestOwnerToolHostExecPolicyCreateAndUpdate` production open + HTTP
      answer), A4/B-P1-1
      (`TestPermissionPolicyCreateLooseningConsentRetryAndReplay`),
      A5 (OwnerBot refusal audit in the same test), A6
      (`TestPolicyApprovalIgnoresActorHeader`), A7/B-P2-3/B-P2-4
      (`TestHostExecPolicyApprovalSessionReservedAndFiltered`,
      `TestServeReservedSessionIDIncludesPolicyApprovals`,
      `TestPolicyDecisionNamespaceIsReservedOnGenericRoutes`), B-P1-3
      (`TestOwnerToolHostExecAncestorAndEscalation`), B-P1-5
      (`TestPermissionPolicyReplayIsIdempotent`,
      `TestSQLitePermissionPoliciesCAS`), B-P1-6
      (`TestPolicyApprovalTerminalRefusalsAndUnwired`,
      `TestPermissionPolicyCLIDeniedAndHelp`), B-P2-1/B-P2-2
      (`TestPermissionPolicyNoWaitAndHelp`,
      `TestPermissionPolicyCLIDeniedAndHelp`), B-P2-5
      (`TestPermissionPolicySubjectValidation`), B-P2-6
      (`internal/policyconsent/policyconsent_test.go`,
      `TestDescribeLooseningExecutableRemapIsLoosening`).
      Delta review round (A/B/C): A-NEW-1
      (`TestDescribeLooseningCreateRemapUsesScopeOrder`,
      `TestPermissionPolicyCreateRemapRequiresConsent`,
      `TestOwnerToolHostExecCreateRemapRequiresConsent`), A-NEW-2
      (`TestTriggerReservedApprovalSessionsRefused`,
      `TestTriggerEngineReservedSessionGuard`), A-NEW-3
      (`TestApprovalRoutesRefuseDerivedPolicySession`), A-P3
      (`TestPolicyApprovalMachineKeyCannotProbeDecisionExistence`), NEW-2
      (`TestDeriveRequestIDIgnoresMutableReasons`,
      `TestOpenReaddressesPendingDecisionWhenReasonsChange`,
      `TestOpenConflictWhenDerivedIDOccupiedByAnotherKind`,
      `TestPermissionPolicyAncestorChangedPendingRetry`,
      `TestOwnerToolHostExecAncestorChangedPendingRetry`,
      `TestPermissionPolicyConsentOpenConflictIsTyped`), NEW-3
      (`TestOwnerToolHostExecConcurrentApprovedReplayOnce`), NEW-4
      (`TestDescribeLooseningCanonicalLaunchTarget`,
      `TestPermissionPolicyCanonicalTargetComparison`,
      `TestOwnerToolHostExecCanonicalPinComparison`), NEW-5
      (`TestPermissionPolicyHelpFlagValuesPerformWrite`), NEW-6
      (`TestOwnerToolHostExecIdenticalUpdateVerifiesConsent`), NEW-1
      (`TestPermissionPolicyExecutableRemapRequiresConsent` under default
      `TMPDIR` and `TMPDIR=/private/tmp`). Delta review round 2 (c7):
      P1 mixed `name+pattern+executable` launch-target identity
      (`TestDescribeLooseningMixedNamePatternExecutable`,
      `TestPermissionPolicyMixedNamePatternExecutable`,
      `TestOwnerToolHostExecMixedNamePatternExecutable`), P2 tenant path
      redaction across refusal/prompt/audit/OwnerBot/CLI/policy view
      (negative assertions in the mixed tests and
      `TestPromptRendersNormalizedRulesAndReasons`), P3 identical-document
      self-minted handle HTTP ( `TestPermissionPolicyIdenticalDocumentSelfMintedHandle`).
- [x] 3.7 Follow-up fix round (PR #668 delta-3 review, issue #688): accept a
      basename/relative `executable` selector on write, resolved uniquely inside
      the configured host executable roots (ambiguous → typed
      `executable_ambiguous`, no roots → typed `executable_no_roots`, same
      binary through two roots is one match), so the basename the tenant-facing
      policy view projects round-trips (`GET -> PUT`, `show --json ->
      set --rules-json`, OwnerBot `hostExec` view rewrite); project the embedded
      `decision` document in every loosening refusal body (HTTP PUT/DELETE and
      OwnerBot) through `policyconsent.DecisionView`, covering legacy pending
      rows with an absolute path in the stored prompt; add negative tests for
      legacy audit-row path projection, 400 validation error bodies and CLI
      JSON/human rows. Evidence: `internal/hostcmd/hostcmd_test.go`
      (`TestResolverExecutableSelector`),
      `internal/harnessapi/permission_policy_followup_test.go`
      (`TestPermissionPolicyViewRoundTripAndBasenameSelector`,
      `TestPermissionPolicyBasenameSelectorResolution`,
      `TestPermissionPolicyCheckerWithoutRootsIsTyped`,
      `TestPermissionPolicyValidationErrorRedactsHostPath`,
      `TestPermissionPolicyRefusalProjectsLegacyDecisionPrompt`,
      `TestAuditPolicyRowProjectsLegacyHostPath`),
      `cmd/keel/permission_cli_test.go`
      (`TestPermissionPolicyCLIShowJSONToSetRulesJSONRoundTrip`),
      `cmd/keel/owner_tool_test.go`
      (`TestOwnerToolHostExecBasenameSelectorRoundTrip`,
      `TestOwnerToolHostExecLegacyDecisionProjected`),
      `internal/modulecli/permission_policy_test.go`
      (`TestPermissionPolicyProjectionStripsHostPaths`). Delta review
      follow-up: root-relative display selector design (`sub/tool` for nested
      binaries) + cross-root ambiguity limit pinned in spec/design and tests
      (`TestResolverRelativeSelector`,
      `TestResolverSelectorRoundTripSubdirectoryAndAmbiguous`,
      `TestPermissionPolicyNestedExecutableRoundTrip`,
      `TestPermissionPolicyCrossRootAmbiguousViewRoundTrip`), no-roots wording
      for absolute selectors (`TestPermissionPolicyCheckerWithoutRootsAbsoluteIsTyped`),
      legacy `questions[].prompt` projection
      (`TestDecisionViewProjectsLegacyQuestionPrompt`,
      `TestPolicyApprovalRouteProjectsLegacyQuestionPrompt`).

## 4. Slice S4 — settings UI, docs, evidence and review

- [ ] 4.1 Settings UI: new section in `settings-nav.ts` under
      `deployment` (or inside the existing devices/sandbox area) for host-exec
      policies: subject list, effective view preview, default + rules editor
      (name/pattern/alias), guardian rule badges, consent flow for loosening,
      five states (loading, empty, error, permission face naming
      `shell.exec.policy`, success), capability gate `can("shell.exec.policy")`,
      shadcn official components + solid-glass tokens, zh-CN/en locale parity.
      Evidence: `web/src/screens/*` + tests.
- [ ] 4.2 Docs and release notes: `docs/GBASH-CONTRACT.md` §4.3 amendment
      (session host commands as the explicit host-exec path; `internal/bashbridge`
      still no `os/exec`; the run host package owns `os/exec`), deployment /
      security boundary docs (keel identity, file rules do not constrain
      syscalls, root sandbox mapping unchanged, no sudo), model-facing `bash`
      text (`internal/toolsurface/bash.go`), release notes. `node
      site/scripts/check-citations.mjs` current.
      Evidence: docs diff, citation check.
- [ ] 4.3 Script-generated evidence bundle per slice under
      `openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/`:
      coverage.json bound to `git diff base..head`, report.json, report.html,
      transcripts/logs; `UNCOVERED=0`, `sourceDirtyAtCapture=[]`, `codeCommit`/
      `base` recorded; `s3-evidence-template --check` PASS on each final slice
      head; evidence excluded from changed-files coverage per its own definition.
      Tests are the main evidence: unit, integration, acceptance transcripts by
      code, security cases, PG/SQLite parity, orphan-process cleanup proof.
      UI evidence (4.1) includes shots at 1440/1280/1024/768/390 × light/dark
      with non-vacuous five-state assertions.
- [ ] 4.4 Collect the backend acceptance matrix in the evidence report:
      default open (`node`/`git`), all-open, blacklist (`vite` + pattern),
      whitelist + alias, guardian (timeout/unavailable/allow/deny/stale/
      unauthorized), inheritance live update, session override, background job
      policy, sandbox equivalence, platform unsupported, refusal text
      non-forgeable, audit redaction.
- [ ] 4.5 Independent A/B/C review gates (implementation team MUST NOT
      self-review; project discipline uses independent subagents, no Codex):
      A security/red-team, B functional/link, C operational/device + evidence.
      P0/P1 zero; P2s in backlog with destination; defect table filled.
- [ ] 4.6 PRs cite Owner 2026-12-23 (#599 comment 8012351918), baseline
      `8d1056988`, `Refs #621`, evidence paths, validation output, and the
      explicit `sudo` exclusion; no merge until review verdict; archive this
      change only after all slices are delivered and close #621 then.

## 5. Cross-change notes

- [ ] 5.1 `keel-bash-modules` slice 1b (injected `keel` command, tasks 2.1-2.3):
      share the single `jobqueue`/`bashbridge` session-construction seam. Land
      order: whichever of S2 or slice 1b lands first owns the seam API (the
      `jobqueue.Options` session builder producing `bashbridge.SessionOptions`
      with `Commands` carrying the injected `keel`/host wrappers as extra
      commands — the `ExtraCommands` seam) and the other rebases; no second
      session construction path.
- [ ] 5.2 `keel-sandbox` / `keel-task-workspace-link`: do not alter sandbox
      definitions, mounts, `root` creation or workspace kind. The S1 evaluator
      delegation must keep the sandbox suites green. **Archive prerequisite**:
      `openspec/specs/sandbox/spec.md` does not exist on main; this change's
      `sandbox` MODIFIED targets the unarchived `keel-sandbox` capability and
      `openspec archive` will refuse it until `keel-sandbox` archives first
      (same dependency as `keel-bash-modules`). `keel-sandbox` MUST archive
      before `keel-bash-host-exec`; if that order cannot be met, move the
      `sandbox` MODIFIED requirement into a follow-up change after archive (see
      design §7).
- [ ] 5.3 `keel-bash-modules` slice 3 (profile binding / `sandbox run` over
      address): session host-exec is not a sandbox device view; no shared
      profile table. `sandbox.host_command` keeps its event; session uses
      `session.host_command`.
- [ ] 5.4 No board module or `internal/boardintegration` change.

## 审查门禁（交付前必须全勾；缺一不得声称「完成」）

- [ ] **A 安全红队**（独立子代理）：`internal/bashbridge` 的传递依赖图无 `os/exec`（含
      不传递依赖 `internal/hostcmd`）；会话策略直接解析/拉起的宿主可执行文件仅在
      `HostExecutableRoots` 内且每次启动重新 canonicalize/拒绝 forbidden root 与符号链接
      交换；直接解析的命令名/别名/pattern 不可绕过 deny/guardian（guardian 规则禁止别名、
      tenant 级 guardian 规则在写入期拒绝）；`source`/`command`/`builtin`/显式路径/相对路径
      等 shell 逃逸被同钩子覆盖；**残余边界**（被允许解释器的子进程/任意路径读取不受规则
      约束）已如实写入 spec/文档并测试为声明边界；策略加载器/环境变量无注入；guardian
      回答仅由声明 subject 对应主体在精确父会话做出（共享 pending/answer authorizer），
      无自签 consent；审计与租户投影无绝对宿主路径/ENV 值；策略拒绝只来自结构化 trace
      而非 stderr 文本；无 `sudo` 临时提权实现；Windows/js typed unsupported；取消/显式
      kill 进程组终止与临时目录清理无孤儿（前台 timeout 不 kill，转后台）。

  - 证据：`openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/report.json`（A 轴段）
- [ ] **B 功能与链路红队**（独立子代理）：默认安装 `node`/`git` 可执行；全开/黑名单
      （含 pattern）/白名单（含别名）/guardian 四态逐项「调用 → 拒绝或执行 → 审计与 UI/CLI
      可读」；继承链 `session → bot → account → tenant → 默认` 实时生效；`shell.exec` 与
      `shell.exec.policy` 独立；前台与后台作业同一策略；`keel`/`jobs`/虚拟命令优先级；
      sandbox `CommandPolicy` 行为不变；OwnerBot `create_bot` 省略策略落 tenant 默认
      （不是创建者策略）、显式策略每可执行名不宽于调用者有效策略；`bash decide` 与
      会话决策路由均可回答；五态齐备；错误可读、可恢复动作正确。
  - 证据：`openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/report.html`（B 轴段）
- [ ] **C 运行/设备与证据红队**（独立子代理）：macOS/Linux 真实 `node`/`git` 执行与退出码
      转录；Windows/js typed unsupported；工作区物化与回写（下一条 gbash 与 `fs.capture`
      可见）、大文件、失败/取消清理；前台 timeout 转后台继续与取消/显式 kill 进程组终止
      实证；无孤儿进程（进程组 kill 与临时目录删除实证）；PG +
      SQLite 策略表与 v32 迁移对表；证据脚本可复现、覆盖绑定真实 diff、`UNCOVERED=0`、
      `s3-evidence-template --check` PASS；`check-citations` 与 zh/en 文档对表；UI 截图
      1440/1280/1024/768/390 × 明暗。
  - 证据：`openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/report.html`（C 轴段）+ shots/
- [ ] **P0/P1 清零**；P2 已进 backlog 并标注去向
- [ ] 缺陷分级表已回填（P0/P1/P2 数量、修复提交、豁免理由）

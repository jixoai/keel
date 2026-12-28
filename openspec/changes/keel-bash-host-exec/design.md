# Design: keel-bash-host-exec (#621)

Status: **design-only contract**. All implementation slices are unchecked in
`tasks.md` until their PR lands with evidence. Baseline: `origin/main`
`8d1056988`. All `file:line` anchors are against that baseline.

## 1. Verified baseline facts

### 1.1 Session bash is a virtual gbash host

- `internal/bashbridge/bridge.go:145` `NewSession` = `NewSessionWithOptions(ctx,
  SessionOptions{})`; the comment at `bridge.go:141-144` says "host binaries are
  unreachable by construction".
- `internal/bashbridge/sandbox.go:170` `NewSessionWithOptions` builds the
  session: workspace mount, extra mounts, `/bin`/`/usr/bin`/`/tmp` memory mounts
  (`:207-211`), `registryFor` (`:296`): `gbash.DefaultRegistry()` + bridge
  `Commands` + session `Commands` + aliases; the command view is enforced only
  by `hookPolicy` (`:388`), never by filtering the registry. `SessionOptions`
  (`:140-166`) has `ExtraMounts`, `AllowedCommands`, `Commands`,
  `CommandAliases`, `Policy`, `OnTrace`, `BaseEnv`, `WorkDir`. `Policy`
  (`:127-137`) is `AllowCommand`, `AllowBuiltin`, `AllowPath`.
- `cmd/keel/serve.go:881-893` injects only `jobs`/`ps`/`nohup`
  (`bashbridge.NewJobCommands`; `internal/bashbridge/jobcommands.go:59`). `keel`
  CLI injection is planned in `openspec/changes/keel-bash-modules/tasks.md:243`
  (slice 1b, unchecked); no `ExtraCommands` seam exists in `jobqueue.Options`
  (`internal/jobqueue/manager.go:69-94`).
- Sessions are built by `internal/jobqueue`: `manager.go:464` (`runSync`) and
  `:645` (`runJob`) call `m.bridge.NewSession(flushCtx)`; the bridge is created
  once in `serve.go:901` with `Workspace` + `Commands: jobCommands`.
- The bash tool reaches `JobManager.Run` through `internal/harnessext/shell.go`
  (`shellRun`, `:200`; `shellScope`, `:163-171`); background jobs carry
  `bashbridge.SessionIdentity` (`internal/bashbridge/layerworkspace.go:30-52`).
- gbash v0.0.41 resolves unqualified names via `PATH` candidates through the
  session FS and builtin command dir `/bin` (`gbash/internal/shell/core.go:1125-1280`),
  with a `command not found` exit 127 when no candidate resolves; no host exec
  fallback exists. `internal/architecture/bashbridge_boundary_test.go:17-30` asserts
  the transitive dependency graph of `internal/bashbridge` never contains `os/exec`.

### 1.2 Host executables exist only in the sandbox plane

- `internal/sandbox/definition.go` defines `RuleMode` (`allow|deny|guardian`,
  `:37-39`), `CommandRule{Mode, Name, Executable, Alias}` (`:69-83`),
  `CommandPolicy{Default, Rules, DefaultAllowAcknowledged}` (`:93-99`), and
  `Catalog{HostRoots, ForbiddenRoots, HostExecutableRoots, HostCommandPaths,
  CommandNames}` (`:272-286`). `NewCatalogWithHost` resolves root-template names
  from `HostExecutableRoots` in PATH order (`:393-414`). `ResolveExecutable`
  (`:709-721`) canonicalizes, refuses forbidden roots, requires the executable
  to live under a configured `HostExecutableRoot` (`:686-702`).
- Command evaluation lives in `internal/sandbox/definition.go`:
  `commandView` (`:1059`), `builtinView` (`:1123`), `commandAliases` (`:1154`),
  `hostExecutables` (`:1168`), `guardianCommands` (`:1180`);
  `validateCommands` (`:873-969`) enforces defaults, duplicate names, aliases
  and `executable` rules; `commands.default=allow` requires
  `DefaultAllowAcknowledged` (`:891-897`).
- `internal/sandbox/rules.go` `decideFile` (`:38-83`) realizes deny > guardian >
  allow and alias translation; permission gate `execPolicy.AllowCommand`
  (`internal/sandbox/runner.go:286-303`), `AllowBuiltin` (`:308-341`),
  `AllowPath` (`:354-392`). Guardian requests go through
  `internal/sandbox/guardian.go` (`GuardianRequest`, `Guardian`,
  `GuardianAnswerAuthorizer`, `Approver` at `:76-81`) and `internal/sandboxguardian/guardian.go`
  (`Transport.Decide` `:182`, `Answer` `:365`; owner + exact parent-session
  gate; `GuardianKind = approval.KindGuardian` = `"sandbox.guardian"`
  `internal/approval/approval.go:65`; answer route
  `internal/harnessapi/decisions.go:403-448`).
- Host execution lives in `internal/sandbox/hostexec.go` (`os/exec` owner):
  `buildHostCommands` (`:47`), `runHostCommand` (`:77`), argv path translation
  (`:132-430`), `hostCommandEnv` (`:506-546`, sanitized PATH/HOME/TMPDIR,
  loader variables stripped), `runHostProcess` (`:557-580`) with
  `configureProcessGroup` (`hostproc_unix.go:14`), and `srv.audit`
  (`internal/sandbox/service.go:460-476`).
- Deployment config: `cmd/keel/serve.go:1306-1312` passes
  `KEEL_SANDBOX_HOST_ROOTS` (`sandboxHostRoots`), `KEEL_SANDBOX_HOST_PATH`
  (`sandboxHostPathDirs`, default process `PATH`), `KEEL_SANDBOX_HOST_COMMANDS`
  (`sandboxHostCommandNames`, default `browser,git`) from
  `cmd/keel/sandbox_tool.go:267-330`. These only affect `sandbox run` / the
  `sandbox` tool (`POST /v1/sandboxes/{ref}/runs`, `internal/accessgate/matrix.go:399`),
  never session `bash`.

### 1.3 The permission model is allow-only with no rule payload

- `internal/access/grants.go:13-15`: "Grant is one (permission key, scope) pair.
  There is no deny grant and no negative scope; a grant only adds authority".
  `EffectiveGrants` (`:95-130`) unions direct + group grants, widest scope wins.
  `internal/access/authorize.go:80-148` evaluates key → grant → optional
  resource relation. There is no rule/pattern/session payload on a grant and no
  default-deny-with-exceptions semantics beyond "key absent".
- `shell.exec` is a single resource-scoped key (`keys.go:130`, `RelationEditor`,
  `resourceScopes`, `keys.go:408`), mapped only by `bash run/jobs`
  (`internal/toolsurface/permissions.go:86-87`, `internal/botteam/coherence.go:45-46`);
  `web/src/data/permission-catalog.ts:123` displays it as "执行命令".
  `internal/access/keys_test.go:111-122` pins the exact catalog size and demands
  `keys.go` + `permission-catalog.ts` + TUI catalog update together.
- Built-in groups (`internal/access/builtin.go:67-73,121`) grant `shell.exec` in
  `bot-operator`/`tenant-admin` (via `allKeysAt`), and the OwnerBot seed grants
  every tenant-scope key (`cmd/keel/owner_bot.go:66-77,311`). OwnerBot
  `create_bot`/`update_bot` derive keys from tools (`cmd/keel/owner_tool.go:1167-1226`)
  and `permissions` is currently only a key list (`internal/toolsurface/owner.go:82`).
- Storage: `permission_grants`, `permission_groups`,
  `permission_group_grants` in `internal/store/schema.sql:1717-1788`; no policy
  table. SQLite migrations are versioned in
  `internal/store/sqliteadapter/schema.go:89-110` (tenant v31 current) and
  PG runs `schema.sql` (`internal/store/store.go:422-500`).
- Existing identity hierarchy: `SessionOwnership{TenantID, SessionID, BotID,
  AccountID, CreatedByAccountID, TeamBotID}` (`internal/store/session_ownership.go:33-46`);
  Bot → Account through Profile; session sub-agent parent edges
  (`subagent_parent_session_id`), and `CreateSpawnedSession`
  (`session_ownership.go:249-304`) lets delegated sessions belong to member
  Bots.
- `hydrate` `internal/sandbox` spec direction: #159 says the `root` sandbox
  is the host view created explicitly; the current `keel-sandbox` delta says
  "A generic real-process or network host shell MUST be a separate decision"
  (`openspec/changes/keel-sandbox/specs/sandbox/spec.md:197`) — this change is
  that decision for session bash.

## 2. Owner ruling and requirements mapped

From #599 comment `8012351918` and #621:

1. Default open: a session `bash` may run host executables (e.g. `node`, `git`)
   by default; OwnerBot creates child agents that are free.
2. Openness is governed by the permission system, which must express:
   - **all-open**: default open, no blacklist;
   - **custom blacklist**: default open + selected executable names/patterns blocked;
   - **custom whitelist**: only selected executables, with alias mapping;
   - **guardian**: authentication on selected commands (same semantics as #159:
     parent Bot decision, audited).
3. "如果做不到，说明是权限系统的数据结构设计有问题，需要破坏性升级" — the
   design therefore accepts a breaking schema/permission-structure upgrade
   (alpha zero-compat, no shim).
4. `sudo` temporary elevation (5–10 min, Bot owner takes over) is explicitly
   deferred: not designed here; no grey-list mid-run prompt.
5. #159 `root` sandbox default-maps the host: this change resolves the
   "generic real-process host shell MUST be a separate decision" clause for the
   session shell and writes the spec delta explicitly.

## 3. Data model: the breaking permission-structure upgrade

### 3.1 Why the current model cannot represent the ruling

`Grant{Key, Scope}` carries no policy payload. The three modes differ in their
**default** (`default=allow` vs `default=deny`) and in rule mode (`allow` /
`deny` / `guardian`) plus name/pattern/alias/executable; none of these is a
scope, a key, or a resource relation. Encoding them as more keys or grant
scopes would produce an unbounded key vocabulary, lose the deny semantics the
invariant forbids, and leave the evaluator unable to answer "may command X run
in this session?" from a session's effective grants. The policy needs its own
first-class document and evaluator — the structural upgrade Owner demanded.

### 3.2 New permission data structure: `PermissionPolicy`

One typed document, matching the sandbox capability's existing `CommandPolicy`
semantics (`internal/sandbox/definition.go:93-99`) so there is one rule
language:

```text
PermissionPolicy {
  id            uuid
  tenantID      uuid
  subject       { kind: tenant|account|bot|session, id: string|uuid }
  kind          "shell.host_exec"
  default       "allow" | "deny"          // default allow = all-open; deny = whitelist unless allowed
  rules[]       { mode: "allow"|"deny"|"guardian",
                  name?: "node",            // exact command name (token grammar)
                  pattern?: "vite*",        // bounded glob on basename (no '/', max 64 chars)
                  alias?: "g",              // allowed on allow rules only; deny/guardian alias refused (definition.go:948-952)
                  executable?: absolute host path or basename/root-relative selector // mapping for a named rule (name required); the stored value is the canonical absolute path, the tenant-facing view projects it to a root-relative display selector (basename for direct-under-root, sub/tool for nested)
                }
  revision, createdBy, updatedBy, updatedReason, createdAt, updatedAt
}
```

Schema columns: `permission_policies(tenant_id, policy_id, subject_kind,
subject_id, kind, policy jsonb, revision, created_at, updated_at, created_by,
updated_by, updated_reason)` with a unique key `(tenant_id, subject_kind,
subject_id, kind)`. Both PG and SQLite carry the table; SQLite tenant schema
bumps to **v32** with a new `schema_v32.go` (PG `schema.sql` adds the table and
the table name MUST be added to `rlsTenantTables` in `internal/store/rls.go:66-125`,
where `permission_grants`/`permission_group_grants` sit at `:121-124`, so PG RLS
applies to it; the same row-level policy as `permission_grants`). No data migration from old env vars or
grants: absence of a policy row means the deployment default (all-open) at
every scope, and the old sandbox env-configured behavior is not copied.

Rules constraints:

- `default` must be `allow` or `deny`.
- `mode` must be `allow`, `deny` or `guardian`.
- at least one of `name` or `pattern` is present; `name`/`pattern`
  are validated by `^[a-z][a-z0-9._-]{0,63}$`/bounded glob; `executable` is a
  mapping and requires an exact `name` (an executable-only rule is refused, so
  it can never silently fall through to the policy default); `alias` is allowed
  only on `allow` (never on `deny` or `guardian`, matching
  `internal/sandbox/definition.go:948-952` and the pinned test
  `internal/sandbox/definition_test.go:43-55`; a guardian alias would be a
  second name the interception could miss) and must be a valid command token
  not already used; `executable` must be an absolute path or a basename/relative
  selector resolved by the shared `hostcmd.Resolver.ResolveExecutableSelector`
  inside the configured `HostExecutableRoot`s (regular, executable, canonical,
  outside `ForbiddenRoots`); a relative selector MUST match exactly one
  canonical binary across the roots (ambiguous → typed `executable_ambiguous`
  refusal; no roots configured → typed `executable_no_roots` for any selector;
  the same binary reachable through two roots is one match), so the root-relative
  display selector the tenant-facing view publishes round-trips back through a
  write: direct-under-root binaries by basename (`node`), nested binaries by
  their root-relative subpath (`sub/tool`); a selector ambiguous across roots is
  refused typed and still needs an absolute path (same checks as
  `Catalog.ResolveExecutable`, `definition.go:709-721`).
- a `guardian` rule MUST be declared only on a `bot`, `account` or `session`
  policy subject; a tenant-subject guardian rule is refused as invalid (no
  concrete declaring authority for the parent decision — see §4.5).
- a deny rule removes a name/pattern; a guardian rule keeps the command in view
  and intercepts every invocation; allow keeps it; unmatched uses `default`.
- Precedence for one command: `deny` > `guardian` > `allow` > `default`;
  matching is exact name, alias resolves to target before matching, pattern is
  shell-glob over the command basename. This is the same precedence and alias
  rule as `sandbox/rules.go` and `sandbox/definition.go:commandView`.

### 3.3 Scopes and inheritance

Subject kinds: `tenant`, `account`, `bot`, `session`. A subject chain is
`session → bot → account → tenant`. For one command, each scope that has a
policy decides by its matching rule mode (deny > guardian > allow) or, when no
rule matches, by its `default`; the effective decision is the strictest across
those scope decisions (deny > guardian > allow). The deployment default is
**all-open** (`default: allow`, zero rules) only when no scope has a policy —
Owner's "默认开放".
This mirrors the existing host-protection inheritance pattern
(`internal/sandbox/protection.go:protectionsFromDefinitions`): derived at
runtime from the live declarations, not copied into child rows, so a change
applies to descendants on the next command without a stale copy. Narrowing is
live for execution: a deny/guardian rule that appears after session build
refuses the next command. Resolution truth (`command -v`, `type`, `which`) and
the session command view (which host names are registered as wrappers) are
fixed at build time from the build-time chain: a newly denied host name still
resolves as present until the next session build, and a loosening that adds a
name the build-time view never contained likewise takes effect at the next
session build. Rules for names already in the view still update for execution
live. A denied virtual/builtin name (`ls`, `jobs`) keeps shell-name truth in
`command -v`/`type` (`ls` resolves nonzero as a command, `jobs` as a builtin),
while execution and `which` refuse it. Resolution truthfulness is enforced on
the command stub stat inside the resolution builtin's own call frames, by
recognizing the gbash virtual command stub file itself (its stub signature read
from the live session filesystem) rather than matching a static list of PATH
directories: gbash installs command stubs at session init for its base PATH
(`/usr/bin:/bin` by default, always present), again for each `Exec`'s PATH
(including nested `bash -c`/`env CMD` subexec and relative, root-normalized or
accumulated spellings), so every layout gbash performs is covered. The probe runs
under a short bounded timeout: it stats first and opens only executable regular
files, re-validates the opened handle's mode, and cuts off the read on timeout,
so even a concurrent rename that swaps the path to a FIFO or device between
stat and open/read cannot block resolution (on timeout it reports false/not a
stub and gbash's own resolution proceeds). A real non-stub-content
workspace file named like a denied command (for example a script with a
shebang) stays visible; a file whose first line is the gbash stub signature for
its basename and which is executable is a virtual command stub to gbash itself
and is refused and audited like any registry stub (gbash's own lookup requires
the executable bit and the first-line signature, and the probe matches that);
a non-executable forged file, a shebang script, a signature on a later line or
a mismatched basename stays visible; a non-stub path such as `/tmp/<name>` is
not refused. Accepted limitation: a model can overwrite a stub with a script
(`printf '#!/bin/sh\necho fake\n' > /usr/bin/vite; chmod +x /usr/bin/vite`);
`command -v vite` then reports `/usr/bin/vite` with status 0 and no audit
(overwritten stubs no longer match the content signature) and gbash runs the
model's own script through its shell interpreter — not a host-exec bypass (the
host execution gate separately refuses a host binary). Each denied target audits
once per query (a multi-target query audits each denied target once; a bare
token looked up through repeated PATH directories is one audit, two tokens with
the same basename audit separately, an absolute slash-path token is one
concrete stub path, and a relative slash-path token is credited in AllowPath
when the refused stub path matches its relative suffix, so a cwd-relative token
audits once). `hash <denied-name>` is an accepted limitation: it records the denied
host name as present and a bare `hash` lists the sandbox stub path
(`/usr/bin/<name>` or another stub directory gbash laid out) — the sandbox path
only, never a host path — while executing that name and `command -v` remain
refused (`hash` is not a resolution-form builtin in the stub check). PATH
entries are interpreted in the sandbox's POSIX namespace (`:`-separated,
normalized against `/`), which matches gbash's shell lookup on POSIX; on the
unsupported Windows platform host execution is typed-unsupported and the path
check follows gbash's own lookup.

For `create_bot`, `cmd/keel/owner_tool.go:895-928` creates a fresh independent
Bot account, Profile and Bot; there is no account-level creator chain to
inherit from. The real semantics are therefore: (a) an omitted policy means the
new Bot/account has no policy row and its session inherits the tenant default
(all-open — the OwnerBot's created child agents are free by default); (b) the
creator MAY pass an explicit bot-scope policy with the create/update request,
validated against the caller's own effective executable policy (a creator whose
effective policy denies `node` cannot grant the child a policy that allows
`node`), audited with the bot id and actor. No automatic copy from the creating
Bot/account is performed, and no creator-chain schema is added. An explicit
narrower policy is the customization path; `update_bot` edits the bot-scope
row under the same authority rule plus loosening consent.

### 3.4 Relationship to `shell.exec`

- `shell.exec` **stays** the gate that decides whether the `bash` tool may
  execute at all (session resource, `keys.go:408`). It does **not** decide which
  host executable. All three modes require `shell.exec` to run a command;
  a policy can only narrow the executable view.
- New key `shell.exec.policy` (tenant-level, `RelationNone`, `tenantScopes`)
  authorizes reading and writing policy documents (HTTP/CLI/OwnerBot). It is
  distinct from `shell.exec` so a principal can run shells without editing the
  policy, and a policy admin does not gain shell execution. `tenant-admin` holds
  it via `allKeysAt`; `bot-operator` does not (same rationale as
  `sandbox.manage`: the operator preset omits the management key, `internal/access/builtin.go:75-135`; `shell.exec` is in `bot-operator` at `:121` and `sandbox.*` is only in `tenant-admin` via `allKeysAt`, `:71-74`). `ownerTenantPermissions`
  picks it up automatically (`owner_bot.go:66-77`).
- The permission structure change is **breaking** for the same reason a new key
  is: `Grant` remains allow-only for key authorization, and the policy document
  is the sanctioned way to express executable-level restrictions. The
  `identity-access` spec's "权限只做加法 / MUST NOT 支持显式 deny" requirement is
  amended to say it governs **permission-key grants**; a typed policy's `deny`
  rule is a resource-view rule, never a negative grant, and never grants a key.

### 3.5 Store and audit

- Store: `permission_policies` with tenant-scoped queries (PG + SQLite), an
  audit row per create/update/delete (`permission_policy.write`, actor,
  subject, before/after revision, reason).
- Runtime audit: `session.host_command` (command name, resolved executable
  identity, scope+rule that matched, exit, duration, canceled; `timed_out` is
  reserved and false at the command level — a foreground timeout moves the
  command to a background job, whose job/run row carries the timeout fact) and
  `session.host_exec_denied` (subject, rule, reason, mode) next to the existing
  `sandbox.host_command` / `sandbox.denied` (`internal/sandbox/service.go:460-476`).
  Guardian decisions for bash use the dedicated kind
  `bash.host_exec.guardian` added to the `approval.IsApprovalKind` family
  (`internal/approval/approval.go:67-71`) so provenance recording works and the
  shared answer route can dispatch by kind; `approval.Mode` MUST map
  `bash.host_exec.guardian` to `ModeConfirm` exactly like `KindGuardian`
  (`internal/approval/approval.go:182-187`, whose check is currently
  `kind == KindGuardian` and must accept both guardian kinds); the existing
  `sandbox.guardian` (`internal/approval/approval.go:65`) stays unchanged for
  the sandbox path.
- Absolute host paths are never published to tenant surfaces; the resolved
  executable identity is logged as basename+scope, host paths only in operator
  logs (same redaction rule as the sandbox plane). Every tenant-facing policy
  surface projects absolute host paths to root-relative executable display
  selectors (basename for direct-under-root, `sub/tool` for nested; never a root
  name): the policy view (HTTP GET/list/PUT, CLI JSON/human, OwnerBot `hostExec`
  view), refusal bodies
  and approval prompts, refusal audit details, the embedded `decision` document
  in a loosening refusal (HTTP PUT/DELETE and OwnerBot, via
  `policyconsent.DecisionView`), 400 validation error bodies, and the audit
  ledger read (including legacy rows an older build wrote with raw paths).

## 4. One evaluator, two consumers

### 4.1 Package split (dependency direction)

New pure package `internal/execpolicy` holds the rule language and evaluator:
`RuleMode`, `Rule`, `Policy`, `Effective(policies, commandName)` with alias
resolution, glob matching, precedence, and validation. It imports only stdlib
(no gbash, no store, no sandbox), so both `internal/sandbox` and
`internal/bashbridge`/`cmd/keel` can use it without violating
`internal/architecture` boundaries.

`internal/sandbox` delegates its command policy decisions to
`internal/execpolicy` (definition validation, `commandView`/`builtinView`/
`commandAliases`/`hostExecutables`/`guardianCommands` and `execPolicy.AllowCommand`
produce the same view/decisions as today). **No second rule engine**: sandbox
`CommandPolicy` becomes a thin conversion `CommandPolicy -> execpolicy.Policy`.
The shared validation covers modes, precedence, alias (allowed only on `allow`,
refused on deny and guardian per `internal/sandbox/definition.go:948-952`),
pattern/name grammar, `executable` containment, and "`default:"deny"` needs at
least one non-deny rule" (`definition.go:880-890`). Sandbox definitions keep
`DefaultAllowAcknowledged` (`definition.go:891-897`) as a sandbox-only guard
for the virtual registry view; the session policy has no acknowledgement gate
because default-open is the Owner ruling and it governs host binaries, not the
virtual registry. A "no host executables" session policy is expressed as
`{default:"allow", rules:[{mode:"deny", pattern:"*"}]}`. The existing sandbox
tests (`internal/sandbox/definition_test.go`,
`security_test.go`, `hostcap*_test.go`) must stay green unchanged, proving
semantic equivalence.

### 4.2 Host executable resolution and PATH

`internal/hostcmd` (new, the only `os/exec` owner besides the sandbox runner)
resolves a command basename to a host executable: search `HostExecutableRoots`
in PATH order, requiring a regular executable file; `EvalSymlinks` and refuse
forbidden roots (reuse `Catalog`'s `ResolveExecutable` logic, hoisted into
`internal/hostcmd` or a shared catalog; `Catalog` keeps its API and delegates).
The deployment root set is the **same** `HostExecutableRoots` +
`ForbiddenRoots` (`cmd/keel/sandbox_tool.go:282-330` / `serve.go:1306-1312`);
a session host command is never allowed to resolve an executable outside those
roots. `KEEL_BASH_HOST_*` env vars are deliberately **not** introduced (Owner:
governed by the permission system, not env vars). A deployment that wants no
host executables at all sets a tenant policy `{default:"allow", rules:[{mode:"deny", pattern:"*"}]}`
(the sandbox `validateCommands` rule at `definition.go:880-890` requires a
`default:"deny"` policy to carry at least one non-deny rule, and the shared
validator keeps that rule); no separate enable switch.

### 4.3 Command visibility and precedence in the session

The session registry (`internal/bashbridge/sandbox.go:296`) keeps the full
gbash default registry, the bridge commands (`jobs/ps/nohup`), the
`keel-bash-modules` slice 1b injected `keel` command, and host-exec wrappers
for the resolved host PATH. Precedence:

1. gbash registry command of the same name (virtual shell commands are
   deterministic and exist for every session);
2. keel-injected commands (`jobs/ps/nohup`, `keel`);
3. a host executable wrapper resolved from the host executable roots.

The command view names host executables as `hostExecutableNames(candidateNames,
hostRoots)` — the union of the resolvable names in the host roots that the
effective policy does **not** remove with a deny rule (blacklist) or only keeps
with an allow whitelist. This view constrains only what the session policy
directly resolves and launches; an allowed interpreter (`sh -c`, `node -e`) can
spawn child processes or open paths outside any rule — the residual boundary is
stated in §6. Refusal remains structural (`hooks.Policy` →
`policy.denied` trace → `PolicyDenial`, `internal/bashbridge/sandbox.go:388-405`),
never stderr text. The shell's `command -v` must stay truthful: `commandView` is
computed from the rules, as `sandbox/definition.go:1056-1059` does.

Gateway vs wrappers: `internal/bashbridge` MUST NOT import `internal/hostcmd`
(even transitively) because `internal/architecture/bashbridge_boundary_test.go:17-30`
forbids `os/exec` anywhere in the bridge's dependency graph. Following the
sandbox precedent (`internal/sandbox/runner.go:206-214` builds host wrappers and
injects them as `SessionOptions.Commands`), the assembly layer (`cmd/keel/serve.go`
and `internal/jobqueue` via the session builder) constructs the
`bashbridge.Command` wrappers from a host-exec runner provided to the assembly
layer and injects them through `SessionOptions.Commands`; `bashbridge` only
calls the opaque `Command.Run` closure. The hard-policy hook still sees every
`AllowCommand` call before execution, and host process ownership stays in
`internal/hostcmd` (plus the sandbox runner's existing `hostexec.go`).

### 4.4 Session workspace and host process boundary

A session `bash` writes to the layerfs workspace (`/workspace`), not a host
directory. A host executable invoked inside session bash runs as a real host
process under the **keel process identity**; it cannot naturally see the
layerfs workspace. `internal/hostcmd` therefore materializes the session
workspace into a **short-lived host root** for the duration of the command
(`os.MkdirTemp`, seeded from `gbashfs.Workspace.Snapshot()`,
`internal/layerfs/gbashfs/workspace.go:585`; read-only copy or writable copy
plus diff-back): the child cwd is the materialized `/workspace`, and after the
process ends, changes are reconciled back through the layerfs workspace
write-through (`Seed`/`WriteFile`/`RemoveFile`, `workspace.go:610-700`) so a
following gbash command and the session `fs.capture` see the writes, and the
temp root is removed (GBASH-CONTRACT §4.2's "short-lived temp roots" rule;
temp root cleanup is bounded and fails closed on clean-up errors as a typed
`workspace_materialize_failed`).
- Path strategy: materialize only `/workspace` (not `/`), mirroring the
  workspace mount. A command that opens an absolute host path outside the
  materialized root is subject to the OS permissions of the keel user, not to
  file rules; this boundary is stated honestly in §7.
- Output and timeout: bounded capture (existing bridge capture limits) and
  total byte volume; a foreground tool timeout MUST NOT kill the host process —
  it moves to a background job and keeps running (the existing bash contract,
  `internal/jobqueue/manager.go:9-13,421-424`; `shellRun` timeout semantics in
  `internal/harnessext/shell.go:173-190`). Only cancellation/explicit kill
  terminates the process group (`internal/hostcmd` unix `Setpgid` + kill
  `-pid`, adapted from `internal/sandbox/hostproc_unix.go`:14-22); cancellation
  maps to exit 130; output over the blob/capture bound is truncated and
  flagged, never used to kill the process. The host process inherits its job's
  context, so a timed-out foreground command continues in the job's goroutine
  and its materialized directory lives until that job settles.
- Environment: constructed, never inherited: `PATH` = host executable roots,
  `HOME`/`TMPDIR` = throwaway scratch, shell/loader variables stripped
  (`LD_*`, `DYLD_*`, `BASH_ENV`, `SHELLOPTS`, ...), reusing
  `internal/sandbox/hostexec.go:506-546`'s `hostEnvBlocked` rules. Session
  `bash` env is still the `shellEnvAllowlist` surface (`harnessext/shell.go:189-200`).

### 4.5 Guardian for session host commands

A `guardian` policy rule intercepts before the host process starts, using the
existing decision chain semantics of #159:
- request opens a durable decision on the owning (parent) session, Allow/Deny
  options, reason, deadline (default 5000 ms, bounded 50..60000, same limits as
  `definition.go:185-196`); missing answer, transport or session denies
  (`guardian_timeout` / `guardian_unavailable`); answer after deadline is stale;
  free text without Allow denies;
- declaring authority, matched to what the schema actually records: the policy
  row carries `subject {kind, id}` plus `created_by`/`updated_by` account id
  (no "declaring owner" field beyond that); a **bot-scope** rule is answered by
  the bot's owning principal in the highest parent-chain session owned by that
  bot/account; an **account-scope** rule by that account's principal in the
  highest parent-chain session; a **session-scope** rule by the session's
  Bot/account principal in the exact bound parent session. A **tenant-scope**
  guardian rule is refused at write (no single declaring owner exists across
  tenants); the shared pending/answer authorizer is one new seam used by both
  the sandbox guardian and the bash host-exec guardian, extending the existing
  `GuardianAnswers` hook (`internal/harnessapi/decisions.go:403-448`) so the
  answer route resolves authority by the pending request's kind+scope instead
  of routing every `approval.KindGuardian` to `sandboxService`. The sandbox
  path keeps its existing owner rule unchanged; the bash path binds the
  declaring subject derived from the request's policy scope.
- answers go through the session decision HTTP route and a new `bash`
  `decide` action (`run | jobs | checkpoint | decide`) so a parent Bot answers
  from its own tool surface; wiring is: closed action table
  `internal/toolsurface/bash.go:33`, permission row
  `{Tool: Bash, Action: ActionDecide, Key: access.KeyShellExec}` in
  `internal/toolsurface/permissions.go` (next to `:86-87`), the mirror row in
  `internal/botteam/coherence.go` (pinned by `coherence_test.go`), dispatch in
  `internal/harnessext/shell.go` (`shellInvoke` `:135-160` gains a `decide`
  branch backed by the guardian answer transport; schema/description updated),
  and a tool-surface delta; `approval.Mode("bash.host_exec.guardian")` MUST
  return `ModeConfirm` (`internal/approval/approval.go:182-187`). The existing
  `sandbox decide` action stays unchanged for sandbox requests.
- Only the owner principal in the exact parent session may answer; the HTTP
  `session.write` gate alone is not enough (existing `GuardianAnswers`
  `internal/harnessapi/decisions.go:452-460` pattern is reused).
- A session-less run cannot ask: `guardian_unavailable`; never auto-allow.
- All decisions are audited with request, rule, resolved command, decision,
  decider, deadline.

### 4.6 Jobs, timeouts and background execution

`jobqueue.Manager` builds sessions at `manager.go:464` (`runSync`) and `:645`
(`runJob`) with `m.bridge.NewSession(flushCtx)`. Both paths must build the
session with `NewSessionWithOptions` and the same policy/command view computed
for the **session principal** (not only for the immediate tool-call context);
background jobs carry the session identity and outlive the run, so the policy
is evaluated at session build and re-evaluated at every command start through
the hooks. The `keel-bash-modules` slice 1b per-session extra-command seam is
shared: the per-session build (`jobqueue.Options` session builder producing
one `bashbridge.SessionOptions`) carries `Commands` (jobs + `keel` + host
wrappers; the `ExtraCommands` seam shared with slice 1b),
`AllowedCommands` (virtual + injected + host view), `Policy` (host-exec hook)
and `CommandAliases`; both slices consume it and MUST NOT add a second session
construction path.

### 4.7 Composition with the sandbox capability

- `internal/sandbox` keeps its definitions, file rules, mounts and root
  template unchanged; only its command policy evaluation delegates to
  `internal/execpolicy`. A sandbox device view is not a session shell and this
  change does not make a sandbox mount into session `/workspace`.
- The session shell becomes the "generic real-process host shell" whose
  resolution was previously reserved as a separate decision; its `executable`
  roots and forbidden roots are the same deployment catalog. A command mapped
  in a sandbox definition and a host command in session bash share the
  executable resolver, env sanitizer, process-group kill and audit vocabulary.
- `keel-sandbox`'s host-protection relation (`internal/sandbox/protection.go`)
  governs sandbox file rules only; session bash has no sandbox host mounts, so
  its file view stays the layerfs workspace and its host reach is the
  executable+workspace boundary in §4.4 (stated, not implied).
- `root` sandbox: still created explicitly, still read-only `HostRoots`; this
  change does not alter root creation. It does make #159's direction coherent:
  the session shell now runs host binaries under the same allowlist, so a root
  sandbox is a device view (files/commands) rather than the only route to host
  executables.

## 5. Permission-model changes in detail

### 5.1 `internal/access`

- Keep `Grants`, `Grant`, scopes, `CanGrant`, `Authorizer` untouched for
  key→scope authorization.
- Add `KeyShellExecPolicy = "shell.exec.policy"` (RiskHigh, `RelationNone`,
  `tenantScopes`) to `keyCatalog` (`keys.go:408` area), the web display catalog,
  and the catalog-size pin test (`keys_test.go:111-122`).
- Add `internal/access/policy.go` (or a small `PolicyStore` seam) defining
  `PolicySubject`, `PermissionPolicy`, validation, and a `LoadEffectivePolicies`
  function that takes a `PolicySource` and resolves a command's effective
  decision for a chain (`session → bot → account → tenant → default`).
  `Authorizer` remains the key-authority engine; policy evaluation is a separate
  pure function invoked by the bash session builder and execution hook.
- Document explicitly in the `identity-access` spec: "权限只做加法" governs
  grants; `PermissionPolicy` is a typed executable-view policy (default open,
  deny/allow/guardian rules), not a negative grant; a `deny` rule never revokes
  a key grant beyond the executable view.

### 5.2 HTTP and CLI surface

- `GET /v1/permission-policies?subjectKind=&subjectId=&kind=` and
  `GET /v1/permission-policies/{id}` require `shell.exec.policy` (or
  `permission.read`? — recommended: `shell.exec.policy` for read and write; the
  route matrix adds both rows and the endpoint catalog).
- `PUT /v1/permission-policies` (upsert by subject+kind) and
  `DELETE /v1/permission-policies/{id}` require `shell.exec.policy`;
  a request body includes `{subject:{kind,id}, kind:"shell.host_exec",
  default, rules[], requestId?}`; validation reuses `execpolicy.Validate`.
  A rule `executable` accepts the absolute path or the root-relative display
  selector the tenant-facing GET projects to (basename for direct-under-root,
  `sub/tool` for nested), resolved uniquely inside the configured host
  executable roots (`executable_ambiguous` / `executable_no_roots` as typed 400
  validation reasons), so the GET document (and `keel permission policy show
  --json` / OwnerBot `hostExec` view) can be written back unchanged unless the
  same relative selector exists in more than one root (cross-root ambiguity is
  the documented limit; an absolute path is required there).
- Loosening baseline is precise: compare the subject's effective chain before
  vs after the write (the subject's row replaced by the candidate), over every
  executable name resolvable in the host roots; a name whose decision becomes
  strictly less restrictive (deny > guardian > allow) makes the write a
  loosening. That needs an operator consent handle (reusing the sandbox
  loosening pattern `internal/sandbox/loosening.go` and `Approver`, which is
  declared at `internal/sandbox/guardian.go:76-81`); a self-minted token is
  refused; refusal/approval is audited. Tightening is direct; deleting a policy
  row is a loosening only when it widens at least one name, otherwise neutral.
- CLI: `keel permission policy list|show|set|delete` (operator host, HTTP
  client) and the agent `keel` command subcommand when slice 1b/3 are present;
  keep the closed dispatcher table in `internal/modulecli`.
- OwnerBot tool: `create_bot`/`update_bot` accept an optional `hostExec`
  policy object (omitted = no bot-scope row, inherits tenant default all-open;
  see §3.3). A requested policy MUST be narrower-or-equal than the caller's own
  effective policy per executable name (a `default:"allow"` child is refused
  when the caller's effective policy denies any host name; an explicit
  `default:"deny"` + allow list is accepted only for names the caller can run);
  audit records the policy write with actor, bot id and revision. `update_bot`
  follows the same authority rule plus loosening consent.

### 5.3 Configuration surface and UI (S4)

- Settings → 部署与诊断 → a new `host-exec` section (or under the existing
  `devices` section's sandbox tab): list policies by subject, edit default +
  rules, show the effective view for a Bot/session, five states (loading,
  empty, error, permission face, success), capability gate `can("shell.exec.policy")`.
  Use shadcn + solid-glass tokens; no custom-styled imitation widgets.
- Show the honest boundary text: "host binaries run as the keel process user;
  file rules do not confine their syscalls; OS-level isolation is a separate
  hardening".
- Locales zh-CN/en parity; UI evidence at 1440/1280/1024/768/390 light/dark.

## 6. Security boundaries (stated honestly)

1. **Host process identity.** A host executable runs as the keel process user
   (same UID/GID); the session policy constrains **which executable** may start
   and its environment, not the process's syscalls. A permitted interpreter
   (`node -e`, `python -c`, `sh -c`) can read any host path the keel process
   can read. This is a capability grant, not an OS sandbox. It is the same
   boundary stated for mapped sandbox commands (`keel-sandbox` design §3.1)
   and `docs/GBASH-CONTRACT.md` §4.3.
2. **File rules do not constrain syscalls.** The sandbox file policy and the
   layerfs file rules constrain gbash's view and the translated argv/cwd of
   mapped sandbox commands; they do not intercept host binary syscalls. Session
   host-exec inherits this statement; file isolation is the layerfs workspace
   plus the host executable allowlist's trust.
3. **Root sandbox mapping.** `root` remains an explicit read-only host device
   view; `/` is never mapped; the session shell never mounts `/`. The host
   executable roots are the deployment's allowlist for every executable the
   session policy directly resolves or launches; a rule `executable` must still
   be inside the roots. **Residual boundary:** an allowed interpreter
   (`sh -c`, `node -e`) can spawn child processes or open paths outside the
   roots and outside deny/guardian rules; the policy cannot constrain those
   subprocesses, and OS-level containment is a separate hardening item.
4. **Default open means executable view open, not host file open.** Session
   bash's file view remains its layerfs workspace; host file reach occurs only
   inside a host process's own syscalls, which is the explicit boundary of this
   decision and must be documented in release notes.
5. **Guardian fail-closed.** Unwired transport, missing parent session,
   timeout, stale answer or unauthorized decider is a denial; an allow is never
   inferred.
6. **Policy loosening consent.** A policy write that makes any executable
   name's effective decision strictly looser across the subject's before/after
   chain requires an operator-bound consent handle; a model cannot
   self-elevate; every refusal/approval is audited.
7. **Audit redaction.** Tenant-facing audit/log projections never include
   absolute host paths or ENV values; only command basename, subject scope,
   rule identity, decision and result. Operator logs may include the host path
   with the sandbox convention.
8. **Windows/js.** Host executables are typed `unsupported` there (same
   `HostCommandsSupported` gate, `definition.go:418-427`); the virtual shell
   remains available.
9. **`shell.exec` still required.** A policy without `shell.exec` cannot run
   bash at all; `shell.exec.policy` alone does not run a command.
10. **Runs as keel identity, not contained.** The host process shares the keel
    UID/GID; a permitted binary's syscalls are unconstrained (same boundary as
    `internal/sandbox/hostexec.go` mapped commands); no `sudo`/temporary
    elevation exists in this change.

## 7. Slice plan and merge order

Each slice is an independent PR with its own evidence directory under
`openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/` and the
`tasks.md` checkboxes remain unchecked until the evidence exists.

- **S1 — permission model and evaluator** (breaking schema + shared evaluator):
  - `internal/execpolicy` new package; hoist sandbox command rule language into
    it and make `internal/sandbox` delegate (semantic equivalence tests).
  - `internal/access`: `shell.exec.policy` key + `PermissionPolicy` validation +
    effective-chain evaluator + catalog pins/tests.
  - Store: `permission_policies` PG + SQLite v32 + RLS/tenant guard + store API
    + PG/SQLite parity tests.
  - No runtime behavior change yet in session bash (the virtual shell remains
    default until S2); the evaluator is unit-tested.
- **S2 — default-open wiring, enforcement, guardian, audit**:
  - `internal/hostcmd` package: resolver, env, process-group kill, workspace
    materialization, bounded output, audit.
  - `bashbridge`/`jobqueue`: `ExtraCommands` seam shared with `keel-bash-modules`
    slice 1b; `NewSessionWithOptions` session build carrying policy + host view;
    structured denial channel; host wrappers built in the assembly layer
    (`serve.go` / `jobqueue` session builder) from a host-exec runner and
    injected as `SessionOptions.Commands`, so `bashbridge` never imports
    `internal/hostcmd` or `os/exec` (architecture test `:17-30`).
  - default install: host executable view open by default under the deployment
    host executable roots; gbash/injected commands precedence; blacklist /
    whitelist / guardian evaluator at `AllowCommand` and `AllowBuiltin`;
    `session.host_command` / `session.host_exec_denied` audit; guardian prompt
    via the existing decision chain; `bash` `decide` action.
  - direct `server` wiring in `serve.go` (catalog roots reused; no new env
    vars); acceptance tests per the Owner ruling.
  - **This slice changes default behavior**: once merged, a session bash runs
    host executables from the deployment roots by default, including `node` and
    `git` when those binaries are present. Keel does not install or guarantee
    them. Before merge it must have A-security review sign-off and release-note
    text.
- **S3 — configuration surface**:
  - HTTP policy routes (`GET/PUT/DELETE`, consent for loosening, audit);
    accessgate matrix rows + endpoint catalog; `modulecli`/CLI
    `keel permission policy ...`; OwnerBot `create_bot`/`update_bot` optional
    policy; policy source in the session builder (per-session/account/bot/
    tenant inheritance, evaluated live per run); session-owned policy manual
    action (`bash {action:"decide"}` plus session decision route).
- **S4 — UI, docs, evidence and review**:
  - settings section (five states, capability gate, zh/en parity, light/dark
    at the standard viewports), `docs/GBASH-CONTRACT.md` amendment,
    deployment/security docs, release notes.
  - script-generated evidence bundle per slice (coverage bound to the real
    diff, `UNCOVERED=0`, `sourceDirtyAtCapture=[]`, codeCommit/base recorded,
    template `--check` PASS; backend/security tests are the main evidence, with
    command transcripts and refusal logs by code); independent A/B/C review
    (A security/red-team: host-exec bypasses, denial forging, path/alias
    escapes, guardian authority, policy loosening, env/loader injection, orphan
    processes; B functional/link: default open, blacklist, whitelist + alias,
    guardian pending/allow/deny/timeout/stale, inheritance, job background
    execution, sandbox equivalence; C operational/device: macOS/Linux/Windows
    unsupported, portability of materialized workspace, failure/cleanup,
    worktree/evidence hygiene). P0/P1 zero; P2 in backlog with destination.

Merge order and dependencies:
- S1 → S2 → S3 → S4 strictly; S1 is independently mergeable (pure refactor +
  schema) but its store migration is a breaking alpha schema version, so it
  lands as its own PR with PG/SQLite migration tests before S2.
- `keel-bash-modules` slice 1b (`ExtraCommands` seam; tasks 2.1-2.3) shares
  one session-construction seam with S2. Recommended order: land the seam and
  `keel` injection first (bash-modules 1b) or co-land in S2; whichever lands
  first owns the `ExtraCommands` + `SessionOptions` session-builder API and the
  other rebases onto it. No duplicate seam.
- `keel-task-workspace-link` depends on `keel-bash-modules` slice 3 (profile
  binding/run); this change does not touch that flow. Its workspace sandbox
  stays a device view; no conflict expected in `internal/sandbox` except the
  delegating evaluator import (S1 rebase).
- **Archive prerequisite (blocking for archive, not for implementation)**:
  `openspec/specs/sandbox/spec.md` does not exist on main; the `sandbox`
  capability is still an unarchived change (`keel-sandbox`). `openspec
  validate keel-bash-host-exec --strict` reports only INFO (exit 0), but
  `openspec archive keel-bash-host-exec` WILL refuse the `sandbox` MODIFIED
  until the target spec exists. Prerequisite: `keel-sandbox` MUST archive
  first (same dependency as `keel-bash-modules`' `sandbox` ADDED delta), and
  only then may this change's `sandbox` MODIFIED apply; alternatively, an
  implementation slice may move the requirement into a follow-up change once
  `keel-sandbox` is archived. `keel-sandbox`'s requirement at
  `openspec/changes/keel-sandbox/specs/sandbox/spec.md:195-197` is resolved by
  the context sentence in this change's `sandbox` delta; after keel-sandbox
  archives, the target name is the one in `openspec/specs/sandbox/spec.md` and
  this delta's MODIFIED resolves cleanly. Record this prerequisite in tasks
  5.2/0.x and in the archive checklist.

## 8. Open decisions (recommended defaults chosen; Owner input only if listed)

Owner already decided the direction (#599 8012351918): default open, permission
system governs, three modes + guardian, breaking upgrade allowed, sudo deferred.
The following are engineering choices with recommended defaults; they are listed
for review, not for re-asking the Owner.

1. **Guardian decision kind.** Recommended and chosen: a dedicated
   `bash.host_exec.guardian` kind added to `IsApprovalKind`
   (`internal/approval/approval.go:67-71`), with `approval.Mode` mapping it to
   `ModeConfirm` (`:182-187`), so provenance recording works and the shared
   answer authorizer dispatches by kind+scope; the existing `sandbox.guardian`
   stays for the sandbox path. Alternative: reuse
   `sandbox.guardian` + a scope discriminator (smaller diff, but every
   `KindGuardian` answer is currently routed to `sandboxService` at
   `internal/harnessapi/decisions.go:411` / `:433-436`, so the discriminator must be threaded
   through that route anyway).
2. **Policy `pattern` grammar.** Recommended: bounded shell-glob on the
   command basename (`*`, `?`, `[class]`, no `/`, max 64 chars, case-sensitive
   on POSIX); exact `name` rules take precedence over pattern rules only in the
   audit-named rule, the mode precedence is deny > guardian > allow regardless
   of specificity (same as `decideFile`). Alternative: regex (not recommended:
   catastrophic backtracking risk on an Agent path).
3. **Workspace materialization semantics.** Recommended: read-copy `/workspace`
   into a temp host dir before the process, diff-back changed/created/deleted
   paths to layerfs after exit, delete the temp dir; symlinks are refused (no
   host symlink escape from the materialized root). Alternative: bind-mount
   (not cross-platform, no layerfs write-through). This is the main S2 risk to
   prove with tests (large workspace, concurrent jobs, crash cleanup).
4. **Where the host executable list comes from.** Recommended: the deployment
   catalog's `HostExecutableRoots` (driven by `KEEL_SANDBOX_HOST_PATH`, default
   process PATH) with the same forbidden roots; no new env var. A policy
   `executable` rule is still subject to the catalog roots. This keeps one
   deployment allowlist for both planes and satisfies "not env-var configured
   openness" (the env controls *where binaries live*, not whether the policy is
   open). Alternative: a separate `KEEL_BASH_HOST_PATH` (rejected: Owner asked
   for the permission system, and two root lists would drift).
5. **Loosening consent scope.** Recommended: compare the subject's effective
   chain before vs after the write (subject row replaced by the candidate) over
   every resolvable executable name; any name whose decision becomes strictly
   less restrictive requires an operator approval bound to the change;
   tightening is direct under `shell.exec.policy`. Alternative: only
   tenant-default changes need consent. Default: match the sandbox loosening
   rule (`internal/sandbox/loosening.go`, `Approver` at
   `internal/sandbox/guardian.go:76-81`) for consistency.
6. **Policy read key.** Recommended: `shell.exec.policy` covers read+write;
   `permission.read` does not read executable policies (it is the key catalog
   view). Alternative: read under `shell.exec` (not recommended: a shell runner
   would see policy management). Default: `shell.exec.policy`.
7. **Session policy subject.** Recommended: `session` policy is an optional
   override (e.g. a delegated child session may be tightened); the session's
   Bot/account chain is the default authority; a removed session policy inherits
   again. No implicit per-session policy rows created on spawn (keeps the
   derived-inheritance simplicity of `protection.go`).

## 9. Test, evidence and gate expectations

- Unit/pure: `internal/execpolicy` table tests (all modes, precedence,
  glob/name/alias, inheritance chains, loosening detection); `internal/hostcmd`
  tests (resolver containment, symlink swap, env sanitization, process-group
  kill, workspace materialization diff-back, crash cleanup).
- Integration: `internal/bashbridge` session build + hook denial channel (no
  os/exec import; structural `policy.denied` only); `internal/jobqueue`
  foreground/background session policy; `internal/sandbox` equivalence suite
  unchanged; `internal/access` key catalog pins (keys.go + web catalog + TUI);
  `internal/store` PG and SQLite parity for `permission_policies` (v32
  migration, RLS/tenant guard, loosen-consent audit).
- Acceptance (S2): default install session `bash` runs a host binary from the
  host executable roots (`node -v`/`git --version` when present), virtual
  commands still work, `jobs`/`keel` precedence holds; blacklist denies
  `node`/`vite*` with structural denial and audit; whitelist allows only
  named + alias; guardian opens a parent-session decision, timeout denies,
  allow runs, audit names decider; a policy with `shell.exec` withheld cannot
  run; a sandbox `CommandPolicy` still behaves identically.
- Security tests: file-rule non-confinement statement verified (a permitted
  interpreter can read a host path outside workspace — asserted as documented
  boundary, not a hidden claim); forbidden root executable refused; swapped
  symlink refused at run time; guardian alias refused at policy write (same as
  `definition_test.go:43-55`); `PATH`/loader env injected via shell variables
  does not reach the host process; code-fenced refusal text cannot forge a
  structural denial.
- Evidence: per-slice script-generated bundle (`coverage.json`, `report.json`,
  `report.html`, transcripts under `evidence/<date>-<slice>/`); coverage bound
  to `git diff base..head`, `UNCOVERED=0`, `sourceDirtyAtCapture=[]`,
  `codeCommit`/`base` recorded; `s3-evidence-template --check` PASS on each
  final slice head; evidence excluded from changed-files coverage per its own
  definition. Because this change is backend/security, tests (unit, integration,
  acceptance transcripts, security cases) are the primary evidence; UI evidence
  (S4) adds the settings screen at 1440/1280/1024/768/390 × light/dark with
  five-state assertions.
- Gates per slice: `gofmt -l .` empty, `go vet ./...`, `go test -race -p 1`
  touched packages; `go test ./internal/architecture/...` (bashbridge
  boundary + layer direction); `openspec validate keel-bash-host-exec --strict`;
  `git diff --check`; `node site/scripts/check-citations.mjs`; no orphan
  processes/daemons left by tests (explicit cleanup evidence); frontend checks
  (S4): `nsh check`, `nsh test --target tui`/`web` for the settings section,
  `solid-glass-imports`, `permission-catalog` parity, `git diff --check`.
- Review gates (independent A/B/C subagents; the implementation team MUST NOT
  self-review), reusing the 审查门禁 structure:
  - **A security/red-team**: no `os/exec` in `bashbridge`; no host path
    outside `HostExecutableRoots`; no guardian/alias/pattern bypass; no
    self-minted consent; no loader/PATH injection; no tenant-facing absolute
    host path or secret; structural denial only; fail-closed guardian.
  - **B functional/link**: default open, three modes, guardian chain, inheritance
    and live policy update, background job execution, `keel`/`jobs` precedence,
    sandbox equivalence, OwnerBot create/update policy path, five states.
  - **C operational/device + evidence**: macOS/Linux real `node`/`git`
    transcripts, Windows/js typed unsupported, workspace materialization
    fidelity and cleanup, no orphan processes (process group kill, temp dir
    removal proven), evidence coverage `UNCOVERED=0`, scripts reproducible,
    citations current, docs en/zh parity.
  - P0/P1 zero; P2s recorded in backlog with destination; defect table filled.

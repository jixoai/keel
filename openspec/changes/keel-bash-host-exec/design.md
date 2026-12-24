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
  (`:201-206`), `registryFor` (`:296`): `gbash.DefaultRegistry()` + bridge
  `Commands` + session `Commands` + aliases; the command view is enforced only
  by `hookPolicy` (`:388`), never by filtering the registry. `SessionOptions`
  (`:140-166`) has `ExtraMounts`, `AllowedCommands`, `Commands`,
  `CommandAliases`, `Policy`, `OnTrace`, `BaseEnv`, `WorkDir`. `Policy`
  (`:127-137`) is `AllowCommand`, `AllowBuiltin`, `AllowPath`.
- `cmd/keel/serve.go:881-889` injects only `jobs`/`ps`/`nohup`
  (`bashbridge.NewJobCommands`; `internal/bashbridge/jobcommands.go:59`). `keel`
  CLI injection is planned in `openspec/changes/keel-bash-modules/tasks.md:243`
  (slice 1b, unchecked); no `ExtraCommands` seam exists in `jobqueue.Options`
  (`internal/jobqueue/manager.go:69-94`).
- Sessions are built by `internal/jobqueue`: `manager.go:464` (`runSync`) and
  `:645` (`runJob`) call `m.bridge.NewSession(flushCtx)`; the bridge is created
  once in `serve.go:889` with `Workspace` + `Commands: jobCommands`.
- The bash tool reaches `JobManager.Run` through `internal/harnessext/shell.go`
  (`shellRun`, `:200`; `shellScope`, `:163-171`); background jobs carry
  `bashbridge.SessionIdentity` (`internal/bashbridge/layerworkspace.go:33-53`).
- gbash v0.0.41 resolves unqualified names via `PATH` candidates through the
  session FS and builtin command dir `/bin` (`gbash/internal/shell/core.go:1125-1280`),
  with a `command not found` exit 127 when no candidate resolves; no host exec
  fallback exists. `internal/architecture/bashbridge_boundary_test.go:15` asserts
  `internal/bashbridge` never imports `os/exec`.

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
  `GuardianAnswerAuthorizer`) and `internal/sandboxguardian/guardian.go`
  (`Transport.Decide` `:182`, `Answer` `:365`; owner + exact parent-session
  gate; `GuardianKind = approval.KindGuardian` = `"sandbox.guardian"`
  `internal/approval/approval.go:65`; answer route
  `internal/harnessapi/decisions.go:263-355`).
- Host execution lives in `internal/sandbox/hostexec.go` (`os/exec` owner):
  `buildHostCommands` (`:47`), `runHostCommand` (`:77`), argv path translation
  (`:132-430`), `hostCommandEnv` (`:506-546`, sanitized PATH/HOME/TMPDIR,
  loader variables stripped), `runHostProcess` (`:557-580`) with
  `configureProcessGroup` (`hostproc_unix.go:14`), and `srv.audit`
  (`internal/sandbox/service.go:460-476`).
- Deployment config: `cmd/keel/serve.go:1294-1300` passes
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
  `create_bot`/`update_bot` derive keys from tools (`cmd/keel/owner_tool.go:589-664`)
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
                  alias?: "g",              // whitelist/guardian alias name; refused on deny
                  executable?: absolute host path // optional explicit mapping, outside session default
                }
  revision, createdAt, updatedAt, updatedBy
}
```

Schema columns: `permission_policies(tenant_id, policy_id, subject_kind,
subject_id, kind, policy jsonb, revision, created_at, updated_at, updated_by)`
with a unique key `(tenant_id, subject_kind, subject_id, kind)`. Both PG and
SQLite carry the table; SQLite tenant schema bumps to **v32** with a new
`schema_v32.go` (PG `schema.sql` adds the table with the tenant guard/RLS
pattern used by `permission_grants`). No data migration from old env vars or
grants: absence of a policy row means the deployment default (all-open) at
every scope, and the old sandbox env-configured behavior is not copied.

Rules constraints:

- `default` must be `allow` or `deny`.
- `mode` must be `allow`, `deny` or `guardian`.
- at least one of `name`, `pattern`, `executable` is present; `name`/`pattern`
  are validated by `^[a-z][a-z0-9._-]{0,63}$`/bounded glob; `alias` is allowed
  only on `allow`/`guardian` and must be a valid command token not already
  used; `executable` must be absolute, regular, executable, canonical, inside a
  `HostExecutableRoot` and outside `ForbiddenRoots` (the same checks as
  `Catalog.ResolveExecutable`, `definition.go:709-721`).
- a deny rule removes a name/pattern; a guardian rule keeps the command in view
  and intercepts every invocation; allow keeps it; unmatched uses `default`.
- Precedence for one command: `deny` > `guardian` > `allow` > `default`;
  matching is exact name, alias resolves to target before matching, pattern is
  shell-glob over the command basename. This is the same precedence and alias
  rule as `sandbox/rules.go` and `sandbox/definition.go:commandView`.

### 3.3 Scopes and inheritance

Subject kinds: `tenant`, `account`, `bot`, `session`. A subject chain is
`session → bot → account → tenant → deployment default`. Inheritance evaluates
from most specific to broadest; the effective mode for a command is the
strictest mode any scope declares (deny > guardian > allow > scope default),
and a `default` only applies when no scope rule matched. If a scope evaluates
to no policy at all, the next scope decides; if none exists, the deployment
default is **all-open** (`default: allow`, zero rules) — Owner's "默认开放".
This mirrors the existing host-protection inheritance pattern
(`internal/sandbox/protection.go:protectionsFromDefinitions`): derived at
runtime from the live declarations, not copied into child rows, so tightening
or loosening a parent applies to descendants on the very next run and there is
no stale copy.

For `create_bot`, the OwnerBot/member can either (a) create the Bot with a
policy at bot scope, or (b) omit it and inherit the creating Bot's/account's
policy (the OwnerBot's all-open default means child agents are free). Creating
a Bot with a narrower policy explicitly is the customization path.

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
  `sandbox.manage`, `internal/access/builtin.go:127`). `ownerTenantPermissions`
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
  identity, scope+rule that matched, exit, duration, timed_out, canceled) and
  `session.host_exec_denied` (subject, rule, reason, mode) next to the existing
  `sandbox.host_command` / `sandbox.denied` (`internal/sandbox/service.go:460-476`).
  Guardian decisions keep the `sandbox.guardian` kind or a new
  `bash.host_exec.guardian` kind — see §8 open decisions; the recommended
  default is a dedicated kind in the same `approval.IsApprovalKind` family so
  provenance recording already works (`internal/approval/approval.go:67-71`).
- Absolute host paths are never published to tenant surfaces; the resolved
  executable identity is logged as basename+scope, host paths only in operator
  logs (same redaction rule as the sandbox plane).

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
The existing sandbox tests (`internal/sandbox/definition_test.go`,
`security_test.go`, `hostcap*_test.go`) must stay green unchanged, proving
semantic equivalence.

### 4.2 Host executable resolution and PATH

`internal/hostcmd` (new, the only `os/exec` owner besides the sandbox runner)
resolves a command basename to a host executable: search `HostExecutableRoots`
in PATH order, requiring a regular executable file; `EvalSymlinks` and refuse
forbidden roots (reuse `Catalog`'s `ResolveExecutable` logic, hoisted into
`internal/hostcmd` or a shared catalog; `Catalog` keeps its API and delegates).
The deployment root set is the **same** `HostExecutableRoots` +
`ForbiddenRoots` (`cmd/keel/sandbox_tool.go:282-330` / `serve.go:1294-1300`);
a session host command is never allowed to resolve an executable outside those
roots. `KEEL_BASH_HOST_*` env vars are deliberately **not** introduced (Owner:
governed by the permission system, not env vars). A deployment that wants no
host executables at all sets a tenant policy `{default:"deny", rules:[]}` or
`default:"allow"` with a deny-all pattern; no separate enable switch.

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
with an allow whitelist. Refusal remains structural (`hooks.Policy` →
`policy.denied` trace → `PolicyDenial`, `internal/bashbridge/sandbox.go:388-405`),
never stderr text. The shell's `command -v` must stay truthful: `commandView` is
computed from the rules, as `sandbox/definition.go:1056-1059` does.

Gateway vs wrappers: host commands are registered as `bashbridge.Command`
wrappers calling `internal/hostcmd.Run` (not `os/exec` in `bashbridge`), so
`internal/architecture/bashbridge_boundary_test.go:15` stays green and the
hard-policy hook still sees every `AllowCommand` call before execution.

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
- Output: bounded capture (existing bridge capture limits), exit code, timeout
  cancellation and process-group kill (`internal/hostcmd` unix `Setpgid` +
  kill `-pid`, adapted from `internal/sandbox/hostproc_unix.go`), cancellation
  = exit 130, timeout = `bash_timeout` behavior (same timeout-to-job semantics
  as the bash tool: `jobqueue` owns timeout/background).
- Environment: constructed, never inherited: `PATH` = host executable roots,
  `HOME`/`TMPDIR` = throwaway scratch, shell/loader variables stripped
  (`LD_*`, `DYLD_*`, `BASH_ENV`, `SHELLOPTS`, ...), reusing
  `internal/sandbox/hostexec.go:506-546`'s `hostEnvBlocked` rules. Session
  `bash` env is still the `shellEnvAllowlist` surface (`harnessext/shell.go:189-200`).

### 4.5 Guardian for session host commands

A `guardian` policy rule intercepts before the host process starts, using the
existing decision chain semantics of #159:
- request opens a durable decision on the owning (parent) Bot's session
  (highest parent-chain session owned by the declaring subject owner; the
  existing `sandboxguardian.StoreSessions` resolver generalizes),
  Allow/Deny options, reason, deadline (default 5000 ms, bounded 50..60000, same
  limits as `definition.go:185-196`); missing answer, transport or session
  denies (`guardian_timeout` / `guardian_unavailable`); answer after deadline
  is stale; free text without Allow denies;
- for a session-owned policy the authority is the session's Bot/account (the
  parent session binding); for a tenant/account/bot policy, the owner of that
  policy declaration (same declaring-owner rule as `protection.go`);
- answers go through the existing `sandbox decide` primitive and the session
  decision HTTP route; the new `bash` `decide` action is added to the closed
  `bash` action set so a parent Bot answers from its own tool surface without
  holding the `sandbox` tool. This is additive to the closed bash action table
  (`internal/toolsurface/bash.go:33`) and needs a tool-surface delta.
- Only the owner principal in the exact parent session may answer; the HTTP
  `session.write` gate alone is not enough (existing `GuardianAnswers`
  `internal/harnessapi/decisions.go:328-355` pattern is reused).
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
shared: one `SessionBuild` context carries `ExtraCommands` (jobs + `keel`),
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
  `PolicySubject`, `PolicyDocument`, validation, and a `LoadEffectivePolicies`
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
- Loosening a policy (default deny→allow, deny→guardian/allow, removing a
  guardian) needs an operator consent handle, reusing the sandbox loosening
  pattern (`internal/sandbox/loosening.go`, `Approver`); a self-minted token is
  refused; a refusal/approval is audited. A create of a policy that is
  *narrower* than the inherited default is not a loosening; removing a policy
  to fall back to `all-open` is a loosening and needs consent (or is an
  explicit owner action).
- CLI: `keel permission policy list|show|set|delete` (operator host, HTTP
  client) and the agent `keel` command subcommand when slice 1b/3 are present;
  keep the closed dispatcher table in `internal/modulecli`.
- OwnerBot tool: `create_bot`/`update_bot` accept an optional
  `hostExec` policy object (default open = omitted/empty), validated against
  the caller's own authority (`grant ⊆ own` analog: a child policy may not be
  looser than the creator's, e.g. cannot grant `default:"allow"` if the creator
  itself has `default:"deny"` without a deny-excepted allow rule); audit records
  the policy write. The OwnerBot default remains all-open.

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
   executable roots are the deployment's allowlist; no path outside them can be
   executed even by the owner of a all-open policy (a rule `executable` must
   still be inside the roots).
4. **Default open means executable view open, not host file open.** Session
   bash's file view remains its layerfs workspace; host file reach occurs only
   inside a host process's own syscalls, which is the explicit boundary of this
   decision and must be documented in release notes.
5. **Guardian fail-closed.** Unwired transport, missing parent session,
   timeout, stale answer or unauthorized decider is a denial; an allow is never
   inferred.
6. **Policy loosening consent.** A looser-than-inherited policy write requires
   an operator-bound consent handle; a model cannot self-elevate; every
   refusal/approval is audited.
7. **Audit redaction.** Tenant-facing audit/log projections never include
   absolute host paths or ENV values; only command basename, subject scope,
   rule identity, decision and result. Operator logs may include the host path
   with the sandbox convention.
8. **Windows/js.** Host executables are typed `unsupported` there (same
   `HostCommandsSupported` gate, `definition.go:418-427`); the virtual shell
   remains available.
9. **`shell.exec` still required.** A policy without `shell.exec` cannot run
   bash at all; `shell.exec.policy` alone does not run a command.

## 7. Slice plan and merge order

Each slice is an independent PR with its own evidence directory under
`openspec/changes/keel-bash-host-exec/evidence/<date>-<slice>/` and the
`tasks.md` checkboxes remain unchecked until the evidence exists.

- **S1 — permission model and evaluator** (breaking schema + shared evaluator):
  - `internal/execpolicy` new package; hoist sandbox command rule language into
    it and make `internal/sandbox` delegate (semantic equivalence tests).
  - `internal/access`: `shell.exec.policy` key + `PolicyDocument` validation +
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
    structured denial channel; keep `os/exec` out of `bashbridge`.
  - default install: host executable view open by default under the deployment
    host executable roots; gbash/injected commands precedence; blacklist /
    whitelist / guardian evaluator at `AllowCommand` and `AllowBuiltin`;
    `session.host_command` / `session.host_exec_denied` audit; guardian prompt
    via the existing decision chain; `bash` `decide` action.
  - direct `server` wiring in `serve.go` (catalog roots reused; no new env
    vars); acceptance tests per the Owner ruling.
  - **This slice changes default behavior**: once merged, a session bash runs
    host `node`/`git` by default. Before merge it must have A-security review
    sign-off and release-note text.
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
  first owns the `SessionOptions.ExtraCommands`/session-builder API and the
  other rebases onto it. No duplicate seam.
- `keel-task-workspace-link` depends on `keel-bash-modules` slice 3 (profile
  binding/run); this change does not touch that flow. Its workspace sandbox
  stays a device view; no conflict expected in `internal/sandbox` except the
  delegating evaluator import (S1 rebase).
- `keel-sandbox` spec remains open; its requirement at
  `openspec/changes/keel-sandbox/specs/sandbox/spec.md:195-197` is resolved by
  the context sentence in this change's `sandbox` delta. Archive order: this
  change's delta references the keel-sandbox ADDED requirement by name; if
  keel-sandbox archives first it moves into `openspec/specs/sandbox/spec.md`
  and this delta's MODIFIED resolves cleanly; if this change archives first,
  the archive gate reports the missing base and the changes must be merged
  before either archive.

## 8. Open decisions (recommended defaults chosen; Owner input only if listed)

Owner already decided the direction (#599 8012351918): default open, permission
system governs, three modes + guardian, breaking upgrade allowed, sudo deferred.
The following are engineering choices with recommended defaults; they are listed
for review, not for re-asking the Owner.

1. **Guardian decision kind.** Recommended: reuse the existing
   `sandbox.guardian` kind (`internal/approval/approval.go:65`) for session
   guardian requests too, with the request carrying a `scope: "session"`
   discriminator, so `IsApprovalKind`, provenance recording and the existing
   answer route work without a new kind. Alternative: a new
   `bash.host_exec.guardian` kind added to `IsApprovalKind` — larger diff,
   clearer audit vocabulary. Default: reuse the existing kind + discriminator.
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
5. **Loosening consent scope.** Recommended: any write that makes the effective
   policy strictly looser than inherited requires an operator approval bound to
   the change; tightening is direct under `shell.exec.policy`. Alternative:
   only tenant-default changes need consent. Default: match the sandbox
   loosening rule (`internal/sandbox/loosening.go`) for consistency.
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
  symlink refused at run time; alias guardian cannot be bypassed; `PATH`/loader
  env injected via shell variables does not reach the host process; code-fenced
  refusal text cannot forge a structural denial.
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

# Spec delta: sandbox (keel-sandbox)

## ADDED Requirements

### Requirement: Sandbox is a named, tenant-scoped device view

A sandbox MUST be a named, tenant-scoped definition with `kind` (`host` | `virtual` | `root`),
kind-specific mounts, file rules, command rules, ENV, quota and an owner
(`tenantID`, `botID`, `accountID`). The owner MUST be recorded from the caller at
create time, never from model-supplied input. A definition MUST validate its name
(token, tenant-unique, `root` reserved), its mount points, its rules, its ENV bounds
and its quota bounds before it is stored; an invalid definition MUST NOT be stored.

#### Scenario: definition surface
- **WHEN** a caller with `sandbox.manage` creates `{name:"host-files", kind:"host", mounts:[{point:"/host", hostPath:"/srv/team", readOnly:true}], commands:{default:"deny", rules:[{mode:"allow", name:"ls"},{mode:"allow", name:"cat"}]}}`
- **THEN** the definition is stored with the caller's tenant and owner
- **AND** a second definition with the same name in the same tenant is refused as a conflict

#### Scenario: invalid definition is refused
- **WHEN** a definition names `point:"/"`, `point:"/workspace"`, a relative host path, or a non-existent host directory
- **THEN** the create is refused with a typed invalid argument error and nothing is stored

### Requirement: Workspace and sandbox are separate content planes

A Bot workspace is its private, session-scoped content-addressed disk. A sandbox is an
external device. A sandbox MUST NOT mount `/`, MUST NOT occupy `/workspace` (or a
subtree), and a sandbox `run` MUST NOT mount the calling session's workspace. Content
MUST cross the boundary only through the explicit transfer primitive; remounting one
plane into the other MUST be impossible.

#### Scenario: sandbox run does not see the workspace
- **GIVEN** a Bot session whose workspace contains `/secret.txt`
- **WHEN** it runs `sandbox run "cat /workspace/secret.txt"`
- **THEN** the command fails (the path is not mounted) and the content is not returned

#### Scenario: no host root mapping
- **WHEN** a definition maps host path `/` or mount point `/`
- **THEN** the definition is refused; the sandbox root is never the host root

### Requirement: File rules are allow, deny or guardian, with aliases

File rules MUST be evaluated only inside a declared device mount, with `deny` winning
over `guardian` and `guardian` winning over `allow`. A write-class action on a
read-only device MUST be denied. A path outside every device mount MUST be denied. An
alias MUST expose the rule's subtree at a second sandbox path and MUST NOT collide
with an existing mount, another alias (equal, ancestor or descendant) or a reserved
path.

#### Scenario: read allowed, write denied
- **GIVEN** a read-only host device at `/host` with `files.default = allow`
- **WHEN** `run "cat /host/x"` executes
- **THEN** the content is returned
- **WHEN** `run "rm /host/x"` executes
- **THEN** the run is denied with a typed path denial (`read_only_mount`) and the file is unchanged

#### Scenario: path outside the device
- **WHEN** `run "cat /etc/passwd"` executes in a sandbox whose only device is `/host`
- **THEN** the run is denied with a typed path denial and no host content is returned

#### Scenario: alias mapping
- **GIVEN** a file rule `{mode:"allow", path:"/host/docs", alias:"/docs"}`
- **WHEN** `run "cat /docs/readme.md"` executes
- **THEN** the content under the host device's `docs` subtree is returned

#### Scenario: alias collision
- **WHEN** a definition declares an alias that equals, contains or is contained by a mount point or another alias
- **THEN** the create is refused; a definition whose nested mounts can never run is not stored

### Requirement: Host protection binds to the declaring definition

A `deny` or `guardian` file rule MUST protect the canonical host subtree it names for
every definition in the tenant that reaches it. Every run MUST derive that protection
set from the live definitions and apply the strictest mode (`deny` > `guardian` >
`allow`) to the canonical host path a request resolves to, including aliases and
differently mounted siblings. A create over a covered root MAY be accepted because it
inherits the restriction; otherwise it MUST require operator approval.

#### Scenario: sibling guardian
- **GIVEN** `guarded` maps host root R with a guardian rule on `/host/secret.txt` and `sibling` maps R with no rules
- **WHEN** `sibling` runs `cat /host/secret.txt`
- **THEN** the run is denied with `guardian_unavailable` or `guardian_denied`, the file content is not returned, and the audit names `guarded` as the declaring sandbox

#### Scenario: sibling deny
- **GIVEN** `guarded` declares a deny rule on a host subtree and `sibling` maps the same root
- **WHEN** `sibling` reads the denied subtree
- **THEN** the run is refused with the typed file denial and no content is returned

#### Scenario: differently mounted sibling and alias
- **GIVEN** `guarded` protects a host subtree under a parent mount and `sibling` mounts only that subtree, or exposes it through an alias
- **WHEN** the sibling reads the protected path through its own mount or alias
- **THEN** the inherited rule applies

#### Scenario: order and lifecycle independence
- **WHEN** the sibling exists before the declaring definition, or the declaring definition is tightened by an update, or the sibling is deleted and recreated
- **THEN** the next sibling run evaluates the live declarations; the restriction appears or persists without a stored copy

### Requirement: Inherited guardian authority, tenant scope and fail-closed evaluation

An inherited guardian MUST be decided by the owner of the declaring definition, and
every matching guardian declaration MUST allow. A protection set that cannot be
evaluated MUST refuse the run. Only explicit `deny`/`guardian` rules are protections;
a file default is not a named subject, and command rules are not inherited. The
relation MUST be tenant-scoped and MUST NOT widen the running definition's command
view; it MUST NOT be claimed as OS-level syscall containment or hard-link resolution.

#### Scenario: declaring owner authority
- **GIVEN** a sibling is owned by a different Bot in the same tenant than the declaring definition
- **WHEN** an inherited guardian rule matches
- **THEN** the request asks the declaring definition's owner, not the sibling's owner, and only that owner's answer can allow it

#### Scenario: unevaluable protection set
- **WHEN** a stored definition carries a protected rule that cannot be mapped to its canonical host subtree, or the definitions cannot be read
- **THEN** the run is refused with `sandbox_protection_unavailable` and nothing executes

#### Scenario: tenant scope and residual boundary
- **WHEN** two tenants map the same deployment host root
- **THEN** one tenant's protection set does not constrain the other tenant; cross-tenant host sharing remains a deployment decision
- **AND** the relation gates the gbash view and a mapped command's translated argv/cwd, not the mapped binary's own syscalls

### Requirement: Command rules define the session's command view

A sandbox's command view MUST be exactly its allowed gbash registry names; a name outside it MUST be a typed structural policy denial, never stderr text. `commands.default=deny` is the default; `allow` MUST require `defaultAllowAcknowledged`. `echo` stays available unless denied. An alias MUST resolve to its target before guardian evaluation and MUST be refused on deny/guardian rules. gbash is the only virtual source; explicit `executable` mappings are the separate host source.

#### Scenario: command outside the allowlist
- **GIVEN** a sandbox with `commands.default = deny` and `allow` for `ls`, `cat`
- **WHEN** `run "grep x /host/file"` executes
- **THEN** the run returns the typed `command_not_in_view` denial and grep does not run

#### Scenario: command alias
- **GIVEN** a command rule `{mode:"allow", name:"ls", alias:"list"}`
- **WHEN** `run "list /host"` executes
- **THEN** the listed entries are returned

#### Scenario: guardian command is intercepted
- **GIVEN** a command rule `{mode:"guardian", name:"cat"}`
- **WHEN** a run executes `cat` and no decision arrives before `guardianTimeoutMs`
- **THEN** the run is denied with `guardian_timeout` and cat does not execute

### Requirement: Guardian interception denies by default and is auditable

A guardian rule MUST intercept before execution. The request MUST open a durable decision on the owning parent Bot's session (highest parent-chain session owned by the sandbox owner), naming the sandbox, rule, resolved subject, Allow/Deny options, a reason and deadline. Missing answer, transport or session MUST deny (`guardian_timeout`/`guardian_unavailable`); absence MUST NOT allow. Every decision, including allow, MUST be audited; a late answer MUST be stale; free text without Allow MUST deny.

#### Scenario: guardian timeout
- **WHEN** a guardian rule matches and the guardian does not answer within the deadline
- **THEN** the request is denied with `guardian_timeout`, the action does not execute, and a denial audit event is recorded

#### Scenario: guardian decision is a real pending question
- **GIVEN** a child session running a sandbox owned by its parent Bot
- **WHEN** a guardian rule matches
- **THEN** an open `sandbox.guardian` decision appears on the parent session (decisions list and SSE), the child's run waits, and the parent can answer with `sandbox decide {requestId, decision, reason}` or the session decision answer route

#### Scenario: session-less guardian
- **WHEN** a guardian rule matches in a run with no session identity
- **THEN** the request is denied with `guardian_unavailable` and the command or file action does not execute

#### Scenario: guardian audit and stale answer
- **WHEN** a guardian decision is allowed or denied
- **THEN** an audit fact names the sandbox, rule, resolved subject, requester, decision and decider
- **AND** an answer after the deadline is refused as stale, and free text without Allow is a denial

### Requirement: Guardian authority and loosening consent

Only the sandbox owner principal in the exact parent session may decide a guardian request; a child, sibling, the owner's other session or another tenant MUST NOT. The HTTP answer route MUST apply the same gate; `session.write` alone MUST NOT suffice. A loosening update MUST require an operator approver bound to the change; a self-minted token MUST NOT count as consent, and every refusal or approved loosening MUST be audited.

#### Scenario: unauthorized decider
- **WHEN** a principal other than the sandbox owner, or the owner in a session other than the bound parent session, calls the decision primitive for a pending request
- **THEN** the call is refused and the pending request keeps waiting or expires


#### Scenario: loosening needs operator consent
- **WHEN** an update removes or weakens a guardian or deny rule, or widens the device set, without a verifier-issued consent handle
- **THEN** the update is refused as `sandbox_not_approved` and audited

### Requirement: Sandbox actions are permission-gated

`list`/read MUST require `sandbox.read`; `create`/`update`/`delete` MUST require `sandbox.manage`; `run` MUST require `sandbox.run`. The keys MUST be tenant-level while no per-sandbox relations exist and MUST NOT be replaced by `shell.exec` or `file.read`. `GET /v1/sandboxes` MUST declare `sandbox.read`; `POST /v1/sandboxes/{ref}/runs` MUST declare `sandbox.run` in the matrix and handler; a missing declaration MUST fail boot.

#### Scenario: run without the key
- **GIVEN** a principal holding `sandbox.read` but not `sandbox.run`
- **WHEN** it calls `sandbox run`
- **THEN** the call is refused by the tool authorizer and no command executes

#### Scenario: HTTP list gate
- **WHEN** `GET /v1/sandboxes` is called without `sandbox.read`
- **THEN** the access gate answers a structured denial and the handler does not run

#### Scenario: list projection hides host paths
- **WHEN** the tenant list is rendered
- **THEN** it carries mount points and rule counts, never an absolute host path

#### Scenario: HTTP run gate
- **WHEN** `POST /v1/sandboxes/{ref}/runs` is called without `sandbox.run`
- **THEN** the access gate answers a structured denial naming `sandbox.run` and the handler does not execute

### Requirement: Host mapping is a virtual read-only view plus explicit mapped commands

`host` sandboxes MUST expose host directories through gbash's read-only host filesystem. Host paths MUST come from a deployment root allowlist, and every device and alias root MUST be symlink-canonicalized and re-validated at run time. Writable devices MUST be refused. Unsupported platforms MUST answer typed `unsupported`. A generic real-process or network host shell MUST be a separate decision; mapped host commands are the explicit exception below.

#### Scenario: no host roots configured
- **WHEN** a deployment has no `KEEL_SANDBOX_HOST_ROOTS`
- **THEN** `create` with `kind:"host"` is refused with a typed error and a `virtual` sandbox can still be created

#### Scenario: host root escape
- **WHEN** a host path resolves (including through a symlink) outside every configured host root
- **THEN** the create is refused

### Requirement: Mapped host commands are explicit, allowlisted capabilities

A command rule MAY map an allowlisted host executable via `executable`; it MUST be absolute, regular, executable, canonicalized, outside forbidden roots and inside a configured host-executable root, and MUST be refused on a deny rule or a `virtual` sandbox. Create and every run MUST re-canonicalize it. The mapped name MUST pass the same command view, alias and guardian gate as a virtual command.

#### Scenario: unallowlisted executable is refused
- **WHEN** a definition maps an executable outside every configured host-executable root
- **THEN** create is refused with `sandbox_host_command_denied`

#### Scenario: shell mapping is explicit and trusted
- **WHEN** an operator maps `sh` or `bash` with an allow rule and an executable
- **THEN** the mapping is accepted as an explicit trusted capability, and the default root template does not include it
- **AND** file rules still gate the translated argv/cwd but not the binary's own syscalls

### Requirement: Mapped host command execution is bounded

A mapped host command MUST run with a constructed environment (configured PATH, scratch HOME/TMPDIR, no inherited shell/loader variables). Timeout, cancellation and output-budget termination MUST kill the process group. The result MUST carry exit code, bounded streams and a `sandbox.host_command` audit event. The binary's own syscalls are outside the file-rule boundary; OS containment is not claimed.

#### Scenario: mapped command runs and reports its exit
- **GIVEN** a host executable allowlisted by the deployment and allowed by the definition
- **WHEN** `run` invokes it with a mapped path argument
- **THEN** the process runs with the translated host path, stdout/stderr and exit code are returned, and `sandbox.host_command` is audited

#### Scenario: deny and guardian still gate the command
- **GIVEN** a command rule with `executable` and a guardian rule for the same command identity
- **WHEN** the guardian does not answer
- **THEN** the process does not start and the run carries `guardian_unavailable` or `guardian_timeout`

#### Scenario: executable swapped after create
- **WHEN** the mapped executable resolves outside the configured roots at run time
- **THEN** the run is refused with `sandbox_host_command_denied` before the session is built

#### Scenario: host absolute path argument
- **WHEN** a mapped command is called with `/etc/passwd`
- **THEN** the run carries `outside_sandbox_mounts` and the process does not start

### Requirement: Host command argv is path-checked

Every path-denoting argv token MUST be resolved against cwd, checked and translated:
absolute paths, existing bare relatives, path-like relatives, attached short-option
values, comma-joined or bundled option paths, `--flag=value` values and `--` operands.
A path outside every device, or a path-like attached value with no target, MUST be a
typed denial before exec. A numeric token stays verbatim only when no same-named cwd
file exists; pure flags and option strings naming no file remain verbatim.

#### Scenario: relative and attached argv paths are gated
- **WHEN** a mapped command receives `secret.txt`, `-f/etc/passwd`, `-fsecret.txt,extra`, `-xfsecret.txt`, or an operand after `--`
- **THEN** each path is checked against the file rules; a denied or outside path, or a path-like attached value with no target, prevents exec
- **AND** pure flags and option strings naming no existing cwd file pass through unchanged

### Requirement: The root sandbox derives the deployment host mapping

`kind:"root"` MUST be created only as `root`. It MUST take no caller-supplied mounts, file rules or command rules; validation MUST derive one read-only mount per configured host root (at `/host` or `/host/<n>`) and one allow rule per resolved host command. It MUST be refused when the deployment has no host roots or no resolved host commands, and MUST NOT map `/`. The list projection MUST omit absolute host paths.

#### Scenario: root sandbox is useful but bounded
- **WHEN** a deployment resolves a host root and a host command and the caller creates `{name:"root", kind:"root"}`
- **THEN** the definition maps the root read-only at `/host`, allows the mapped command, and `run` can execute it

#### Scenario: incomplete deployment
- **WHEN** a deployment has no host roots or no resolved host commands
- **THEN** creating the root sandbox is refused with `sandbox_host_root_denied` or `sandbox_host_command_denied`

#### Scenario: caller-supplied root rules are refused
- **WHEN** a root-sandbox definition supplies mounts, file rules or command rules
- **THEN** the create is refused as invalid; the deployment catalog is the only source

### Requirement: Quota bounds what a run may consume

A sandbox definition MUST declare quota dimensions. A run MUST be admitted only with a free concurrency slot (`quota_exceeded`, no queueing). A command over `maxCommandBytes` MUST be refused before execution. Output over `maxOutputBytes` MUST terminate the run with `quota_exceeded`; `runTimeoutMs` MUST cancel it with `sandbox_timeout`. CPU/memory/disk MUST be recorded and MUST NOT be claimed enforced while no process or writable device exists.

#### Scenario: concurrency limit
- **GIVEN** a sandbox with `maxConcurrency: 1` and one run in flight
- **WHEN** a second run starts
- **THEN** the second run is refused with `quota_exceeded` and does not execute

#### Scenario: oversized command
- **WHEN** a run's script exceeds `maxCommandBytes`
- **THEN** the run is refused before any execution

### Requirement: Transfer between workspace and sandbox is explicit

The only crossing between the workspace plane and a sandbox plane MUST be an explicit
`cp` primitive (later slice) that is directional, bounded (`maxFileBytes`, file count,
byte budget), hash-verified on both sides and audited. A sandbox MUST NOT be mounted
as a workspace and a workspace MUST NOT be mounted as a sandbox; no implicit transfer
through a shell or a model tool exists.

#### Scenario: no implicit transfer
- **WHEN** a `sandbox run` script writes to `/workspace`
- **THEN** it writes the run's throwaway scratch, never a Bot workspace, and nothing is captured

#### Scenario: verified copy (later slice)
- **WHEN** `sandbox cp host-files:/data/report.csv /workspace/report.csv` executes
- **THEN** the destination is written through the normal file-write path with its content hash, and the transfer is audited with direction, size and hash

### Requirement: References are passed without credentials

A Bot MAY hand another Bot a sandbox reference: the sandbox id plus a granted rule
subset. The recipient MUST be evaluated against the intersection of the sandbox's
rules and the granted subset, MUST NOT receive credentials or host roots, and MUST NOT
exceed the definition's rules. The reference MUST be revocable.

#### Scenario: recipient exceeds the grant
- **GIVEN** a reference granting only `cat` on `/host/docs`
- **WHEN** the recipient runs `cat /host/secret`
- **THEN** the run is denied as outside the granted subset

#### Scenario: revoked reference
- **WHEN** a reference is revoked and the recipient runs again
- **THEN** the next call is denied without executing

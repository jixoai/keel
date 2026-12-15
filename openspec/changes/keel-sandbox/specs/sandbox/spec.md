# Spec delta: sandbox (keel-sandbox)

## ADDED Requirements

### Requirement: Sandbox is a named, tenant-scoped device view

A sandbox MUST be a named, tenant-scoped definition with `kind` (`host` | `virtual`),
one or more mounts, file rules, command rules, ENV, quota and an owner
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

### Requirement: Command rules define the session's command view

A sandbox session's command view MUST be the set of command names allowed by its
command rules over the gbash registry. A command outside the view MUST be a typed
denial derived from the shell's structural policy-denial event, never from stderr
text: a command may print any message, and a flood of stderr MUST NOT hide a real
refusal. `commands.default = deny` (whitelist) MUST be the default; `allow` is the
blacklist mode and MUST require the explicit `defaultAllowAcknowledged` flag because
the registry contains shells, archivers and signal tools. `echo` MUST remain
available as a pure shell builtin unless explicitly denied. A command alias MUST
register an additional name for the same registry command and MUST be part of the
view; an alias MUST be refused on deny and guardian rules, and the policy gate MUST
resolve an alias to its target identity before consulting a guardian rule. A command
rule MUST NOT create host binaries: gbash remains the only command source.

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

A guardian rule MUST intercept the request before the command or file action executes.
The intercepted request MUST be opened as a durable decision on the owning (parent)
Bot's session, chosen as the highest session in the run's sub-agent parent chain owned
by the sandbox owner (bot handle first, then owning account). The decision MUST carry a
prompt naming the sandbox, the guardian rule and the resolved command/path, Allow/Deny
options, an optional free-text reason and the sandbox's `guardianTimeoutMs` deadline.
When no decision arrives before the deadline, no decision transport is wired, or the run
has no session that can ask, the request MUST be denied (`guardian_timeout` /
`guardian_unavailable`); absence of an answer MUST NOT be an allow. Every request and
decision, including an allow, MUST produce an audit fact naming the sandbox, the rule,
the resolved subject, the requester, the decision and the decider. The decision
primitive MUST accept only the sandbox owner principal running in the exact parent
session the decision was opened on; a child, a sibling, the owner's other session or
another tenant MUST NOT decide. The HTTP decision answer route MUST apply the same
owner/session gate; `session.write` on the parent session alone MUST NOT be sufficient
to answer a guardian decision. A decision that arrives after the deadline MUST be
refused as stale, and a free-text answer without an explicit Allow option MUST be a
denial. An update that removes or weakens a guardian
or deny rule (or widens the device set) MUST be refused unless an operator-controlled approver verifies a
consent handle; with none wired every loosening MUST be refused, and a token the
model-facing tool supplies itself MUST NOT count as consent, so an owner cannot raise its own permissions; the refusal and the
approved loosening MUST be audited with actor, token and reason.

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

#### Scenario: unauthorized decider
- **WHEN** a principal other than the sandbox owner, or the owner in a session other than the bound parent session, calls the decision primitive for a pending request
- **THEN** the call is refused and the pending request keeps waiting or expires

### Requirement: Sandbox actions are permission-gated

`list`/read MUST require `sandbox.read`; `create`/`update`/`delete` MUST require
`sandbox.manage`; `run` MUST require `sandbox.run`. The keys MUST be tenant-level in
the slice that has no per-sandbox relations, and MUST NOT be replaced by `shell.exec`
or `file.read`: a sandbox is an external shared device, not the session's own
workspace and not blob storage. The HTTP list route MUST declare `sandbox.read` in the
route matrix; a route without a declaration MUST fail the boot coverage check.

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

### Requirement: Host mapping is a virtualized read-only view

A `host` sandbox MUST expose its host directory through gbash's read-only host
filesystem (a virtualized file view), not through real host processes. The host path
MUST be inside a deployment-configured host-root allowlist; with no roots configured a
`host` sandbox MUST be refused. The layerfs/CAS root and the ephemeral layerfs root
MUST NOT be permitted host roots. Every device root, including an alias root, MUST be
canonicalized with symlink resolution and re-validated against the host/forbidden
roots at run time, not only at create time, so a directory replaced after validation
MUST NOT be mounted. Writable host devices MUST be refused in the virtual slice. On a
platform whose host filesystem is unavailable (Windows/js) or when the deployment
disables host devices, a host sandbox MUST be refused with a typed `unsupported`
answer, never an unexplained invalid-argument error. A real-process host sandbox
(actual binaries, host process table, network) MUST be a separate, explicitly decided
slice and MUST NOT be silently substituted.

#### Scenario: no host roots configured
- **WHEN** a deployment has no `KEEL_SANDBOX_HOST_ROOTS`
- **THEN** `create` with `kind:"host"` is refused with a typed error and a `virtual` sandbox can still be created

#### Scenario: host root escape
- **WHEN** a host path resolves (including through a symlink) outside every configured host root
- **THEN** the create is refused

### Requirement: Quota bounds what a run may consume

A sandbox definition MUST declare quota dimensions. A run MUST be admitted only when
its sandbox has a free concurrency slot; the refusal MUST be a typed `quota_exceeded`
(no implicit queueing). A command larger than `maxCommandBytes` MUST be refused before
execution. Output MUST be bounded by `maxOutputBytes`: the combined stdout+stderr
volume is capped and the run MUST be terminated when it passes the budget, carrying a
typed `quota_exceeded` denial; the run MUST also be cancelled at `runTimeoutMs` with
`sandbox_timeout`. CPU/memory/disk quota MUST be recorded in the definition and MUST
NOT be claimed as enforced while the execution model has no processes or writable
device.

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

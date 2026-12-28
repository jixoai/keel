# Spec delta: shell-host-exec (keel-bash-host-exec)

## Purpose

Define the contract for host executable execution in the session `bash` tool:
default-open host executable view governed by a typed executable policy
(all-open, custom blacklist, custom whitelist with aliases, guardian), scope
inheritance, bounded host-process execution and honest security boundaries.

## ADDED Requirements

### Requirement: Session bash hosts executables are open by default

The session `bash` tool MUST expose host executables resolved from the
deployment's host executable roots by default: a session holding `shell.exec`
runs host `node`, `git` and every other executable under those roots with no
policy row. Virtual gbash and keel-injected commands (`jobs`, `ps`, `nohup`,
`keel`) MUST keep precedence over a host executable of the same name.

#### Scenario: default-open policy runs node and git when present
- **GIVEN** a deployment with no policy row and a host executable root that actually contains `node` and `git`
- **WHEN** a session with `shell.exec` runs `node --version` and `git --version` through `bash`
- **THEN** the host executables run and their stdout, stderr and exit code are returned
- **AND** keel neither installs nor guarantees the presence of `node` or `git`; a root without them simply has no such host name

#### Scenario: virtual and injected commands win over host names
- **GIVEN** a host executable root that also contains `ls`, `jobs` or `keel`
- **WHEN** the session runs `ls`, `jobs` or `keel`
- **THEN** the gbash registry command, the injected job view or the injected `keel` command runs, not the host binary

### Requirement: Executable policy is typed permission data with three modes

The permission system MUST store one typed executable policy per subject and
kind (`shell.host_exec`): `default: allow|deny` plus rules `{mode:
allow|deny|guardian, name?, pattern?, alias?, executable?}`. All-open, custom
blacklist, custom whitelist (with aliases) and guardian MUST be expressible.
Precedence MUST be deny > guardian > allow > default; aliases MUST resolve to
targets before matching and MUST be refused on deny and guardian rules; a
tenant-subject guardian rule MUST be refused.

#### Scenario: blacklist blocks a selected executable
- **GIVEN** a policy `{default:"allow", rules:[{mode:"deny", name:"vite"},{mode:"deny", pattern:"vite*"}]}`
- **WHEN** a session runs `vite` and `node`
- **THEN** `vite` is refused with a typed structural denial and no process starts, and `node` runs

#### Scenario: whitelist allows only named executables with aliases
- **GIVEN** a policy `{default:"deny", rules:[{mode:"allow", name:"node", alias:"n"},{mode:"allow", name:"git"}]}`
- **WHEN** a session runs `n -v`, `git --version` and `node -v`
- **THEN** `git` and `node` (directly or via `n`) run, and any other host executable is refused

#### Scenario: executable mapping without a name is refused
- **WHEN** a policy supplies `{mode:"allow", executable:"/host/bin/node"}`
- **THEN** the write is refused as invalid because an executable maps a named rule, not a standalone selector

#### Scenario: alias is refused on deny and guardian rules
- **WHEN** a policy supplies `{mode:"deny", name:"node", alias:"n"}` or `{mode:"guardian", name:"node", alias:"n"}`
- **THEN** the policy write is refused as invalid and nothing is stored

#### Scenario: tenant-scope guardian rule is refused
- **WHEN** a tenant-scope policy supplies `{mode:"guardian", name:"node"}`
- **THEN** the policy write is refused as invalid because a guardian needs a concrete bot/account/session declaring authority

### Requirement: Policy scopes inherit and evaluate at run time

A policy subject MUST be `tenant`, `account`, `bot` or `session`. For a
command, each scope with a policy in `session → bot → account → tenant`
decides by its matching rule mode or its `default`; the strictest scope
decision wins (deny > guardian > allow), and the deployment default all-open
applies only when no scope has a policy. Evaluation MUST read live rows at
session build and command start; no copies on child subjects.

#### Scenario: inherited tightening applies without a stored copy
- **GIVEN** a tenant policy denying `vite` and a Bot and session with no policy rows
- **WHEN** the Bot's session runs `vite`
- **THEN** the call is refused by the tenant rule, and after removing the rule a new session build allows the next call (the existing session's command view was narrowed at build)

#### Scenario: session policy narrows its bot chain
- **GIVEN** an all-open Bot policy and a session policy `{default:"deny", rules:[{mode:"allow", name:"node"}]}`
- **WHEN** the session runs `git`
- **THEN** `git` is refused and `node` runs

#### Scenario: live suppression versus a widening name set
- **GIVEN** a session built while `vite` was permitted and a policy row that later denies `vite`
- **WHEN** the session runs `vite`
- **THEN** the live deny applies to the next command
- **AND** a later policy change that instead allows a host name the build-time view never contained takes effect on the next session build, because the session command view is fixed at build time

### Requirement: shell.exec gates execution and the policy narrows the view

`shell.exec` MUST remain the permission key that authorizes the `bash` tool to
execute at all; a new tenant-level key `shell.exec.policy` MUST authorize
reading and writing executable policy documents. A policy MUST NOT grant
`shell.exec`, and `shell.exec.policy` MUST NOT authorize a shell run.
`bot-operator` MUST NOT hold `shell.exec.policy`; `tenant-admin` MUST hold it
at tenant scope.

#### Scenario: shell.exec withheld despite an open policy
- **GIVEN** a session whose principal lacks `shell.exec` and an all-open executable policy
- **WHEN** the model calls `bash run`
- **THEN** the call is refused as `permission_denied` naming `shell.exec` and no command runs

#### Scenario: policy admin cannot run a shell
- **GIVEN** a principal holding `shell.exec.policy` at tenant scope and not `shell.exec`
- **WHEN** it calls `bash run`
- **THEN** the call is refused and it can still read and write policy documents

#### Scenario: operator preset excludes the policy key
- **WHEN** the built-in groups are inspected
- **THEN** `bot-operator` does not hold `shell.exec.policy` and `tenant-admin` holds it at tenant scope

### Requirement: Host commands resolve only inside deployment executable roots

A host executable MUST resolve by searching the deployment's host executable
roots in order, requiring a regular executable file; every resolved path MUST
be symlink-canonicalized, outside forbidden roots and inside a configured root,
re-validated at every command start. A rule `executable` MUST pass the same
checks. This constrains only the executable the session policy directly
resolves or launches; a permitted interpreter's child processes and syscalls
are outside it (residual boundary).

#### Scenario: executable selector accepts an absolute path or a root-relative name
- **GIVEN** a deployment with host executable roots configured
- **WHEN** a policy rule's `executable` is an absolute host path, a bare basename or a root-relative path
- **THEN** the write is accepted only when the selector canonicalizes to a regular executable inside a host executable root and outside forbidden roots; a basename or root-relative selector MUST resolve to exactly one canonical binary across the configured roots (the same binary reachable through two roots is one match), an ambiguous selector is refused with the typed validation reason `executable_ambiguous` (an absolute path disambiguates), a missing selector is `invalid_policy`, and a deployment with no configured roots refuses ANY executable selector (absolute or root-relative) with the typed reason `executable_no_roots`
- **AND** the stored canonical absolute path is what runtime resolution and audit use; the tenant-facing policy view (HTTP GET/list/PUT response, CLI JSON/human output and OwnerBot `hostExec` view) publishes a root-relative display selector that never contains an absolute path or a root directory name: a direct-under-root binary is shown by its basename (`node`) and a nested binary by its path inside the root (`sub/tool`); writing that projected document back unchanged (`GET -> PUT`, `show --json -> set --rules-json`, re-submitting the OwnerBot view) succeeds whenever the display selector resolves uniquely inside the configured roots
- **AND** a stored executable whose display selector matches the same relative name in more than one configured root is still projected to that root-relative name; writing it back is refused with `invalid_policy` and the typed reason `executable_ambiguous` (the view never disambiguates by revealing which deployment root holds the binary), so an absolute path is required to write it — this cross-root ambiguity is the documented limit of the round-trip; a legacy row whose stored path is outside the current roots is shown by basename only

#### Scenario: directly resolved executable outside roots is refused
- **GIVEN** a command name resolving only to a path outside every host executable root
- **WHEN** an all-open session runs that command
- **THEN** the command is not found in the host view and the session policy launches no process for it

#### Scenario: swapped symlink is refused at run time
- **GIVEN** a host executable path replaced by a symlink into a forbidden root after session build
- **WHEN** the session starts that command
- **THEN** the run is refused with a typed structural denial before any process starts

#### Scenario: unsupported platform answers typed unsupported
- **WHEN** a session on Windows or js attempts to run a host executable
- **THEN** the refusal is the typed unsupported answer and the virtual shell stays available

### Requirement: Host commands run as bounded host processes

A host command MUST run with a constructed environment (PATH = host executable
roots, scratch HOME/TMPDIR, loader variables stripped), returning exit code and
bounded streams. A foreground timeout MUST NOT kill it: it keeps running as a
background job (existing bash contract); only cancel/kill terminates the
process group. The workspace MUST be materialized into a short-lived host dir
living with the command, reconciled into layerfs on settle and removed;
symlinks inside it are refused.

#### Scenario: host command sees the session workspace
- **GIVEN** a session workspace containing `a.txt`
- **WHEN** the session runs a host executable that reads and writes `a.txt`
- **THEN** the host process sees the file, the following gbash command reads the new content, and the session capture includes the change

#### Scenario: timeout moves the command to a background job
- **GIVEN** a host command that exceeds the bash tool timeout
- **WHEN** the timeout fires
- **THEN** the process keeps running as a background job, the tool returns the job id and bounded output so far, and the materialized directory stays with the job until it settles

#### Scenario: cancellation kills the process group
- **WHEN** a running host command job is killed or canceled, or its session is deleted
- **THEN** the whole process group is terminated, no process survives, the materialized directory is reconciled and removed, and the terminal state is canceled (exit 130)
- **AND** output over the capture/blob bound is truncated and flagged, never used to kill the process

#### Scenario: loader variables do not reach the host process
- **WHEN** the script exports `LD_PRELOAD`, `DYLD_INSERT_LIBRARIES` or `BASH_ENV`
- **THEN** the host process environment does not contain them

### Requirement: Guardian for host executables is fail-closed and auditable
A guardian rule MUST intercept before any host process starts and open a durable decision on the owning parent session with Allow/Deny, reason and bounded deadline. The declaring subject (`bot`, `account` or `session`) is the authority; a tenant guardian rule is refused. Missing answer, transport or session MUST deny (`guardian_timeout`/`guardian_unavailable`); late answers MUST be stale. Every decision MUST be audited; only the declaring authority may answer, pause or extend the countdown.
#### Scenario: guardian timeout denies
- **GIVEN** a guardian rule on `node` and no answer before the deadline
- **WHEN** the session runs `node`
- **THEN** the run is denied with `guardian_timeout`, no host process starts, and a denial audit event is recorded

#### Scenario: parent allows and the process runs
- **GIVEN** a child session whose parent Bot owns the policy declaring guardian on `node`
- **WHEN** the parent answers Allow before the deadline
- **THEN** the host process starts and the audit records the decision, decider and deadline

#### Scenario: unauthorized decider is refused
- **WHEN** a child, sibling, other session of the owner or another tenant tries to answer the request
- **THEN** the answer is refused and the pending request keeps waiting or expires

### Requirement: Refusals are structural and every decision is audited
A host command refused by the executable policy MUST produce the shell's structural `policy.denied` trace (or this package's typed denial), never a stderr-text inference. A run MUST audit `session.host_command` (command, resolved identity, matched scope and rule, exit, duration, canceled; `timed_out` is reserved/false at command level) and `session.host_exec_denied` (subject, kind, rule, mode, reason). Tenant-facing projections MUST NOT include an absolute host path or ENV value.
#### Scenario: denied builtin or injected names keep shell-name truth
- **GIVEN** a policy denying the virtual `ls` and the injected builtin `jobs`
- **WHEN** the session runs `command -v ls`, `command -v jobs`, `type jobs`, `which jobs` and `jobs`
- **THEN** `command -v ls` and `type ls` return nonzero with no host path, `command -v jobs` / `type jobs` report the shell builtin with status 0, and `which jobs` plus executing `jobs` return 126
- **AND** each resolution query emits one `session.host_exec_denied` per denied target token (a bare target looked up through repeated PATH directories, including duplicates of one directory, is one audit; two tokens with the same basename audit separately; an absolute slash-path target is one concrete stub path and a cwd-relative slash-path target is matched when its refused stub path is resolved, so each token audits once)

#### Scenario: resolution truth is fixed at session build
- **GIVEN** a session built while `vite` was permitted, and a live policy row that later denies `vite`
- **WHEN** the session runs `command -v vite` or `type vite` and then `vite`
- **THEN** execution of `vite` is refused on the next command by the live deny, while resolution (`command -v`, `type`) reflects the build-time view until the next session build
- **AND** once the deny exists at build time, `command -v vite` returns nonzero and prints no path wherever gbash installs its virtual command stubs (its session-init base PATH dirs, per-run `env.PATH` including root/relative spellings, in-script PATH assignments, nested subexec PATH, and stubs accumulated from earlier runs of the same session), with no effect on later `[[ -e /usr/bin/vite ]]`, non-stub paths, real workspace files (for example a script with a shebang) or directory listings in the same session
- **AND** a workspace or temporary file whose first line is the gbash stub signature for its basename and which is executable is a virtual command stub to gbash itself and is refused and audited like any registry stub; a non-executable forged file stays visible; a non-regular path (FIFO/device/directory) is stat-rejected and the probe is bounded, so even a rename race that swaps the path to a FIFO between stat and read cannot block resolution; a stub overwritten with a script reports the script path with status 0 and gbash runs the model's script through its shell interpreter (not a host-exec bypass; host execution is separately refused by the live gate)

#### Scenario: refusal text cannot forge a denial
- **GIVEN** a policy denying `git` and a permitted command printing `git: command not found`
- **WHEN** both execute in one script
- **THEN** the printed text is not recorded as a denial and the refused `git` carries a typed structural denial

#### Scenario: audit carries no host path
- **WHEN** a host command runs or is denied, or a policy-write audit row is read (including a legacy row written by an older build whose detail embeds an absolute host path)
- **THEN** the tenant-visible audit fields name the command basename, scope, rule and result, never the absolute host executable path; every string value (including nested maps and lists) is projected to the executable basename

### Requirement: Host process boundary is stated honestly

A session host executable MUST run as a real process under the keel process
identity; the policy and materialization constrain only the directly
resolved/launched executable, its environment and cwd — not syscalls, child
processes or paths an allowed interpreter opens or spawns. A permitted
interpreter MUST be a trusted capability, not an OS sandbox; deny/guardian
rules cannot constrain its subprocesses; no OS syscall containment or container
isolation is claimed.

#### Scenario: documented boundary is asserted
- **GIVEN** a permitted interpreter (`node` or `sh`) and a host path outside the materialized workspace
- **WHEN** the interpreter reads that host path
- **THEN** the read succeeds as the keel process identity and the behavior is documented as the explicit boundary, not a defect

### Requirement: Policy writes need consent for loosening and are audited

A policy write MUST compare the subject's effective chain before vs after
(candidate replacing its row at its scope position, including a created row)
over resolvable executable names. A name whose decision becomes less
restrictive (deny > guardian > allow) or whose canonical launch target changes
is a loosening needing an operator-bound consent handle. A self-minted token
MUST NOT count; refusals and approved loosenings are audited; tightening is
accepted under `shell.exec.policy`.

#### Scenario: loosening without consent is refused
- **GIVEN** a tenant policy `default:"deny"` and a caller with `shell.exec.policy`
- **WHEN** the caller updates it to `default:"allow"` without a consent handle
- **THEN** the write is refused as `policy_not_approved` and audited, and the stored policy is unchanged

#### Scenario: canonical launch target pin is neutral or widening
- **GIVEN** a deployment executable root whose `git` resolves through PATH
- **WHEN** a policy writes an explicit `executable` pin to that same canonical binary
- **THEN** the write is neutral; a pin to another binary or an unresolvable target is a loosening

#### Scenario: mixed name and pattern rule uses the matched command identity
- **GIVEN** a deployment root containing `node` and `node16` and a whitelist `default:"deny"` with `{mode:"allow", name:"node", pattern:"node*"}`
- **WHEN** the caller adds `executable` for `node` to that mixed rule
- **THEN** the write is a loosening because pattern-matched `node16` would move from PATH-resolved `node16` to `node`; it is refused pending consent, while creating the same mixed rule without `executable` from all-open is neutral
- **AND** tenant-facing refusal bodies, approval prompts, refusal audit details and operator-facing output name only executable basenames (never absolute host paths)
- **AND** a 403 loosening refusal body's embedded `decision` document (and the OwnerBot refusal body's `decision`) is the same tenant-safe projection as `GET /v1/policy-approvals/{decisionId}`: even a pending row stored by an older build whose prompt carries an absolute host path is projected to executable basenames when the request re-addresses it

#### Scenario: tightening is accepted and audited
- **GIVEN** an all-open policy and a caller with `shell.exec.policy`
- **WHEN** the caller adds `{mode:"deny", name:"vite"}`
- **THEN** the write succeeds, the revision increments, and the audit names actor, subject and before/after

### Requirement: Session construction is one shared seam

Session `bash` build MUST use one session-construction seam shared with
`keel-bash-modules` slice 1b: injected commands (`jobs`/`ps`/`nohup`, `keel`),
the command view (virtual, injected, permitted host executables) and the policy
hook MUST be assembled together for foreground runs and background jobs through
`bashbridge.NewSessionWithOptions`. `internal/bashbridge` MUST NOT import
`os/exec`.

#### Scenario: foreground and background jobs share the policy
- **GIVEN** a session policy denying `vite` with a background `nohup vite` job
- **WHEN** the job builds its own gbash session
- **THEN** the job is refused by the same policy and the refusal is audited against the job

#### Scenario: adapter stays os/exec-free
- **WHEN** `go list -deps github.com/jixoai/keel/internal/bashbridge` runs
- **THEN** the dependency graph does not contain `os/exec`

# Design: keel-sandbox

Status: slices 1, 2, 1c (host capability mapping) and 1d (host-root protection binding,
#179) implemented in this change; later slices are recorded in `tasks.md` and are **not
claimed**. The sections marked (design-only) are the contract the later slices implement.

## 1. Vocabulary

| term | meaning |
| --- | --- |
| **workspace** | the Bot's private, session-scoped, content-addressed disk (`internal/layerfs`, mounted by the bash bridge at `/workspace`). It is never shared between sessions. |
| **sandbox** | a named, tenant-scoped *device view*: mounts (host directories virtualized read-only), a command view, ENV, quota, rules and an owner. It is shareable by reference. |
| **device** | one mounted host directory inside a sandbox (the SSH-inspired unit: `sandbox:path`). |
| **workspace transfer** | an explicit `sandbox cp` between the Bot workspace and a sandbox device. The only way content crosses the boundary. |
| **guardian** | a rule mode: an intercepted request is decided by the owning Bot; denial by default on timeout. |
| **root sandbox** | the reserved name and kind for the deployment's host view: every configured host root is mapped read-only at `/host` (or `/host/<n>` when several are configured) and every configured host command is a mapped capability. It is created explicitly (never by the default install), cannot map `/`, and is not a general-purpose host shell. |

## 2. The workspace/sandbox boundary (non-negotiable)

1. A workspace is the Bot's private disk. It is keyed by `(tenant, session)` and is
   content-addressed; it is not a directory another Bot can mount.
2. A sandbox is an external device. Mount paths are declared by the definition and are
   **never** `/workspace`:
   - the host mount default is `/host`;
   - `/` is refused (a host root mapped at the sandbox root would make the sandbox the
     whole OS without a rule boundary, and gbash's layout must own `/`);
   - `/workspace`, `/bin`, `/usr/bin`, `/tmp` and their subtrees are reserved.
3. `sandbox run` mounts the sandbox's devices only. The Bot's workspace is **not**
   mounted into a sandbox run, so `run` cannot read or write workspace content by
   accident. The session's cwd is the first device mount (or `/workspace` scratch for a
   virtual sandbox with no device).
4. Content moves only through `sandbox cp` (slice 1b). The primitive is directional,
   bounded and audited; it is never a mount of one plane into the other.
5. A Bot passes a *reference* (sandbox id + the granted rule subset), never a
   credential. The recipient's run is evaluated against the granted subset only
   (slice 3).

## 3. Honest execution model: virtual shell plus explicit mapped host commands

**gbash is the shell.** It has no real processes of its own, `$$ == 1`, no network,
and the command registry is the only virtual command source; explicit
`executable` mappings are the separate host-command source (§3.1). In this change:

- a `host` sandbox is a **virtualized read-only file view** of a host directory:
  `gbash/fs.HostFS` (root-confined, symlink traversal denied by the bridge policy)
  mounted at the sandbox mount point. It exposes files the keel process can read; it
  does not execute host binaries.
- a command rule selects which **virtual commands** (gbash registry names) exist in
  the sandbox. `ls`/`cat` read through the mapped device; a command rule without
  `executable` never reaches a host binary.
- a `virtual` sandbox has no host device; `run` sees the gbash base (in-memory) plus
  the session scratch.

### 3.1 Mapped host commands (slice 1c, implemented)

A command rule may set `executable` to an absolute host binary. That is an explicit
**capability grant**, not a general host shell:

- the deployment configures the executable roots (`KEEL_SANDBOX_HOST_PATH`, default
  the process PATH) and, for the root template, the command names to resolve
  (`KEEL_SANDBOX_HOST_COMMANDS`, default `browser,git`, no shell or interpreter). A rule
  outside those roots is refused (`sandbox_host_command_denied`).
- create and every run canonicalize the executable with `EvalSymlinks`; a binary
  swapped for a symlink after create is refused before the session is built.
- the command view, alias mapping and guardian gate are unchanged and are evaluated
  before the process starts. A host command therefore cannot bypass a command deny
  or guardian rule.
- the wrapper resolves every argv token that can denote a path against the sandbox
  cwd and translates it through the effective mounts after applying the file rules:
  absolute paths, bare relative names (when they exist under cwd), path-like relative
  tokens (containing `/`, `\` or `.`), attached short-option values (`-f<path>`,
  `-f=<path>`, `-DNAME=<path>`), comma-joined or bundled option paths, `--flag=<path>`
  values, and operands after `--`. A path-like attached value with no existing target
  is a typed denial, and a numeric token is checked when a same-named cwd file exists.
  Pure flags and option strings that name no existing cwd file (`-n`, `-Wl,-z,now`)
  stay verbatim. A path outside every device is a typed denial before exec. The child's
  cwd is the translated device path (or the run's throwaway scratch).
- the child environment is constructed, never inherited: `PATH` is the configured
  executable roots, `HOME`/`TMPDIR` are the throwaway scratch, and shell/loader
  variables (`PATH`, `LD_*`, `DYLD_*`, `BASH_ENV`, ...) are stripped. Definition ENV
  and script-local non-reserved variables survive.
- the process runs in its own process group; timeout, caller cancellation and the
  output-budget termination kill the group. Exit code, bounded stdout/stderr,
  `timedOut`, `canceled`, duration and a `sandbox.host_command` audit event are
  returned.

**Boundary, stated honestly:** the mapped binary runs as a real host process under the
keel identity. The sandbox file rules constrain the gbash file view and the translated
argv/cwd; they are **not** an OS syscall sandbox around the binary. `node -e` or
`python -c` can read paths the binary can read. A mapped executable is therefore a
trusted deployment capability (like an SSH forced command), only explicit allowlisted
binaries may be mapped, and OS-level syscall containment is a separate hardening
decision; it is not silently implied by this slice. Inherited host protections (§8.1)
follow the same boundary: they gate the gbash view and the translated argv/cwd, not a
path the binary opens itself.

An operator **may** explicitly map a shell or interpreter (`sh`, `bash`, `python`):
that is an allowlisted command capability, not a defaulted generic shell, and it runs
under the same boundary (file rules gate the sandbox view and translated argv/cwd,
not the binary's own syscalls). The root template does not include shells. A generic
host shell as a default/unmapped surface remains a separate decision; slice 1c has
none, and `docs/GBASH-CONTRACT.md` §3/§4 still pins the gbash adapter itself to no
`os/exec`.

## 4. Definition model

```text
Sandbox {
  id            uuid
  name          token, tenant-unique; "root" is reserved for kind root
  kind          "host" | "virtual" | "root"
  owner         { tenantID, botID, accountID }   // recorded at create from the caller
  mounts[]      { point, hostPath, readOnly }    // host kind: 1..8; virtual kind: none; root: derived
  files         { default: allow|deny, rules[]: { mode, path, alias? } }
  commands      { default: allow|deny, rules[]: { mode, name, executable?, alias? } }
  env           map[string]string                // non-secret config only
  quota         { cpuMillis, memoryBytes, diskBytes,  // declared, see §12
                  maxConcurrency, maxCommandBytes, maxOutputBytes, runTimeoutMs }
  guardianTimeoutMs
  revision, createdAt, updatedAt
}
```

- `kind: host` requires at least one mount and at least one command rule (a sandbox
  whose command view is empty is not useful and is almost always a mistake).
- `kind: virtual` must not declare mounts or file rules, and must not map a host
  executable.
- `kind: root` must be named `root`, must not supply mounts, file rules or command
  rules, and is refused when the deployment exposes no host roots (`sandbox_host_root_denied`)
  or no mapped host commands (`sandbox_host_command_denied`). Validation derives its
  mounts from `HostRoots` and its command rules from the resolved host command map;
  the stored definition carries the derived values so later policy checks see one
  representation.
- a command rule's `executable` is an explicit host capability (§3.1): absolute,
  regular, executable, canonicalized, outside forbidden roots and inside a configured
  host executable root. It is refused on a deny rule and on a virtual sandbox; a
  guardian rule may carry it (the guardian intercepts the command identity).
- `hostPath` must be absolute, an existing directory, not `/`, not a symlink escape,
  and inside a deployment-configured host root allowlist (`KEEL_SANDBOX_HOST_ROOTS`).
  With no roots configured, `host` sandboxes are refused (fail closed); the default
  install never exposes a host directory.
- `readOnly` must be `true` in slice 1. A writable host mount is a separate decision:
  it would make `sandbox run` write through to the host without the layerfs capture
  semantics.
- ENV: uppercase `NAME` grammar, bounded count/size, reserved names refused
  (`PATH`, `PWD`, `SHELL`, `OLDPWD`, `IFS`, `LD_*`). Sandbox ENV is not a secret store;
  credentials stay in `.env.team` / `.env.personal`.

## 5. Rule language

Modes: `allow`, `deny`, `guardian`. Evaluation is deterministic:

- **File rules** are evaluated only inside a declared device mount.
  - a path under a mount: `deny` wins over `guardian`, `guardian` wins over `allow`;
    no matching rule uses the definition's `files.default` (`allow` for a mapped
    device is the explicit grant of the mount itself);
  - a write-class action (`write`, `mkdir`, `remove`, `rename`) on a read-only device
    is always denied (`read_only_mount`), regardless of rules;
  - a path outside every device mount is denied (`outside_sandbox_mounts`) — the
    gbash base is not a device. The sandbox layout (`/bin`, `/usr/bin`, `/tmp`) and
    the scratch `/workspace` are always readable; `/workspace` and `/tmp` are the only
    writable roots.
- **Command rules** define the command view. The command source is gbash's
  registry plus the definition's explicitly mapped host commands; `bashbridge.Command`
  is the registry's injection seam (keel-owned and host-command wrappers ride it).
  The full registry stays installed and the view is enforced at
  the session policy gate, not by filtering the registry: a filtered registry makes
  a refused name disappear, and the shell then reports only a text "command not
  found" with no structural event — indistinguishable from a command that printed
  the same text. Policy-gate enforcement gives every refusal a structural
  `policy.denied` trace event (the denial channel):
  - `deny` removes the name from the view; `allow` keeps it; `guardian` keeps it but
    every execution is intercepted (the command runs only after an allow decision);
  - `commands.default = deny` is the whitelist mode (only named commands exist) and is
    the default; `allow` is the blacklist mode (all registry names exist except the
    denied ones, plus explicitly mapped host commands). Blacklist mode exposes shells, archivers and signal tools
    (`bash`, `sh`, `tar`, `dd`, `chmod`, `kill`, ...) and therefore requires
    `defaultAllowAcknowledged`; it is never a silent default;
  - a name outside the view is a typed denial (`command_not_in_view`) derived from
    the shell's structural `policy.denied` event, never from stderr text. A command
    can print any message; a flood of stderr cannot hide a refusal, and text that
    looks like a refusal cannot create one;
  - `echo` is always allowed as a pure shell builtin (printing/state only); an
    explicit deny rule still wins.
- **Aliases**:
  - a file rule alias exposes the rule's subtree at a second sandbox path (an
    additional read-only mount of the same host subtree); alias points may not
    collide with an existing mount or another alias (equal, ancestor or
    descendant), and the aliased subtree may not overlap a deny
    or guardian rule. The evaluator also translates an alias path back to its
    source subtree before matching, so an alias can never route around a protected
    path even if a rule form reaches the evaluator without passing create-time
    validation; a declared mount is authoritative and is never translated through
    an alias;
  - a command rule alias registers an additional name that resolves to the same
    registry command (`list -> ls`); the alias is part of the command view. It is
    refused on deny and guardian rules: a guardian rule covers the command
    identity, and an alias would be a second name the interception could miss. The
    policy gate additionally resolves an alias to its target before consulting a
    guardian rule (second line of defence).
- **Inherited host protections (slice 1d).** A deny or guardian file rule is a
  statement about its canonical host subtree, not only about the definition whose
  name declared it. Every run derives the tenant's protection set from the live
  definitions and applies it to the host path each file request resolves to,
  including alias mounts and a sibling that mounts the same subtree at a different
  sandbox point. Precedence is deny > guardian > allow across the running
  definition and every declaration. An inherited guardian is decided by the owner
  of the declaring definition; every matching declaration must allow. The
  relation is per tenant, does not cross a tenant boundary, and does not widen a
  definition's command view. See §8.1.

## 6. Execution (`sandbox run`)

1. Resolve the definition by name/id in the caller's tenant.
2. Require the caller to be the definition's owner Bot (or owning account) — slice 1;
   reference passing adds granted subset evaluation (slice 3).
3. Admit the run: per-sandbox concurrency semaphore (typed `quota_exceeded` when
   full; no implicit queueing), command-bytes bound, run timeout (definition bound,
   the call may not widen it).
4. Re-canonicalize and re-validate every device root, including every alias root,
   immediately before building the shell: `EvalSymlinks` then the same
   `HostRoots`/`ForbiddenRoots` containment as create time. Create-time validation
   cannot see a directory replaced by a symlink after the definition was accepted;
   an alias root is derived from a sandbox path and is never trusted unresolved.
   At the same point, derive the tenant's host-protection index (§8.1) from the
   live definitions and fold it into the session policy. A protection set that
   cannot be evaluated refuses the run (`sandbox_protection_unavailable`) instead
   of executing without its inherited rules.
5. Build one gbash session per call through `internal/bashbridge`:
   - the workspace mount is a throwaway temp root at `/workspace` (no capture, no
     layerfs write-through);
   - each device is a read-only HostFS mount of its canonicalized root; aliases are
     extra mounts;
   - the registry is the full gbash registry plus keel injections and the definition's
     mapped host command wrappers; the command view is enforced by the policy gate
     (see §5), so refusals are structural events;
   - ENV is the definition's ENV (merged over the bridge base env); a mapped host
     command gets the sanitized child environment of §3.1 instead of the bridge env;
   - the session policy hook enforces §5 file rules and guardian command rules; a
     mapped host command's absolute sandbox path arguments and cwd are additionally
     passed through the same file rules and translated to host paths before exec.
6. Execute the script with a context deadline; stdout/stderr are captured through a
   bounded window (`maxOutputBytes`) AND the combined byte volume is enforced: when
   the run exceeds the budget the context is canceled (for a host command the process
   group is killed), the result is flagged truncated and carries a typed
   `quota_exceeded` denial. Retention alone would hide output without bounding work.
7. Denials come from two structural sources only: this package's own policy
   decisions, and the shell's `policy.denied` trace events (which also report the
   bridge's command view and base-policy refusals). Stderr text is never evidence.
8. Return `{exitCode, stdout, stderr, timedOut, duration, denials[]}`. A run with any
   denial returns the typed error code of the first denial and still carries the
   partial output and every denial.
9. Audit every run and every denial as a structured event (§13); a guardian allow is
   audited exactly like a guardian deny.

There is no shell-level timeout command and no `ExecutionRequest.Timeout`; keel's
timeout cancels the context and reports `sandbox_timeout`.

## 7. Transfer: `sandbox cp` (design-only; slice 1b)

`cp <sandbox>:<path> /workspace/<path>` and `cp /workspace/<path> <sandbox>:<path>`.

- direction is explicit and each direction has its own permission posture: reading a
  device requires the same file rules as a read; writing a device requires a writable
  device (not slice 1) and `sandbox.manage`;
- bounded by `maxFileBytes`, `maxFiles` and a total byte budget; a page/offset form
  supports large files;
- the copied bytes are hashed (sha256) on both sides; a mismatch aborts and records a
  failed event; the workspace side commit is the normal `fs.write` path (hash is the
  content identity), so a copy is an ordinary, replayable file write;
- every transfer is audited with direction, sandbox, path, size, hash and caller.

## 8. Relations: host protection (implemented) and reference passing (design-only)

### 8.1 Host protection is bound to the declaring definition (slice 1d, implemented)

Issue #179. A deny or guardian file rule is a statement about the canonical host
subtree it names, not only about the definition whose name declared it. The relation
is `(tenant, canonical host prefix) -> (mode, declaring definition)`:

- the index is **derived** at run time from the tenant's live definitions, not stored
  as a second relation table. The definitions registry is the durable source of truth,
  so create/update/delete/recreate and sibling creation cannot drift from the declared
  protections; there are no half-built tuples;
- a definition's canonical mount root is stored at create (`EvalSymlinks` plus the
  catalog containment checks). The protection prefix is that root plus the rule's
  sandbox path, and every request maps its sandbox path (declared mount or alias) to
  the canonical host path before matching;
- precedence is deny > guardian > allow across the running definition and every
  declaration. An inherited guardian asks the declaring definition's owner (the
  declaration is what withholds the reach), and every matching declaration must
  allow. The guardian prompt names the declaring sandbox;
- a create that maps a host root already covered by a more restrictive definition is
  accepted because it inherits the restriction at run time (the "inherit" branch of
  #179). It does not copy the rule into its own document, so a later tightening or an
  approved removal applies without a stale second copy;
- only explicit `deny`/`guardian` file rules are protections. A file DEFAULT is not a
  named subject, for the same reason the delete/recreate gate does not treat it as
  one: `files.default=deny` is how an ordinary allowlisted sandbox is spelled, so a
  default-deny sandbox protects itself but does not tenant-wide-protect the rest of
  the root. Command rules are not inherited either; they are properties of the
  running definition's command view. The relation binds host file reach;
- an unevaluable protection set (a stored definition whose protected rule names no
  device, or a definitions read failure) refuses the run with
  `sandbox_protection_unavailable`; the run never executes without its inherited
  rules.

Scope and boundary, stated honestly:

- the relation is **tenant-scoped**. A host root shared by two tenants is a deployment
  configuration choice; tenant A's guardian does not constrain tenant B. Cross-tenant
  host sharing is not a sibling definition and remains a deployment decision;
- the relation is lexical over canonical mount roots, like every file rule. It does
  not resolve hard links. The gbash shell still denies symlink traversal; a mapped
  host binary's own syscalls are outside the file-rule boundary (§3.1), so an
  inherited protection gates its translated argv/cwd, not a path the binary opens
  itself or a symlink inside the mounted root that its syscall follows;
- this is not the slice-3 reference relation. Viewer/editor/owner tuples, granted rule
  subsets, resource-scoped `sandbox.*` keys and revocation remain slice 3 (tasks
  3.1–3.3). The host-protection index is the minimal relation this slice needed and is
  derived from the definitions, not a general tuple store.

### 8.2 Reference passing (design-only; slice 3)

A Bot hands another Bot a **reference**: sandbox id + the granted rule subset (and
nothing else). The recipient's `run`/`cp` evaluates against the intersection of the
sandbox's rules and the granted subset. Credentials never travel: a sandbox has none,
and the host roots are deployment configuration the model never sees. Slice 3 adds the
`sandbox` relation resource (viewer/editor/owner tuples) so `sandbox.read`/`run`
become resource-scoped; slice 1 keys stay tenant-level (§10).

## 9. Guardian protocol (interception in slice 1; decision loop in slice 2)

Interception points: the session policy hook (file actions, command names and closed
builtins). A guardian match produces one request:

```text
GuardianRequest { id, tenantID, sandboxID, sandboxName, owner, kind: command|builtin|file,
                  subject, resolved, rule, action?, callerBot, callerAccount,
                  callerSessionId, deadline }
```

- Slice 1: the sandbox service consults an injected `Guardian`; nil (no transport
  wired) or a timeout denies (`guardian_unavailable` / `guardian_timeout`), the
  denial is recorded and the run result carries it. Denial by default is the safe
  half of the protocol and is what the accept tests exercise.
- Slice 2 (implemented): `internal/sandboxguardian.Transport` opens a real
  `sandbox.guardian` decision through `harnessext.DecisionBroker` (prompt,
  Allow/Deny options, free text for a reason, `guardianTimeoutMs` deadline) on the
  owning (parent) Bot's session. The session is the highest session in the run's
  sub-agent parent chain whose ownership matches the sandbox `Owner` (bot handle
  first, then owning account); a session-less run cannot ask and is
  `guardian_unavailable`. The parent decides with the `sandbox decide {requestId,
  decision, reason}` action on the same `sandbox` tool, or through the existing
  `POST /v1/sessions/{id}/decisions/{decisionId}` route. Only the exact parent
  session and the sandbox owner principal may answer; a child, sibling, other
  session of the owner or another tenant is refused. The HTTP route's
  `session.write` gate is not an owner gate: the API asks the sandbox service's
  `GuardianAnswerAuthorizer` before recording the answer and attributes the
  decision answer to the authenticated owner principal, so the `sandbox.guardian`
  row carries `decided_by` on both the tool and HTTP paths. A free-text answer
  without an explicit Allow option is a denial.
- Authority: the authoritative object for this slice is the `sandbox.Definition`
  profile the service executes; the request carries its `Owner`. The guardian chain
  never reads the device-sandbox address row or a grant table, so it adds no second
  identity surface. When keel-bash-modules binds the address row to the profile, the
  binding decides which owner is authoritative; `GuardianRequest.Owner` is the only
  input to change. For a project/Bot-granted sandbox the parent is the sandbox
  owner, never the caller or the grantee: a grant authorizes a run, not the decision.
- Auditable: the decision row (prompt/deadline/answer/answeredBy), the approval
  provenance row (who answered, over which channel) and the structured
  `sandbox.guardian` log row (request, rule, resolved subject, decision, decider)
  carry request, decision, decider, reason and deadline; a denied request never
  executes the command or the file action.
- Slice 2 is backend/TUI-only: the decision is visible through the existing
  decisions list and SSE stream. A dedicated settings/notification UI (rendering a
  guardian prompt in the parent conversation) is a follow-up; no web Settings or
  board screen is touched.

## 10. Permissions

Three new keys, all **tenant-level** (`RelationNone`, scopes `tenant|all`) because
slice 1 sandboxes are tenant-global definitions with no relation tuples yet:

| key | risk | covers |
| --- | --- | --- |
| `sandbox.read` | normal | list/describe definitions, HTTP `GET /v1/sandboxes` |
| `sandbox.manage` | high | create/update/delete definitions (maps host directories) |
| `sandbox.run` | high | execute a command in a sandbox |

Rationale (the design must justify not reusing existing keys):

- **not `shell.exec`**: `shell.exec` is the Bot's own session sandbox (its private
  workspace, captured into layerfs). `sandbox.run` reaches an external, shared device
  whose content other sessions may also use. Reusing `shell.exec` would silently give
  every shell-capable Bot host-file reach and would make the two capabilities
  impossible to revoke independently.
- **not `file.read`/`file.write`**: those are tenant blob-storage keys; a sandbox is
  not a blob and its paths are rules, not object ids.
- `sandbox.manage` and `sandbox.run` are independent: an operator may run devices
  without being able to map new host directories, and a tenant administrator may
  configure devices without executing in them.
- Slice 1 registers `sandbox.*` in `tenant-admin` (all keys at tenant scope) and the
  tool permission map; it does not add them to `bot-operator` (a Bot that can map host
  directories is a deliberate grant). The tool catalog test pins the tenant-admin
  preset instead, like the owner tool.
- When reference passing lands (slice 3), the keys become resource-scoped on a
  `sandbox` relation and the allowed scopes widen; that is a breaking change recorded
  in that slice.

HTTP: `GET /v1/sandboxes` is `ModeKey` + `sandbox.read` in the accessgate matrix;
`POST /v1/sandboxes/{ref}/runs` is `ModeKey` + `sandbox.run` (the same key as the
tool's `run` action) and the handler re-checks it and passes the authenticated
principal as the caller.
Tool: `sandbox` actions map to the keys above in `internal/toolsurface/permissions.go`.

## 11. Storage (slice 1 boundary)

The sandbox definitions live in a **process-local registry** behind a `Definitions`
interface, keyed by tenant, with name uniqueness and revisions. This is deliberate:

- a sandbox maps host paths on **this node**; a shared database row created on another
  replica would name a path that does not exist there. Durable storage must be
  node-affine (or a definition must declare affinity) — that is a separate task;
- the settings page (slice 4) and `sandbox cp` audit rows need the durable store and
  land with it.

Honest consequence: definitions are lost on restart in slice 1. The registry is
seeded empty; no definition is auto-created and the default install exposes no host
directory. The design records the node-affinity requirement so the later store does
not repeat the mistake. The host-protection relation (§8.1) adds no store of its own:
it is derived per run from the tenant's definitions, so it inherits exactly the same
durability boundary as the definitions.

## 12. Quota

Fields exist for all four dimensions:
`cpuMillis`, `memoryBytes`, `diskBytes`, `maxConcurrency`, `maxCommandBytes`,
`maxOutputBytes`, `runTimeoutMs`.

Enforced in slice 1:

- `maxConcurrency`: per-sandbox semaphore; a run that finds no slot is refused
  (`quota_exceeded`) instead of queueing;
- `maxCommandBytes`: a script larger than the bound is refused before execution;
- `maxOutputBytes`: a hard combined byte ceiling across stdout and stderr. When the
  run passes it, the context is canceled (the run terminates) and the result carries
  a `quota_exceeded` denial plus the retained head of each stream; retention alone
  only hides output, it does not bound work;
- `runTimeoutMs`: wall-clock deadline (`sandbox_timeout`).

Declared, **not enforced** in slice 1: `cpuMillis`, `memoryBytes`, `diskBytes`. A
virtual gbash sandbox has no processes, no resident memory and no writable device, so
these have no measurable subject. They are recorded so the real-process slice (which
must enforce them with OS controls) and the writable-device slice (disk) have the
contract already in place. This document states the gap instead of implying the
numbers are enforced.

## 13. Security and audit

- No host `/` mapping; reserved mount points; host roots allowlist; symlink escapes
  denied by `HostFS` confinement plus `policy.SymlinkDeny`; the layerfs/CAS root is
  forbidden as a host root (a mapped CAS would leak other sessions' objects).
- Host mounts are read-only; the bridge refuses write-intent opens and the sandbox
  policy denies write-class actions before the backend sees them.
- Mapped host commands are explicit deployment capabilities: only allowlisted
  executable roots, re-canonicalized at create and at every run; no generic host
  shell, no inherited keel environment and no network transport is added. Their own
  syscalls are outside the file-rule boundary (§3.1), so a mapped executable is a
  trusted grant rather than an OS sandbox.
- No network and no host binaries through the gbash registry itself (gbash contract);
  a sandbox cannot become an exfiltration channel beyond the files and commands its
  definition maps (the model can still read those and print them — that is the
  capability, not a bug).
- Guardian denies by default: an unwired transport or a missed deadline never
  executes the request.
- Delete of a definition carrying explicit guardian/deny rules needs the same
  approval, and a same-name recreate is compared against the deleted definition
  (a tombstone). The deny DEFAULT is not a protection: `commands.default=deny` is
  how every ordinary sandbox is spelled, and treating it as protected would make
  delete unreachable while protecting no named subject.
- Host protection is bound to the declaring definition (slice 1d, issue #179): a
  deny/guardian file rule protects its canonical host subtree for every definition in
  the tenant that reaches it. The index is derived per run from the live definitions
  (§8.1), so siblings, create/update/delete/recreate and order of creation cannot
  shed it; an inherited guardian is decided by the declaring definition's owner, and
  an unevaluable set fails the run closed. The boundary is tenant-scoped and lexical
  (§8.1); a mapped binary's own syscalls and cross-tenant host-root sharing remain
  outside the claim.
- An update that loosens the definition (removes/weakens a guardian or deny rule,
  changes a default to allow, adds or moves a device, exposes a new alias) needs an
  operator-controlled `Approver` to verify a consent handle. Slice 1 wires no
  approver and the model-facing tool cannot supply its own token, so a loosening
  always fails closed; every refusal and every approved loosening is audited with
  the actor and reason.
- Audit events (slice 1: structured log records with fixed keys; durable rows in
  slice 2): `sandbox.create|update|delete`, `sandbox.run` (caller, sandbox, exit,
  duration, bytes), `sandbox.denied` (kind, subject, rule, reason),
  `sandbox.guardian` (request, decision, decider, deadline),
  `sandbox.host_command` (command name, exit, duration, timed_out, canceled).

## 14. Slice plan

1. **Slice 1**: primitives + rule language + host read-only device + command view +
   guardian interception/timeout + quota + read surface.
1b. **Transfer**: `sandbox cp` with limits, hashes and audit; durable definitions.
1c. **Host capability mapping (implemented)**: explicit mapped host executables with
   executable-path allowlisting, the derived `root` sandbox, sanitized host process
   execution (stdout/stderr/exit/timeout/cancel/audit) and the `sandbox.run` HTTP run
   route. OS-level syscall confinement of a mapped binary is not claimed; see §3.1.
1d. **Host protection binding (implemented, #179)**: a deny/guardian file rule is
   bound to its canonical host subtree and inherited by every definition in the
   tenant that reaches it; the index is derived from the live definitions, an
   inherited guardian is decided by the declaring owner, and an unevaluable set fails
   the run closed. This is not the slice-3 reference relation (§8.1).
2. **Guardian loop (implemented)**: the owning parent Bot's durable decision,
   `sandbox decide`, approval provenance and the fail-closed timeout.
3. **Multi-device and reference passing**: several devices per Bot, granted subsets,
   `sandbox` relation tuples and resource-scoped keys.
4. **Settings**: sandbox management page with all five states.

`openspec/changes/keel-sandbox/tasks.md` carries these as unchecked tasks; a slice is
claimable only when its tasks are checked with evidence.

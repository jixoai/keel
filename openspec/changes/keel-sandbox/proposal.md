# Proposal: keel-sandbox

> Issue: `jixoai/keel#159` (Owner escalation). Baseline: `origin/main` @ `3a474af5`.
> This change is **design + slice 1 + slice 2 + slice 1c (host capability mapping) +
> slice 1d (host-root protection binding, #179)**; the transfer primitive, reference
> passing and the settings UI are recorded slices that this PR does not claim.

## Why

OwnerBot measured the current product and the result is correct but insufficient: every
Bot session is an isolated layerfs workspace (`Scope{TenantID, SessionID}` mounted at
`/workspace`), gbash exposes a virtual shell with no host binaries, no network and no
host files. Two consequences follow:

1. a Bot cannot see the machine it runs on (no mapped host directories, no curated
   command view, no ENV), and
2. two Bots cannot exchange files at all: the workspace is private by construction and
   there is no shared medium.

The Owner's direction (issue #159): model the host OS as a `root` sandbox and let a
tenant create further sandboxes that map host directories, commands and ENV with
blacklist/whitelist/guardian rules. Bots read/write sandbox files directly, transfer
content between their workspace and a sandbox, and pass sandbox references to other
Bots. The model is inspired by SSH (a named capability view) but is **not SSH**: there
are no credentials, no network transports and no host login.

## What Changes

### 1. A capability model, not a new shell

A sandbox is a named, tenant-scoped **device view**: mounts, file rules, command rules,
ENV, quota and an owner. A Bot's `/workspace` stays its private content-addressed disk
(layerfs); a sandbox is an external, shareable device. The two are separate planes:

- `sandbox run` executes inside the sandbox only (no `/workspace` mount);
- content moves only through the explicit `sandbox cp` primitive (slice 1b);
- a host directory is mounted read-only at a dedicated path (`/host`), never as `/`,
  never as the workspace;
- a sandbox may not occupy the `/workspace` path, so a workspace can never be
  mistaken for a sandbox or vice versa.

### 2. Rules: allow / deny / guardian, with aliases

- File rules: `allow` / `deny` / `guardian` over sandbox path prefixes, with an alias
  that exposes the same subtree at a second sandbox path (a mount alias).
- Command rules: `allow` / `deny` / `guardian` over the gbash registry names and, since
  slice 1c, explicit mapped host executables (`executable`); the command view of a
  session is exactly the allowlist (a command outside it is a typed denial, not a
  silent 127). A mapped executable is an explicit deployment capability, not a
  generic host shell.
- Guardian: an intercepted file/command request becomes a decision request for the
  owning (parent) Bot; timeout denies by default and the decision is auditable.

### 3. Slice 1 (this PR): the primitives and the rule language

- `sandbox` model-callable tool: `list | create | update | delete | run`.
- Two rule sources: a host directory read-only mount virtualized through gbash's
  `HostFS`, and a command allowlist implemented through the gbash registry (the
  bridge's existing `Command` injection seam plus a per-session registry filter).
- Permission keys `sandbox.read` / `sandbox.manage` / `sandbox.run`, registered in
  the access catalog, the tool permission map and the HTTP route matrix.
- `GET /v1/sandboxes` (permission-gated) as the read surface a future settings page
  consumes.
- Guardian **interception + deny-on-timeout + audit event**; the notify/decide
  transport is slice 2.
- Quota enforcement: concurrent runs, command bytes, output bytes, run timeout.

### 3a. Slice 1c (this PR): host capability mapping and the operator run route

- A command rule may map an allowlisted host executable (`executable`); the
  deployment configures executable roots (`KEEL_SANDBOX_HOST_PATH`) and the root
  template names (`KEEL_SANDBOX_HOST_COMMANDS`). Create and every run canonicalize
  the binary, so a symlink swap is refused.
- `kind:"root"` derives the deployment's host mapping: configured host roots read-only
  at `/host` (or `/host/<n>`) plus one allow rule per resolved host command. It is
  created explicitly (never by the default install), must be named `root`, and is
  refused when the deployment exposes no host roots or no host commands.
- `sandbox run` over mapped host commands captures stdout/stderr/exit code, applies
  the command view/alias/guardian gate before process start, resolves and translates
  every path-denoting argv token (absolute, relative, attached short-option values,
  comma-joined/bundled option paths, `--flag=value`, operands after `--`) through the
  file rules, sanitizes ENV, kills the process group on timeout/cancellation/output
  budget, and audits `sandbox.host_command`. A path-like attached value with no target
  is a typed denial; a numeric token is checked when a same-named cwd file exists and
  stays verbatim otherwise.
- `POST /v1/sandboxes/{ref}/runs` is the operator HTTP run surface; it uses the
  existing `sandbox.run` key and passes the authenticated principal as the caller.
- Boundary: the mapped binary runs as a host process under the keel identity; the file
  rules constrain the shell view and translated argv/cwd, not the binary's syscalls.
  An operator may explicitly map a shell/interpreter as an allowlisted capability (the
  default root template does not); OS-level syscall containment remains a separate
  hardening decision (design §3.1).

### 3b. Slice 1d (#179): host protection is bound to the declaring definition

- A deny/guardian file rule is bound to its canonical host subtree, not to the
  definition name: every run derives the tenant's protection index from the live
  definitions and folds it into the file policy. A sibling over the same (or an
  overlapping) host root inherits the restriction (the #179 "inherit" branch), an
  inherited guardian is decided by the declaring definition's owner, and an
  unevaluable protection set fails the run closed.
- The relation is tenant-scoped and gates the gbash file view and a mapped command's
  translated argv/cwd; it does not claim OS syscall containment, hard-link resolution
  or cross-tenant host-root sharing. The general `sandbox` relation store and
  reference passing remain slice 3.

### 4. Explicitly not in slice 1/1c/1d

- `sandbox cp` (slice 1b): the transfer primitive, hash verification and audit rows.
- Guardian notify to the owning Bot and the `sandbox decide` primitive (slice 2).
- Reference passing between Bots and granted-rule subsets (slice 3). The derived
  host-protection relation from #179 lands in slice 1d; the general viewer/editor/
  owner tuple store is still slice 3.
- Settings page / five states (slice 4).
- Durable sandbox definitions (node-affine store) and durable audit rows.
- A generic real-process host shell or network shell, and OS-level syscall
  containment of mapped host binaries (design §3.1); an explicit mapped command is
  not a general host sandbox and its containment must not be inferred.

## Capabilities

### New Capabilities

- `sandbox`: the definition model, the workspace/sandbox boundary, the rule language,
  the guardian protocol, the permission gates and the honest execution model.

### Modified Capabilities

- `tool-surface`: the `sandbox` product extra tool is added to the model surface and
  to the permission map; the constant eleven builtin tools are unchanged.
- `identity-access`: three new tenant-level permission keys.

## Impact

- `internal/bashbridge` (per-session mounts, command view, policy hook and exit-status
  helpers), `internal/sandbox` (new; host command bridge, root kind and the derived
  host-protection index in `protection.go`), `internal/toolsurface` (sandbox tool +
  permission map), `internal/access` (three keys), `internal/accessgate` (two route
  rows), `internal/harnessapi` (list and run routes, protection refusal mapping),
  `cmd/keel` (catalog wiring, tool backend), `internal/sandboxguardian` (inherited
  guardian prompt/source fields),
  `web/src/data/permission-catalog.ts` + TUI catalogue count (display vocabulary).
- No store schema change in slice 1: definitions are process-local (design §11).
- No site documentation change.

# Proposal: keel-sandbox

> Issue: `jixoai/keel#159` (Owner escalation). Baseline: `origin/main` @ `3a474af5`.
> This change is **design + slice 1**; the transfer primitive, the guardian decision loop,
> reference passing and the settings UI are recorded slices that this PR does not claim.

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
- Command rules: `allow` / `deny` / `guardian` over the gbash registry names; the
  command view of a session is exactly the allowlist (a command outside it is a
  typed denial, not a silent 127).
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

### 4. Explicitly not in slice 1

- `sandbox cp` (slice 1b): the transfer primitive, hash verification and audit rows.
- Guardian notify to the owning Bot and the `sandbox decide` primitive (slice 2).
- Reference passing between Bots and granted-rule subsets (slice 3).
- Settings page / five states (slice 4).
- Durable sandbox definitions (node-affine store) and durable audit rows.
- Real host processes (see design §3: gbash is virtual; a real-process host sandbox is
  its own higher-risk decision).

## Capabilities

### New Capabilities

- `sandbox`: the definition model, the workspace/sandbox boundary, the rule language,
  the guardian protocol, the permission gates and the honest execution model.

### Modified Capabilities

- `tool-surface`: the `sandbox` product extra tool is added to the model surface and
  to the permission map; the constant eleven builtin tools are unchanged.
- `identity-access`: three new tenant-level permission keys.

## Impact

- `internal/bashbridge` (per-session mounts, command view, policy hook),
  `internal/sandbox` (new), `internal/toolsurface` (sandbox tool + permission map),
  `internal/access` (three keys), `internal/accessgate` (one route row),
  `internal/harnessapi` (list route), `cmd/keel` (wiring, tool backend),
  `web/src/data/permission-catalog.ts` + TUI catalogue count (display vocabulary).
- No store schema change in slice 1: definitions are process-local (design §11).
- No site documentation change.

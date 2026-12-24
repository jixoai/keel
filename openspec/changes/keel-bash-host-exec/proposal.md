# Proposal: keel-bash-host-exec (#621)

> Owner decision 2026-12-23 on issue [#599](https://github.com/jixoai/keel/issues/599)
> (comment `8012351918`), tracked as issue [#621](https://github.com/jixoai/keel/issues/621).
> Baseline `origin/main` `8d1056988`.
>
> **Design-only. This change implements no product code, adds no schema or
> `internal/` change, and does not merge.** All implementation tasks below are
> unchecked until a slice PR lands with its evidence. The contract is written as
> delta specs under `specs/` (validated `--strict`); archive moves them into
> `openspec/specs` only after the slices are delivered.

## Why

Owner ruled on #599: the session `bash` tool must be **open to host executables by
default** ("默认开放"), governed by the **permission system**, not by a deployment
environment variable or an ad-hoc grey list. The permission system must express
three modes — all-open, custom blacklist (default open + selected blocks),
custom whitelist (selected executables + alias mapping) — plus guardian-style
authentication on selected commands; "如果做不到，说明是权限系统的数据结构设计有问题，
需要破坏性升级". Today the session shell is a virtual gbash host with no host
binary reach (`internal/bashbridge/bridge.go:141-148`), host executables exist
only behind explicit sandbox definitions (`internal/sandbox/hostexec.go`), and
the permission system is an allow-only key→scope union with a boolean
`shell.exec` — it has no deny, no rule payload and no command-level scope.

## What Changes

### 1. Session bash hosts executables are open by default

The default install lets a session `bash` run host executables resolved from the
deployment's host executable roots (`internal/sandbox/definition.go`
`HostExecutableRoots`; `cmd/keel/sandbox_tool.go:282-305` defaults the roots to
the process PATH). `node`, `git` and the rest of the host PATH are reachable by
default under the session principal's `shell.exec` grant; child agents created by
the OwnerBot inherit the same open default ("创建出来的子代理是自由的"). Virtual
gbash commands and keel-injected commands (`jobs`/`ps`/`nohup`, and `keel` from
`keel-bash-modules` slice 1b) stay the shell's own command surface and keep
precedence over host binaries of the same name.

### 2. Permission system three modes + guardian (breaking structural upgrade)

The current `internal/access` model cannot express this: `Grant{Key, Scope}` is
allow-only by construction (`internal/access/grants.go:13-15`), effective grants
are a widest-scope union (`grants.go:95-130`), and `shell.exec` is a boolean
resource-scoped key (`internal/access/keys.go:408`). The design makes the
**breaking permission-structure upgrade** Owner called for:

- a typed executable policy document `PermissionPolicy` (`kind:
  shell.host_exec`, `{default: allow|deny, rules[]: {mode: allow|deny|guardian,
  name?, pattern?, alias?, executable?}}`) with the semantics of
  `internal/sandbox`'s `CommandPolicy` (`default` + allow/deny/guardian rules +
  alias), hoisted to one shared evaluator package `internal/execpolicy`;
  sandbox `CommandPolicy` delegates to it (no second rule engine; alias allowed
  only on `allow`, refusals match `definition.go:948-952`);
- a new `permission_policies` store (PG + SQLite tenant migration) scoped by
  subject `tenant | account | bot | session`, inherited down the chain; absence
  means the deployment default (all-open);
- one new permission key `shell.exec.policy` to read/write policy documents;
  `shell.exec` remains the gate that lets `bash` run at all and the policy
  decides which host executables;
- guardian rules reuse the existing durable decision chain (parent session,
  Allow/Deny, deadline, deny by default, audited), with the same semantics as
  #159; guardian is valid only on `bot`/`account`/`session` subjects (tenant
  scope has no single declaring authority) and a dedicated
  `bash.host_exec.guardian` decision kind + shared answer authorizer serve it;
- alpha zero-compat: no shim, no legacy env-configured mode; existing
  `shell.exec` holders become all-open by default, and a deployment that wants
  the old virtual-only behavior sets a tenant blacklist/whitelist policy.

### 3. One evaluator, one execution bridge

One evaluator (`internal/execpolicy`) decides all command rules for both the
sandbox and session bash; one host-process bridge (`internal/hostcmd`, `os/exec`
owner) runs host executables with a constructed environment, process-group kill
(on cancel/kill; a foreground timeout never kills and moves to a background
job), bounded output and workspace materialization, keeping
`internal/bashbridge` free of `os/exec` and of `internal/hostcmd`
(`docs/GBASH-CONTRACT.md` §4.3). The assembly layer builds host wrappers and
injects them through the existing `bashbridge` command injection seam and the
`keel-bash-modules` slice 1b per-session `ExtraCommands` seam.

### 4. Explicitly out of scope: temporary elevation (`sudo`)

Owner's `sudo vite` temporary elevation (5–10 min, Bot owner takes over) was
explicitly deferred: "我还没跟你仔细说过 sudo 的架构，所以你先别管先别做". This
change does **not** design or implement it; it is recorded as a separate future
design. No grey-list mid-run prompt is added (guardian is an explicit rule mode
in the policy, not an ad-hoc prompt).

### 5. Slices

S1 breaking model/schema + shared evaluator → S2 default-open wiring in
`bashbridge`/`jobqueue`/`hostcmd` with rule enforcement, guardian and audit →
S3 policy configuration surface (HTTP/CLI/OwnerBot `create_bot`/`update_bot`) →
S4 settings UI, docs, script-generated evidence and A/B/C review. Merge order,
tests and gates are detailed in `design.md` and `tasks.md`.

## Capabilities

### New Capabilities

- `shell-host-exec`: session bash host-executable resolution, the three policy
  modes plus guardian, scope inheritance, runtime boundary, audit and the
  consistency rules with the sandbox capability.

### Modified Capabilities

- `identity-access`: the allow-only permission invariant is scoped to key
  grants; executable policy documents become a first-class permission data
  structure; new key `shell.exec.policy`.
- `tool-surface`: `bash` host execution is governed by the effective policy;
  refusal is structural; `bash` gains the `decide` action for host-exec guardian
  requests.
- `sandbox`: the "generic real-process host shell MUST be a separate decision"
  requirement is resolved for session bash by this change; sandbox mapped
  commands and session host execution share one evaluator and the deployment
  host executable roots.

## Impact

- `internal/execpolicy` (new, pure evaluator hoisted from `internal/sandbox`),
  `internal/hostcmd` (new, the `os/exec` owner and workspace materialization),
  `internal/sandbox` (`definition.go`, `rules.go`, `hostexec.go` delegate),
  `internal/bashbridge` / `internal/jobqueue` (per-session policy hook,
  `ExtraCommands`/session-builder seam, structured denials; assembly-layer host
  wrappers so `internal/bashbridge` stays `os/exec`- and `internal/hostcmd`-free),
  `internal/access` (key + policy model), `internal/accesswire` /
  `internal/harnessapi` (policy HTTP surface and shared guardian answer gate),
  `internal/store` (policy table, PG + SQLite v32, `rlsTenantTables`),
  `cmd/keel` (`serve.go` wiring, OwnerBot tool, CLI, sandbox catalog reuse),
  `internal/toolsurface` + `internal/botteam` + `internal/harnessext` (`bash
  decide` action, permission row, coherence mirror, dispatch),
  `web/src/data/permission-catalog.ts` + settings UI + locales (S4).
- Documentation: `docs/GBASH-CONTRACT.md` amendment, deployment/security boundary
  docs and release notes (S4).
- No board module change, no `internal/boardintegration` change.

## Non-goals

- No `sudo` / temporary elevation design or implementation.
- No OS-level syscall containment or container isolation around host binaries;
  the host process runs as the keel identity (stated boundary, not a sandbox).
- No change to sandbox `root` creation semantics: a root sandbox remains an
  explicit device view; this change does not auto-create or auto-map host
  directories.
- No new model tool name: the eleven builtin tools are unchanged.
- No compatibility shim for the old virtual-only session shell behavior.

## Acceptance summary

1. Default install: a session with `shell.exec` runs host `node`/`git` from the
   `bash` tool (foreground and background job) when they are on the deployment's
   host executable roots; virtual gbash commands keep working.
2. A Bot/session policy can switch to blacklist (`deny node`/pattern `vite*`),
   whitelist (`allow node`, `allow git` with alias `g`), or guardian on a
   command; the call is refused with a typed structural denial, the guardian
   prompt reaches the parent Bot session, and every decision is audited.
3. Policy is stored per subject with inheritance; the OwnerBot can create a
   child Bot with an explicit policy or let it inherit the open default.
4. The sandbox `CommandPolicy` and session host-exec use one evaluator; no
   second rule engine exists; `internal/bashbridge` still has no `os/exec`.
5. Docs and release notes state the security boundary honestly; script-generated
   evidence with `UNCOVERED=0`; independent A/B/C review; P0/P1 zero.

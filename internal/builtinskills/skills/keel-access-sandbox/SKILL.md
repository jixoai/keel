---
name: keel-access-sandbox
description: "Built-in Keel manual: permission keys, grants and relations, the effective-permission rule, per-session access modes (ask/auto/full), sandbox/device tools, bash host-exec policy (shell.host_exec) and the approval/guardian surfaces."
license: MIT
---

# Keel Access, Sandbox & Shell Policy

## What it is

### Permission model

- **Permission keys** are the only authority vocabulary: a closed `domain.action` registry
  (`internal/access/keys.go`; the catalog is also returned by `owner list_permissions`). Do not
  invent a key that is not in the registry; a refused call names the required key verbatim.
- **Grants** attach a key + a **scope** to an account or a permission group. Scopes: `own`, `team`,
  `tenant`, `all`. Tenant-level keys accept only `tenant`/`all`; resource-scoped keys accept
  resource scopes (`own`/`team`/`tenant`/`all`) and additionally need a **relation** on the target
  resource (for example session `owner`/`editor`/`viewer`).
- **Effective permission** for a Bot run is `Account grants ∩ Harness permissions`, plus the
  resource relation. Role/Instruction grant nothing; a TeamBot is never a permission subject.
- Built-in permission groups: `super-admin` (all keys at scope all), `tenant-admin` (all keys at
  tenant scope), `bot-operator` (operate existing Bots/teams/tasks, no identity creation),
  `viewer` (read-only), `auditor` (audit + account/permission read).

Routes: `GET/POST /v1/accounts`, `/v1/roles`, `/v1/profiles`, `/v1/permission-groups` (+ membership
and grant sub-routes), `/v1/permission-policies` (host-exec policies, `shell.exec.policy`), and
`GET /v1/audit/events` (`audit.read`). Model-facing: `owner list_permissions {held?}` returns the
catalog and your held keys; `owner create_bot/update_bot` can only grant keys within your own
effective set.

### Access modes (per session, #745)

A session carries one access mode (`ask` default, `auto`, `full`) stating who answers guardian and
destructive-tool confirmations:

- `ask` — every confirmation goes to a human (the default).
- `auto` — non-destructive confirmations (sandbox file read/stat/lstat/readlink/readdir) are
  auto-allowed; destructive actions still ask a human.
- `full` — guardian and destructive confirmations are auto-allowed without a human question, still
  subject to hard policy denies.

Read it as `accessMode` on `GET /v1/sessions/{id}` (also `GET /v1/sessions/{id}/inputs`); change it
with `PATCH /v1/sessions/{id}/access-mode {"accessMode":"ask|auto|full"}`. The write requires
`session.write` on the session, an authenticated human principal (a bot/machine key is refused
403 `machine_principal_forbidden`; a bot must never lift its own confirmation gate), and answers
`{sessionId, accessMode, changed}`; an unchanged write is `changed:false` with no audit row, an
accepted change is audited as `session.access_mode`. Invalid values answer 400
`invalid_access_mode`. A child/fork session inherits the parent's mode. A frozen session keeps its
mode (metadata action, not content lock). Auto-allows record approval provenance with
`actor=access_mode`, `channel=mode`.

### Approvals and decisions

- **`approve` tool** — asks a human durably: `confirm {prompt, yesLabel?, noLabel?}` (approval;
  needs `approval.write`), `prompt`/`choice` (informational; `approval.read`). Supports
  `sensitive:true` for secrets (masked input, value never echoed), `timeoutMs` (default 5m, max
  24h) and `requestId` idempotency. The model cannot answer its own question; a timeout is a
  persisted `timed_out` (confirm's safe answer is "no").
- **Session decision routes** — `GET/POST /v1/sessions/{id}/decisions`, `GET
  /v1/sessions/{id}/decisions/stream`, `GET/POST /v1/sessions/{id}/decisions/{decisionId}`, `POST
  /v1/sessions/{id}/decisions/{decisionId}/deadline`; `GET /v1/sessions/{id}/approvals`, `GET
  /v1/sessions/{id}/approvals/{decisionId}` expose approval provenance.
- **Policy approvals** — `GET/POST /v1/policy-approvals/{decisionId}` (both require
  `shell.exec.policy`; answering also requires a human principal — a machine/bot key cannot
  approve). A loosening host-exec policy write opens one of these durably.

### Sandbox and devices

- **Sandbox** (`sandbox` product tool, `sandbox.read`/`sandbox.manage`/`sandbox.run`): a named,
  tenant-scoped capability view (`host`/`virtual`/`root` kind) with mounts (host directories mapped
  read-only under a sandbox point), file rules, command rules (allow/deny/guardian), ENV and quota.
  It is **not** the Bot workspace: a sandbox run does not mount `/workspace`; content moves only
  through explicit primitives. `sandbox` actions: `list`, `create`, `update`, `delete`, `run`,
  `decide` (answer a pending guardian request from the owning Parent Bot/account in the declared
  session). A host sandbox maps a host directory inside the deployment's `KEEL_SANDBOX_HOST_ROOTS`
  or a mapped executable inside `KEEL_SANDBOX_HOST_PATH` roots; forbidden roots include `KEEL_HOME`,
  CAS/layerfs and the ephemeral layerfs root. Root sandbox template commands default to
  `browser,git` (`KEEL_SANDBOX_HOST_COMMANDS`); shells/interpreters are never default. A mapped
  host command runs a real host process: its syscalls are not confined, so an executable mapping is
  a trusted capability. A guardian timeout denies by default.
- **Device** (`/v1/devices*`, `keel device`, `device.read`/`device.manage`): an SSH transport target
  (not an execution sandbox in this base). `keel device add --name --address ssh://user@host:port`
  probes reachability by default (`--no-probe` skips, recorded `probed=false`). Removal refuses while
  child sandboxes/sessions depend on it; `--force` requires a matching plan hash.
- **Device sandboxes** (`/v1/device-sandboxes*`, `keel sandbox list/show/create/delete/grant/revoke`,
  `sandbox.read`/`sandbox.manage`): named sandboxes rooted at a device (`device://<deviceId>` root,
  children `sandbox://<deviceId>/<name>`); `keel sandbox grant/revoke` changes only the project
  authorization group. Delete refuses children, sessions in use, or a device root.

### Session bash and host-exec policy

- The agent `bash` tool runs in a virtual shell (gbash) where `/workspace` is the session's layerfs
  workspace. The default virtual registry has no network tools (`curl`, `wget` are absent); the
  bridge mounts `/bin`, `/usr/bin`, `/tmp` as memory views and has no network access. `bash`
  actions: `run`, `jobs`, `checkpoint`, `decide`; permission keys: `shell.exec` for run/jobs/decide,
  `file.write` for checkpoint.
- **Host executables** are exposed to session bash only from the deployment's host executable roots
  (`KEEL_SANDBOX_HOST_PATH`, default process `PATH`) excluding forbidden roots (CAS, `KEEL_HOME`,
  temp layerfs). A host name that matches a virtual command or injected command keeps the
  virtual/injected one. `keel` is **not** injected in this build and should not be assumed.
- **Host-exec policy** (`shell.host_exec` key, `access.PolicyKindShellHostExec`): a typed document
  `{default: allow|deny, rules:[{mode: allow|deny|guardian, name|pattern|executable, alias?}]}`
  attached to a subject scope `session → bot → account → tenant`. When no scope has a row, the
  deployment default is all-open (allow). The effective chain is strictest-wins across scopes;
  deny > guardian > allow; exact and glob (`pattern`) rules matched, later stricter rules win; a
  guardian rule intercepts execution with a durable human question (timeout denies). Virtual shell
  commands/builtins honour only explicit exact-name rules; host binaries follow the full policy
  (default + rules). The `owner` tool's `create_bot`/`update_bot` accept an optional `hostExec`
  policy for the Bot scope; a policy wider than the caller's own effective chain is refused
  (`permission_denied`), and a loosening write opens an operator approval question and returns
  `permission_denied` with `consentRequired:true`, `decisionId`, `answerUrl` and a hint to retry
  with the same `requestId` and `consent` set to the approved decision id. The key
  `shell.exec.policy` is required to read/write policy documents.
- Host command policy route: `GET/PUT /v1/permission-policies`, `GET/DELETE
  /v1/permission-policies/{id}` (all `shell.exec.policy`), plus `keel permission policy
  list|show|set|delete` (a widening write exits 3 with the decision id). The write gate is
  `shell.exec.policy`; `keel permission` grammar includes only `policy`.
- **Browser tool** (`browser` product tool, `browser.use`): drives a logged-in BrowserPort profile
  with closed actions `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`,
  `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`. Bindings come from
  the trusted account principal (`accountRef`/`profileRef`), not from arbitrary arguments; a lease
  from `open` is required for read actions.

## When to use

- When a tool/route returns `permission_denied` and you need to explain or repair the grant.
- When configuring a Bot's own host-exec policy (`owner update_bot hostExec`) or a sandbox.
- When a bash command is denied (`policy.denied`/guardian) or a script needs a host binary.
- When a human must approve an action (`approve` tool or policy approval route).
- When diagnosing device/sandbox dependency refusals.

## How to use

1. **Ask what you hold.** `owner list_permissions {"held":true}` → keys/scopes you hold; the error's
   `requiredKey`/`reason`/`scope` names what is missing. Use `owner update_bot` only to grant keys
   you already hold (and include every existing key).
2. **For a human approval,** use the `approve` tool (`confirm` for yes/no; `prompt`/`choice` for
   input). If a prompt needs a secret, set `sensitive:true`. Reuse the same `requestId` on timeout
   to address the same question; pass a new one to ask again. Never answer your own approval.
3. **For host binaries in bash,** check the effective `shell.host_exec` chain: if no row exists the
   deployment default allows resolvable host names from configured roots; otherwise a deny default
   requires an allow/guardian rule. Ask a policy holder (`shell.exec.policy`) to update policy:
   `keel permission policy set --subject-kind bot|account|tenant|session --subject-id <id>
   --default allow|deny [--rule mode,name=...]`. A loosening needs human consent via
   `/v1/policy-approvals/{decisionId}`.
4. **For sandboxes,** create a definition with explicit mounts/commands/files/quota; `host`
   mounts require a deployment root and are read-only. Run a command with `sandbox {action:"run",
   sandbox:"<name>", command:"..."}`. A guardian rule opens a decision in the declaring parent
   session; answer with `sandbox {action:"decide", requestId, decision:"allow"|"deny"}` only from
   the owning parent Bot/account in that session.
5. **For a missing grant,** report the exact key and ask the owner/human to add it to the group or
   account through `/v1/permission-groups*` or `/v1/accounts*` (tenant keys required).

## Boundaries and forbidden

- **Never bypass permissions, relations or guardian/policy approvals.** Do not forge approvals,
  reuse another session's decision id, edit the database, or call operator-only surfaces from a
  Bot session.
- **Never grant more than you hold**, never give `scope:"all"` to a Bot (tenant-only cap), and
  never assign a Bot the deployment super-admin flag.
- **Never change a session's access mode from a Bot or machine key**; the route is human-only
  (403 `machine_principal_forbidden`). A Bot cannot lift its own guardian/confirmation gate; ask
  the owning human to switch the mode instead, and never claim the mode changed without reading
  `GET /v1/sessions/{id}` back.
- **Never treat `full` as a permission bypass**: hard policy denies, permission keys and resource
  relations still apply; only the human confirmation questions are skipped.
- **Never map a shell/interpreter into a sandbox by default**, and never assume a mapped host
  executable is syscall-confined; it runs as a real host process.
- **Never describe the virtual shell as a host shell**: no network, no host binaries except
  permitted wrappers, `/workspace` only. Do not assume `keel`, `curl`, `wget`, `node` or `git` are
  available in session bash.
- **Never treat a sandbox run as the session workspace**: `/workspace` is not mounted in a sandbox.
- **Never answer a policy approval from a bot key**; answering requires a human principal.
- **Never delete a device/sandbox with dependents** without explicit intent; removal refusals list
  dependencies; `--force` requires the current plan hash.
- **Never claim a host-exec policy loosening took effect** without the returned row/consent
  decision; the tool returns `permission_denied` + `consentRequired` until approved and replayed.
- **Never expose host paths** in tenant-facing text/audit; use executable basenames and permission
  keys.

## Example commands

List your held keys and inspect a refusal:

```json
{"action":"list_permissions","held":true}
```
```json
{"action":"update_bot","botId":"owner","hostExec":{"default":"deny","rules":[{"mode":"allow","name":"git"}]}}
```

Approve a human question:

```json
{"action":"confirm","prompt":"Allow the release script to publish?","yesLabel":"Allow","noLabel":"Deny"}
```
```json
{"action":"prompt","prompt":"Paste the new provider key","sensitive":true}
```

Host CLI for policy and sandbox:

```sh
keel permission policy list --kind shell.host_exec
keel permission policy show <policyId>
keel permission policy set --subject-kind tenant --subject-id <tenant> \
  --default deny --rule 'allow,name=git' --reason "tighten executables"
keel sandbox list
keel sandbox create --device <deviceId> --address device://<deviceId>
keel device list
```

Model sandbox tool:

```json
{"action":"list"}
```
```json
{"action":"run","sandbox":"root","command":"git --version"}
```

## On failure

- `permission_denied` with `requiredKey`: the caller lacks that key/relation. Read
  `list_permissions`; ask for the grant; do not retry with another identity. With
  `consentRequired:true` on a hostExec update: open/answer the policy approval as a human, then
  retry the exact call with the same `requestId` and `consent:<decisionId>`; terminal denials
  (`policy_consent_denied`/`expired`) require a new request id.
- `policy_not_approved` / `policy_consent_unavailable`: the approval is pending or the decision
  broker is not wired; do not bypass, report the decision id/answer URL.
- `sandbox` `not_wired`: the deployment has no sandbox backend; report the code.
- `policy.denied` with `Reason: the command is not in this sandbox's command view` or a deny mark:
  the command is outside the effective host-exec chain; ask for a policy rule or use a permitted
  path. Do not try to escape the view with absolute paths or child shells.
- Guardian timeout/unavailable: fail-closed `deny`; explain that a human decision is required.
- `device_has_dependencies` / `sandbox_has_children` / `sandbox_in_use` / `sandbox_device_root`:
  read the dependency list/plan (`keel device deps`), resolve or archive dependents; for `--force`
  use the current plan hash (`device_dependencies_changed` means re-read the plan).
- `host_exec` validation errors: the message names the invalid rule/field (executable selector must
  resolve uniquely in the deployment roots; a default-deny policy needs at least one allow/guardian
  rule; alias only on allow). Fix and retry; widening beyond your own chain is `permission_denied`.
- `approve` timeout: the question is `timed_out`; confirm's safe side is "no". Ask again with a new
  `requestId` if needed; never assume approval.
- `not_found` for devices/sandboxes: list first; do not invent ids/addresses.

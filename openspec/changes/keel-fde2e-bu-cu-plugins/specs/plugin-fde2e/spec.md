# plugin-fde2e

## ADDED Requirements

### Requirement: Official BU and CU packages

The repository MUST ship `plugins/keel.browser-use` and
`plugins/keel.computer-use` as official `kind: sidecar` packages that pass the
official-package gate (extensibility documents, manifest validation, version
gate). Each package MUST declare exactly one aggregate model tool in
`provides.tools`:

- `keel.browser-use` declares `browser`, published as
  `keel_browser-use_browser`, with the closed action set
  `bind|status|targets|run|stop|resume`.
- `keel.computer-use` declares `computer`, published as
  `keel_computer-use_computer`, with the closed action set
  `bind|status|targets|run|stop`.

The packages MUST NOT add a second executor protocol or a parallel plugin
runtime; they use the existing sidecar contract and the documented Omni server
surface.

#### Scenario: official gate accepts both packages

- **WHEN** the official-package test loads `plugins/keel.browser-use` and
  `plugins/keel.computer-use` with `RequireExtensibility`
- **THEN** both packages are usable, declare extensibility documents, and
  publish exactly the two names above

#### Scenario: installing extends the model surface

- **WHEN** an operator installs and enables one of the packages
- **THEN** its published tool appears in the model surface and the eleven
  builtin tools and their manifest hash are unchanged

### Requirement: Fail-closed configuration and secret handling

The sidecars MUST read the Omni base URL, profile id, internal token, bound
profile, session key and local stopctl path only from the host environment
declared in `entry.env`. They MUST NOT accept a URL, token or profile binding
from tool arguments.

A call that needs a missing required value MUST return `E_NOT_CONFIGURED` with
the missing names and MUST NOT make an outbound request or spawn a process. A
base URL whose host is neither loopback nor `*.fde2e.com` MUST be refused with
`E_POLICY` unless `KEEL_FDE2E_ALLOW_ANY_HOST=1`; the internal token MUST be sent
as `x-omni-internal` only to an allowed host. The token MUST NOT appear in a tool
result, log line, error message or committed file.

#### Scenario: no token configured

- **WHEN** a call requires the Omni bridge but `KEEL_FDE2E_INTERNAL_TOKEN` is
  absent
- **THEN** the result is `E_NOT_CONFIGURED` listing
  `KEEL_FDE2E_INTERNAL_TOKEN`, and no HTTP request is attempted

#### Scenario: custom host without opt-in

- **WHEN** `KEEL_FDE2E_OMNI_URL` points at a non-loopback host outside
  `*.fde2e.com`
- **THEN** the result is `E_POLICY` and the token is never sent

### Requirement: Browser Use actions

`keel_browser-use` MUST implement:

- `bind`/`status`: `GET /api/bridge/status` and return the bound profile and
  executor truth; `bind` is a verification, not a link redemption.
- `targets`: send `windowList` through `POST /api/cmd`.
- `run`: accept a command object whose `cmd` is in the browser allowlist, send
  it to `POST /api/cmd` with the profile and optional `targetTabId`,
  `taskCardId` and `stepId`, and return the executor reply with upstream errors
  preserved.
- `stop`: `POST /api/freeze` with a reason and either `KEEL_FDE2E_SESSION_KEY`
  or explicit `windowIds`; `resume`: `POST /api/unfreeze`.

Browser commands MUST be rejected locally when their `cmd` belongs to the CU
command set. The seven BU-reserved commands that the Omni cloud surface rejects
(`windowFocus`, `windowBounds`, `windowUpdateMeta`, `mailbox*`) MUST NOT be
accepted. Omni's ownership, approval and freeze gates remain the authority; the
plugin MUST NOT bypass or re-implement them.

#### Scenario: browser command forwarded

- **WHEN** the model calls `browser {action:"run", command:{cmd:"open",url:"https://example.com"}}`
- **THEN** the sidecar sends `/api/cmd` with `profileId` and the unchanged
  command, and returns the executor reply

#### Scenario: CU command refused

- **WHEN** `browser.run` names `observe.capture`
- **THEN** the result is `E_INVALID_COMMAND` and no HTTP request is made

#### Scenario: freeze without a target

- **WHEN** `browser.stop` has no session key and no `windowIds`
- **THEN** the result is `E_INVALID_ARGUMENT` and no freeze request is made

### Requirement: Computer Use actions and emergency stop

`keel.computer-use` MUST implement:

- `bind`/`status`: `GET /api/bridge/status`; `status` MAY add the local
  `stopctl status` projection when `KEEL_FDE2E_CU_STOPCTL` is configured.
- `targets`: send `meta.capabilities` through `POST /api/cmd` and read
  `GET /api/cu/scope?profileId=…`; a scope read failure MUST be reported without
  hiding the capability matrix.
- `run`: accept a command object whose `cmd` is in the CU 19-command closed set,
  forward it to `/api/cmd`, and preserve the CUA `ActionReply` envelope and
  error codes. `intent_run` MUST NOT be exposed in this change.
- `stop`: run the operator-provided local `stopctl` wrapper with fixed arguments
  `stop --reason=<reason> --wait=0`, without a shell, and report
  `STOPPED_CONFIRMED`/`STOPPED_UNCONFIRMED` truthfully. The plugin MUST NOT
  claim a remote stop exists; `resume` MUST NOT be exposed.

Browser command names MUST be rejected locally. `stop` without
`KEEL_FDE2E_CU_STOPCTL` MUST return `E_NOT_CONFIGURED` and MUST NOT spawn a
process.

#### Scenario: CU command forwarded

- **WHEN** the model calls `computer {action:"run", command:{cmd:"observe.capture", mode:"ax"}}`
- **THEN** the sidecar sends `/api/cmd` and returns the CUA reply

#### Scenario: intent_run refused

- **WHEN** `computer.run` names `intent_run`
- **THEN** the result is `E_INVALID_COMMAND`

#### Scenario: no local stopctl

- **WHEN** `computer.stop` runs without `KEEL_FDE2E_CU_STOPCTL`
- **THEN** the result is `E_NOT_CONFIGURED` and no process is started

### Requirement: Explicit permission keys for real-device control

Every action of the two published tools MUST have an explicit
`internal/toolsurface` declaration. The required key MUST be `browser.use` for
`keel_browser-use_browser` and `computer.use` for
`keel_computer-use_computer`; `internal/toolauth` MUST additionally require
`plugin.invoke` for both tools. Both keys MUST be high-risk tenant-level keys in
the access registry and MUST be held by the `bot-operator` preset (alongside
`tenant-admin`/`super-admin` all-key presets).

A call without either key MUST be denied before the sidecar is invoked and MUST
be audited through the existing denial path.

#### Scenario: specific key missing

- **WHEN** a principal holds `plugin.invoke` but not `browser.use` and calls
  `keel_browser-use_browser`
- **THEN** the tool call is denied and the sidecar receives no call

#### Scenario: plugin key missing

- **WHEN** a principal holds `browser.use` but not `plugin.invoke`
- **THEN** the tool call is denied

### Requirement: Bounded results and typed errors

The sidecars MUST bound replies before they reach the model: image/base64
payloads over 4 KiB are elided with their byte count, individual strings over
32 KiB and the whole reply over 256 KiB are truncated with a `truncated` marker.
Upstream error codes matching `^E_[A-Z0-9_]+$` MUST be preserved; other upstream
failures MUST become `E_PROTOCOL`. Every failure MUST return `ok:false` with
`isError:true` and MUST NOT be reported as a success.

#### Scenario: screenshot elided

- **WHEN** an executor reply contains a multi-megabyte base64 image field
- **THEN** the tool result replaces it with an elided marker and keeps any URL

#### Scenario: upstream failure preserved

- **WHEN** Omni answers `E_OWNERSHIP_DENIED`
- **THEN** the tool result has `ok:false`, `code:"E_OWNERSHIP_DENIED"` and
  `isError:true`

### Requirement: Operator documentation

The change MUST ship configuration documentation that names every environment
variable, its default, requiredness and secret status; a runbook for binding a
BU/CU executor, granting the permission keys, configuring the CU stopctl
wrapper, verifying status and rotating the internal token; and an explicit list
of residual risks and follow-ups. No secret value may be committed.

#### Scenario: runbook covers a cold start

- **WHEN** an operator follows the runbook on a fresh host
- **THEN** they can install the packages, configure the host environment,
  grant `browser.use`/`computer.use`, verify `bind`/`status`, and know exactly
  what `stop` does and does not do for each executor

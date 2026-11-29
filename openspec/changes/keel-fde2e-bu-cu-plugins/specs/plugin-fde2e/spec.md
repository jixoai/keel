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
the missing names and MUST NOT make an outbound request or spawn a process. The
token-bearing bridge MUST be IPv4-loopback-only: a base URL whose host is not
loopback (`127.0.0.1` or `localhost`; literal `::1`/`[::1]` is refused) MUST be refused with `E_POLICY`, because
Omni's internal auth is loopback-only and a reverse proxy strips the internal
header. The internal token and caller session key MUST be sent only to loopback
and MUST NOT appear in a tool result, log line, error message or committed file.
A non-loopback deployment requires a real service-auth mode (not in this change)
and HTTPS.

#### Scenario: no token configured

- **WHEN** a call requires the Omni bridge but `KEEL_FDE2E_INTERNAL_TOKEN` is
  absent
- **THEN** the result is `E_NOT_CONFIGURED` listing
  `KEEL_FDE2E_INTERNAL_TOKEN`, and no HTTP request is attempted

#### Scenario: non-loopback host

- **WHEN** `KEEL_FDE2E_OMNI_URL` points at any non-loopback host, including a
  `fde2e.com` subdomain or an HTTPS host
- **THEN** the result is `E_POLICY` and the token is never sent

### Requirement: Browser Use actions

`keel_browser-use` MUST implement:

- `bind`/`status`: `GET /api/bridge/status` and return the bound profile and
  executor truth; `bind` is a verification, not a link redemption.
- `targets`: send `windowList` through `POST /api/cmd`.
- `run`: accept a command object whose `cmd` is in the browser allowlist, send
  it to `POST /api/cmd` with the profile and optional `targetTabId`,
  `taskCardId` and `stepId`, and return the executor reply with upstream errors
  preserved. `targetTabId` MUST be a non-negative integer; a number or a decimal string is
  accepted, and an opaque/negative/non-integer value MUST be refused with
  `E_INVALID_ARGUMENT` before any request.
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
  error codes, including the six CUA codes without the `E_` prefix
  (`STALE_TARGET`, `GEOMETRY_CHANGED`, `INPUT_REFUSED`,
  `FOREGROUND_TAKEOVER_REQUIRED`, `ACTION_OUTCOME_UNKNOWN`,
  `UNSUPPORTED_CAPABILITY`). `ACTION_OUTCOME_UNKNOWN` MUST be non-retryable.
  `intent_run` MUST NOT be exposed in this change.
- `stop`: run the operator-provided local `stopctl` wrapper with fixed arguments
  `stop --reason=<reason> --wait=0`, without a shell. The receipt MUST be parsed
  before the exit code: exit 1 with a valid `STOPPED_UNCONFIRMED` receipt MUST
  be `E_STOP_UNCONFIRMED` with its residual state, never `ok:true`; a non-zero
  exit without a valid receipt MUST be `E_STOP_FAILED`; a
  `STOPPED_CONFIRMED` receipt is success. The plugin
  MUST NOT claim a remote stop exists; `resume` MUST NOT be exposed.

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

#### Scenario: unconfirmed stop

- **WHEN** stopctl reports `STOPPED_UNCONFIRMED`
- **THEN** the result is `E_STOP_UNCONFIRMED` with `retryable:false`, never
  `ok:true`

#### Scenario: opaque target tab id

- **WHEN** `browser.run` sends `targetTabId:"abc"` or a negative/non-integer value
- **THEN** the result is `E_INVALID_ARGUMENT` and no HTTP request is made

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
32 KiB are truncated with an explicit suffix; the whole reply over 256 KiB is
replaced by a top-level `truncated:true` preview with its byte count. An Omni
response body over 8 MiB MUST be refused before JSON parsing, and an HTTP
redirect MUST be refused with `E_POLICY` rather than followed with the token.
Upstream error codes matching `^E_[A-Z0-9_]+$` and the six CUA non-`E_` codes
MUST be preserved; `ACTION_OUTCOME_UNKNOWN` MUST be non-retryable; other
upstream failures MUST become `E_PROTOCOL`. Every failure MUST return
`ok:false` with `isError:true` and MUST NOT be reported as a success.

#### Scenario: post-send mutation failure

- **WHEN** a mutating `/api/cmd` call loses its connection after being sent
- **THEN** the result is `E_OFFLINE` with `retryable:false` and an explicit
  outcome-unknown message; a read-only observation keeps `retryable:true`

#### Scenario: redirect

- **WHEN** Omni answers a `tools/call` with an HTTP 3xx
- **THEN** the result is `E_POLICY`; the redirect is not followed and the token
  is never sent to the Location origin

#### Scenario: screenshot elided

- **WHEN** an executor reply contains a multi-megabyte base64 image field
- **THEN** the tool result replaces it with an elided marker and keeps any URL

#### Scenario: upstream failure preserved

- **WHEN** Omni answers `E_OWNERSHIP_DENIED`, `STALE_TARGET` or
  `ACTION_OUTCOME_UNKNOWN`
- **THEN** the code is preserved, `ok:false` and `isError:true`; the outcome
  unknown result is `retryable:false`

#### Scenario: Node floor

- **WHEN** the sidecar runs on Node < 20
- **THEN** tool calls return `E_RUNTIME_UNSUPPORTED` and no network request is
  attempted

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

### Requirement: Host deadline covers the batch budget

The sidecar host MUST configure a `tools/call` deadline of at least 320 seconds
for these packages. The plugins MUST clamp their own `KEEL_FDE2E_TIMEOUT_MS`
(and every command budget) to at most 305 seconds, leaving 15 seconds under the
host deadline. The gateway's default 60-second request timeout MUST NOT cut a
legitimate batch: the plugins' HTTP budget can reach 305 seconds, so a shorter
host deadline would abort the call before the plugin's own timeout can return
an executor receipt.

#### Scenario: delayed batch

- **WHEN** a sidecar batch takes longer than 60 seconds but less than the plugin
  budget
- **THEN** the host does not cancel it at 60 seconds and the sidecar's own
  receipt is returned

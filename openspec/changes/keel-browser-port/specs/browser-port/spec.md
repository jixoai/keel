# browser-port

## Purpose

Keel 的提供方无关浏览器契约：用可信调用上下文与不透明账号/profile 引用，通过单一版本化 loopback wire，以单 profile lease、人机协同、类型化结果、证据/审计和 unknown_outcome journal 支撑 Lens 的 VIP 账号自动化，同时让 BU 只是可替换的 adapter。

## ADDED Requirements

### Requirement: Provider-neutral contract with a closed command set

Keel MUST define a provider-neutral browser contract whose page-command set is exactly
`open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`,
`download`, `screenshot` and `getState`, plus the control operations `resume`, `release`
and `close`. `heartbeat` is a wire-level control operation mapped to the separate
`Port.Heartbeat` method; it is not a page command and is not in the closed page-command
set. The contract MUST NOT expose any adapter's vendor command names, profile ids or error
strings. A request outside the closed set MUST fail with a typed `unsupported`
error.

#### Scenario: unknown command
- **WHEN** a caller sends a command not in the closed set
- **THEN** the port returns `unsupported` and performs no browser action

#### Scenario: BU is one adapter
- **WHEN** the BU adapter is bound
- **THEN** callers use the same contract names and results as the mock adapter, with no Omni names in the request or response

### Requirement: The contract has a callable v1 wire surface

Keel MUST serve the contract at a versioned loopback HTTP route
(`POST /v1/browser-port/v1/commands`) with a JSON request/result schema carrying `v`,
`requestId`, `command`, `leaseId`, `accountRef`, `profileRef`, `deadlineMs`, `args`,
`outcome`, `error`, `timeout`, `human`, `lease`, `evidence`, `snapshotRefs` and an optional `journalId`.
The only v1 caller is a sidecar presenting the host-injected per-process browser-port
service secret and the host-signed `keel.invocation` envelope from the archived
`plugin-trusted-context` contract. The wire route is an explicit edge-bypass route
evaluated before machine-principal authentication, in the same shape as the board bridge:
the handler compares the secret in constant time, then verifies the envelope signature,
expiry and permissions; the mutating command route consumes the single-use nonce, while the
read-only caller journal route verifies the same signature/expiry/audience/permission/binding
factors without consuming or requiring nonce liveness. There is no anonymous access, no human-session caller, no bot-key
substitute and no CSRF on this route. The schema MUST be language-neutral and versioned;
unknown versions and unknown arguments MUST be refused without a browser action. The host
MUST derive the envelope audience from the one sidecar manifest that declares both
`KEEL_BROWSER_PORT_URL` and `KEEL_BROWSER_PORT_SECRET` and exactly one `trusted_context`
tool; no matching declaration leaves the route unarmed, and an ambiguous declaration MUST
fail startup rather than produce a silent 401. Both values MUST be available when the
declaring sidecar is activated, so its first process starts with the same secret the wire
uses; a manifest that declares only one name MUST fail activation with the missing name
visible, and a manifest that declares neither MUST receive neither value and leave the
route unarmed. The in-process mock MUST NOT be the
production default: without a real adapter the route MUST fail closed with
`adapter_unavailable`; an explicit development/test switch MAY bind the mock.

#### Scenario: Lens calls the port from a sidecar
- **WHEN** a trusted sidecar presents the browser-port service secret and a valid `keel.invocation` envelope
- **THEN** the port binds tenant/Bot/account/session/tool-call id from the envelope and executes the command

#### Scenario: audience comes from the declaring manifest
- **WHEN** the host boots with one sidecar declaring both browser-port env names and one trusted-context tool
- **THEN** the wire audience is that manifest's id and local tool, matching what the sidecar loader signs
- **AND** two declaring sidecars or an undeclared trusted tool fail startup

#### Scenario: the declaring sidecar receives the wire address and secret
- **WHEN** the one sidecar declares both browser-port env names and is activated
- **THEN** it receives the loopback wire URL and the per-process secret the handler verifies, and no other sidecar receives either value

#### Scenario: partial browser-port declaration
- **WHEN** a sidecar manifest declares only one of `KEEL_BROWSER_PORT_URL` or `KEEL_BROWSER_PORT_SECRET`
- **THEN** its activation fails visibly with the missing name, it receives neither value, and the route stays unarmed

#### Scenario: no mock in production
- **WHEN** no real adapter is configured and the development mock switch is off
- **THEN** every authenticated command fails with `adapter_unavailable`, never a mock success

#### Scenario: no anonymous wire access
- **WHEN** a request arrives without the browser-port service secret and a valid envelope
- **THEN** it is refused before any lease or browser action, and never falls back to a session or bot key

#### Scenario: non-loopback caller
- **WHEN** the request's Host header or transport peer is not loopback
- **THEN** it is refused before the service secret or envelope is read

#### Scenario: the bypass is exactly two routes
- **WHEN** the same service secret is presented on another `/v1` path or with a non-POST method on the command route (or a non-GET method on the journal route)
- **THEN** the normal machine-principal/session edge owns the request and the browser-port handler is not reached

#### Scenario: foreign audience
- **WHEN** the envelope is signed for another plugin or tool than the one v1 caller
- **THEN** the request is refused with `policy_denied` before any adapter action

### Requirement: Identity and profile references come from trusted context

Every trusted browser call MUST bind tenant, Bot, account, session and tool-call id from
the verified invocation envelope. All five are mandatory; no request field may supply or
override them. `accountRef` and `profileRef` MUST be opaque references derived by the
calling plugin from that trusted principal; they MUST NOT be accepted as model-supplied
identity or as an override of the trusted account. A call with no verified identity MUST fail closed with a typed error and
no args-only fallback. The host MUST NOT impose a global one-account-one-profile rule; the
number of profiles per account is owned by the caller's domain, while the host enforces one
active lease per `profileRef`.

#### Scenario: model tries to choose another account
- **WHEN** model-controlled arguments contain an `accountRef` or `profileRef` that differs from the caller's trusted binding
- **THEN** the call is refused with `policy_denied` and no profile is opened

#### Scenario: missing trusted context
- **WHEN** a browser command arrives without a verified envelope
- **THEN** it fails closed with `adapter_unavailable` or `policy_denied`, never with an anonymous profile

### Requirement: One active lease per profile and account binding

A profile (`profileRef`) MUST have at most one active lease. A second `open` for the same
profile MUST return `profile_busy` with a bounded `retryAfterMs` and MUST NOT create a
second browser context. A lease MUST be bound to the tenant/account/profile that acquired
it; a command with a stale, released or foreign lease MUST fail with `lease_lost`/
`policy_denied`. Leases MUST be ephemeral and MUST NOT survive an adapter restart; in-flight
side effects after a restart MUST be reported as `unknown_outcome`, never replayed
automatically. `heartbeat` MAY renew a lease within its bounded TTL; `release`/`close` MUST
be idempotent.

#### Scenario: second caller opens the same profile
- **WHEN** two callers try to lease one profile concurrently
- **THEN** one succeeds and the other gets `profile_busy` with a retry hint; no second browser context is created

#### Scenario: adapter restart during an action
- **WHEN** the adapter restarts while a side-effecting command was in flight
- **THEN** the caller observes `lease_lost`/`unknown_outcome`, the unknown outcome is journalled, and the host does not auto-retry it

### Requirement: Human-in-the-loop is explicit and credential-free

A command MAY return `needs_human` with a closed reason (`login`, `2fa`, `captcha`,
`consent`, `other`), human instructions, `windowVisible` and an expiry. The adapter SHOULD
attempt to focus the window when it reports `needs_human`; focusing is a non-contract
behavior, not a result field. A headless adapter that cannot show a window MUST return
`unsupported` instead. `resume` MUST re-observe
the page and continue only when the human state is resolved; it MUST NOT assume the human
succeeded. The host and adapter MUST NOT capture or return passwords, cookies, one-time
codes or other credentials entered by the human.

#### Scenario: login requires a human
- **WHEN** a page shows a login or 2FA challenge
- **THEN** the command returns `needs_human` with a reason, `windowVisible` and an expiry, and no credential is returned

#### Scenario: resume before the human finishes
- **WHEN** `resume` is called while the human challenge is still pending
- **THEN** the result remains `needs_human` (or `timeout` at the deadline), with no fabricated success

### Requirement: Timeout, cancellation and unknown outcome are typed and journalled

The port MUST distinguish `timeout`, `cancelled` and `unknown_outcome` from success and from
an ordinary failure. A timeout MUST identify the phase (`connect`, `dispatch`, `observe`,
`human`, `download`) and whether the side effect was attempted. `waitFor` and any unmet
wait condition report `observe`. Cancellation MUST be idempotent. A side-effecting command
whose effect cannot be proven MUST return `unknown_outcome`; the host MUST NOT
automatically retry it and MUST write a durable journal row with a host-assigned
`journalId`, request identity, tenant/Bot/account/session/tool-call binding, command,
outcome, timeout phase, attempted flag, lease, evidence SHA-256 hashes and
created/purge/reconciled timestamps. Only `unknown_outcome` and its later reconciliation
carry a `journalId`; no other result does. An ordinary `ok`, `failed`, `timeout` or
`cancelled` result MUST NOT create a journal row. A reconciliation updates the same
unknown-outcome row; it never inserts a second command row. A journal row stores hashes,
never bytes, blob refs, page bodies, form values, cookies or credentials. It is purged
after 30 days by default (configurable 7–90); purge is tenant- and time-scoped and the
same on PostgreSQL and SQLite. The journal MUST be readable by the same trusted caller
only when the verified tenant/Bot/account/session/tool-call binding matches, and by
operators within the tenant (by `journalId` or a time range); it MUST NOT be a
model-facing tool. `profile_busy` and `adapter_unavailable` MAY carry `retryAfterMs`; no
other error may.

#### Scenario: timed-out submit
- **WHEN** a click/submit times out after the action may have been dispatched
- **THEN** the result is `unknown_outcome` (or `timeout` with `attempted: true`), the outcome is journalled, and the host does not retry

#### Scenario: ordinary result is not journalled
- **WHEN** a command returns `ok`, `failed`, `timeout` or `cancelled`
- **THEN** no journal row is written and the result carries no `journalId`

#### Scenario: caller reads only its own journal entry
- **WHEN** a trusted caller reads a `journalId` whose stored Bot/account/session/tool-call binding differs from its verified invocation
- **THEN** the read reports not found and returns no journal content

#### Scenario: caller journal read route
- **WHEN** a trusted caller sends `GET /v1/browser-port/v1/journal/{journalId}` on the loopback edge-bypass surface with the per-process secret and a valid `keel.invocation` envelope
- **THEN** a matching row is returned with its identifier, opaque `accountRef`/`profileRef` and hash fields only, a foreign or missing row reports `not_found`, and the read writes one `browser_port.journal` audit row

#### Scenario: caller reads the journalId its own command produced
- **WHEN** one trusted tool call's command POST returns `unknown_outcome` with a `journalId` (consuming the envelope nonce) and the same tool call then sends `GET /v1/browser-port/v1/journal/{journalId}` with that same envelope
- **THEN** the read verifies the envelope signature, expiry, audience and binding without requiring or consuming nonce liveness, returns the row, and a replay of the command POST with the consumed envelope is still refused

#### Scenario: operator journal read route
- **WHEN** an operator sends `GET /v1/admin/browser-port/journal/{journalId}` with the deployment operator credential and a tenant
- **THEN** a row in that tenant is returned, a row in another tenant reports `not_found`, and a request without the operator credential is refused

#### Scenario: journal retention
- **WHEN** a journal entry's purge time is reached
- **THEN** a tenant-scoped purge deletes that entry and leaves entries whose purge time has not been reached

#### Scenario: cancel twice
- **WHEN** a caller cancels the same command twice
- **THEN** both calls are idempotent and the second does not change the recorded outcome

### Requirement: Evidence is bounded, hashed and reusable

Every result that observed a page MUST carry evidence with URL, title, observation
timestamp, bounded HTML/text and SHA-256 hashes, with flat screenshot fields
(`screenshotSha256`/`screenshotRef`/`screenshotWidth`/`screenshotHeight`) and flat download
fields (`downloadSha256`/`downloadRef`/`downloadFilename`/`downloadBytes`). Each result
carries at most one screenshot and one download; both are flat fields, and their bytes are
never inlined. A refused result before any browser action MAY carry zero-value evidence. Evidence MUST be immutable per capture; an updated page MUST produce a new
capture. Oversized content MUST be represented by a truncated inline prefix plus a
reference; truncation without a reference MUST fail the command. Evidence MUST be redacted
of credential-shaped values. Evidence bytes are adapter-local and lease-scoped; they are
never persisted host-side and are not served over the wire in v1. A ref is valid only
while its lease is live; after release or restart the adapter resolves it as `not_found`.
Inline bounded evidence plus hashes are the v1 durable artifact.

#### Scenario: screenshot and download evidence
- **WHEN** a command captures a screenshot or downloads a file
- **THEN** the result contains the SHA-256 and a content-addressed reference, and the bytes are not inlined in the model context

#### Scenario: redaction failure
- **WHEN** the adapter cannot redact a credential-shaped value from HTML/text evidence
- **THEN** the command fails rather than returning the secret

### Requirement: Cookies and credentials never leave the host

Cookies, storage state, auth headers, passwords, one-time codes and profile files MUST stay
in the adapter's host-local profile store. They MUST NOT appear in command results,
evidence, audit, telemetry or logs. Cross-account isolation MUST be enforced: a profile
bound to one account MUST NOT be usable by another account or tenant. The adapter process
is the trust boundary; the host wire handler and lease registry verify the caller but never
persist browser secrets.

#### Scenario: cookie never serialized
- **WHEN** a caller reads or inspects a page
- **THEN** no cookie value, `Set-Cookie` value or auth header is present in the result

#### Scenario: cross-account profile
- **WHEN** a caller presents a profile bound to a different account
- **THEN** the adapter refuses with `policy_denied` and does not open the page

### Requirement: Every browser action is attributable

The host MUST record an audit row for every command, resume, lease operation (acquire,
heartbeat, release, close and expiry) and journal operation (record, read, list,
reconcile and purge), including failed attempts. A caller-scoped row MUST carry tenant,
Bot, account, session, tool-call id, plugin/adapter, `accountRef`, `profileRef`,
command/operation, outcome, error code, duration, `leaseId`, `journalId` and evidence
hashes where the operation has them. An operator/system journal row MUST carry the
tenant, scope, `journalId`, reconciliation/purge fields and its typed outcome/error
instead of a trusted caller identity. Audit MUST NOT contain page bodies, form values,
cookies or credentials, and MUST answer which Bot/account/session used which profile. A
terminal audit/journal write MUST NOT be suppressible by request cancellation or the wire
deadline, and an audit write failure MUST withhold the affected result/data (a typed,
non-retryable failure) rather than release it un-audited. An expiry/lost audit event that
cannot be written MUST remain queued for retry and its identity MUST be logged.

#### Scenario: audit query
- **WHEN** an operator asks which account used a profile
- **THEN** the audit answers with tenant/Bot/account/session/profile refs and command outcomes, without page content

#### Scenario: audit write failure
- **WHEN** the host cannot persist the terminal audit row for a command or control operation
- **THEN** it returns a typed non-retryable refusal and releases neither a success result nor its evidence

### Requirement: Mock adapter is the conformance reference

Keel MUST ship an in-process mock adapter that implements every page command, control
operation, typed outcome (including `needs_human`, `timeout`, `cancelled` and
`unknown_outcome`) and the evidence shape without a browser binary. The conformance suite
MUST run against the in-process mock and MUST be reusable by a real adapter; any real
adapter MUST pass the same suite before it is bound. Journal persistence and the wire
edge-bypass are host-side and are tested separately; the mock is not a wire server.

#### Scenario: Lens develops against the mock
- **WHEN** Lens runs its browser flow without the BU adapter
- **THEN** the in-process mock produces deterministic pages, human states, typed failures and evidence that satisfy the same contract; the journal is host-side, not an adapter responsibility

### Requirement: CA certificate and USB key support is a non-goal

CA certificate and USB-key authentication MUST be explicitly unsupported in this contract.
The adapter MUST return `unsupported` rather than attempting a partial flow. Keel MUST
document the limitation for the Lens bid pack; the bid pack itself is a Lens deliverable
and is not enforced by this contract. A future support contract MUST be a separate change.

#### Scenario: CA/USB request
- **WHEN** a caller requests a CA-certificate or USB-key authentication flow
- **THEN** the port returns `unsupported` and does not start a browser flow

### Requirement: Offline queue and platform-change detection are caller-owned

An offline work queue and platform/selector-change detection MUST NOT be implemented by
this contract. The host MUST expose the durable `unknown_outcome` journal, `retryAfterMs`
and evidence needed by the caller, and the Lens integration note MUST state that these
issue #4 requirements are owned by Lens Core on top of BrowserPort.

#### Scenario: no hidden queue
- **WHEN** a browser action fails or its outcome is unknown
- **THEN** Keel records the journal row and returns the typed outcome; it does not enqueue or replay the action later

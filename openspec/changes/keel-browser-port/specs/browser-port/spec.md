# browser-port

## Purpose

Keel 的提供方无关浏览器契约：用可信调用上下文与不透明账号/profile 引用，通过版本化 loopback wire 与模型侧产品工具两条可调用面，以单 profile lease、人机协同、类型化结果、证据/审计和 unknown_outcome journal 支撑 Lens 的 VIP 账号自动化，同时让 BU 只是可替换的 adapter。

## ADDED Requirements

### Requirement: Provider-neutral contract with a closed command set

Keel MUST define a provider-neutral browser contract whose command set is exactly `open`,
`read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`,
`screenshot` and `getState`, plus the control operations `resume`, `release`, `close` and
`heartbeat`. The contract MUST NOT expose any adapter's vendor command names, profile ids
or error strings. A request outside the closed set MUST fail with a typed `unsupported`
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
`outcome`, `error`, `timeout`, `human`, `lease`, `evidence` and `journalId`. A sidecar
caller MUST authenticate with the host-injected per-process browser-port service secret
and the host-signed `keel.invocation` envelope from the archived `plugin-trusted-context`
contract. A trusted service caller MUST authenticate with a human session or bot/service
key. The schema MUST be language-neutral and versioned; unknown versions and unknown
arguments MUST be refused without a browser action. The model-facing `browser` tool is a
separate, narrower surface without `accountRef`/`profileRef`/`leaseId` parameters.

#### Scenario: Lens calls the port from a sidecar
- **WHEN** a trusted sidecar presents the browser-port service secret and a valid `keel.invocation` envelope
- **THEN** the port binds tenant/Bot/account/session/tool-call id from the envelope and executes the command

#### Scenario: model tool cannot choose a profile
- **WHEN** the `browser` product tool is called with an `accountRef` or `profileRef` argument
- **THEN** the argument is stripped/refused and the bound default profile is used, never the model-supplied ref

### Requirement: Identity and profile references come from trusted context

Every trusted browser call MUST bind tenant, Bot and account from the verified invocation
envelope or the authenticated service principal. A sidecar envelope MUST also bind session
and tool-call id; a service principal has no session, so the request's optional
`sessionId`/`requestId` are correlation only and MUST NOT be treated as authority.
`accountRef` and `profileRef` MUST be opaque references derived by the calling plugin from
that trusted principal; they MUST NOT be accepted as model-supplied identity or as an
override of the trusted account. A call with no verified identity MUST fail closed with a typed error and
no args-only fallback. The host MUST NOT impose a global one-account-one-profile rule; the
number of profiles per account is owned by the caller's domain, while the host enforces one
active lease per `profileRef`.

#### Scenario: model tries to choose another account
- **WHEN** model-controlled arguments contain an `accountRef` or `profileRef` that differs from the caller's trusted binding
- **THEN** the call is refused with `policy_denied` and no profile is opened

#### Scenario: missing trusted context
- **WHEN** a browser command arrives without a verified envelope or authenticated service principal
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
`consent`, `other`), human instructions, `window.visible`, `window.focused` and an expiry.
The adapter MUST attempt to focus the window when it reports `needs_human`; a headless
adapter that cannot show a window MUST return `unsupported` instead. `resume` MUST re-observe
the page and continue only when the human state is resolved; it MUST NOT assume the human
succeeded. The host and adapter MUST NOT capture or return passwords, cookies, one-time
codes or other credentials entered by the human.

#### Scenario: login requires a human
- **WHEN** a page shows a login or 2FA challenge
- **THEN** the command returns `needs_human` with a reason, visible/focused window state and an expiry, and no credential is returned

#### Scenario: resume before the human finishes
- **WHEN** `resume` is called while the human challenge is still pending
- **THEN** the result remains `needs_human` (or `timeout` at the deadline), with no fabricated success

### Requirement: Timeout, cancellation and unknown outcome are typed and journalled

The port MUST distinguish `timeout`, `cancelled` and `unknown_outcome` from success and from
an ordinary failure. A timeout MUST identify the phase (`connect`, `dispatch`, `observe`,
`human`, `download`) and whether the side effect was attempted. Cancellation MUST be
idempotent. A side-effecting command whose effect cannot be proven MUST return
`unknown_outcome`; the host MUST NOT automatically retry it and MUST write a durable
journal row with a `journalId`, request identity, command, phase, lease and evidence
hashes. The journal MUST be readable by the same trusted caller and by operators, and MUST
NOT contain page bodies, form values or credentials. `profile_busy` and
`adapter_unavailable` MAY carry `retryAfterMs`; no other error may.

#### Scenario: timed-out submit
- **WHEN** a click/submit times out after the action may have been dispatched
- **THEN** the result is `unknown_outcome` (or `timeout` with `attempted: true`), the outcome is journalled, and the host does not retry

#### Scenario: cancel twice
- **WHEN** a caller cancels the same command twice
- **THEN** both calls are idempotent and the second does not change the recorded outcome

### Requirement: Evidence is bounded, hashed and reusable

Every command result MUST carry evidence with URL, title, observation timestamp, bounded
HTML/text, content-addressed references for the full HTML/text, and SHA-256 hashes plus
content-addressed references for screenshots and downloads. Evidence MUST be immutable per
capture; an updated page MUST produce a new capture. Oversized content MUST be represented
by a truncated inline prefix plus a reference; truncation without a reference MUST fail the
command. Evidence MUST be redacted of credential-shaped values.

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

The host MUST record an audit row for every command, resume, journal read and lease
operation with tenant, Bot, account, session, tool-call id, adapter, `accountRef`,
`profileRef`, command, outcome, duration, `journalId` and evidence hashes. Audit MUST NOT
contain page bodies, form values, cookies or credentials, and MUST answer which
Bot/account/session used which profile.

#### Scenario: audit query
- **WHEN** an operator asks which account used a profile
- **THEN** the audit answers with tenant/Bot/account/session/profile refs and command outcomes, without page content

### Requirement: Mock adapter and mock HTTP server are the conformance reference

Keel MUST ship an in-process mock adapter that implements every command, control
operation, typed outcome (including `needs_human`, `timeout`, `cancelled` and
`unknown_outcome`), the journal and the evidence shape without a browser binary. Keel MUST
also ship a development-only mock HTTP server serving the same v1 wire contract on
loopback. The conformance suite MUST run against both and MUST be reusable by a real
adapter; any real adapter MUST pass the same suite before it is bound.

#### Scenario: Lens develops against the mock
- **WHEN** Lens runs its browser flow without the BU adapter
- **THEN** the in-process mock and the mock HTTP server produce deterministic pages, human states, journal rows and typed failures that satisfy the same contract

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

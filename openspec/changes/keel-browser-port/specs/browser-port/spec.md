# browser-port

## Purpose

Keel 的提供方无关浏览器契约：用可信调用上下文绑定不透明账号/profile 引用，以单 profile lease、人机协同、类型化结果和证据/审计支撑 Lens 的 VIP 账号自动化，同时让 BU 只是可替换的 adapter。

## ADDED Requirements

### Requirement: Provider-neutral contract with a closed command set

Keel MUST define a provider-neutral browser contract whose command set is exactly `open`,
`read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`,
`screenshot` and `getState`, plus the control operations `resume` and lease release/close.
The contract MUST NOT expose any adapter's vendor command names, profile ids or error
strings. A request outside the closed set MUST fail with a typed `unsupported` error.

#### Scenario: unknown command
- **WHEN** a caller sends a command not in the closed set
- **THEN** the port returns `unsupported` and performs no browser action

#### Scenario: BU is one adapter
- **WHEN** the BU adapter is bound
- **THEN** callers use the same contract names and results as the mock adapter, with no Omni names in the request or response

### Requirement: Identity and profile references come from trusted context

Every trusted browser call MUST bind tenant, Bot, account, session and tool-call id from
the host-verified invocation envelope. `accountRef` and `profileRef` MUST be opaque
references derived by the calling plugin from that trusted principal; they MUST NOT be
accepted as model-supplied identity or as an override of the trusted account. A call with
no verified envelope MUST fail closed with a typed error and no args-only fallback.

#### Scenario: model tries to choose another account
- **WHEN** model-controlled arguments contain an `accountRef` or `profileRef` that differs from the caller's trusted binding
- **THEN** the call is refused with `policy_denied` and no profile is opened

#### Scenario: missing trusted context
- **WHEN** a browser command arrives without a verified invocation envelope
- **THEN** it fails closed with `adapter_unavailable` or `policy_denied`, never with an anonymous profile

### Requirement: One active lease per profile and account

A profile MUST have at most one active lease. A second `open` for the same profile MUST
return `profile_busy` with a bounded retry hint and MUST NOT create a second browser
context. A lease MUST be bound to the tenant/account/profile that acquired it; a command
with a stale, released or foreign lease MUST fail with `lease_lost`/`policy_denied`. Leases
MUST be ephemeral and MUST NOT survive an adapter restart; in-flight side effects after a
restart MUST be reported as `unknown_outcome`, never replayed automatically.

#### Scenario: second account opens the same profile
- **WHEN** two callers try to lease one profile concurrently
- **THEN** one succeeds and the other gets `profile_busy`; no second browser context is created

#### Scenario: adapter restart during an action
- **WHEN** the adapter restarts while a side-effecting command was in flight
- **THEN** the caller observes `lease_lost`/`unknown_outcome` and the host does not auto-retry it

### Requirement: Human-in-the-loop is explicit and credential-free

A command MAY return `needs_human` with a closed reason (`login`, `2fa`, `captcha`,
`consent`, `other`), human instructions, visible-window state and an expiry. `resume` MUST
re-observe the page and continue only when the human state is resolved; it MUST NOT assume
the human succeeded. The host and adapter MUST NOT capture or return passwords, cookies,
one-time codes or other credentials entered by the human.

#### Scenario: login requires a human
- **WHEN** a page shows a login or 2FA challenge
- **THEN** the command returns `needs_human` with a reason and a visible window, and no credential is returned

#### Scenario: resume before the human finishes
- **WHEN** `resume` is called while the human challenge is still pending
- **THEN** the result remains `needs_human` (or `timeout` at the deadline), with no fabricated success

### Requirement: Timeout, cancellation and unknown outcome are typed

The port MUST distinguish `timeout`, `cancelled` and `unknown_outcome` from success and from
an ordinary failure. A timeout MUST identify the phase and whether the side effect was
attempted. Cancellation MUST be idempotent. A side-effecting command whose effect cannot be
proven MUST return `unknown_outcome`; the host MUST NOT automatically retry it. Read-only
commands MAY be retried within their deadline.

#### Scenario: timed-out submit
- **WHEN** a click/submit times out after the action may have been dispatched
- **THEN** the result is `unknown_outcome` (or `timeout` with `attempted: true`), not a retry

#### Scenario: cancel twice
- **WHEN** a caller cancels the same command twice
- **THEN** both calls are idempotent and the second does not change the recorded outcome

### Requirement: Evidence is bounded, hashed and reusable

Every command result MUST carry evidence with URL, title, observation timestamp, bounded
HTML/text, and SHA-256 hashes plus content-addressed references for screenshots and
downloads. Evidence MUST be immutable per capture; an updated page MUST produce a new
capture. Oversized content MUST be represented by a reference, never silently truncated
without a reference. Evidence MUST be redacted of credential-shaped values.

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
bound to one account MUST NOT be usable by another account or tenant.

#### Scenario: cookie never serialized
- **WHEN** a caller reads or inspects a page
- **THEN** no cookie value, `Set-Cookie` value or auth header is present in the result

#### Scenario: cross-account profile
- **WHEN** a caller presents a profile bound to a different account
- **THEN** the adapter refuses with `policy_denied` and does not open the page

### Requirement: Every browser action is attributable

The host MUST record an audit row for every command, resume and lease operation with
tenant, Bot, account, session, tool-call id, adapter, `accountRef`, `profileRef`, command,
outcome, duration and evidence hashes. Audit MUST NOT contain page bodies, form values,
cookies or credentials, and MUST answer which Bot/account/session used which profile.

#### Scenario: audit query
- **WHEN** an operator asks which account used a profile
- **THEN** the audit answers with tenant/Bot/account/session/profile refs and command outcomes, without page content

### Requirement: Mock adapter is the conformance reference

Keel MUST ship an in-process mock adapter that implements every command, control
operation, typed outcome (including `needs_human`, `timeout`, `cancelled` and
`unknown_outcome`) and the evidence shape without a browser binary. The conformance suite
MUST run against the mock, and any real adapter MUST pass the same suite before it is
bound.

#### Scenario: Lens develops against the mock
- **WHEN** Lens runs its browser flow without the BU adapter
- **THEN** the mock produces deterministic pages, human states and typed failures that satisfy the same contract

### Requirement: CA certificate and USB key support is a non-goal

CA certificate and USB-key authentication MUST be explicitly unsupported in this contract.
The adapter MUST return `unsupported` rather than attempting a partial flow, and Lens's bid
pack MUST surface that limitation. A future support contract MUST be a separate change.

#### Scenario: CA/USB request
- **WHEN** a caller requests a CA-certificate or USB-key authentication flow
- **THEN** the port returns `unsupported` and does not start a browser flow

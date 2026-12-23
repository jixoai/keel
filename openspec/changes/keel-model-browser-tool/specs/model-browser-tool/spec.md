# model-browser-tool Specification

## Purpose

Define Keel's model-facing `browser` tool over the existing BrowserPort v1
contract: a product-extra aggregate tool with a closed action set, trusted
identity and a canonical default-profile binding, typed outcomes including
`needs_human`/`resume` and `unknown_outcome`/`journalId`, fail-closed adapter
behavior, evidence and audit boundaries, and the `browser.use` permission key.

## ADDED Requirements

### Requirement: The model surface entry is a product-extra `browser` tool

Keel MUST expose the browser capability as exactly one product-extra aggregate
tool named `browser`, registered by the product layer in host `ExtraTools`
beside `owner` and `sandbox`. It MUST NOT be added to `BuiltinNames()` or
`BuiltinTools()`; the builtin set MUST remain exactly eleven tools. Visibility
is gated by the Bot's Harness tool whitelist, and a nil backend MUST answer
with a typed `not_wired` refusal.

#### Scenario: builtin set is unchanged
- **WHEN** the `browser` product extra is registered
- **THEN** `BuiltinNames()` still returns exactly the eleven builtin tools and
  the builtin tool manifest hash is unchanged

#### Scenario: harness whitelist gates visibility
- **WHEN** a Bot's Harness does not list `browser`
- **THEN** the model does not see or call the `browser` tool
- **AND** a Bot whose Harness lists `browser` does see it

#### Scenario: nil backend fails closed
- **WHEN** the `browser` tool is assembled without a product backend
- **THEN** every call returns a typed `not_wired` tool refusal and opens no
  browser profile

### Requirement: The tool action set is the closed BrowserPort command set

`browser` MUST accept exactly one closed `action` set: the BrowserPort v1
commands `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`,
`waitFor`, `upload`, `download`, `screenshot`, `getState`, `resume`, `release`
and `close`. `heartbeat` MUST NOT be a model action. The advertised schema MUST
show the action enum; an out-of-set action MUST return typed `unknown_action`
with `availableActions` and invoke nothing. Calls MUST run sequentially.

#### Scenario: unknown action
- **WHEN** the model calls `browser {action:"deleteEverything"}`
- **THEN** the result is a typed `unknown_action` naming the available
  actions, and no adapter or browser action occurs

#### Scenario: heartbeat is not exposed
- **WHEN** the model calls `browser {action:"heartbeat"}`
- **THEN** the call is refused as an unknown action; no Profile.Heartbeat is
  issued

#### Scenario: action call is ordered
- **WHEN** the model emits `open` then `click` in one turn
- **THEN** the tool reports sequential execution mode and the calls run in
  order without racing

### Requirement: The argument schema is closed per action

Each action MUST accept only its BrowserPort argument fields plus the
host-returned `leaseId`. A field outside the action's row MUST be refused as
`invalid_arguments`, never ignored. `authMethod` MUST NOT be a model field.
`upload` accepts `selector`, `fileRef` and `timeoutMs` only (no `ref`). Values
are bounded; `timeoutMs` 1000-300000 is a stricter model-side bound clamped to
the host deadline. `fileRef` is an adapter-local opaque token (conservative
non-path check), never a host path.

#### Scenario: field outside the action matrix
- **WHEN** `browser {action:"read", url:"https://example.test/"}` is called
- **THEN** the call is refused as `invalid_arguments` and nothing is dispatched

#### Scenario: upload accepts a file reference only
- **WHEN** `browser {action:"upload", selector:"#file", fileRef:"/etc/passwd"}`
  is called
- **THEN** the call is refused before dispatch and no host file is read
- **AND** an `upload` call supplying `ref` is refused as `invalid_arguments`

#### Scenario: auth method is not model-selectable
- **WHEN** the model supplies `authMethod` on `open`
- **THEN** the call is refused as `invalid_arguments`; CA/USB flows remain
  unsupported and cannot be requested

### Requirement: Identity fields are not model arguments

The schema MUST NOT contain `accountRef`, `profileRef`, `tenantId`, `botId`,
`accountId`, `sessionId`, `toolCallId` or `pluginId`. A call supplying any of
them MUST be refused with a typed `invalid_arguments` result before any
adapter call, and MUST open no profile even when the value matches the
caller's binding. The backend MUST check the raw argument key set, not merely
rely on the advertised schema; the BrowserPort `policy_denied` code stays in
the port/lease layer.

#### Scenario: model tries to choose another account
- **WHEN** model arguments contain `accountRef` or `profileRef` (matching or
  not)
- **THEN** the call is refused with a typed `invalid_arguments` result and no
  browser profile is opened

### Requirement: Identity and the default-profile binding come from trusted context

Every `browser` call MUST bind tenant, Bot, account, session and tool-call id
from the trusted run scope and session principal, never from model input. With
no profile argument, the default binding is profile key `default`,
`accountRef` = `keel-account:<accountId>`, `profileRef` =
`keel-profile:<accountId>:default`, resolved by a host seam; headers or query
strings never select a profile.

#### Scenario: default binding per account
- **WHEN** two accounts in one tenant each open the browser with no profile
  argument
- **THEN** their calls bind to distinct `keel-account:<accountId>` and
  `keel-profile:<accountId>:default` refs and do not share a lease

#### Scenario: missing trusted principal
- **WHEN** a `browser` call arrives without a run scope or a Bot-owned
  principal
- **THEN** it fails closed with a typed refusal, no profile is opened and no
  adapter call runs

#### Scenario: second open of one profile
- **WHEN** a second `open` is made for the same default profile while a lease
  is active
- **THEN** the result is `profile_busy` with a bounded `retryAfterMs` and no
  second browser context is created

#### Scenario: stale or foreign lease
- **WHEN** a command uses a released, expired or foreign `leaseId`
- **THEN** the result is `lease_lost` or `policy_denied`, the lease is not
  replayed, and an adapter restart is never auto-retried

### Requirement: Results use the closed typed vocabulary

Every result MUST carry exactly one BrowserPort outcome (`ok`, `needs_human`,
`timeout`, `cancelled`, `unknown_outcome`, `failed`), and a failed outcome MUST
carry a closed error code. The model projection is fixed: outcome, error,
`journalId`, page identity (`leaseId`, `pageId`, `url`, `title`), bounded
evidence/result fields and the human/resume hint. It MUST omit
`accountRef`, `profileRef`, `tenantId`, `botId`, `accountId`, `sessionId` and
`pluginId`, even as echoes; host audit retains them.

#### Scenario: failed outcome carries a typed code
- **WHEN** a command returns `failed` or `timeout`
- **THEN** the model result carries the closed BrowserPort error code in
  `browserError.code` (and `browserCode`, `outcome`), the toolsurface envelope
  `error.code` is the mapped toolsurface code, and `IsError` is true

#### Scenario: identity refs are not echoed
- **WHEN** any browser result is projected for the model
- **THEN** it contains no `accountRef`, `profileRef`, `tenantId`, `botId`,
  `accountId`, `sessionId` or `pluginId` field

### Requirement: requestId is host-derived and stable

Every call MUST get a host-derived `requestId`: the trusted tool call id when
it is a valid journal token (at most 128 chars), otherwise
`browser-req-<32 lowercase hex>`. A model-supplied `requestId` MUST be refused.
The same value MUST appear in the command audit row and any unknown-outcome
journal row, and MUST stay stable for the call. It is a correlation id, not an
idempotency key; a new call gets a new id.

#### Scenario: requestId derivation
- **WHEN** a call has tool call id `call_abc` and another has none
- **THEN** the first audits/journals `call_abc` and the second
  `browser-req-<32 hex>`, with no model input

#### Scenario: requestId cannot be chosen
- **WHEN** model arguments contain `requestId`
- **THEN** the call is refused as `invalid_arguments` before dispatch

### Requirement: The host renews the lease through Port.Heartbeat

While a `needs_human` continuation is pending, the host executor MUST renew
the lease with `Port.Heartbeat` on a bounded 30 s ticker, up to 60 min.
Renewal MUST stop on `resume`, `release`/`close`, `lease_lost`, or run
termination. A durable stop terminates renewal for every in-scope session even
when the scope's Runs are already terminal (empty targets); a scope with no Run
at all is a no-op. Ordinary commands and idle leases MUST NOT be renewed, so an
abandoned `open` expires at the 5 min idle TTL. It MUST NOT rely on adapter
page-command `Touch`. Heartbeats MUST be audited.

#### Scenario: long human challenge keeps the lease
- **WHEN** a `needs_human` result stays pending longer than the lease TTL
- **THEN** host heartbeats keep the lease alive until the 60 min maximum and
  the later `resume` does not fail with `lease_lost`

#### Scenario: abandoned lease expires
- **WHEN** an `open` returns `ok` and is never released or resumed
- **THEN** no heartbeat is issued for it, the 5 min idle TTL expires the lease,
  and the profile is no longer `profile_busy`

#### Scenario: run termination stops renewal
- **WHEN** a pending `needs_human` run/session terminates
- **THEN** the host ticker stops, no further heartbeats are issued, and the
  lease expires at the idle TTL

#### Scenario: terminal-target durable stop stops renewal
- **WHEN** a durable stop scope contains an already-terminal Run whose session
  still has a pending `needs_human` renewal
- **THEN** the stop response reports empty targets (200 `allTerminal`) and the
  host ticker still stops for that session; a scope with no Run does not notify

### Requirement: Evidence is bounded, redacted and hashed

Results MUST carry bounded redacted evidence: inline HTML/text/snapshot limits,
SHA-256 digests and `blob:sha256:` refs, and only metadata for screenshot and
download bytes (hash, ref, dimensions/filename/size; never bytes). Fill values,
cookies, credentials and authorization headers MUST NOT appear in any result,
evidence field or audit row. Evidence redaction MUST be fail-closed.

#### Scenario: read returns bounded redacted evidence
- **WHEN** `browser {action:"read", format:"html"}` succeeds on a page with
  credential-shaped content
- **THEN** the result carries outcome `ok`, bounded/redacted HTML, its SHA-256
  digest and a `blob:sha256:` ref, and no password, cookie or bearer value

#### Scenario: screenshot and download never inline bytes
- **WHEN** `screenshot` or `download` succeeds
- **THEN** the result carries hash/ref/dimensions or filename/bytes metadata
  only, with no image or file bytes

#### Scenario: redaction failure fails the command
- **WHEN** evidence redaction cannot prove a credential-shaped value removed
- **THEN** the command fails and the secret is not returned

### Requirement: needs_human delegates the human step and resume continues it

A `needs_human` result MUST be a non-error result with the closed `human`
object (`reason` in `login|2fa|captcha|consent|other`, `instructions`,
`windowVisible`, `expiresAt`), the lease id and evidence. It MUST instruct the
model to relay the instructions and NOT to enter credentials or one-time codes
via `fill`. A headless adapter MUST return `unsupported` instead of
`needs_human`. `resume` MUST re-observe without assuming success; Keel MUST
NOT capture or return human-entered credentials.

#### Scenario: login challenge
- **WHEN** an `open` or `click` reaches a login/2FA page
- **THEN** the result is `needs_human` with `human.reason`, `windowVisible` and
  `expiresAt`, plus a hint naming `resume`, and no credential is returned

#### Scenario: resume before the human finishes
- **WHEN** `browser {action:"resume", leaseId:"…"}` is called while the human
  challenge is still pending
- **THEN** the result remains `needs_human` (or `timeout` at the deadline)
  with no fabricated success

### Requirement: unknown_outcome is journalled and never auto-retried

An `unknown_outcome` MUST be journalled before release and carry the host
`journalId` and `attempted`; the model is told it is terminal and MUST NOT
retry (it may call `getState`). Journal/audit write failure withholds the
result as non-retryable `adapter_unavailable`. The journal stores unknown-only
rows without page bodies, form values, cookies or credentials, and the tool
exposes no journal-read action.

#### Scenario: side effect becomes unknown
- **WHEN** a click/press/upload has an `unknown_outcome`
- **THEN** the result has outcome `unknown_outcome`, `attempted:true`, a host
  `journalId` and a no-retry hint
- **AND** exactly one `browser_port_journal` row exists for it and no page body
  or form value is stored

#### Scenario: journal failure withholds the outcome
- **WHEN** the journal or its audit row cannot be written
- **THEN** the caller receives a non-retryable `adapter_unavailable` and no
  success/evidence, and no automatic retry is dispatched

### Requirement: Production fails closed without a real adapter

When no real adapter is statically bound, every `browser` action MUST return
typed `adapter_unavailable`, non-retryable, with no evidence and no lease; the
port MUST NOT fabricate success. `KEEL_BROWSER_PORT_MOCK` MUST be a
development/test-only switch that never produces mock success in production.
The in-process mock is the conformance reference; a real adapter MUST pass the
exported BrowserPort conformance suite before serving production commands.

#### Scenario: production with no adapter bound
- **WHEN** a model calls any `browser` action while `KEEL_BROWSER_PORT_MOCK` is
  unset and no real adapter is bound
- **THEN** the toolsurface error envelope carries `error.code:"backend_error"`
  (the mapped code) with `error.browserCode:"adapter_unavailable"` and
  `error.browserError.code:"adapter_unavailable"`, the model result carries
  `outcome:"failed"`, `retryable:false`, and no evidence or lease

#### Scenario: mock is dev/test only
- **WHEN** a test enables `KEEL_BROWSER_PORT_MOCK` with the deterministic mock
  fixture
- **THEN** mock pages and typed outcomes satisfy the same contract, and the
  production selection path never binds the mock

### Requirement: Every call requires browser.use

Keel MUST register `browser.use` as a high-risk tenant-level permission key
(tenant/all scopes) and map every `browser` action to it in the runtime tool
permission catalog. Tool authorization MUST deny a call without the key or
Harness narrowing before the backend executes. `super-admin`, `tenant-admin`
and `bot-operator` MUST hold the key; `viewer` and `auditor` MUST remain
default-deny.

#### Scenario: missing browser.use
- **WHEN** a Bot calls `browser` without `browser.use` in its effective grants
  or Harness narrowing
- **THEN** the call is denied before the backend runs, no adapter executes and
  no browser port command audit row is written

#### Scenario: presets
- **WHEN** the built-in groups are inspected
- **THEN** `super-admin`, `tenant-admin` and `bot-operator` hold `browser.use`,
  while `viewer` and `auditor` do not

#### Scenario: coverage gate
- **WHEN** the tool permission endpoints are checked
- **THEN** every `browser.<action>` row declares `browser.use` and the
  permission coverage gate passes

### Requirement: browser.use registration includes tests and display

Adding `browser.use` MUST extend the mandatory acceptance list and catalogue
size in `internal/access/keys_test.go`, and add the display entry to the web
permission catalogue, EN/zh-CN labels, the `fixture-identity.ts` known-key
fixture, and keep the TUI catalogue test green (it derives its count from
`CAPABILITIES.length`). A key registered only in `keys.go`/`builtin.go` is
incomplete.

#### Scenario: access acceptance test
- **WHEN** `go test ./internal/access` runs
- **THEN** the acceptance list includes `browser.use` and the catalogue size is
  79

#### Scenario: web permission display
- **WHEN** the web permission screen or its TUI catalogue renders
- **THEN** `browser.use` appears with its label and the known-key fixture
  accepts it

### Requirement: Every call is audited fail-closed

Every executed call MUST write one `browser_port.command` audit row with the
five identity fields, refs, command, outcome, error code, phase/attempted,
duration, leaseId/journalId/requestId and five evidence digests, plus lease
acquire/release/close and expiry rows. Audit failure withholds the result as
non-retryable `adapter_unavailable`; no row stores page content, form values,
blob refs, cookies or credentials.

#### Scenario: audit failure withholds the result
- **WHEN** the audit ledger write fails for a browser command
- **THEN** the caller receives a non-retryable `adapter_unavailable` and no
  success or evidence is returned

#### Scenario: audit is identifier-only
- **WHEN** audit rows for a browser command are inspected
- **THEN** they carry the five identity fields, refs, outcome and digests, and
  no page body, HTML/text, form value, blob ref, cookie or credential

### Requirement: Slice scope MUST stay explicit and tracked

The change MUST record its implementation state honestly: S1 landed dark, S2
(tool surface, `browser.use` key, model backend), S3 tests/evidence and S4
docs are implemented (PR #581, `feat/565-s2-browser-tool`), S5 follow-ups
(real adapter binding, browser UI) remain unimplemented (the journal HTTP read
routes were delivered separately by `keel-browser-port` task 3.6), no plugin
branch is merged, no issue is edited (planning only touched planning files; S1
did not touch `web/`), and `openspec validate keel-model-browser-tool --strict`
passes.

#### Scenario: S1-S4 implemented, S5 pending
- **WHEN** this change's implementation state is reviewed
- **THEN** S1 code exists and the S2/S3 surface, key and backend exist on the
  implementation branch, S5 is recorded as unimplemented (journal HTTP read
  routes noted as delivered by `keel-browser-port` task 3.6), strict
  validation passes and `git diff --check` is clean

#### Scenario: implementation dependencies are explicit
- **WHEN** the implementation slices are compared with the BrowserPort change
- **THEN** the real adapter binding (keel-browser-port 5.1/5.2) is recorded as
  an external dependency/follow-up, not claimed delivered by this change, and
  the journal HTTP read routes are recorded as delivered by `keel-browser-port`
  task 3.6

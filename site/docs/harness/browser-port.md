# BrowserPort (browser automation contract)

> **Status.** The provider-neutral BrowserPort v1 contract ships in this repository:
> the closed command/outcome/error vocabulary, the loopback wire command route, the
> single-profile lease registry, the durable unknown-outcome journal on PostgreSQL and
> SQLite, the audit rows on the existing `auth_events` ledger, the in-process mock
> adapter with its exported conformance suite, and the model-facing `browser`
> product-extra tool (`browser.use`) over the shared host executor. **Not delivered
> here:** the BU adapter (change tasks 5.1/5.2, which depend on the existing loopback
> Omni bridge outside this repository). The caller journal read route
> (`GET /v1/browser-port/v1/journal/{journalId}`) and the operator admin route
> (`GET /v1/admin/browser-port/journal/{journalId}`) are wired. Production without a
> bound real adapter still fails closed with `adapter_unavailable`.

BrowserPort is a contract between Keel and one browser adapter. It is not a browser
engine, not a new model primitive and not a queue. Keel defines the wire, identity,
lease, typed outcomes, evidence, journal and audit boundaries; an adapter does the
browsing. The v1 callers are a trusted sidecar over the loopback wire and, since
`keel-model-browser-tool`, the model-facing `browser` product-extra tool (see §10).

```
Lens domain (accounts, SourceAccount ACL)          Lens owns this
        │  opaque refs derived from trusted context
        ▼
BrowserPort v1 wire (Keel host, loopback)  ──►  mock adapter (in-process, development)
        │                    └──►  BU adapter (follow-up; loopback Omni bridge outside this repo)
        ▼
trusted sidecar
```

## 1. The wire

The wire is one versioned, language-neutral HTTP route
(`internal/browserport/wire.go:27`):

```http
POST /v1/browser-port/v1/commands
Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>
Content-Type: application/json
```

- **Loopback only.** Both the `Host` header and the transport peer must be loopback;
  an empty or non-loopback value is refused before the secret is read
  (`internal/browserport/wire.go:358`).
- **Bounded.** The body is capped at 1 MiB and `deadlineMs` is bound to
  1–300 seconds (default 30 s) (`internal/browserport/wire.go:32`, `internal/browserport/wire.go:33`,
  `internal/browserport/wire.go:396`).
- **Strict JSON.** Unknown fields, a wrong `v`, a wrong argument for the command and a
  malformed body are `invalid_request`; no adapter runs in the validation phase.
- **One request shape.** There is no second in-process shape: the wire maps JSON directly
  to `browserport.Args`.

Request:

```json
{
  "v": 1,
  "requestId": "req_01",
  "command": "open",
  "leaseId": "",
  "accountRef": "lens-acct:acme",
  "profileRef": "lens-profile:acme-main",
  "deadlineMs": 30000,
  "invocation": {
    "keel.invocation": {
      "v": 1,
      "tenantId": "…",
      "botId": "…",
      "accountId": "…",
      "sessionId": "…",
      "toolCallId": "…",
      "pluginId": "lens.browser",
      "tool": "browser_call",
      "issuedAt": 1790000000000,
      "exp": 1790000030000,
      "nonce": "…",
      "sig": "…"
    }
  },
  "args": { "url": "https://example.test/" }
}
```

The command set is closed (`internal/browserport/errors.go:11`):

| Page commands | Control operations |
| --- | --- |
| `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`, `screenshot`, `getState` | `resume`, `release`, `close` |

`heartbeat` is a separate wire control operation mapped to `Port.Heartbeat`, not a page
command. Anything outside the set is `unsupported` and performs no browser action.

Command arguments are a closed matrix; a field outside the command's row is
`invalid_request`, never ignored:

| Command | `args` |
| --- | --- |
| `open` | `url` (absolute http/https), optional `authMethod`, `timeoutMs` |
| `read` | optional `selector`, `format: text\|html`, `timeoutMs` |
| `snapshot` | `timeoutMs` |
| `click` | `selector` or `ref`, `timeoutMs` |
| `fill` | `selector`, `value`, `timeoutMs` (the value is redacted) |
| `press` | `key`, optional `selector`, `timeoutMs` |
| `scroll` | `dx`/`dy`, `timeoutMs` |
| `waitFor` | at least one of `selector`/`text`/`url`, `timeoutMs` |
| `upload` | `selector` and a Keel file ref `fileRef`; no arbitrary host path |
| `download` | `selector` or `ref`, `timeoutMs` |
| `screenshot` | optional `fullPage`, `timeoutMs` |
| `getState`, `resume`, `release`, `close` | `timeoutMs` |

`accountRef` and `profileRef` are required opaque tokens of at most 256 bytes. `leaseId`
is required for every command except `open`; `open` must not carry one. `requestId` is
the correlation key for audit and journal rows. The design's bounded live-lease
`requestId` idempotency cache is not part of the shipped wire yet; do not treat a
repeated side-effecting `requestId` as a guaranteed replay.

An adapter result is normally HTTP 200 and carries the semantic outcome:

```json
{
  "v": 1,
  "requestId": "req_01",
  "command": "open",
  "outcome": "ok",
  "leaseId": "lease-…",
  "lease": {
    "leaseId": "lease-…",
    "accountRef": "lens-acct:acme",
    "profileRef": "lens-profile:acme-main",
    "state": "active",
    "expiresAt": "…"
  },
  "evidence": { "url": "https://example.test/", "title": "Example", "capturedAt": "…" }
}
```

The lease object echoes the opaque refs it is bound to; it never contains pages, cookies or
credentials. A request that fails before dispatch (bad secret, bad envelope, non-loopback caller,
invalid shape) returns the typed error with an HTTP status, and an audit failure
withholds the result as `adapter_unavailable` (HTTP 503). An adapter `Result` otherwise
stays HTTP 200 and its `outcome`/`error.code` carry the semantics. The error vocabulary is
closed (`internal/browserport/errors.go:113`): `invalid_request`, `not_found`,
`profile_busy`, `lease_lost`, `needs_human`, `timeout`, `cancelled`, `unknown_outcome`,
`unsupported`, `adapter_unavailable`, `policy_denied`.

## 2. Identity and the invocation envelope

Every command binds **tenant, Bot, account, session and tool-call id** from the verified
`keel.invocation` envelope (the archived `plugin-trusted-context` contract). All five are
mandatory and none may be supplied or overridden by a request field or an argument
(`internal/browserport/identity.go:10`). There is no args-only fallback, no anonymous
profile, no human-session caller and no bot-key substitute on this route.

The route is an explicit edge-bypass evaluated before `machinePrincipal`, in the same
shape as the board bridge. It requires both factors:

1. `Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>` — a per-process secret generated at
   boot, held in memory, compared in constant time, never persisted or logged.
2. A valid `keel.invocation` envelope — signature, expiry and permissions verified
   against the host signer, for the audience of the one declaring sidecar. The command
   `POST` additionally consumes the single-use nonce (`VerifyAndConsume`) so a replay
   cannot reach the adapter twice; the idempotent caller journal `GET` verifies the same
   envelope factors read-only without requiring or consuming nonce liveness, so a sidecar
   can read the `journalId` its own tool call just produced.

The audience is derived at boot from the **one** sidecar manifest that declares both
`KEEL_BROWSER_PORT_URL` and `KEEL_BROWSER_PORT_SECRET` in `entry.env` and declares
exactly one `trusted_context` tool (`cmd/keel/browser_port.go:36`). No matching manifest
leaves the route unarmed (the path stays on the normal session/bot-key edge and fails
closed); two matching manifests or an ambiguous trusted-tool declaration fail startup.

The host generates the loopback wire URL and the secret **before** `manager.Boot`, so a
declaring sidecar's first process starts with the same secret the handler verifies
(`cmd/keel/serve.go:3591`). A manifest that declares only one name fails activation with
the missing name in its diagnostics; a manifest that declares neither receives neither
value. The host-env consumer is frozen to the one audience plugin after boot, so a later
install cannot acquire the secret without a restart that re-derives the route.

`accountRef` and `profileRef` are opaque: the calling plugin derives them from the
trusted principal and its own domain store. Keel never parses them, only binds and
compares them. A ref presented under another tenant/account is `policy_denied`; a
foreign lease is `policy_denied`/`lease_lost`.

## 3. Lease

One profile has at most one active lease. The registry key is
`(tenant, accountRef, profileRef)` (`internal/browserport/lease.go:34`); caller identity
is recorded and checked on lookup but is not part of the single-active key. A second
`open` gets `profile_busy` with a bounded `retryAfterMs` and never opens a second browser
context behind the caller's back. The host does **not** enforce a global
"one account, one profile" rule; how many profiles an account may have is a Lens domain
decision.

- Idle TTL is 5 minutes and total lifetime is 60 minutes by default
  (`internal/browserport/lease.go:14`); `heartbeat` renews within both bounds.
- `release` and `close` are idempotent and remove the lease.
- Leases are ephemeral: they are not persisted, do not survive an adapter restart, and
  an in-flight side effect is never automatically replayed after a restart. `getState`
  after a restart reports `lease_lost`, not a fabricated success.
- An adapter that owns leases must expose expiry/lost events for audit; the host refuses
  to bind a stateful adapter that does not implement the drainer.

## 4. Typed outcomes

Every result carries exactly one outcome from a closed set
(`internal/browserport/errors.go:81`):

| Outcome | Meaning | Automatic retry? |
| --- | --- | --- |
| `ok` | The command completed. | Read-only commands may retry within the deadline. |
| `needs_human` | A login, 2FA, CAPTCHA or consent needs a visible window. Carries `reason`, `windowVisible`, `expiresAt`. | No; call `resume` after the human acts. |
| `timeout` | The deadline expired. Carries `phase` (`connect`, `dispatch`, `observe`, `human`, `download`) and `attempted`. | Only when `attempted` is false and the command is read-only. |
| `cancelled` | Cancellation is idempotent. | No. |
| `unknown_outcome` | The adapter cannot prove whether a side effect happened. Terminal for automation. | **Never** automatically; reconcile via `getState`, the journal or a human. |
| `failed` | An ordinary typed failure. | Per `error.code`; side-effecting commands are never auto-retried. |

`profile_busy` and `adapter_unavailable` may carry `retryAfterMs`; the host lease
registry returns the busy holder's remaining TTL clamped to 1–30000 ms. No other error
carries a retry hint. Read-only commands (`read`, `snapshot`, `getState`,
`screenshot`) are safe to retry within the deadline. `click`, `fill`, `press`, `upload`,
`download`, a navigating `open` and a side-effecting `waitFor` are not.

Human-in-the-loop never captures credentials: the human types into the visible browser
window and Keel receives none of it. A headless adapter that cannot show a window must
return `unsupported`, not `needs_human`. CAPTCHA solving is a human action, not an
adapter feature.

## 5. Evidence

Every result that observed a page carries immutable evidence: URL, title, observation
time, bounded inline HTML (≤256 KiB), text (≤64 KiB) and snapshot (≤64 KiB), SHA-256
hashes, and flat screenshot/download metadata:

```json
{
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "…bounded prefix…",
    "htmlTruncated": true,
    "htmlSha256": "…",
    "htmlRef": "blob:sha256:…",
    "screenshotSha256": "…",
    "screenshotRef": "blob:sha256:…",
    "screenshotWidth": 1280,
    "screenshotHeight": 800,
    "downloadSha256": "…",
    "downloadRef": "blob:sha256:…",
    "downloadFilename": "report.pdf",
    "downloadBytes": 5678
  }
}
```

Truncation always carries a reference; truncation without a reference fails the command.
Screenshot and download bytes are never inlined and never base64-encoded into the
context. Evidence bytes are adapter-local and lease-scoped; they are **not**
host-persisted and have no wire read route in v1. A ref resolves as `not_found` after
its lease ends. Inline bounded evidence plus hashes are the durable v1 artifact.

Redaction removes password values, cookie/`Set-Cookie` values, `Authorization` headers,
CSRF tokens and other credential-shaped fields from HTML, text, titles and URLs. A
redaction failure fails the command instead of returning the secret.

## 6. Journal and audit

### 6.1 Unknown-outcome journal

Only `unknown_outcome` and its later reconciliation are journalled. The host assigns the
`journalId` (`bpj_…`); the adapter and the model never do. The row stores identity
(tenant/Bot/account/session/tool-call), refs, command, outcome, timeout phase, attempted,
lease, the five evidence SHA-256 digests and created/purge/reconciled timestamps. It
stores **no** page body, form value, blob ref, cookie or credential — there is no column
for them.

The table is `browser_port_journal`, with identical semantics on PostgreSQL and SQLite
(`internal/store/schema.sql:2109`). A database CHECK repeats the unknown-only rule. The
host stamps `purge_at = created_at + retention`; retention defaults to 30 days and is
bounded to 7–90 (`internal/browserport/journal.go:39`). Purge is tenant- and time-scoped.
A reconciliation updates the same row and never inserts a second command row.

Reads are host surfaces, not a model tool (`internal/browserport/journal.go:5`): a
trusted caller reads only when its verified tenant/Bot/account/session/tool-call binding
matches the stored row, and an operator reads by tenant + `journalId` or a tenant time
range. The caller route is `GET /v1/browser-port/v1/journal/{journalId}` on the same
loopback edge-bypass surface with the same per-process secret and a host-signed
`keel.invocation` envelope in the `X-Keel-Invocation` header
(`internal/browserport/journal_http.go:30`). The GET verifies the envelope read-only
(signature, expiry, audience, permissions and binding; no nonce consumption) because the
command POST of the same tool call already consumed the nonce; the command route stays
single-use. A row response is the full `JournalEntry`: identifiers, the opaque
`accountRef`/`profileRef` (never blob refs), the five evidence SHA-256 digests and
timestamps — no page body, form value, cookie or credential. The operator route is
`GET /v1/admin/browser-port/journal/{journalId}` on the host admin surface with the
operator credential (`KEEL_ADMIN_KEY`, tenant from `X-Tenant-ID` or `?tenantId=`).

### 6.2 Audit

There is no parallel browser-port log table: every operation writes to the existing
`auth_events` ledger through `internal/browserport/storeadapter`
(`internal/browserport/audit.go:7`). Three kinds are closed:

| Kind | Rows |
| --- | --- |
| `browser_port.command` | One terminal row per command/control call, including `resume`, `release` and `close`. |
| `browser_port.lease` | Acquire, heartbeat, release, close, expiry and lost transitions. |
| `browser_port.journal` | Record, caller/operator read, list, reconcile and purge, including failed attempts. |

A caller row carries tenant/Bot/account/session/tool-call id, plugin/adapter,
`accountRef`, `profileRef`, command/operation, outcome, error code, timeout phase and
attempted flag, duration, `leaseId`, `journalId`, `requestId` and the five evidence
digests. An operator/system journal row carries the tenant, scope, `journalId`,
reconciliation/purge fields and its typed outcome instead of a trusted caller identity.
No row stores page content, form values, blob refs, cookies or credentials.

Writes are fail-closed and detached: a terminal audit or unknown-outcome journal write
runs on a bounded context that request cancellation and the wire deadline cannot
suppress, and an audit failure withholds the result as a non-retryable
`adapter_unavailable` (no success and no evidence is returned). Lease expiry has no
caller to refuse, so its events are queued and acknowledged only after the audit row is
durable; the host also runs a 30-second idle sweep so a naturally expired lease is
audited without waiting for a later command. Cross-account questions ("which
Bot/account/session used which profile") are answered by the tenant-scoped audit read,
without page content.

## 7. Mock adapter and conformance

The in-process mock is deterministic and needs no browser binary
(`internal/browserport/mock.go:164`). It implements every page command and control
operation, every typed outcome (`needs_human`, `timeout`, `cancelled`, `unknown_outcome`)
and the evidence/redaction shape against scripted role pages. It is the development
reference for Lens and the conformance reference for real adapters.

The exported suite in `internal/browserport/browserporttest` drives only the public
contract (`internal/browserport/browserporttest/conformance.go:49`); any real adapter
must pass it before it is bound. Cases cover the closed command set, cross-account
denial, lease contention/TTL/restart, human resume, timeout/cancel/unknown, evidence
hashing and redaction, screenshot/download fields, credential absence and an opaque-ref
Lens flow with no Omni names.

The mock is an explicit development/test opt-in (`KEEL_BROWSER_PORT_MOCK`), never the
production default. Production binds a fail-closed port that returns
`adapter_unavailable` for every command until a real adapter replaces it at assembly
time (`cmd/keel/browser_port.go:207`); a valid secret and envelope can never produce
mock success in a real deployment.

## 8. Static adapter assembly

Only one adapter is bound per deployment, and registration is static/assembly-time:
there is no dynamic browser-adapter plugin loader and no compatibility shim for vendor
command names. The host mounts the wire beside the board bridge, not inside the httpapi
accessgate matrix, because there is no Keel principal to scope. The sidecar env pair and
the envelope audience are derived from the same manifest declaration, so the signer and
the wire cannot drift into a silent 401.

## 9. Scope decisions and limitations

- **CA certificates and USB keys are unsupported.** `authMethod` accepts `password`,
  `ca_certificate` and `usb_key` syntactically (`internal/browserport/contract.go:169`),
  but a CA/USB request returns a typed `unsupported` and starts no partial flow
  (`internal/browserport/mock.go:695`). This limitation is recorded for the Lens bid
  pack; the bid-pack deliverable is Lens-owned. A future support contract must be a
  separate change.
- **The model-facing `browser` tool is a product extra, not the wire.** The model
  cannot call the wire: it needs the per-process secret and a trusted envelope. The
  `browser` tool is a host-registered product extra over the shared host executor with
  a closed schema, trusted identity and default-profile binding (§10).
- **An offline work queue and platform/selector-change detection are Lens Core
  responsibilities.** Keel does not queue browser actions and does not detect
  platform-change drift in v1. It provides the signals Lens builds on: the durable
  `unknown_outcome` journal, `retryAfterMs`, evidence hashes and `lease_lost`. This is
  the deliberate disposition of Lens issue #4, not an omission.
- **One active lease per profile, no durable session.** Multiple concurrent leases and a
  browser session that survives an adapter restart are non-goals.
- **BU adapter is a follow-up.** Tasks 5.1/5.2 (map the existing loopback Omni bridge to
  BrowserPort and keep Omni command names/profile ids/errors internal) are **not
  delivered in this change**. The bridge implementation is outside this repository. The
  contract does not expose Omni names, and the adapter must pass the same conformance
  suite; until it is bound, production stays fail-closed.
- **Journal HTTP read routes are wired.** Caller `GET /v1/browser-port/v1/journal/{journalId}`
  (same loopback secret + `X-Keel-Invocation` envelope, verified read-only so the same
  trusted tool-call envelope can read the row its command POST produced) and operator
  `GET /v1/admin/browser-port/journal/{journalId}` (operator credential + tenant) return the
  identifier/hash entry with its opaque `accountRef`/`profileRef`; reconciliation and purge
  remain service methods, and no route exposes evidence bytes.
- **The design's live-lease `requestId` replay cache is not implemented.** `requestId`
  currently correlates audit and journal rows; a side-effecting retry is still a new
  command.

## 10. Model-facing `browser` tool

The model-facing surface is exactly one product-extra aggregate tool named `browser`
(not one of the eleven builtins; `BuiltinNames()` stays 11). It is registered by the
product layer in host `ExtraTools` beside `owner` and `sandbox`, and every call requires
the high-risk tenant-level permission key `browser.use` (`super-admin`,
`tenant-admin` and `bot-operator` hold it; `viewer`/`auditor` default-deny). A Bot must
also list `browser` in its Harness tool whitelist to see it. Because `browser` is a
product extra without a derivable builtin key, an Owner `create_bot`/`update_bot` call
that lists `browser` in `tools` with `permissions` omitted is refused (`invalid_arguments`):
the caller must pass `browser.use` explicitly (and hold it).

- **Closed actions.** The action enum is exactly the 15 BrowserPort commands in contract
  order: `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`,
  `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`.
  `heartbeat` is not a model action. Unknown actions return typed `unknown_action` with
  `availableActions` and invoke nothing. Calls run sequentially.
- **Closed arguments.** Each action accepts only its BrowserPort argument matrix plus the
  host-returned `leaseId` (`open` must not carry a lease; every other action requires
  one). `upload` accepts `selector`, `fileRef` and `timeoutMs` only (no `ref`). Bounds:
  `url` ≤ 2048, `selector` ≤ 512, `value` ≤ 16 KiB, `key` ≤ 64, `text` ≤ 2048, `leaseId`
  ≤ 128, `timeoutMs` 1000–300000 ms (clamped to the host deadline), `dx`/`dy` ±100000.
  `selector`, `ref` and `leaseId` are non-empty whitespace-free tokens; `fileRef` is an
  adapter-local opaque token with a conservative non-path check (no `/`, `\`, `..`,
  `file:` or drive/UNC prefix, no whitespace) and is never a host path. An out-of-matrix
  field is refused with `invalid_arguments`.
- **Trusted identity.** The model never supplies `accountRef`, `profileRef`, `tenantId`,
  `botId`, `accountId`, `sessionId`, `toolCallId`, `pluginId`, `requestId` or
  `authMethod`; supplying any of them is refused as `invalid_arguments` before dispatch.
  Tenant/Bot/account/session/tool-call id come from the trusted run scope and session
  principal. The default-profile binding is profile key `default`,
  `accountRef = keel-account:<accountId>`, `profileRef = keel-profile:<accountId>:default`,
  resolved through the host `BrowserBindingResolver`; the adapter owns the opaque-ref
  mapping. A human-only session (no Bot principal) fails closed.
- **Result projection.** The model result carries the fixed tuple: `outcome`, `error`,
  `journalId`, page identity (`leaseId`, `pageId`, `url`, `title`), bounded redacted
  evidence (hashes/refs; never screenshot/download bytes), `snapshotRefs`, `state`
  (lease limited to `{leaseId, state, expiresAt}`), `human`, `timeout`, `attempted` and
  the feedback hint. It never echoes `accountRef`/`profileRef`/identity fields.
  `needs_human` is a non-error result with `human.instructions` and a `resume`
  `next_action`; `unknown_outcome` is terminal with the host `journalId` and a no-retry
  hint; `timeout`/`cancelled`/`failed` and pre-dispatch refusals are toolsurface error
  envelopes (`profile_busy`/`lease_lost` → `conflict`; port `policy_denied` →
  `permission_denied`).
- **Host renewal.** The host executor renews a pending `needs_human` lease with
  `Port.Heartbeat` on a bounded 30 s ticker (up to 60 min) and stops on
  `resume`/`release`/`close`, `lease_lost`, timeout/cancel, run/session termination or
  host close. Every production termination path stops renewal: the session cancel seam
  (`cancelFn`), durable stop routes (`POST /v1/sessions/{id}/stop`,
  `POST /v1/runs/{id}/stop` and `POST /v1/tenants/{id}/stop`, plus
  `/v1/subagents/{id}/cancel`, via the harnessapi `StopRenewals` seam; an
  already-terminal target yields empty targets yet still stops renewal for the
  in-scope session, while a scope with no Run is a no-op), sub-agent
  cancel/budget-exhaustion paths (`SubagentOptions.SessionStopped`) and superagent
  `CancelTree`. Ordinary open/page-command/idle leases are not heartbeated, so an
  abandoned `open` expires at the 5 min idle TTL and frees the profile.
- **Journal/audit.** Each dispatched (executed) call writes one `browser_port.command`
  audit row (plus lease rows); pre-dispatch refusals (argument/identity validation,
  missing run scope or principal, `not_wired`) write no audit row and never reach the
  adapter. `unknown_outcome` is journalled before release with the host `journalId`.
  Audit/journal failure withholds the result as non-retryable `adapter_unavailable`. The
  tool exposes no journal-read action.
- **Fail-closed adapter.** The tool shares the wire's selected adapter. With no real
  adapter statically bound (BU adapter tasks 5.1/5.2 still open), every action returns
  typed `adapter_unavailable` non-retryable with no evidence or lease and writes the
  failed command audit row; `KEEL_BROWSER_PORT_MOCK` remains a development/test-only
  switch. The host runtime is built independently of the sidecar wire audience/secret,
  so the model path works (fail-closed) without a BrowserPort sidecar.

The integration contract for Lens, including the issue #4 disposition, is
[`docs/LENS-BROWSER-INTEGRATION.md`](https://github.com/jixoai/keel/blob/main/docs/LENS-BROWSER-INTEGRATION.md).
The limitations Lens must carry into its bid pack are
[`docs/LENS-BID-PACK-LIMITATIONS.md`](https://github.com/jixoai/keel/blob/main/docs/LENS-BID-PACK-LIMITATIONS.md).

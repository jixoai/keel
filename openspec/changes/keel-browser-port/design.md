# Design: keel-browser-port

## 1. Position in the stack

`BrowserPort` is a contract between the host and one browser adapter. It is not a browser
engine and not a new model primitive:

```
Lens domain (accounts, SourceAccount ACL)      <- Lens owns this
        │  opaque refs derived from trusted context
        ▼
BrowserPort v1 wire (host, loopback)  ──►  mock adapter (in-process, development)
        │                    └──►  mock HTTP server (development/conformance)
        │                    └──►  BU adapter (follow-up, reuses trusted context)
        ▼
model-facing product tool `browser` (actions = port commands)
```

There are two callable surfaces with one contract:

1. **Model-facing `browser` tool.** Registered only when an adapter is configured. It has
   no `accountRef`/`profileRef`/`leaseId` parameters; the host derives them from the
   trusted principal and uses the caller's bound default profile. Model-supplied identity
   arguments are stripped by the existing `plugincontext.SanitizeArguments` boundary.
2. **BrowserPort v1 wire (`POST /v1/browser-port/v1/commands`, loopback only).** The path
   for Lens and other non-model callers. Two authentication forms:
   - **Sidecar trusted caller:** a sidecar whose manifest lists both
     `KEEL_BROWSER_PORT_URL` and `KEEL_BROWSER_PORT_SECRET` in `entry.env` receives the
     host-generated values; listing only one is an activation error. The request carries
     the host-signed `keel.invocation`
     envelope it received in the tool call `_meta` plus
     `Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>`. The handler verifies the service
     secret, the envelope signature, expiry and nonce, and binds tenant/Bot/account/
     session/tool-call id from the verified envelope.
   - **Trusted service caller:** a human session cookie + CSRF, or a bot/service key, on
     the same loopback route. The host binds tenant/account/Bot from the authenticated
     principal; `sessionId`/`toolCallId` are taken from the request's optional
     `sessionId`/`requestId` and are correlation only. This is the Lens Core companion
     path; it is not a new identity or service token.

The wire route is registered as public at the session edge because it accepts three
credential forms; its handler performs the service-secret check, envelope verification, or
session/bot-key authentication itself, and applies the double-submit CSRF rule when the
caller is a human session. A service caller authenticating with a bot key still goes through
the same grant check as any other `model.invoke` route. The journal read route is
`GET /v1/browser-port/v1/journal/{journalId}` and uses the same authentication forms.

The calling plugin resolves opaque refs from the trusted principal and its own domain
store, then calls the port. A host-side lease registry keys every lease by `(tenant,
accountRef, profileRef)` and refuses a ref presented under a different tenant/account;
the caller/plugin identity is recorded and checked on lookup, not part of the single-active
key. The adapter remains responsible for its own account/profile binding and
MUST NOT read identity from model arguments.

## 2. Wire contract (v1)

`POST /v1/browser-port/v1/commands`

```json
{
  "v": 1,
  "requestId": "req_...",
  "command": "open",
  "leaseId": "",
  "accountRef": "lens-acct:...",
  "profileRef": "lens-profile:...",
  "sessionId": "optional correlation for a service caller",
  "deadlineMs": 30000,
  "invocation": { "keel.invocation": { "…": "the envelope received in tool-call _meta" } },
  "args": { "url": "https://example.test/", "viewport": {"width":1280,"height":800} }
}
```

- `command` is one of `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`,
  `waitFor`, `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`,
  `heartbeat`. Anything else is `unsupported`.
- `leaseId` is required for every command except `open` and the service-caller `getState`
  (which may query by `profileRef`). `accountRef`/`profileRef` are required on the wire
  surface. They are opaque strings of at most 256 bytes, namespaced by the caller; the host
  never parses them, only binds and compares them.
- `requestId` is the correlation key and a best-effort idempotency key. While the lease is
  live, a repeated `requestId` with the same command and args returns the cached result (or
  the current state) instead of dispatching a second side effect; the cache is bounded and
  ephemeral with the lease. After a host restart the id is correlation only. A
  side-effecting command is never automatically re-executed.
- `deadlineMs` is bounded (1000–300000, default 30000). The host enforces it and reports
  which phase expired.

Result:

```json
{
  "v": 1,
  "requestId": "req_...",
  "command": "open",
  "outcome": "ok|needs_human|timeout|cancelled|unknown_outcome|failed",
  "accountRef": "lens-acct:...",
  "profileRef": "lens-profile:...",
  "leaseId": "lease_...",
  "journalId": "bpj_...",
  "error": {
    "code": "profile_busy|lease_lost|needs_human|timeout|cancelled|unknown_outcome|unsupported|adapter_unavailable|invalid_request|not_found|policy_denied",
    "message": "bounded, non-secret",
    "retryable": false,
    "retryAfterMs": 0
  },
  "timeout": { "phase": "connect|dispatch|observe|human|download", "attempted": false },
  "human": {
    "reason": "login|2fa|captcha|consent|other",
    "instructions": "bounded text",
    "window": { "visible": true, "focused": true },
    "expiresAt": "2026-11-29T10:00:00Z"
  },
  "lease": {
    "leaseId": "lease_...",
    "accountRef": "...",
    "profileRef": "...",
    "ttlMs": 120000,
    "expiresAt": "2026-11-29T10:02:00Z"
  },
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "bounded inline HTML (<=256 KiB)",
    "text": "bounded inline text (<=64 KiB)",
    "htmlRef": "blob:<blobId>",
    "textRef": "blob:<blobId>",
    "screenshot": { "sha256": "...", "ref": "blob:<blobId>", "bytes": 1234, "width": 1280, "height": 800 },
    "downloads": [ { "sha256": "...", "ref": "blob:<blobId>", "bytes": 5678, "filename": "report.pdf" } ]
  }
}
```

Command argument shapes (closed; unknown arguments are `invalid_request`):

| Command | `args` | Result additions |
|---|---|---|
| `open` | `url`, optional `viewport{width,height}`, optional `visible` | `lease`, page `url`/`title` in evidence |
| `read` | optional `selector`, `format: text\|html` | bounded inline body + `htmlRef`/`textRef` |
| `snapshot` | none | accessibility/DOM summary in `text` + `textRef` |
| `click` | `selector` or `ref` | evidence |
| `fill` | `selector`, `value` | evidence; `value` is redacted |
| `press` | `key`, optional `selector` | evidence |
| `scroll` | `dx`/`dy` or `selector` | evidence |
| `waitFor` | `selector`/`url`/`text`, optional `timeoutMs` | evidence or `timeout` |
| `upload` | Keel file ref (`blob:` or project file ref), `selector` | evidence; no arbitrary host path |
| `download` | `selector` or `ref`, optional `timeoutMs` | `downloads[]` |
| `screenshot` | optional `fullPage` | `screenshot` |
| `getState` | none (or `profileRef` for service callers) | URL/title/lease state/`human` |
| `resume` | `leaseId` | re-observes the page; `needs_human` or continuation |
| `release`/`close` | `leaseId` | `ok`, lease removed idempotently |
| `heartbeat` | `leaseId` | `lease.expiresAt` renewed within the bound |

Evidence is the product of every command, not an optional side channel. Inline HTML/text
are bounded; when content exceeds the bound, the inline field is a truncated prefix and
the `*Ref` field points at the complete content-addressed bytes. A reference is never
silently omitted: truncation without a ref fails the command. `capturedAt` is the adapter's
observation time, not the request time.

## 3. Identity and isolation

- Tenant, Bot, account, session and tool-call id come only from the verified invocation
  envelope or the authenticated service principal. Without a verified identity, a command
  fails closed with `adapter_unavailable`/`policy_denied`; there is no args-only fallback.
- `accountRef` and `profileRef` are opaque strings. The caller derives them from the
  trusted principal and its domain store; they are not model-visible tool arguments. The
  lease registry rejects the same `profileRef` under a different tenant or account, and
  the adapter rejects a profile that is not bound to the trusted account.
- One profile has at most one active lease. A second `open` gets `profile_busy` with a
  bounded `retryAfterMs`; it never opens a second browser context behind the caller's back.
  The host does not enforce "one account, one profile"; that is a Lens product rule over
  its own refs.
- Leases are ephemeral: bounded TTL plus heartbeat, released on `close`, and lost on
  adapter restart. There is no durable lease in the database and no automatic replay of an
  in-flight action. `getState` after a restart reports `lease_lost`, not a fabricated
  success.
- The adapter process is the trust boundary. Cookies, storage state, passwords, auth
  headers and profile files stay in the adapter's host-local profile store; they are never
  returned in a command result, written to Keel audit, or logged. The model sees page
  text/HTML/evidence only. The wire handler and lease registry are host-side; a plugin
  caller is untrusted and cannot ask the host to open a profile outside its bound refs.

## 4. Human-in-the-loop

A command that needs a human returns `needs_human` with:

```json
{ "outcome": "needs_human",
  "human": { "reason": "login|2fa|captcha|consent|other",
             "instructions": "…",
             "window": { "visible": true, "focused": true },
             "expiresAt": "…" } }
```

`window.visible` means the human can see the browser window; `window.focused` means the
adapter brought it to the foreground. The adapter MUST attempt focus when it reports
`needs_human`. A headless adapter that cannot show a window MUST NOT return `needs_human`;
it returns `unsupported` (human steps are not satisfiable). The human types credentials
directly into the visible window. Keel never receives them. `resume` re-observes the page
and continues only when the human state is resolved; if it is still pending it returns
`needs_human` again (bounded by the lease/human timeout). A cancelled or timed-out human
step returns `cancelled`/`timeout` with `timeout.phase=human` and leaves the lease
releasable. Solving a CAPTCHA is a human action, not an adapter feature.

CA certificate / USB key authentication is an explicit non-goal: the adapter returns
`unsupported`, and the Lens bid pack must state that limitation. Keel records the
limitation in the BrowserPort docs; the bid pack itself is owned by Lens and is not
enforced by this contract.

## 5. Outcomes, timeout, cancellation and journal

- `timeout`: the command deadline expired. The result says which phase timed out
  (`connect`, `dispatch`, `observe`, `human`, `download`) and whether the side effect was
  attempted (`attempted: true|false`).
- `cancelled`: the caller or host cancelled; cancellation is idempotent. If the side
  effect may already have happened, the outcome is `unknown_outcome`, not `cancelled`.
- `unknown_outcome`: the adapter cannot prove whether a side-effecting action happened
  (navigation, submit, upload). It is terminal for automation: the host MUST NOT auto-retry
  a non-idempotent command. The host writes a durable journal row (`journalId`) with the
  request identity, command, phase, lease and evidence hashes; the caller reconciles via
  `getState`, `GET /v1/browser-port/v1/journal/{journalId}`, or a human.
- `profile_busy` and `adapter_unavailable` MAY carry `retryAfterMs` (bounded 0–60000). No
  other error carries a retry hint.
- Read-only commands (`read`, `snapshot`, `getState`, `screenshot`) are safe to retry
  within the deadline. `click`, `fill`, `press`, `upload`, `download`, `open` with a
  navigation and `waitFor` with a side effect are not auto-retried.

## 6. Evidence and audit

- SHA-256 is computed by the adapter; the blob store keeps the bytes content-addressed.
  Evidence references are immutable; an overwritten page produces a new capture.
- Redaction: password input values, cookie/`Set-Cookie` values, `Authorization` headers,
  CSRF tokens and other credential-shaped fields are removed from HTML/text evidence and
  from logs. A redaction failure fails the command rather than returning the secret.
- The durable journal is the `browser_port_journal` table (PostgreSQL and SQLite):
  tenant, `journalId`, `requestId`, caller kind/id, Bot/account/session/tool-call id,
  `accountRef`, `profileRef`, `leaseId`, command, outcome, timeout phase, evidence hashes,
  created/reconciled timestamps and the reconciliation result. It stores no page body,
  form value or credential.
- Host audit records one row per command/control operation with tenant, Bot, account,
  session, tool-call id, plugin/adapter, `accountRef`, `profileRef`, command, outcome,
  duration, `journalId` and evidence hashes. It never stores the page body, form values,
  cookies or credentials. The journal is the durable record of `unknown_outcome` rows and
  their later reconciliation; `GET /v1/browser-port/v1/journal/{journalId}` is available to
  the same trusted caller (and operators) and returns no page content.
- Cross-account audit is a query: "which Bot/account/session used which profile" is
  answerable from the same row.

## 7. Adapters and conformance

- **Mock adapter** (this change): in-process, deterministic, scripted pages and human
  states. It implements every command and every typed outcome, needs no browser binary and
  is the conformance reference for Lens development.
- **Mock HTTP server** (this change): serves the same v1 wire contract on a loopback port
  with a fixed service secret and scripted responses, so Lens (a separate process) can
  develop without Keel's full assembly. It is development-only and refuses non-loopback
  binds.
- **BU adapter** (follow-up): implements the same contract over the existing loopback Omni
  bridge. It maps Omni commands internally; the contract, evidence and audit never expose
  Omni names. It reuses the archived `plugin-trusted-context` envelope; that contract has
  already landed and is not a prerequisite to be re-specified.
- Only one adapter is bound per deployment. Registration is static/assembly-time; no
  dynamic browser-adapter plugin loading.

## 8. Non-goals and issue #4 disposition

- CA certificates and USB keys (explicit `unsupported`).
- CAPTCHA solving or credential capture: a human does it in the visible window.
- An offline work queue and platform-change detection: Lens Core owns these on top of the
  port. Keel provides the durable `unknown_outcome` journal, `retryAfterMs`, evidence and
  `lease_lost` signals, but does not queue actions or detect selector drift in v1. This is
  a deliberate scope decision for issue #4, not an accidental omission.
- Multiple concurrent leases per profile, or a durable browser session that survives an
  adapter restart.
- Binding Lens to Omni command names, Omni profile ids or Omni error strings.

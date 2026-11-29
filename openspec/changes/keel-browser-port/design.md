# Design: keel-browser-port

## 1. Position in the stack

`BrowserPort` is a contract between the host/plugin caller and one browser adapter. It is
not a browser engine and not a new tool primitive:

```
Lens domain (accounts, SourceAccount ACL)      <- Lens owns this
        │  opaque refs derived from trusted context
        ▼
BrowserPort contract (host)  ──►  mock adapter (in-process, development)
        │                    └──►  BU adapter (follow-up, after trusted context)
        ▼
product tool `browser` (actions = port commands) for a Bot turn
```

The model may call the product tool, but it never supplies identity, `accountRef` or
`profileRef`. The product tool has no such parameters and operates only on the caller's
bound default profile. A multi-profile caller such as Lens uses the plugin-facing port and
passes opaque refs resolved from its own domain layer. The calling plugin resolves refs
from the trusted principal and its own domain store, then calls the port. A host-side
lease registry keys every lease by `(tenant, plugin, accountRef, profileRef)` and refuses a
ref presented under a different tenant/account. The adapter remains responsible for its
own account/profile binding and MUST NOT read identity from model arguments.

## 2. Contract

The closed command set is:

| Command | Inputs | Result |
|---|---|---|
| `open` | URL, optional viewport/visibility | `leaseId`, page id, URL, title |
| `read` | optional selector, `text`/`html` | bounded text or HTML, evidence |
| `snapshot` | none | accessibility/DOM snapshot summary, URL/title |
| `click` | selector or snapshot ref | outcome, evidence |
| `fill` | selector, value | outcome; value is redacted from evidence/audit |
| `press` | key, optional selector | outcome, evidence |
| `scroll` | dx/dy or selector | outcome, evidence |
| `waitFor` | selector/URL/text condition, timeout | outcome or `timeout` |
| `upload` | Keel file ref, selector | outcome; no arbitrary host path |
| `download` | trigger selector/action, timeout | download blob ref, SHA-256, bytes, filename |
| `screenshot` | optional full-page | screenshot blob ref, SHA-256, dimensions |
| `getState` | none | URL, title, lease state, `needsHuman` if any |

Control operations: `resume` (continue after `needs_human`), `release`/`close` (drop the
lease), and lease heartbeat. `resume` is not a page command; it never guesses what the
human did and MUST re-observe the page before the next action.

A command result always carries `outcome` and `evidence`:

```json
{
  "outcome": "ok|needs_human|timeout|cancelled|unknown_outcome|failed",
  "evidence": {
    "url": "https://…",
    "title": "…",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "…", "text": "…",
    "screenshotSha256": "…", "downloadSha256": "…",
    "screenshotRef": "blob:…", "downloadRef": "blob:…"
  },
  "error": { "code": "…", "message": "…", "retryable": false }
}
```

HTML/text are bounded inline (HTML ≤256 KiB, text ≤64 KiB) and also content-addressed;
screenshots and downloads are stored as blobs with SHA-256, never as base64 in the model
context. `capturedAt` is the adapter's observation time, not the request time.

## 3. Identity and isolation

- Tenant, Bot, account, session and tool-call id come only from the trusted invocation
  envelope (`plugin-trusted-context`). Without a verified envelope, trusted commands fail
  closed with `adapter_unavailable`/`policy_denied`; there is no args-only fallback.
- `accountRef` and `profileRef` are opaque strings. The caller derives them from the
  trusted principal and its domain store; they are not model-visible tool arguments and
  the host never interprets them. The lease registry rejects the same `profileRef` under
  a different tenant or account, and the adapter rejects a profile that is not bound to
  the trusted account.
- One account has at most one active profile and one profile has at most one active lease.
  A second `open` gets `profile_busy` with `retryAfterMs`; it never opens a second browser
  context behind the caller's back.
- Leases are ephemeral: bounded TTL plus heartbeat, released on `close`, and lost on
  adapter restart. There is no durable lease in the database and no automatic replay of an
  in-flight action. `getState` after a restart reports `lease_lost`, not a fabricated
  success.
- The adapter process is the trust boundary. Cookies, storage state, passwords, auth
  headers and profile files stay in the adapter's host-local profile store; they are never
  returned in a command result, written to Keel audit, or logged. The model sees page
  text/HTML/evidence only.

## 4. Human-in-the-loop

A command that needs a human returns `needs_human` with:

```json
{ "outcome": "needs_human",
  "human": { "reason": "login|2fa|captcha|consent|other",
             "instructions": "…", "windowVisible": true,
             "expiresAt": "…" } }
```

The browser window is visible to the human; the human types credentials directly into it.
Keel never receives them. `resume` re-observes the page and continues only when the human
state is resolved; if it is still pending it returns `needs_human` again (bounded by the
lease/human timeout). A cancelled or timed-out human step returns `cancelled`/`timeout`
and leaves the lease releasable. Solving a CAPTCHA is a human action, not an adapter
feature. CA certificate / USB key authentication is an explicit non-goal: the adapter
returns `unsupported`, and the Lens bid pack must state that limitation.

## 5. Outcomes, timeout and cancellation

- `timeout`: the command deadline expired. The result says which phase timed out and
  whether the side effect was attempted (`attempted: true|false`).
- `cancelled`: the caller or host cancelled; cancellation is idempotent. If the side
  effect may already have happened, the outcome is `unknown_outcome`, not `cancelled`.
- `unknown_outcome`: the adapter cannot prove whether a side-effecting action happened
  (navigation, submit, upload). It is terminal for automation: the caller must call
  `getState` or ask a human; the host MUST NOT auto-retry a non-idempotent command.
- Read-only commands (`read`, `snapshot`, `getState`, `screenshot`) are safe to retry
  within the deadline. `click`, `fill`, `press`, `upload`, `download`, `open` with a
  navigation and `waitFor` with a side effect are not auto-retried.
- Closed error codes: `invalid_request`, `not_found`, `profile_busy`, `lease_lost`,
  `needs_human`, `timeout`, `cancelled`, `unknown_outcome`, `unsupported`,
  `adapter_unavailable`, `policy_denied`.

## 6. Evidence and audit

- Evidence is the product of every command, not an optional side channel: URL, title,
  observation timestamp, bounded HTML/text, screenshot hash/ref and download hash/ref.
- SHA-256 is computed by the adapter; the blob store keeps the bytes content-addressed.
  Evidence references are immutable; an overwritten page produces a new capture.
- Redaction: password input values, cookie/`Set-Cookie` values, `Authorization` headers,
  CSRF tokens and other credential-shaped fields are removed from HTML/text evidence and
  from logs. A redaction failure fails the command rather than returning the secret.
- Host audit records one row per command/control operation with tenant, Bot, account,
  session, tool-call id, plugin/adapter, `accountRef`, `profileRef`, command, outcome,
  duration and evidence hashes. It never stores the page body, form values, cookies or
  credentials.
- Cross-account audit is a query: "which Bot/account/session used which profile" is
  answerable from the same row.

## 7. Adapters

- **Mock adapter** (this change): in-process, deterministic, scripted pages and human
  states. It implements every command and every typed outcome, needs no browser binary and
  is the conformance reference for Lens development.
- **BU adapter** (follow-up, after `plugin-trusted-context`): implements the same contract
  over the existing loopback Omni bridge. It maps Omni commands internally; the contract,
  evidence and audit never expose Omni names. Swapping the adapter must not change Lens's
  domain model or UI.
- Only one adapter is bound per deployment. Registration is static/assembly-time; no
  dynamic browser-adapter plugin loading.

## 8. Non-goals

- CA certificates and USB keys (explicit `unsupported`).
- CAPTCHA solving or credential capture: a human does it in the visible window.
- An offline work queue, multi-profile concurrency per account, or a durable browser
  session that survives an adapter restart.
- Binding Lens to Omni command names, Omni profile ids or Omni error strings.

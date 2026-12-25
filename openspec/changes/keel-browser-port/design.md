# Design: keel-browser-port

## 1. Position in the stack

`BrowserPort` is a contract between the host and one browser adapter. It is not a browser
engine and not a new model primitive:

```
Lens domain (accounts, SourceAccount ACL)      <- Lens owns this
        │  opaque refs derived from trusted context
        ▼
BrowserPort v1 wire (host, loopback)  ──►  mock adapter (in-process, development)
        │                    └──►  BU adapter (follow-up, reuses trusted context)
        ▼
Lens / trusted sidecar

There is one callable wire surface with one contract and two routes on the same
loopback edge-bypass: the command route `POST /v1/browser-port/v1/commands` and the
trusted-caller journal read route `GET /v1/browser-port/v1/journal/{journalId}` (design
§5). v1 has no model-facing `browser` tool; a future model surface MUST be a separate change
with a closed schema and a default profile binding, not an argument sanitizer.

The only caller is a sidecar whose manifest lists both `KEEL_BROWSER_PORT_URL` and
`KEEL_BROWSER_PORT_SECRET` in `entry.env`; listing only one is an activation error. The
request carries the host-signed `keel.invocation` envelope it received in the tool call
`_meta` plus `Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>`. The route is an explicit
edge-bypass route evaluated before `machinePrincipal`, in the same shape as
`/v1/board/sync/bridge`; the handler compares the per-process secret in constant time, then
verifies the envelope signature, expiry and permissions, and binds tenant/Bot/account/session/
tool-call id from the verified envelope. The command route consumes the single-use nonce
(`VerifyAndConsume`). The caller journal read route reuses the same trusted tool-call
envelope after that command consumed the nonce, so it verifies the envelope read-only —
structure, signature, issuance/expiry window, audience, permissions and the five-field
binding, without consuming or requiring nonce liveness — and remains fail-closed, idempotent
and audited; the mutating command route stays single-use. There is no anonymous access, no human session, no
bot-key substitute and no CSRF on this route. Evidence bytes stay adapter-local in v1 and
have no wire read route; the result carries inline bounded evidence plus refs/hashes, and a
ref resolves as `not_found` after its lease ends. The caller journal read route is `GET /v1/browser-port/v1/journal/{journalId}` with the same
edge-bypass secret and trusted caller binding; a GET has no body, so its envelope travels
in the `X-Keel-Invocation` header. Operators read the journal through the host
admin surface (`GET /v1/admin/browser-port/journal/{journalId}`), not through the sidecar
secret.

The host mounts the handler beside the board bridge, not inside the httpapi accessgate
matrix, because there is no keel principal to scope. The bypass is armed only for the one
sidecar whose manifest lists both `KEEL_BROWSER_PORT_URL` and `KEEL_BROWSER_PORT_SECRET`
and declares exactly one `trusted_context` tool: the boot derives the envelope audience as
`{manifest.ID, local tool}` from that declaration, so the signer and the wire cannot drift
into a silent 401. No matching sidecar leaves the route unarmed; two matching sidecars or a
matching sidecar without exactly one trusted tool is a startup error. The handler is built
with the sidecar verifier (same signing key and nonce registry, so an envelope is
single-use across the callback and the mutating wire command route; the read-only journal
GET verifies the same factors without consuming the nonce) and a per-process secret generated from the
host RNG. Because the sidecar loader reads `HostEnv` at activation, the loopback wire URL
and secret are generated before `manager.Boot`; only the audience waits for the discovered
manifests, and the handler is then built with that same secret. This is why task 1.6 needs
no sidecar restart. The secret is held in memory, never persisted or logged, and is
injected only into a manifest that declares both names; a manifest that declares only one
fails activation with the missing name in its diagnostics, and a manifest that declares
neither receives neither value. Only `kind: sidecar` manifests are audience candidates:
a webview package with a sidecar backend is loaded by the same loader but its full
declaration is refused at activation, so a second process cannot hold the live secret. A
fully declaring manifest also requires the host to carry a non-empty value for both names;
without them (for example a non-loopback bind) activation fails before spawn, and a
configured port then fails startup. The URL is derived from the bound listener address,
and duplicate `entry.env` names are rejected by manifest validation. The edge and the
handler both require a loopback `Host` and
peer, so a DNS-rebinding page or a proxied connection is refused before the secret is read.
A token signed for another plugin or tool is a foreign token and is refused. An unarmed
host leaves the path on `machinePrincipal`/session (fail closed), never an anonymous route.

The in-process mock is development/conformance-only: an explicit
`KEEL_BROWSER_PORT_MOCK` switch selects it. Production binds a fail-closed port that answers
`adapter_unavailable` for every command until a real adapter replaces it at assembly time,
so a valid secret and envelope can never produce mock success in a real deployment.

The wire JSON and the in-process `Args` carry the same flat fields: `selector`/`url`/`text`
for `waitFor`, `timeoutMs` for the optional per-command observation bound, and `authMethod`
(`password|ca_certificate|usb_key`; CA/USB return `unsupported` in v1) for the login flow.
A positive `args.timeoutMs` is clamped to the host `deadlineMs`; absent or zero applies no
additional bound (the host deadline and the adapter default apply). v1 has no `viewport` or
`visible` field. The wire handler validates the JSON and maps it directly to
`Args`; there is no second shape.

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
  "deadlineMs": 30000,
  "invocation": { "keel.invocation": { "…": "the envelope received in tool-call _meta" } },
  "args": { "url": "https://example.test/" }
}
```

- `command` is one of `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`,
  `waitFor`, `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`.
  `heartbeat` is a separate wire control operation mapped to `Port.Heartbeat`, not a page
  command. Anything else is `unsupported`.
- `leaseId` is required for every command except `open`. `accountRef`/`profileRef` are
  required on the wire surface. They are opaque strings of at most 256 bytes, namespaced by the caller; the host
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
  "journalId": "bpj_... (only unknown_outcome/reconciliation)",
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
    "windowVisible": true,
    "expiresAt": "2026-11-29T10:00:00Z"
  },
  "lease": {
    "leaseId": "lease_...",
    "accountRef": "...",
    "profileRef": "...",
    "ttlMs": 120000,
    "expiresAt": "2026-11-29T10:02:00Z"
  },
  "snapshotRefs": [{"ref": "snap-1", "selector": "#submit", "label": "Submit"}],
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "bounded inline HTML (<=256 KiB)",
    "text": "bounded inline text (<=64 KiB)",
    "htmlRef": "blob:<blobId>",
    "textRef": "blob:<blobId>",
    "snapshot": "bounded accessibility/DOM summary",
    "snapshotRef": "blob:<blobId>",
    "screenshotSha256": "...", "screenshotRef": "blob:<blobId>",
    "screenshotWidth": 1280, "screenshotHeight": 800,
    "downloadSha256": "...", "downloadRef": "blob:<blobId>",
    "downloadFilename": "report.pdf", "downloadBytes": 5678
  }
}
```

Command argument shapes (closed; unknown arguments are `invalid_request`):

| Command | `args` | Result additions |
|---|---|---|
| `open` | `url`, optional `authMethod` | `lease`, page `url`/`title` in evidence |
| `read` | optional `selector`, `format: text\|html` | bounded inline body + `htmlRef`/`textRef` |
| `snapshot` | none | summary in `evidence.snapshot` + `snapshotRef`; refs in `snapshotRefs` |
| `click` | `selector` or `ref` (a ref from the last snapshot) | evidence |
| `fill` | `selector`, `value` | evidence; `value` is redacted |
| `press` | `key`, optional `selector` | evidence |
| `scroll` | `dx`/`dy` or `selector` | evidence |
| `waitFor` | `selector`/`url`/`text`, optional `timeoutMs` (≤ `deadlineMs`) | evidence or `timeout` (phase `observe`) |
| `upload` | Keel file ref (`blob:` or project file ref), `selector` | evidence; no arbitrary host path |
| `download` | `selector` or `ref`, optional `timeoutMs` (≤ `deadlineMs`) | flat download fields |
| `screenshot` | optional `fullPage` | flat screenshot fields |
| `getState` | none; `leaseId` required | URL/title/lease state/`human` |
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
  envelope. All five are mandatory. Without a verified envelope a command fails closed with
  `adapter_unavailable`/`policy_denied`; there is no args-only fallback.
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
             "windowVisible": true,
             "expiresAt": "…" } }
```

`windowVisible` means the human can see the browser window. The adapter SHOULD attempt to
focus the window when it reports `needs_human`; focusing is a non-contract behavior, not a
result field. A headless adapter that cannot show a window MUST NOT return `needs_human`;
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
  request identity, command, phase, lease and evidence hashes; no other result carries a
  `journalId`. The caller reconciles via `getState`,
  `GET /v1/browser-port/v1/journal/{journalId}`, or a human.
- `profile_busy` and `adapter_unavailable` MAY carry `retryAfterMs` (bounded 0–60000). No
  other error carries a retry hint.
- Read-only commands (`read`, `snapshot`, `getState`, `screenshot`) are safe to retry
  within the deadline. `click`, `fill`, `press`, `upload`, `download`, `open` with a
  navigation and `waitFor` with a side effect are not auto-retried.

## 6. Evidence and audit

- SHA-256 is computed by the adapter; evidence bytes are adapter-local and lease-scoped,
  never persisted host-side and not retrievable over the wire. A ref is valid only while
  its lease is live; after release or restart it resolves as `not_found`. Inline bounded
  evidence plus hashes are the v1 durable artifact; the mock's `MemoryBlobs` is dev-only
  and non-durable.
- Redaction: password input values, cookie/`Set-Cookie` values, `Authorization` headers,
  CSRF tokens and other credential-shaped fields are removed from HTML/text evidence and
  from logs. A redaction failure fails the command rather than returning the secret.
- The durable journal is the `browser_port_journal` table (PostgreSQL and SQLite):
  tenant, host-assigned `journalId` (`bpj_...`), `requestId`, caller kind/id,
  Bot/account/session/tool-call id, `accountRef`, `profileRef`, `leaseId`, command,
  outcome, timeout phase, attempted flag, the five evidence SHA-256 digests,
  created/purge/reconciled timestamps and the reconciliation result. It stores no page
  body, form value, blob ref, cookie or credential; there is no column for them. Only
  `unknown_outcome` rows are inserted (a database CHECK repeats the rule), and a later
  reconciliation updates the same row; it never inserts a second command row. The host
  stamps `purge_at = created_at + retention` (30 days by default, bounded 7–90 in
  `internal/browserport`); purge deletes by `(tenant_id, purge_at)` with identical SQL on
  both dialects. The business layer talks to a `JournalStore`; `internal/browserport`
  owns the rules, `internal/browserport/storeadapter` is the only binding to
  `internal/store`, and no SQL is built outside the store adapter.
- Journal reads are host surfaces, not a model tool. A trusted caller reads by
  `journalId` only when its verified tenant/Bot/account/session/tool-call binding matches
  every stored identity field; an operator reads by tenant + `journalId` or a tenant time
  range. The caller route `GET /v1/browser-port/v1/journal/{journalId}` is mounted on the
  same edge-bypass surface (the command route is `POST /v1/browser-port/v1/commands`); a
  GET has no body, so its `keel.invocation` envelope travels in the `X-Keel-Invocation`
  header. Because the command POST already consumed that envelope's nonce, the GET verifies
  the envelope read-only (signature, expiry, audience, permissions, Bot id and the five-field
  binding) without consuming or requiring nonce liveness, so a sidecar can read the
  `journalId` its own trusted tool call just produced; the command route keeps
  `VerifyAndConsume` and refuses replay. The response is the full `JournalEntry`:
  identifiers, the opaque `accountRef`/`profileRef` (never blob refs), the five evidence
  SHA-256 digests and timestamps. The operator route `GET /v1/admin/browser-port/journal/{journalId}` is a
  mode-operator admin route with tenant scoping. Every journal operation (record,
  caller/operator read, list, reconcile, purge) is itself audited by task 3.5 and refuses
  to complete when its audit row cannot be written.
- Host audit reuses the existing `auth_events` ledger; there is no parallel browser-port
  log table. It records one terminal row per wire command/control operation
  (`browser_port.command`, including `resume`, `release` and `close`), one row per lease
  transition (`browser_port.lease`: acquire, heartbeat, release, close and expiry/lost),
  and one row per journal operation (`browser_port.journal`: record, read, list,
  reconcile, purge), including failed attempts. A caller-scoped row carries tenant, Bot,
  account, session, tool-call id, plugin/adapter, `accountRef`, `profileRef`,
  command/operation, outcome, error code, timeout phase/attempted flag, duration,
  `leaseId`, `journalId`, `requestId`, the five evidence SHA-256 digests and the ledger's
  observation time where that operation has them. An operator/system journal row has no
  trusted Bot/session caller; it carries the tenant, `scope`, `journalId`,
  reconciliation/purge fields and its typed outcome/error instead. No row stores a page
  body, HTML or text evidence, form value, blob ref, cookie or credential.
- Lease expiry has no wire caller. An adapter that owns leases MUST implement the
  host audit drainer: it queues expiry/lost transitions and the wire drains them after the
  adapter lock is released. The drain peeks first and acknowledges an event only after its
  audit row is durable, so a ledger failure retains the failed and later events (they are
  retried after recovery); the structured failure goes to the host logger. The host also
  runs a bounded 30-second sweep and every command/heartbeat drains, so a naturally
  expired lease is audited without waiting for a later command.
- Audit and the terminal `unknown_outcome` journal write run on a detached bounded
  context (`context.WithoutCancel` + 5 s). A sidecar disconnecting or the wire deadline
  expiring cannot suppress the row; only a real store failure fails closed. The terminal
  row is written before a command/control result is released, and an audit write failure
  withholds the result as a non-retryable `adapter_unavailable` (no success and no evidence
  is returned). An `unknown_outcome` is journalled before the result is released and
  before its command row; if the journal or its audit row cannot be written, the result is
  refused the same way. Journal reads/reconciliation/purge return an error instead of data
  when their audit row fails, and a failed journal attempt is audited with
  `not_found`/`policy_denied`/`invalid_request`/`adapter_unavailable`; the failure is never
  silently swallowed.
- Cross-account audit is a query on the same ledger: "which Bot/account/session used which
  profile" is answered by the tenant-scoped, keyset-paginated audit read
  (`QueryAuditEvents`/`ListAuthEvents`), which returns identity, refs, outcome and hashes
  without page content. Operators use the existing audit surface; there is no new
  model-facing tool.

## 7. Adapters and conformance

- **Mock adapter** (this change): in-process, deterministic, scripted pages and human
  states. It implements every command and every typed outcome, needs no browser binary and
  is the conformance reference for Lens development.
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

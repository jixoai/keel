# Proposal: keel-browser-port

## Why

Lens's differentiator is a VIP account plus a real browser. Keel has a BU plugin
implementation on a side branch, but it is one profile per plugin instance, speaks Omni
command names, has no human-in-the-loop contract and no evidence/audit boundary. If Lens
codes against it, Lens's domain model and UI are bound to one vendor adapter. Lens needs a
stable, provider-neutral browser contract now, with a mock adapter for development; the BU
adapter becomes one implementation behind it.

This is a contract change, not a browser engine: Keel defines the port, lease, typed
outcomes, evidence and audit; an adapter does the browsing. Static plugins only, no new
runtime loader, no compatibility shim for Omni names.

## What Changes

- Add a provider-neutral `BrowserPort` v1 contract with the closed page commands `open`,
  `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`,
  `screenshot` and `getState`, plus the control operations `resume`, `release` and `close`.
  `heartbeat` is a separate wire control mapped to `Port.Heartbeat`.
- Define a **versioned, language-neutral HTTP wire contract** at
  `POST /v1/browser-port/v1/commands` (loopback only) so Lens can call the port. The only
  v1 caller is a sidecar presenting the host-signed `keel.invocation` envelope (the
  archived `plugin-trusted-context` contract) plus the host-injected per-process
  browser-port service secret. The route is an explicit edge-bypass before
  `machinePrincipal`, with no anonymous access, human session, bot-key substitute or CSRF.
  v1 has no model-facing `browser` tool; a future model surface requires a separate change
  with a closed schema and a default-profile binding.
- Bind every call to the trusted context: tenant, Bot, account, session and tool-call id
  are mandatory from the invocation envelope; `accountRef` and `profileRef` are opaque
  references supplied by the calling plugin from that trusted context, never read from
  model-controlled arguments.
- Enforce one active lease per profile (`profileRef`), typed
  `profile_busy`/`lease_lost`, bounded lease lifetime and no durable lease across process
  restart. The lease registry is keyed by `(tenant, accountRef, profileRef)`; caller
  identity is checked on lookup, not part of the single-active key, and a ref presented
  under a different tenant/account is rejected. The host does **not** impose a
  global "one account, one profile" rule: how many profiles an account may have is a Lens
  domain decision. Issue #4's one-account-one-profile rule is enforced by Lens, not by
  Keel.
- Support human-in-the-loop: a command may return `needs_human` (login, 2FA, captcha,
  consent) with `windowVisible` and a typed reason; `resume` continues after the human
  completes it. Focus is a non-contract adapter behavior. No credential or cookie capture.
- Define evidence: URL, title, capture timestamp, bounded HTML/text, flat screenshot and
  download fields, and SHA-256 hashes. Evidence bytes are adapter-local and lease-scoped,
  never host-persisted or retrievable over the wire. Only `unknown_outcome` and its
  reconciliation carry a host-assigned `journalId`; it is durably journalled and
  reconcilable, never silently retried.
- Define typed outcomes/errors: `timeout` (with phase and `attempted`), `cancelled`,
  `unknown_outcome`, `profile_busy` (with `retryAfterMs`), `lease_lost`, `needs_human`,
  `unsupported`, `adapter_unavailable`, `invalid_request`, `not_found`, `policy_denied`.
- Audit every command with tenant/Bot/account/session/profile/account refs, command and
  outcome; cookies, credentials and page form values never leave the host or reach audit.
- Provide an in-process mock adapter and a conformance suite usable by a real adapter;
  wire-handler tests exercise the edge-bypass secret and envelope separately. The BU adapter is a
  follow-up that reuses the archived `plugin-trusted-context` envelope; the contract MUST
  NOT expose Omni command names or bind Lens to the Omni bridge.
- Explicitly dispose of issue #4's remaining asks: an offline work queue and
  platform-change detection are **Lens Core responsibilities**, implemented on top of the
  port's outcomes, `retryAfterMs`, evidence and `unknown_outcome` journal. Keel does not
  queue browser actions and does not detect selector/platform drift in v1; this scope
  decision is recorded in the Lens integration note and the bid pack.
- Non-goals: CA certificate / USB key support (explicitly unsupported; the Lens bid pack
  must show that limitation), CAPTCHA solving, an offline work queue, platform-change
  detection, and multiple concurrent leases per profile.

## Capabilities

### New Capabilities

- `browser-port`: the provider-neutral browser contract, its versioned wire surface,
  trusted identity and opaque profile references, single-profile lease, human-in-the-loop,
  typed outcomes, evidence and journal, isolation/audit and the in-process mock adapter.

### Modified Capabilities

None. The sidecar envelope is the already-archived `plugin-trusted-context` contract. No
existing requirement's text changes.

## Impact

- New `internal/browserport`: contract types, JSON schemas, outcome/error vocabulary,
  lease registry, evidence hashing, outcome journal and the in-process mock adapter.
- New `internal/browserport/wire`: the v1 HTTP handler, edge-bypass service-secret and
  invocation-envelope verification, request limits and the `journalId` read route.
- No model-facing product tool in v1; a future surface is a separate change with a closed
  schema and a default-profile binding.
- `internal/harnessapi` / `cmd/keel`: mount the loopback BrowserPort wire handler and
  inject `KEEL_BROWSER_PORT_URL`/`KEEL_BROWSER_PORT_SECRET` into a sidecar whose manifest
  lists both names in `entry.env` (listing only one fails activation); no new identity or
  service token.
- Reuses the archived `plugin-trusted-context` envelope (`keel.invocation`, HMAC signer,
  nonce registry, callback verifier); the port verifies the envelope plus its own
  per-process secret. No new identity keys.
- BU adapter work (follow-up): map the Omni bridge into BrowserPort without changing the
  contract or Lens's domain model/UI.
- `internal/store`: a `browser_port_journal` table (PostgreSQL and SQLite) for durable
  `unknown_outcome` reconciliation; tenant-scoped queries, no page bodies or credentials.
- Audit rows reuse the existing audit store; evidence bytes stay in the adapter-local blob
  store (not host-persisted); no cookie or credential persistence.
- Docs: `site/docs/harness/` BrowserPort contract, `docs/PLUGIN-EXTENSIBILITY.md`, the Lens
  browser integration note, and the bid-pack limitation note.

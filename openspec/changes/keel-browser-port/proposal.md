# Proposal: keel-browser-port

## Why

Lens's differentiator is a VIP account plus a real browser. Keel has a BU plugin
implementation on a side branch, but it is one profile per plugin instance, speaks Omni
command names, has no human-in-the-loop contract and no evidence/audit boundary. If Lens
codes against it, Lens's domain model and UI are bound to one vendor adapter. Lens needs a
stable, provider-neutral browser contract now, with a mock adapter for development; the BU
adapter becomes one implementation behind it after trusted context exists.

This is a contract change, not a browser engine: Keel defines the port, lease, typed
outcomes, evidence and audit; an adapter does the browsing. Static plugins only, no new
runtime loader, no compatibility shim for Omni names.

## What Changes

- Add a provider-neutral `BrowserPort` contract with the closed commands `open`, `read`,
  `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`, `upload`, `download`,
  `screenshot` and `getState`, plus the control operations `resume` and lease
  release/close.
- Bind every call to the trusted context: tenant, Bot, account, session and tool-call id
  come from `keel.invocation`; `accountRef` and `profileRef` are opaque references
  supplied by the calling plugin from that trusted context, never read from
  model-controlled arguments.
- Enforce one active lease per profile (one account, one profile), typed
  `profile_busy`/`lease_lost`, bounded lease lifetime and no durable lease across process
  restart.
- Support human-in-the-loop: a command may return `needs_human` (login, 2FA, captcha,
  consent) with a visible window and a typed reason; `resume` continues after the human
  completes it. No credential or cookie capture.
- Define evidence: URL, title, capture timestamp, bounded HTML/text, and SHA-256 hashes
  plus content-addressed references for screenshots and downloads.
- Define typed outcomes/errors: `timeout`, `cancelled`, `unknown_outcome`,
  `profile_busy`, `lease_lost`, `needs_human`, `unsupported`, `adapter_unavailable`,
  `invalid_request`, `not_found`, `policy_denied`.
- Audit every command with tenant/Bot/account/session/profile/account refs, command and
  outcome; cookies, credentials and page form values never leave the host or reach audit.
- Provide an in-process mock adapter and a conformance suite. The BU adapter is a
  follow-up after `plugin-trusted-context`; the contract MUST NOT expose Omni command names
  or bind Lens to the Omni bridge.
- Non-goals: CA certificate / USB key support (explicitly unsupported; the Lens bid pack
  must show that limitation), CAPTCHA solving, an offline work queue, and multiple
  concurrent profiles per account.

## Capabilities

### New Capabilities

- `browser-port`: the provider-neutral browser contract, trusted identity and opaque
  profile references, single-profile lease, human-in-the-loop, typed outcomes, evidence,
  isolation/audit and the mock adapter contract.

### Modified Capabilities

None. Existing plugin/tool contracts are reused; the port is a new product/plugin surface.

## Impact

- New `internal/browserport`: contract types, outcome/error vocabulary, lease registry,
  evidence hashing and the mock adapter.
- `internal/harnessext` / tool assembly: a conditional product tool (not one of the 11
  builtins) whose actions map to the port commands; registered only when an adapter is
  configured, gated by `model.invoke` and the Bot harness whitelist.
- Depends on `plugin-trusted-context` for the invocation envelope; without it the port
  cannot bind identity and MUST fail closed for trusted operations.
- BU adapter work (follow-up): map the Omni bridge into BrowserPort without changing the
  contract or Lens's domain model/UI.
- Audit and blob evidence references reuse the existing audit and blob store; no cookie or
  credential persistence.
- Docs: `docs/PLUGIN-EXTENSIBILITY.md`, `docs/HARNESS.md`, Lens browser integration notes.

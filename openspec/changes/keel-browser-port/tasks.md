# Tasks: keel-browser-port

## 1. Contract

- [ ] 1.1 Add `internal/browserport` with the closed command set, control operations,
      request/result types, evidence shape and the typed outcome/error vocabulary.
- [ ] 1.2 Define bounded HTML/text limits, SHA-256 evidence hashing and content-addressed
      screenshot/download references; no base64 in the model context.
- [ ] 1.3 Define the product tool `browser` (actions = port commands) as a conditional
      product extra tool, not one of the 11 builtins; gate it by `model.invoke` and the Bot
      harness whitelist.
- [ ] 1.4 Fail closed when `plugin-trusted-context` is not wired: no args-only identity,
      no anonymous profile.

## 2. Identity and lease

- [ ] 2.1 Bind tenant/Bot/account/session/tool-call id from the invocation envelope; reject
      model-supplied identity/ref overrides with `policy_denied`.
- [ ] 2.2 Implement the opaque `accountRef`/`profileRef` handling and the lease registry
      keyed by tenant/plugin/account/profile; refuse a ref under another tenant/account.
- [ ] 2.3 Enforce one active lease per profile, bounded TTL/heartbeat, `profile_busy` with
      retry hint, `lease_lost` on expiry/restart and idempotent release/close.
- [ ] 2.4 Ensure leases are ephemeral and no in-flight side effect is replayed after an
      adapter restart.

## 3. Human, outcomes and evidence

- [ ] 3.1 Implement `needs_human` (login/2fa/captcha/consent) with visible-window state,
      expiry and `resume` re-observation; no credential capture.
- [ ] 3.2 Implement `timeout` (phase + attempted), idempotent `cancelled` and terminal
      `unknown_outcome`; block automatic retry of side-effecting commands.
- [ ] 3.3 Implement evidence capture, bounded text/HTML, redaction of password/cookie/
      auth/CSRF-shaped values and fail-closed redaction.
- [ ] 3.4 Audit every command/resume/lease operation with the required fields and evidence
      hashes; never store page bodies, form values or credentials.

## 4. Mock and conformance

- [ ] 4.1 Implement the in-process mock adapter with scripted pages, human states, every
      command and every typed outcome.
- [ ] 4.2 Add a conformance suite that runs against the mock and is reusable by a real
      adapter; include cross-account, lease, timeout/cancel/unknown and evidence cases.
- [ ] 4.3 Prove Lens can build its browser flow against the mock with no Omni names in its
      domain model or UI.

## 5. BU adapter boundary (follow-up)

- [ ] 5.1 After `plugin-trusted-context` lands, map the existing loopback BU bridge to
      BrowserPort without changing the contract.
- [ ] 5.2 Keep Omni commands/profile ids/errors internal to the adapter; pass the same
      conformance suite.
- [ ] 5.3 Document that CA certificates/USB keys are unsupported and that the Lens bid pack
      must show that limitation.

## 6. Verification and docs

- [ ] 6.1 Unit/integration tests: identity binding, lease contention, human resume,
      timeout/cancel/unknown, evidence hashing/redaction and audit fields.
- [ ] 6.2 Update `docs/PLUGIN-EXTENSIBILITY.md`, `docs/HARNESS.md` and the Lens browser
      integration note.
- [ ] 6.3 Run `go test` affected packages, `go vet`, `openspec validate keel-browser-port
      --strict`; independent review P0/P1=0.

# Tasks: keel-browser-port

## 1. Contract and wire surface

- [ ] 1.1 Add `internal/browserport` with the closed command set, control operations,
      request/result types, `accountRef`/`profileRef`/`leaseId`, `journalId`, evidence
      shape and the typed outcome/error vocabulary.
- [ ] 1.2 Add the versioned loopback wire handler `POST /v1/browser-port/v1/commands` with
      the JSON schema, version/argument validation, request-size/deadline bounds and
      language-neutral error mapping.
- [ ] 1.3 Authenticate the wire surface: per-process service secret for sidecar callers,
      verified `keel.invocation` envelope (archived `plugin-trusted-context`) or human
      session / bot-service key for trusted service callers. Never accept identity from
      arguments. Register the wire and journal routes as public at the session edge and do
      the authentication in the handler; apply CSRF for a human-session caller.
- [ ] 1.4 Define bounded HTML/text limits, SHA-256 evidence hashing, content-addressed
      screenshot/download/text references and the `htmlRef`/`textRef` truncation rule; no
      base64 in the model context.
- [ ] 1.5 Register the model-facing product tool `browser` (actions = port commands) as a
      conditional product extra tool, not one of the 11 builtins; gate it by
      `model.invoke` and the Bot harness whitelist; strip/refuse model-supplied refs.
- [ ] 1.6 Inject `KEEL_BROWSER_PORT_URL`/`KEEL_BROWSER_PORT_SECRET` only into a sidecar
      whose manifest lists both names in `entry.env`; fail activation when only one is
      listed. No args-only identity and no anonymous profile; fail closed when the port is
      not configured.

## 2. Identity and lease

- [ ] 2.1 Bind tenant/Bot/account/session/tool-call id from the envelope or authenticated
      principal; reject model-supplied identity/ref overrides with `policy_denied`.
- [ ] 2.2 Implement opaque `accountRef`/`profileRef` handling and the lease registry keyed
      by tenant/account/profile; caller identity is checked on lookup but is not part of
      the key; refuse a ref under another tenant/account.
- [ ] 2.3 Enforce one active lease per profile, bounded TTL/heartbeat, `profile_busy` with
      `retryAfterMs`, `lease_lost` on expiry/restart and idempotent release/close.
- [ ] 2.4 Ensure leases are ephemeral and no in-flight side effect is replayed after an
      adapter restart.
- [ ] 2.5 Do not implement or enforce a global one-account-one-profile rule; document that
      the rule belongs to Lens's domain.

## 3. Human, outcomes, journal and evidence

- [ ] 3.1 Implement `needs_human` (login/2fa/captcha/consent) with
      `window.visible`/`window.focused`, expiry and `resume` re-observation; no credential
      capture; headless returns `unsupported`.
- [ ] 3.2 Implement `timeout` with `phase` + `attempted`, idempotent `cancelled` and
      terminal `unknown_outcome`; block automatic retry of side-effecting commands.
- [ ] 3.3 Add the `browser_port_journal` table (PostgreSQL and SQLite), implement the
      durable `unknown_outcome` journal (`journalId`) and the trusted caller/operator read
      path; never store page bodies, form values or credentials.
- [ ] 3.4 Implement evidence capture, bounded text/HTML, redaction of password/cookie/
      auth/CSRF-shaped values and fail-closed redaction.
- [ ] 3.5 Audit every command/resume/lease/journal operation with the required fields and
      evidence hashes.

## 4. Mock and conformance

- [ ] 4.1 Implement the in-process mock adapter with scripted pages, human states, every
      command and every typed outcome.
- [ ] 4.2 Implement the development-only mock HTTP server on loopback with a fixed service
      secret, scripted responses and the same v1 wire schema.
- [ ] 4.3 Add a conformance suite that runs against both mocks and is reusable by a real
      adapter; include cross-account, lease, human focus, timeout/cancel/unknown, journal,
      evidence and redaction cases.
- [ ] 4.4 Prove Lens can build its browser flow against the mock with no Omni names in its
      domain model or UI.

## 5. BU adapter boundary (follow-up)

- [ ] 5.1 Map the existing loopback BU bridge to BrowserPort using the archived
      `plugin-trusted-context` envelope (already landed); no args-only fallback.
- [ ] 5.2 Keep Omni commands/profile ids/errors internal to the adapter; pass the same
      conformance suite and wire contract.
- [ ] 5.3 Document that CA certificates/USB keys are unsupported and record the limitation
      for the Lens bid pack; the bid-pack deliverable remains Lens-owned.

## 6. Verification and docs

- [ ] 6.1 Unit/integration tests: wire schema/version, identity binding, lease contention,
      human focus/resume, timeout/cancel/unknown, journal read, evidence hashing/redaction
      and audit fields.
- [ ] 6.2 Update the BrowserPort section of `site/docs/harness/`, the Lens browser
      integration note (including the issue #4 offline-queue/platform-change disposition)
      and the bid-pack limitation note.
- [ ] 6.3 Run `go test` affected packages, `go vet`, `openspec validate keel-browser-port
      --strict`; independent review P0/P1=0.

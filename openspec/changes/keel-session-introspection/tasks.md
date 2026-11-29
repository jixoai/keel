# Tasks: keel-session-introspection

## 1. Session contract

- [ ] 1.1 Freeze the `GET /v1/auth/session` response shape and document it: anonymous
      shape, human session, bot key, local admin, invalid/expired 401.
- [ ] 1.2 Add `account.kind`, `csrfHeader`, `csrfCookie` and `capabilities` to the
      response; keep the existing cookie/CSRF issuance behavior.
- [ ] 1.3 Project effective capabilities with the same authorization model as
      `GET /v1/auth/whoami`, including Bot narrowing and loopback local admin.
- [ ] 1.4 Add tests proving no secret is serialized and that a revoked grant disappears on
      the next probe.

## 2. Same-origin BFF guidance

- [ ] 2.1 Document cookie attributes/domain rules, `SameSite` behavior, and the
      `Cookie` + `X-Keel-CSRF` forwarding contract.
- [ ] 2.2 Document the no-identity-header rule, no authenticated-response caching and
      `Set-Cookie` passthrough.
- [ ] 2.3 Add a BFF integration note with the login/logout/expiry/CSRF-failure walkthrough
      and the five UI states; no second identity state machine.

## 3. CORS and BFF token

- [ ] 3.1 Keep CORS denied by default; refuse wildcard or arbitrary credentialed origins.
- [ ] 3.2 Add the optional `bffToken.enabled` config, exact-origin allowlist and
      CSRF-protected `POST /v1/auth/bff-token` with a 60–900s TTL.
- [ ] 3.3 Store only token hashes plus tenant/account/session/expiry/revocation; verify
      revocation on every use.
- [ ] 3.4 Implement `POST /v1/auth/bff-token/revoke` and revoke on logout, password change,
      disable, session revoke/expiry; audit issuance/use/revoke without the token value.
- [ ] 3.5 Refuse token use for password change, bootstrap, admin provisioning and token
      minting; prove no escalation.
- [ ] 3.6 Tests: expiry, logout revocation, cross-session refusal, allowlist refusal and
      same-origin BFF not needing the token.

## 4. Chat-surface versioning

- [ ] 4.1 Export `contractVersion`, add `CHANGELOG.md` and document the semver rules for
      projection/event/type changes.
- [ ] 4.2 Add a CI check that fails a public type/event change without a version and
      changelog update.
- [ ] 4.3 Publish a versioned package artifact with each release; pin it in `web/` and the
      Lens integration note.

## 5. Verification and docs

- [ ] 5.1 Update `docs/WEBUI.md`, `docs/HARNESS.md` and the Lens UI/BFF docs.
- [ ] 5.2 Run the auth/accessgate tests, `go test ./cmd/keel/... ./internal/auth/...
      ./internal/harnessapi/...`, the chat-surface tests and `openspec validate
      keel-session-introspection --strict`.
- [ ] 5.3 Independent review: no secret in the probe, CSRF cannot be bypassed, token cannot
      escalate; P0/P1=0.

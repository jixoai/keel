# Tasks: keel-session-introspection

## 1. Session contract

- [ ] 1.1 Freeze the `GET /v1/auth/session` response shape and document it: anonymous shape,
      human session, local admin, invalid/expired 401, machine-credential 403. Document
      `GET /v1/auth/whoami` as the bot/service introspection contract.
- [ ] 1.2 Add `account.kind` from the stored account row (never `local`), plus
      `bootstrapRequired`, `csrfHeader`, `csrfCookie` and `capabilities` to the
      authenticated response; add `capabilities: {}` and the CSRF names to the anonymous
      shape; return the stored session expiry as `expiresAt`; keep the existing cookie/CSRF
      issuance behavior.
- [ ] 1.3 Project effective capabilities with the same authorization model as
      `GET /v1/auth/whoami`, including the loopback local admin.
- [ ] 1.4 Add tests proving no secret is serialized, a revoked grant disappears on the
      next probe, a machine credential gets 403, and anonymous/invalid shapes stay distinct.

## 2. Same-origin BFF guidance

- [ ] 2.1 Document cookie attributes/domain rules, `SameSite` behavior, the
      `Secure`-except-loopback-cleartext rule and the `Cookie` + `X-Keel-CSRF` forwarding
      contract.
- [ ] 2.2 Document the no-identity-header rule, no authenticated-response caching and
      `Set-Cookie` passthrough.
- [ ] 2.3 Add a BFF integration note with the login/logout/expiry/CSRF-failure walkthrough
      and the five UI states; no second identity state machine.
- [ ] 2.4 Document `GET /v1/auth/whoami` fields (`account`, `permissions`, `bot`, `keyId`,
      `keyPrefix`) for bot/service callers.

## 3. CORS and BFF token

- [ ] 3.1 Keep CORS denied by default; refuse wildcard or arbitrary credentialed origins.
- [ ] 3.2 Add the optional `bffToken.enabled` config, exact-origin allowlist and
      CSRF-protected `POST /v1/auth/bff-token` with a 60–900s TTL and the `keel_bff_`
      prefix.
- [ ] 3.3 Implement the auth-edge precedence: `X-API-Key` only bot/service keys;
      `Authorization: Bearer keel_bff_…` only the BFF-token store; `keel_bot_`/`keel_svc_`
      only the bot/service tables.
- [ ] 3.4 Store only token hashes plus tenant/account/session/expiry/revocation; verify
      revocation on every use; add PostgreSQL and SQLite migrations for `bff_tokens`.
- [ ] 3.5 Implement `POST /v1/auth/bff-token/revoke` and revoke on logout, password change,
      disable, session revoke/expiry; audit issuance/use/revoke without the token value.
- [ ] 3.6 Refuse token use for the auth surface, password change, bootstrap, admin/
      provisioning, plugin/pack lifecycle and approvals, MCP sign-in, key issuance and token
      minting/revocation; prove BFF-token writes pass without cookies/CSRF under the
      session grants; prove no escalation and deny-by-default for new routes.
- [ ] 3.7 Tests: expiry, logout revocation, cross-session refusal, allowlist refusal,
      prefix/precedence, route denial and same-origin BFF not needing the token.

## 4. Chat-surface versioning

- [ ] 4.1 Export `contractVersion`, add `CHANGELOG.md` and document the semver rules for
      projection/event/type changes.
- [ ] 4.2 Add a CI check that fails a public type/event change without a version and
      changelog update.
- [ ] 4.3 Attach a versioned chat-surface tarball to the Keel release and add a build-time
      `contractVersion` assertion in `web/`; document the exact artifact/version Lens
      records. Do not claim a package-manager pin until a registry publish exists.

## 5. Verification and docs

- [ ] 5.1 Update `docs/WEBUI.md`, `docs/HARNESS.md`, `site/docs/` (English and Chinese) and
      the Lens UI/BFF docs.
- [ ] 5.2 Run the auth/accessgate tests, `go test ./cmd/keel/... ./internal/auth/...
      ./internal/harnessapi/...`, the chat-surface tests and `openspec validate
      keel-session-introspection --strict`.
- [ ] 5.3 Independent review: no secret in the probe, CSRF cannot be bypassed, token cannot
      escalate; P0/P1=0.

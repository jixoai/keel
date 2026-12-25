# Design: keel-session-introspection

## 1. Session response

`GET /v1/auth/session` keeps its current top-level field names and adds the missing ones.
It is a **browser-session and loopback-local-admin** probe. Machine credentials (bot/service
keys) are deliberately rejected by the auth edge on every `/v1/auth/*` route except
`/v1/auth/whoami`; this change preserves that rule instead of documenting a contradictory
bot-key shape.

Authenticated human session:

```json
{
  "authenticated": true,
  "mode": "required",
  "tenantId": "…",
  "account": {
    "id": "…", "username": "…", "displayName": "…",
    "kind": "human", "isSuperAdmin": false
  },
  "sessionId": "…", "expiresAt": "2026-11-30T00:00:00Z",
  "csrfToken": "…", "csrfHeader": "X-Keel-CSRF", "csrfCookie": "keel_csrf",
  "capabilities": { "session.read": "team", "model.invoke": "tenant" },
  "mustChangePassword": false,
  "bootstrapRequired": false
}
```

Local admin (`local-only`/`off`, loopback) has the same shape with `localAdmin: true` and
no `sessionId`/`expiresAt` (there is no browser session row).

Anonymous:

```json
{
  "authenticated": false,
  "mode": "required",
  "bootstrapRequired": false,
  "csrfToken": "…", "csrfHeader": "X-Keel-CSRF", "csrfCookie": "keel_csrf",
  "capabilities": {}
}
```

- Anonymous is HTTP 200. An invalid or expired session credential is HTTP 401
  `invalid_session` and clears the cookies; it is not reported as anonymous. An unwired or
  unavailable auth service is 503 `auth_unavailable`.
- `expiresAt` MUST be the stored session's expiry, not a freshly computed `now + TTL`. The
  implementation reads the authenticated session row; the response helper currently
  recomputes it and must be corrected in this change.
- `capabilities` is the materialized effective grant set for the caller, in the same
  `key -> scope` form that `GET /v1/auth/whoami` calls `permissions`. It is not the
  `/v1/capabilities` feature list (that route stays separate). For a human session it is
  the account's grants; for the loopback local admin it is the full registry at `all`
  scope. It is computed per request and never cached across sessions, so a revoked grant is
  visible on the next probe.
- `account.kind` is the stored account row kind, exactly `human|bot|service`
  (`accounts_kind_check`); `local` is never a kind. The loopback local admin is signaled by
  top-level `localAdmin:true`; because the local identity is seeded as `kind:"service"`,
  its `account.kind` is `service`. `account` fields are `id`, `username`, `displayName`,
  `kind`, `isSuperAdmin`; no `disabled` flag is added by this contract.
- Anonymous responses include `csrfHeader`/`csrfCookie` and an explicit `capabilities: {}`.
  They do not include `tenantId`, `account`, `sessionId`, `expiresAt` or
  `mustChangePassword`.
- Field stability: additions are allowed within v1; a rename or removal is breaking and
  needs a new version. Docs freeze this exact shape.
- No secret is returned: not the session cookie, session HMAC key, password hash, bot key,
  provider credential, or the CSRF signing key. `csrfToken` is a double-submit token, not a
  credential; it is still redacted from logs like other tokens.
- Machine introspection is `GET /v1/auth/whoami`: it returns `tenantId`, `account`
  (id/username/displayName/kind/disabled/isSuperAdmin when resolvable), `permissions`
  (key→scope), `bot {id}` for a bot key, and `keyId`/`keyPrefix` for a machine credential.
  A machine credential calling `/v1/auth/session` gets `403 machine_browser_forbidden`;
  this is the existing rule, now documented on both sides.

## 2. Same-origin BFF

The recommended deployment is a same-origin reverse proxy: the browser talks to the BFF
origin, the BFF forwards `/v1/*` to Keel.

- `keel_session`: `HttpOnly`, `SameSite=Lax`, `Path=/`, no `Domain` by default. `Secure`
  is set for HTTPS and for non-loopback HTTP. On a loopback cleartext request
  (`http://127.0.0.1`/`http://localhost`) `Secure` is omitted: the packaged native shell
  fetches over loopback and NSURLSession follows RFC 6265 strictly, discarding a `Secure`
  cookie received over cleartext. This mirrors the existing `cookieSecure` rule; a blanket
  "always Secure" requirement would break the native shell. `SameSite=None` is not
  supported for the cookie session; cross-site must use the BFF or the explicit token
  path.
- `keel_csrf`: readable by the BFF/browser (`HttpOnly=false`), `SameSite=Lax`, `Path=/`,
  `Secure` under the same HTTPS/non-loopback rule. The write header is exactly
  `X-Keel-CSRF`; the token is bound to the session subject.
- The BFF forwards the incoming `Cookie` header and the `X-Keel-CSRF` header on writes. It
  must not synthesize an identity or tenant header: Keel derives the tenant and account
  from the session, never from `X-Tenant-ID` or a request body.
- The BFF must not cache authenticated responses, must not log cookie/CSRF values, and
  must forward `Set-Cookie` unchanged so login/logout/expiry behave identically.
- If the BFF is on a sibling subdomain, either reverse-proxy the API on the BFF's exact
  origin (recommended) or configure the cookie `Domain` to the shared parent explicitly.
  Subdomains are same-site; `SameSite=Lax` still applies. The deployment config, not a
  request, chooses the domain.

## 3. CORS and CSRF

- CORS is denied by default: no wildcard origin, no `Access-Control-Allow-Credentials`
  for an arbitrary origin. Cookie authentication is same-origin only.
- Cross-origin browser calls are not the supported path. If a deployment needs one, it
  uses the short-lived bearer token from section 4 with an exact origin allowlist,
  `Authorization` in `Access-Control-Allow-Headers`, and credentials disabled.
- Every write keeps the double-submit rule: cookie `keel_csrf` and header
  `X-Keel-CSRF` must match and the token must verify for the current session. A BFF that
  forwards only the cookie but drops the header gets 403; that is the intended failure.
- A preflight that asks for credentials from a non-allowlisted origin is refused, not
  answered with a permissive header.

## 4. Short-lived BFF token (cross-origin only)

- `POST /v1/auth/bff-token` requires a human session and the normal CSRF pair. Body:
  `{ "ttlSeconds": 300 }` bounded to 60–900 seconds (default 300). Response:
  `{ "token": "keel_bff_…", "tokenId": "…", "expiresAt": "…", "sessionId": "…",
  "header": "Authorization", "scheme": "Bearer" }`.
- The token is an opaque 32-byte random value with the literal prefix `keel_bff_`; only
  its SHA-256 hash, `tokenId`, tenant, account, session, expiry and status are stored. It
  is returned once and never logged.
- **Precedence.** The auth edge recognizes the credential by shape:
  `X-API-Key` is only bot/service keys; `Authorization: Bearer keel_bff_…` is verified by
  the BFF-token store; `Authorization: Bearer keel_bot_…`/`keel_svc_…` by the bot/service
  key table; any other bearer is 401. A BFF token is never accepted in `X-API-Key` and is
  never treated as a bot/service key, even if its stored hash collides (it cannot: the
  prefix and separate table make the authority boundary explicit).
- It resolves to a distinct edge principal `kind="bff"` carrying the session's
  tenant/account/session. Authorization is the session's current grants, so a revoked grant
  applies immediately. The principal is CSRF-exempt because its credential is an explicit
  `Authorization` header, not an ambient cookie; it MUST NOT be accepted in place of the
  session/CSRF cookies. Its route scope is `accessgate.Match` and is accepted only for
  `key|held_key|tenant_key|resource_key` rules; `public|operator|delegated` rules (including
  all `/v1/auth/*`) are denied. A bot/service key is not a substitute.
- **Route restrictions (deny by default).** A BFF token MUST NOT be accepted on:
  `/v1/auth/*` (including login/logout/password/bootstrap/session/whoami and the
  bff-token mint/revoke routes), `/v1/admin/*`, `/v1/tenants` or `/v1/tenants/*`,
  `/v1/runtime/*`, `/v1/plugins/*` lifecycle writes (install/enable/disable/uninstall/
  update/purge-data), `/v1/plugin-approvals/*`, `/v1/pack-approvals/*`,
  `/v1/packs/*/apply|upgrade|uninstall`, `/v1/mcp/servers/*/signin`, and bot/account
  credential or key issuance (`/v1/bots/*/keys*`, account key routes). These require a
  human cookie session. A future route is deny-by-default for the token until explicitly
  reviewed.
- TTL is hard: there is no refresh token. Expiry revokes it. Logout, password change,
  account disable, session revoke/expiry and an explicit
  `POST /v1/auth/bff-token/revoke` (cookie + CSRF, revokes all tokens for the session)
  revoke it immediately; verification checks the durable revocation state on every use.
- No tenant-wide, long-lived or service-account token is introduced. A bot continues to
  use its bot key; a companion uses its own bot identity.
- The feature is off by default (`bffToken.enabled=false`). Enabling it requires the
  exact cross-origin allowlist; a deployment that keeps the same-origin BFF does not need
  it and should not enable it.

## 5. `@keel/chat-surface` version contract

- The package carries `contractVersion` (a string exported from `src/index.ts`) and a
  semver `version` in `package.json`, plus `CHANGELOG.md`.
- `contractVersion` changes only on a breaking projection/event/type change; compatible
  additions keep the contract version and bump the minor. Removing a field, changing its
  meaning or requiring a new client behavior is a major.
- CI fails when `packages/chat-surface/src/types.ts` or `events.ts` changes without a
  version/changelog update.
- **Consumption is artifact-based today.** `web/` imports `packages/chat-surface/src`
  through a relative path, so it does not have a package-manager pin. This change adds a
  versioned release artifact (a tarball attached to the Keel release) and a required
  `contractVersion` assertion in `web/`'s build; Lens records the exact Keel release tag +
  `contractVersion` it vendors. A registry publish and exact semver dependency pin are
  future packaging work and MUST NOT be claimed as already present.
- The package stays zero-DOM, zero-runtime-dependency and contains no Keel server
  contract that is not already in its public types. Lens consumes it; it does not fork or
  copy the state machine.

## 6. Failure and security

- Session probe failures are explicit: 401 only for a bad credential; 403
  `machine_browser_forbidden` for a machine credential (existing rule); 503 when the auth
  service is not ready. The BFF must surface these instead of falling back to a fake
  identity.
- The BFF must not trust a client-supplied `X-Tenant-ID`, `X-Account-ID`, `X-Keel-Subject`
  or similar header. Keel ignores/strips them; the proxy must not add them.
- Token issuance and revocation are audited (tenant, account, session, tokenId, result,
  IP/user agent); the token value is never audited.
- All new fields are additive to the current response; no compatibility shim is added for
  an old client that expected a different shape.

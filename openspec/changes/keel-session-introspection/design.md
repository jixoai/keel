# Design: keel-session-introspection

## 1. Session response

`GET /v1/auth/session` keeps its current top-level field names and adds the missing ones.
The documented shape is:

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

- Anonymous: HTTP 200 with `authenticated:false`, `mode`, `bootstrapRequired`, an
  anonymous `csrfToken` and empty `capabilities`; `account`, `sessionId`, `expiresAt` are
  absent. An invalid or expired session credential is HTTP 401 `invalid_session` and
  clears the cookies; it is not reported as anonymous.
- `capabilities` is the materialized effective grant set for the caller, in the same
  `key -> scope` form as `GET /v1/auth/whoami`. It is not the `/v1/capabilities` feature
  list (that route stays separate). For a human session it is the account's grants; for a
  bot key it is the account's grants narrowed by the Bot harness. For the loopback local
  admin it is the full registry at `all` scope. It is computed per request and never cached
  across sessions, so a revoked grant is visible on the next probe.
- `kind` is added to `account` so a BFF can distinguish human/bot/service/local without
  guessing from other fields.
- Field stability: additions are allowed within v1; a rename or removal is breaking and
  needs a new version. Docs freeze this exact shape.

No secret is returned: not the session cookie, session HMAC key, password hash, bot key,
provider credential, or the CSRF signing key. `csrfToken` is a double-submit token, not a
credential; it is still redacted from logs like other tokens.

## 2. Same-origin BFF

The recommended deployment is a same-origin reverse proxy: the browser talks to the BFF
origin, the BFF forwards `/v1/*` to Keel.

- `keel_session`: `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, no `Domain` by default.
  `SameSite=None` is not supported for the cookie session; cross-site must use the BFF or
  the explicit token path.
- `keel_csrf`: readable by the BFF/browser (`HttpOnly=false`), `Secure`, `SameSite=Lax`,
  `Path=/`. The write header is exactly `X-Keel-CSRF`; the token is bound to the session
  subject.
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
  `{ "token": "…", "tokenId": "…", "expiresAt": "…", "sessionId": "…", "header":
  "Authorization", "scheme": "Bearer" }`.
- The token is an opaque 32-byte random value; only its SHA-256 hash, `tokenId`, tenant,
  account, session, expiry and status are stored. It is returned once and never logged.
- It authenticates as the same human principal and session. Authorization is the session's
  current grants, so a revoked grant applies immediately. It cannot mint another token,
  change the password, bootstrap, or act on admin/tenant-provisioning routes.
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
  version/changelog update. The package is published as a versioned tarball with each Keel
  release (registry publish when configured); Lens and `web/` pin an exact version.
- The package stays zero-DOM, zero-runtime-dependency and contains no Keel server
  contract that is not already in its public types. Lens consumes it; it does not fork or
  copy the state machine.

## 6. Failure and security

- Session probe failures are explicit: 401 only for a bad credential; 503 when the auth
  service is not ready; the BFF must surface these instead of falling back to a fake
  identity.
- The BFF must not trust a client-supplied `X-Tenant-ID`, `X-Account-ID`, `X-Keel-Subject`
  or similar header. Keel ignores/strips them; the proxy must not add them.
- Token issuance and revocation are audited (tenant, account, session, tokenId, result,
  IP/user agent); the token value is never audited.
- All new fields are additive to the current response; no compatibility shim is added for
  an old client that expected a different shape.

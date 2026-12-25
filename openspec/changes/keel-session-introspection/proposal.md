# Proposal: keel-session-introspection

## Why

Lens UI is an independent NSH shell that proxies Keel through a same-origin BFF. It must
learn who the current user is, which tenant and CSRF token apply, and which capabilities
the session holds without copying Keel's identity/session/permission state machine. Today
`GET /v1/auth/session` is an ad-hoc map: it has no effective capabilities, no stable
documented shape and no BFF/CSRF contract. There is also no sanctioned cross-origin path,
which tempts a long-lived service token.

This change makes the existing session probe a stable contract and documents the BFF
boundary. It does not add a second authentication system: the cookie session remains the
authority, and the optional token is a short-lived, single-session, revocable view of that
same session.

## What Changes

- Stabilize `GET /v1/auth/session` for **browser sessions and the loopback local admin
  only**: `authenticated`, `mode`, `tenantId`, `account` (id/username/displayName/kind/
  isSuperAdmin), `sessionId`/`expiresAt`, `csrfToken` + `csrfHeader` + `csrfCookie`,
  effective `capabilities` (key → scope), `mustChangePassword`, `bootstrapRequired` and
  `localAdmin` (local admin only). Anonymous responses carry `authenticated:false`, `mode`,
  `bootstrapRequired`, the CSRF token/header/cookie names and `capabilities:{}`. Apart
  from the CSRF token itself, no cookie value, signing key, password hash, bot key or
  secret is ever returned.
- Do **not** promise a bot-key shape on this route. Keel's auth edge deliberately forbids
  machine credentials on `/v1/auth/*` except `/v1/auth/whoami`; a bot/service key calling
  `/v1/auth/session` receives `403 machine_browser_forbidden`. Machine introspection is
  `GET /v1/auth/whoami` (account, bot, keyId/keyPrefix, effective `permissions`), which is
  documented as the machine-facing contract. `capabilities` on the session probe is the
  same effective key→scope map that whoami exposes as `permissions`.
- Document the same-origin BFF contract: cookie attributes and domain rules, the
  `Secure`-except-loopback-cleartext rule required by the native shell, forwarding the
  session cookie and the `X-Keel-CSRF` header, no client-supplied identity headers, no
  permissive CORS, and the loading/empty/error/permission/success states a BFF must
  preserve.
- Add an optional short-lived, single-session, revocable BFF bearer token for the
  cross-origin case only; no refresh, no tenant-wide service token, no escalation beyond
  the underlying session. The token has a `keel_bff_` prefix so the auth edge can
  distinguish it from bot/service keys, and a deny-by-default route restriction.
- Give `@keel/chat-surface` a stable semver/contract-version and a truthful consumption
  story: a versioned release artifact plus `contractVersion`, with `web/` and Lens
  asserting the exact version they consume. A package-manager `dependencies` pin is only
  claimed once a registry publish exists; today `web/` imports the source through a
  relative path.
- Non-goal: fullscreen `keel.ui.product` and any new first-class product surface. That is
  an explicitly separate follow-up.

## Capabilities

### New Capabilities

- `session-introspection`: the stable browser-session probe, effective capabilities, the
  machine whoami boundary, BFF cookie/CSRF and CORS guidance, the short-lived BFF token,
  and the chat-surface version contract.

### Modified Capabilities

None. `identity-access` remains authoritative and unchanged: this capability adds an
introspection shape and a revocable view of the same session; it does not add an
authentication mode or change cookie-session semantics.

## Impact

- `cmd/keel/auth.go`: session response shape (human/local only) and the BFF token routes;
  keep the existing cookie/CSRF issuance behavior. The existing machine-credential guard
  (`machine_browser_forbidden` outside whoami) is preserved.
- `internal/auth`: token minting/verification/revocation storage and capability projection;
  no change to login, session or permission semantics.
- `internal/harnessapi` and `internal/accessgate`: route registration/permission matrix for
  the token endpoints; `/v1/auth/session` remains public (anonymous shape) and returns 401
  only for an invalid/expired session credential.
- `internal/store`: `bff_tokens` table (hashed token, session/account/tenant, expiry,
  revocation, last used); no plaintext token. PostgreSQL and SQLite migrations.
- `docs/WEBUI.md`, `docs/HARNESS.md`, a new BFF integration note, `site/docs/` (English and
  Chinese) and Lens UI docs.
- `packages/chat-surface`: `contractVersion`, changelog and release/version gate; the
  release packaging exposes the exact artifact and `web/`/Lens record the consumed version.

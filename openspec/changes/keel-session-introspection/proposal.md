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

- Stabilize `GET /v1/auth/session`: `authenticated`, `mode`, `tenantId`, `account`
  (id/username/displayName/kind/isSuperAdmin), `sessionId`/`expiresAt` (human session),
  `botId`/`keyId` (bot key), `csrfToken` + `csrfHeader` + `csrfCookie`, effective
  `capabilities` (key → scope), `mustChangePassword`, `bootstrapRequired`, `localAdmin`.
  Apart from the CSRF token itself, no cookie value, signing key, password hash, bot key
  or secret is ever returned.
- Document the same-origin BFF contract: cookie attributes and domain rules, forwarding
  the session cookie and the `X-Keel-CSRF` header, no client-supplied identity headers,
  no permissive CORS, and the loading/empty/error/permission/success states a BFF must
  preserve.
- Add an optional short-lived, single-session, revocable BFF bearer token for the
  cross-origin case only; no refresh, no tenant-wide service token, no escalation beyond
  the underlying session.
- Give `@keel/chat-surface` a stable semver/contract-version and release strategy so Lens
  consumes exactly one published conversation projection contract.
- Non-goal: fullscreen `keel.ui.product` and any new first-class product surface. That is
  an explicitly separate follow-up.

## Capabilities

### New Capabilities

- `session-introspection`: the stable session probe, effective capabilities, BFF
  cookie/CSRF and CORS guidance, the short-lived BFF token, and the chat-surface version
  contract.

### Modified Capabilities

None. The existing identity-access requirements remain authoritative; this capability
specifies the introspection and BFF boundary without redefining authentication.

## Impact

- `cmd/keel/auth.go`: session response shape and the new BFF token routes; keep the
  existing cookie/CSRF issuance behavior.
- `internal/auth`: token minting/verification/revocation storage and capability projection;
  no change to login, session or permission semantics.
- `internal/harnessapi` and `internal/accessgate`: route registration/permission matrix for
  the token endpoints; `/v1/auth/session` remains public (anonymous shape) and returns 401
  only for an invalid/expired session credential.
- `internal/store`: `bff_tokens` table (hashed token, session/account/tenant, expiry,
  revocation, last used); no plaintext token.
- `docs/WEBUI.md`, `docs/HARNESS.md`, a new BFF integration note, and Lens UI docs.
- `packages/chat-surface`: `contractVersion`, changelog and release/version gate; `web/`
  and Lens pin a version.

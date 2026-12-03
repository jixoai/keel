# session-introspection

## Purpose

Keel 的会话自省与外部 UI 接入契约：稳定 `GET /v1/auth/session` 的浏览器会话身份、租户、CSRF 与有效能力字段，明确机器凭据走 whoami 的边界，记录同源 BFF 的 cookie/CSRF 规则，并为跨源场景提供短期、单会话、可撤销的 BFF token；`@keel/chat-surface` 以 semver 合同供独立 UI 消费。

## ADDED Requirements

### Requirement: Session introspection has a stable, secret-free browser-session shape

`GET /v1/auth/session` MUST return a documented stable shape for a browser session and the
loopback local admin: `authenticated`, `mode`, `tenantId`, `account` (`id`, `username`,
`displayName`, `kind`, `isSuperAdmin`), `sessionId`/`expiresAt` for a real session,
`localAdmin: true` for the local admin, `bootstrapRequired`, `mustChangePassword`, the
CSRF token plus `csrfHeader`/`csrfCookie`, and the effective `capabilities` map. The
anonymous shape MUST carry `authenticated:false`, `mode`, `bootstrapRequired`, the CSRF
token/header/cookie names and `capabilities: {}`.
`expiresAt` MUST be the stored session expiry. `tenantId` MUST be the authenticated tenant,
never a request-supplied value. `account.kind` MUST be the stored account row kind, exactly
`human|bot|service`; `local` is never a kind. The loopback local admin carries
`localAdmin:true` and `kind:"service"`. The response MUST NOT contain a session cookie value,
session signing key, password hash, bot key, provider credential or any other secret. A
machine credential MUST NOT be given a session shape on this route: it is refused by the
auth edge (`403 machine_browser_forbidden`) and MUST use `GET /v1/auth/whoami` for machine
introspection.

#### Scenario: human session probe
- **WHEN** a logged-in human calls `GET /v1/auth/session`
- **THEN** the response identifies the account, tenant, stored session expiry, CSRF header/cookie names and effective capabilities
- **AND** it contains no cookie value, signing key or password material

#### Scenario: machine credential uses whoami
- **WHEN** a bot or service key calls `GET /v1/auth/session`
- **THEN** it receives 403 `machine_browser_forbidden`; `GET /v1/auth/whoami` answers its account, bot/key identity and effective permissions instead

#### Scenario: tenant cannot be forged
- **WHEN** a client sends a different `X-Tenant-ID` while holding a valid session
- **THEN** the response still reports the session's tenant and the request header does not change it

### Requirement: Capabilities are the current effective grants

The `capabilities` field MUST be the materialized effective permission set (`key -> scope`)
for the current browser session, computed by the same authorization model as the rest of
the API. It MUST reflect the current account grants; it is the same map that
`GET /v1/auth/whoami` returns as `permissions`. A grant or membership revoked in another
request MUST be absent on the next probe; the response MUST NOT serve a stale capability
snapshot across sessions. The anonymous shape MUST return `capabilities: {}`.

#### Scenario: revoked grant disappears
- **WHEN** an account's permission group loses `model.invoke` and the same session probes again
- **THEN** `capabilities` no longer contains `model.invoke`

#### Scenario: anonymous capabilities are empty
- **WHEN** a browser with no session probes the endpoint
- **THEN** the response contains `capabilities: {}` and no tenant or account object

### Requirement: Anonymous and invalid sessions are distinct

An unauthenticated request MUST receive HTTP 200 with `authenticated:false`, the current
`mode`, `bootstrapRequired`, an anonymous CSRF token plus `csrfHeader`/`csrfCookie`, and
empty capabilities. A request carrying an invalid, expired or revoked session credential
MUST receive HTTP 401 `invalid_session` and clear the session cookies; it MUST NOT be
silently downgraded to the anonymous shape. An unavailable auth service MUST be 503.

#### Scenario: fresh browser
- **WHEN** a browser with no cookie probes the session
- **THEN** it receives 200 `authenticated:false`, an anonymous CSRF token, `csrfHeader`/`csrfCookie` and empty capabilities

#### Scenario: expired cookie
- **WHEN** a request presents an expired session cookie
- **THEN** it receives 401 and the session cookies are cleared

### Requirement: Same-origin BFF uses cookie plus CSRF

The supported external-UI deployment MUST be a same-origin BFF that forwards the session
cookie and the `X-Keel-CSRF` header on writes. The session cookie MUST be `HttpOnly`,
`SameSite=Lax` and `Path=/` with no `Domain` by default; `Secure` MUST be set for HTTPS and
non-loopback HTTP, and MAY be omitted on loopback cleartext because the packaged native
shell follows RFC 6265 strictly and would discard a `Secure` cookie over HTTP. The CSRF
cookie MUST be readable by the BFF, `SameSite=Lax`, and bound to the session subject. The
BFF MUST NOT synthesize identity/tenant headers, MUST NOT cache authenticated responses and
MUST forward `Set-Cookie` unchanged. `SameSite=None` cookie authentication MUST NOT be
supported.

#### Scenario: write without the CSRF header
- **WHEN** a BFF forwards the session cookie but drops `X-Keel-CSRF` on a write
- **THEN** Keel refuses the write with 403 and does not perform the action

#### Scenario: loopback native shell keeps its cookie
- **WHEN** the native shell exchanges cookies over `http://127.0.0.1` in loopback cleartext
- **THEN** the auth cookies are accepted without `Secure`, matching the existing `cookieSecure` rule

#### Scenario: BFF login round-trip
- **WHEN** a user logs in through the same-origin BFF
- **THEN** the browser receives and returns the same session and CSRF cookies, and the BFF forwards them unchanged

### Requirement: CORS is denied by default

Keel MUST NOT enable wildcard-origin CORS or credentialed cross-origin cookie access. A
cross-origin browser call MUST be refused unless the deployment explicitly allowlists the
exact origin for the short-lived token path, and that path MUST use `Authorization`, not
cookies.

#### Scenario: arbitrary origin preflight
- **WHEN** an unlisted origin sends a credentialed preflight
- **THEN** Keel does not return a permissive allow-origin/allow-credentials response

### Requirement: Cross-origin BFF token is short-lived, single-session and revocable

Only when the same-origin BFF is not used, Keel MAY issue a BFF token through a
CSRF-protected human-session request. The token MUST carry the `keel_bff_` prefix, MUST be
short-lived (60–900 seconds, default 300), MUST be bound to exactly one
tenant/account/session, MUST authenticate with the session's current grants, and MUST NOT
escalate or mint another token. It MUST have no refresh; logout, password change, account
disable, session revoke/expiry or an explicit revoke MUST invalidate it immediately. The
auth edge MUST distinguish it by prefix/precedence: `X-API-Key` remains bot/service-only,
`Authorization: Bearer keel_bff_…` goes to the BFF-token store, and `keel_bot_`/`keel_svc_`
bearers go to the bot/service key tables. A BFF token MUST resolve to a distinct edge
principal `kind="bff"` carrying the session's tenant/account/session. It is CSRF-exempt:
the cookie double-submit rule MUST NOT apply because its credential is an explicit
`Authorization` header, not an ambient cookie; it MUST NOT be accepted in place of the
session/CSRF cookies. Its route scope is derived from `accessgate.Match` and is accepted
only for `key|held_key|tenant_key|resource_key` rules; `public|operator|delegated` rules
(therefore all `/v1/auth/*`, including whoami and BFF-token mint/revoke) are denied. A
bot/service key MUST NOT be accepted as a substitute. A BFF token MUST NOT be accepted on
the auth surface (`/v1/auth/*`), admin/provisioning (`/v1/admin/*`, `/v1/tenants*`,
`/v1/runtime/*`), plugin/pack lifecycle or approval routes, MCP sign-in, or bot/account key
issuance; those require a human cookie session. New routes are deny-by-default for the
token. No long-lived tenant-wide or service token is introduced.

#### Scenario: token expires
- **WHEN** a BFF token passes its expiry
- **THEN** every request with it is refused as unauthenticated and the token cannot be refreshed

#### Scenario: session logout revokes the token
- **WHEN** the underlying human session logs out
- **THEN** a previously issued BFF token for that session stops authenticating immediately

#### Scenario: token write without cookies
- **WHEN** a BFF token POSTs a product route with no `Cookie` and no `X-Keel-CSRF`
- **THEN** the write succeeds under the session's grants and is not refused as `csrf_failed`

#### Scenario: no escalation
- **WHEN** a BFF token is used to change a password, mint another BFF token, or reach a plugin/admin lifecycle route
- **THEN** the request is refused even though the underlying session is valid

### Requirement: `@keel/chat-surface` has a semver contract and an exact artifact

The chat-surface package MUST export a `contractVersion`, carry a semver package version
and a changelog, and publish a versioned artifact per release. A compatible projection
addition MUST bump the minor; removing or changing a public field, event or required client
behavior MUST bump the major and change `contractVersion`. Consumers MUST record and assert
the exact artifact/`contractVersion` they consume; they MUST NOT vendor a diverging copy of
the projection/state machine. A package-manager semver pin MUST NOT be claimed until a
registry publish exists; today `web/` imports the source through a relative path and MUST
assert `contractVersion` at build time instead.

#### Scenario: breaking projection change
- **WHEN** a public message/event field is removed or its meaning changes
- **THEN** the package major version and `contractVersion` change and the changelog records the migration

#### Scenario: compatible addition
- **WHEN** a new optional projection field is added
- **THEN** the minor version and changelog change while existing consumers keep working

#### Scenario: consumer version is exact
- **WHEN** `web/` or Lens builds against chat-surface
- **THEN** the build asserts the exact `contractVersion` and release artifact it was written for

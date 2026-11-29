# session-introspection

## Purpose

Keel 的会话自省与外部 UI 接入契约：稳定 `GET /v1/auth/session` 的身份、租户、CSRF 与有效能力字段，明确同源 BFF 的 cookie/CSRF 边界，并为跨源场景提供短期、单会话、可撤销的 BFF token；`@keel/chat-surface` 以 semver 合同供独立 UI 消费。

## ADDED Requirements

### Requirement: Session introspection has a stable, secret-free shape

`GET /v1/auth/session` MUST return a documented stable shape with `authenticated`, `mode`,
`tenantId`, `account` (`id`, `username`, `displayName`, `kind`, `isSuperAdmin`), the CSRF
token plus its header/cookie names, and the effective `capabilities` map. A human session
MUST also carry `sessionId` and `expiresAt`; a bot key MUST carry `botId` and `keyId`.
`tenantId` MUST be the authenticated tenant, never a request-supplied value. The response
MUST NOT contain a session cookie value, session signing key, password hash, bot key,
provider credential or any other secret.

#### Scenario: human session probe
- **WHEN** a logged-in human calls `GET /v1/auth/session`
- **THEN** the response identifies the account, tenant, session expiry, CSRF header name and effective capabilities
- **AND** it contains no cookie value, signing key or password material

#### Scenario: tenant cannot be forged
- **WHEN** a client sends a different `X-Tenant-ID` while holding a valid session
- **THEN** the response still reports the session's tenant and the request header does not change it

### Requirement: Capabilities are the current effective grants

The `capabilities` field MUST be the materialized effective permission set (`key -> scope`)
for the current caller, computed by the same authorization model as the rest of the API. It
MUST reflect the current account grants and Bot narrowing (when the credential is a bot
key). A grant or membership revoked in another request MUST be absent on the next probe;
the response MUST NOT serve a stale capability snapshot across sessions.

#### Scenario: revoked grant disappears
- **WHEN** an account's permission group loses `model.invoke` and the same session probes again
- **THEN** `capabilities` no longer contains `model.invoke`

#### Scenario: bot narrowing applies
- **WHEN** a bot key authenticates and the Bot harness narrows its account's tools
- **THEN** the reported capabilities are the narrowed set for that bot, not the account's full set

### Requirement: Anonymous and invalid sessions are distinct

An unauthenticated request MUST receive HTTP 200 with `authenticated:false`, the current
`mode`, `bootstrapRequired`, an anonymous CSRF token and empty capabilities. A request
carrying an invalid, expired or revoked session credential MUST receive HTTP 401
`invalid_session` and clear the session cookies; it MUST NOT be silently downgraded to the
anonymous shape.

#### Scenario: fresh browser
- **WHEN** a browser with no cookie probes the session
- **THEN** it receives 200 `authenticated:false`, an anonymous CSRF token and empty capabilities

#### Scenario: expired cookie
- **WHEN** a request presents an expired session cookie
- **THEN** it receives 401 and the session cookies are cleared

### Requirement: Same-origin BFF uses cookie plus CSRF

The supported external-UI deployment MUST be a same-origin BFF that forwards the session
cookie and the `X-Keel-CSRF` header on writes. The session cookie MUST be `HttpOnly`,
`Secure`, `SameSite=Lax` and `Path=/` with no `Domain` by default; the CSRF cookie MUST be
readable by the BFF and bound to the session subject. The BFF MUST NOT synthesize
identity/tenant headers, MUST NOT cache authenticated responses and MUST forward
`Set-Cookie` unchanged. `SameSite=None` cookie authentication MUST NOT be supported.

#### Scenario: write without the CSRF header
- **WHEN** a BFF forwards the session cookie but drops `X-Keel-CSRF` on a write
- **THEN** Keel refuses the write with 403 and does not perform the action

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
CSRF-protected human-session request. The token MUST be short-lived (60–900 seconds,
default 300), MUST be bound to exactly one tenant/account/session, MUST authenticate with
the session's current grants, and MUST NOT escalate or mint another token. It MUST have no
refresh; logout, password change, account disable, session revoke/expiry or an explicit
revoke MUST invalidate it immediately. No long-lived tenant-wide or service token is
introduced.

#### Scenario: token expires
- **WHEN** a BFF token passes its expiry
- **THEN** every request with it is refused as unauthenticated and the token cannot be refreshed

#### Scenario: session logout revokes the token
- **WHEN** the underlying human session logs out
- **THEN** a previously issued BFF token for that session stops authenticating immediately

#### Scenario: no escalation
- **WHEN** a BFF token is used to change a password or mint another BFF token
- **THEN** the request is refused even though the underlying session is valid

### Requirement: `@keel/chat-surface` has a semver contract

The chat-surface package MUST export a `contractVersion`, carry a semver package version
and a changelog, and publish a versioned artifact per release. A compatible projection
addition MUST bump the minor; removing or changing a public field, event or required client
behavior MUST bump the major and change `contractVersion`. Consumers MUST pin an exact
version; they MUST NOT vendor a diverging copy of the projection/state machine.

#### Scenario: breaking projection change
- **WHEN** a public message/event field is removed or its meaning changes
- **THEN** the package major version and `contractVersion` change and the changelog records the migration

#### Scenario: compatible addition
- **WHEN** a new optional projection field is added
- **THEN** the minor version and changelog change while existing consumers keep working

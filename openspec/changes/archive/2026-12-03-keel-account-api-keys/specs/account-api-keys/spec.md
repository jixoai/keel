# account-api-keys Specification

## Purpose

Define account-level API keys for `service` accounts: a credential bound to a
tenant and an account (never a Bot), its authentication and authorization
semantics, the management API, atomic create-with-key, and the UI surfaces that
show a credential exactly once.

## ADDED Requirements

### Requirement: Service accounts authenticate with account-bound keys

The system MUST support `keel_svc_<32 random bytes, base64url>` credentials for
accounts whose kind is `service`. A key MUST bind to one `(tenant_id,
account_id)` pair and MUST NOT name a Bot. Authentication MUST produce a
principal with no Bot identity, `IsSuperAdmin=false`, and effective permissions
computed from the account's direct and permission-group grants. The Bot Harness
narrowing MUST NOT apply. Only `SHA-256(plaintext)` and a short display prefix
MAY be stored; the plaintext MUST appear once in the issue response and MUST
NOT be stored, logged, echoed or recoverable. A service account is key-only:
password login, password change and password reset (HTTP or `keel admin reset`)
MUST be refused, and account creation MUST NOT attach a password to it.

#### Scenario: service key authenticates as the account, not a Bot
- **GIVEN** service account A has key K
- **WHEN** a client calls a `/v1` route with `Authorization: Bearer K`
- **THEN** the principal is A with no Bot ID
- **AND** `GET /v1/auth/whoami` reports A's permissions and no `bot` block
- **AND** `isSuperAdmin` is false even if A's row was marked super admin

#### Scenario: grants, not Harness, decide authority
- **GIVEN** A holds `account.read` at tenant scope through a group
- **WHEN** K calls `GET /v1/accounts`
- **THEN** the request is allowed by that grant
- **AND** no Bot Harness permission list narrows or widens it

#### Scenario: revoked, disabled or foreign key is one 401
- **WHEN** K is revoked, A is disabled, or K's tenant differs from the serving tenant
- **THEN** the next request returns 401
- **AND** the response does not distinguish the reason

#### Scenario: service account is key-only
- **GIVEN** a service account
- **WHEN** it tries password login, a password change, a password reset, or creation with a password
- **THEN** each request is refused
- **AND** its account key remains the only credential path

#### Scenario: Bot keys are unchanged
- **GIVEN** a `keel_bot_` key bound to (account, bot)
- **WHEN** it authenticates
- **THEN** the principal still carries its Bot ID and Harness narrowing
- **AND** it cannot use the account-key management routes through Bot authority

### Requirement: Account-key management API

The system MUST expose:
- `GET /v1/accounts/{id}/keys` returning metadata only (key id, prefix, label,
  created, last used, revoked);
- `POST /v1/accounts/{id}/keys` returning the plaintext exactly once;
- `DELETE /v1/accounts/{id}/keys/{keyId}` revoking idempotently.

Every route MUST require `account.manage` and MUST enforce the caller's tenant
boundary. Only a **human browser session** MAY manage account keys: a Bot key
or an account-level service key MUST be refused even when its effective grants
include `account.manage`. Only accounts whose kind is `service` MAY use this
surface. A bot-kind account MUST be refused (its credentials come from
`/v1/bots/{id}/keys`). The response MUST NOT contain the hash, and a key that
belongs to another account MUST answer 404.

#### Scenario: issue returns plaintext once
- **WHEN** an authorized caller posts to a service account's key collection
- **THEN** the response contains the key metadata, the plaintext and a
  once-only notice
- **AND** a later list request returns no plaintext

#### Scenario: bot-kind account cannot use the account route
- **WHEN** a caller posts to `/v1/accounts/{botAccount}/keys`
- **THEN** the response is refused with a clear error
- **AND** no key row is written

#### Scenario: machine credentials cannot manage account keys
- **GIVEN** a Bot key or service key whose account holds `account.manage`
- **WHEN** it calls any account-key list/issue/revoke route, or sends `issueKey: true` on create
- **THEN** the response is 403 `human_session_required`
- **AND** no key or account is minted; a human session still succeeds

#### Scenario: cross-tenant and missing key
- **WHEN** the account is in another tenant or the key id belongs to another account
- **THEN** the response is 404
- **AND** the store lookup is tenant-scoped

#### Scenario: revoke is immediate and idempotent
- **WHEN** the caller deletes a key twice
- **THEN** both calls succeed
- **AND** the key answers 401 from the first revocation onward

### Requirement: Create-with-key is atomic

`POST /v1/accounts` MUST accept `issueKey: true` for `kind=service`. The account
row and its first key MUST commit in one transaction. A successful response MUST
contain both the account view and the one-time key. Any failure MUST leave
neither row behind, so the request can be retried with the same username. A
response MUST NOT claim success when no usable credential exists. `issueKey`
MUST be refused for `human` and `bot` kinds.

#### Scenario: service create returns account and key
- **WHEN** a caller creates a service account with `issueKey: true`
- **THEN** the response is 201 with the account and a `keel_svc_` plaintext
- **AND** the key list shows the key's prefix and label
- **AND** no second create is needed to obtain a credential

#### Scenario: failure rolls back both rows
- **WHEN** the username is taken or key insertion fails
- **THEN** no account and no key row remain
- **AND** retrying with a free username can succeed

#### Scenario: human and bot kinds refuse issueKey
- **WHEN** `issueKey: true` is sent with `kind=human` or `kind=bot`
- **THEN** the request is refused
- **AND** no account is created

### Requirement: Account-key lifecycle is audited

Issuing and revoking an account key MUST write append-only `auth_events` with
the actor, target account, key id and display prefix. The plaintext and hash
MUST NOT appear in any audit row. Disabling an account MUST make all of its keys
fail authentication; deleting an account MUST cascade its keys.

#### Scenario: issue and revoke are traceable
- **WHEN** a key is issued and later revoked
- **THEN** two audit rows name the actor, account, key id and prefix
- **AND** neither row contains the plaintext or the hash

#### Scenario: disable invalidates without per-key revoke
- **GIVEN** service account A has two live keys
- **WHEN** A is disabled
- **THEN** both keys return 401
- **AND** re-enabling A restores the keys that were not individually revoked

### Requirement: UI shows credentials once and never fakes success

The new-account dialog MUST show the one-time service key on the 服务 success
face with copy/save guidance; closing the dialog MUST lose the plaintext and the
account page MUST only offer issuing a new key. The account page MUST offer a
service-key panel with issue, metadata list and revoke, including loading,
empty, error, permission-denied and success states. A 精灵 MUST create a real
Bot through the inline Bot-create path and then issue a Bot-bound key; it MUST
NOT leave a bot-kind account with no Bot and MUST NOT present a missing key as
working. If the key step fails after the Bot exists, the dialog MUST say so and
offer re-issue. Bot-kind account pages MUST point to the Bot key page; human
accounts MUST NOT show a key surface.

#### Scenario: service success face
- **WHEN** the reader creates a 服务 account
- **THEN** the success face shows `keel_svc_...` once
- **AND** closing and reopening the account cannot read the old plaintext
- **AND** the security section can issue a new key

#### Scenario: sprite is a real Bot with a real key
- **WHEN** the reader creates a 精灵 from the account dialog or the Bot chapter
- **THEN** a Bot, its account and its persona exist
- **AND** the success face shows a `keel_bot_...` key issued through the Bot route
- **AND** no account-level service key is issued to that bot-kind account

#### Scenario: key step fails after the Bot exists
- **WHEN** Bot creation succeeds and key issuance fails
- **THEN** the dialog says the Bot exists but has no key
- **AND** it offers re-issue instead of showing a credential

### Requirement: Alpha zero compatibility

This change MAY add the `account_api_keys` table and the `keel_svc_` shape
without a migration shim for earlier builds. It MUST NOT change the meaning of
existing `keel_bot_` rows, routes or permissions. PostgreSQL and SQLite MUST
both carry the new table and identical credential invariants.

#### Scenario: old bot key keeps working
- **WHEN** an existing deployment upgrades
- **THEN** every live `keel_bot_` key authenticates exactly as before
- **AND** its Bot Harness narrowing still applies

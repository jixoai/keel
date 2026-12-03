# Proposal: keel-account-api-keys

## Why

`keel-identity-ux` closed the account-dialog gap by creating `service` accounts,
but it had to state a known gap: `bot_api_keys` binds every credential to
`(account_id, bot_id)` and there is no generic account-key route, so a service
account is created with no usable credential. That is a dead end, not a
deliberately deferred feature: the product says "服务用密钥登录" and then cannot
issue the key.

This change closes that MUST gap without widening Bot authority or inventing a
second permission subject. A service account gets a credential bound to the
account alone; the existing `keel_bot_` key keeps its `(account, bot)` binding
and Harness narrowing unchanged.

## What Changes

### 1. Account-level keys for `service` accounts

- New credential shape `keel_svc_<32 random bytes, base64url>`.
- A key binds to `(tenant_id, account_id)` only. Authentication produces a
  principal with **no BotID**; effective permissions are the account's direct
  and group grants, never the Bot Harness narrowing.
- `service` principals are never super admins, even if the account row was
  marked: the same rule that forbids delegating deployment authority to a Bot.
- Disabled account, revoked key, wrong tenant, non-service account: all one 401.
- `keel_bot_` authentication, bot/profile binding, and Harness narrowing are
  untouched.

### 2. Storage: a dedicated `account_api_keys` table

`bot_api_keys` keeps its non-null `(account_id, bot_id)` contract. The new table
mirrors the established credential invariants: SHA-256 only, globally unique
hash, short display prefix, tenant isolation, revocation timestamp and
`last_used_at`. PostgreSQL and SQLite schemas are both extended; Alpha zero
compatibility allows the additive table without a migration shim.

### 3. Account key management API

- `GET /v1/accounts/{id}/keys` — metadata only (prefix, label, created,
  last used, revoked).
- `POST /v1/accounts/{id}/keys` — issue; the plaintext is returned once.
- `DELETE /v1/accounts/{id}/keys/{keyId}` — revoke; idempotent.
- Every route requires `account.manage` and the tenant/resource boundary.
- Only `kind=service` accounts may use this surface. Bot-kind accounts continue
  to use `/v1/bots/{id}/keys`; a request naming a bot-kind account is refused.
- Issue/revoke write `auth_events` with actor, target account, key id and
  prefix. Plaintext and hash never reach the audit detail.

### 4. Atomic create-with-key

`POST /v1/accounts` accepts `issueKey: true` for `kind=service`. The account
row and its first key commit in one store transaction, so a successful response
always carries both; any failure rolls both back and the request can be retried
with the same username. The response is `{ account, key, plaintext, notice }`.

### 5. UI: real credentials, no fake success

- The new-account dialog's 服务 success face shows the one-time `keel_svc_...`
  key with copy and "save it now" guidance. Closing the dialog loses the
  plaintext; the account page can only issue a new key.
- The account page's 安全 section gains a service-key panel: issue, list,
  revoke, with loading/empty/error/permission/success states.
- The 精灵 path creates a real Bot through `POST /v1/bots` inline
  account+persona, then issues a `keel_bot_` key through
  `/v1/bots/{id}/keys`. It no longer creates a bare bot-kind account plus
  Role/Profile with no Bot. If the key step fails after the Bot exists, the
  dialog says the Bot was created and offers re-issue; the Bot is never
  presented as having a working credential when it does not.
- A bot-kind account never receives an account-level service key.

### 6. Documentation

`docs/HARNESS.md` gains an account-key section: format, permissions, lifecycle,
rotation, audit and UI behaviour, including the Alpha zero-compatibility note.

## Dependency order

`keel-identity-ux` remains the source of the account-dialog, one-flow Bot create
and localization MUSTs. This change depends on its `POST /v1/bots` inline
identity path and completes the account-key MUST that `keel-identity-ux`
recorded as blocked. No requirement in that change is downgraded.

## Capabilities

### New Capabilities

- `account-api-keys`: account-bound service credentials, management API,
  authentication semantics, atomic create-with-key and the UI credential
  surface.

## Impact

- `internal/store/{account_keys,schema.sql,sqlite_identity,identity_sqlite_dispatch,ready,rls}.go`
- `internal/store/sqliteadapter/schema.go` (tenant schema v14)
- `internal/auth/{botkeys,service}.go`, `cmd/keel/auth.go`
- `internal/accesswire/{bridge,audit}.go`
- `internal/accessgate/matrix.go`, `internal/harnessapi/{accounts,identity}.go`
- `web/src/data/{identity,identity-api,identity-access,http,fixture-identity,fixture}.ts`
- `web/src/screens/books/accounts.tsx`
- `web/locales/{en,zh-CN}.json`
- Go/TUI tests and `docs/HARNESS.md`

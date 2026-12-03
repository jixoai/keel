# Design: keel-account-api-keys

## 1. Credential shape and authority

```
keel_svc_<base64url(32 random bytes)>   // 43 characters of entropy body
```

- Prefix (`keel_svc_` plus 8 display characters) is stored and returned in list
  views; the SHA-256 digest is the lookup key; plaintext exists once.
- The key row names `(tenant_id, account_id)` and no Bot. The prefix is the
  dispatch token at the HTTP edge: `keel_bot_` never enters the account table
  and `keel_svc_` never enters the bot table.
- Authentication checks, in order: shape → live row by hash → row tenant equals
  the serving tenant → account exists and is enabled → account kind is
  `service`. Any miss is the same 401.
- The principal is `Kind=service`, `BotID=""`, `IsSuperAdmin=false`. The access
  bridge therefore skips Bot Harness narrowing and materializes the account's
  direct + group grants. This is the smallest change to the principal model:
  the engine already treats `BotID == ""` as "no Bot narrowing".

## 2. Why a separate table instead of generalizing `bot_api_keys`

Chosen: **new `account_api_keys` table**.

- `bot_api_keys` encodes a real invariant in the schema: a Bot key always names
  a Bot, the Bot's Profile must name the same account, and authentication
  narrows by that Bot's Harness. Making `bot_id` nullable would weaken that
  invariant for every existing read/write and force a `kind` filter into all
  Bot-key queries.
- A separate table keeps the Bot-key path byte-for-byte compatible and lets the
  account-key insert enforce `kind = 'service'` in SQL, not only in Go.
- The hash index is unique per table. Prefix dispatch makes the plaintext
  namespace disjoint, so a global cross-table index would add nothing.
- Alpha zero compatibility permits the additive table with no backfill.

Both backends get the same shape: `tenant_id` first in the primary key, a
tenant-scoped account index, `key_hash` unique globally, `revoked_at` and
`last_used_at`. PostgreSQL applies it through `schema.sql` + RLS registration;
SQLite applies tenant schema v14.

## 3. Principal model changes and every call site

- `auth.Principal` gains `PrincipalService = "service"` and `IsService()`.
  `IsBot()` stays exactly `Kind == "bot"`.
- `cmd/keel/auth.go`: `machinePrincipal` dispatches by credential prefix. A
  service principal is a machine credential: no CSRF, no browser auth surface
  except `whoami`, no `X-Bot-ID` claim to honour (`botIDFromPath` is only a
  Bot-key check; a service principal has no Bot to mismatch).
- `accesswire.Bridge.Principal`: super-admin is granted only to a non-Bot,
  non-service human/local identity. A service principal gets
  `HarnessPermissions=nil`, `BotID=""`, and the account's grants.
- `harnessapi/tenancy.go` whoami: a service key reports `keyId`/`keyPrefix`
  like a bot key but no `bot` block.
- Audit denial/invoke writers already tolerate an empty `BotID`; no schema
  change there.
- Every code path that branches on `IsBot()` continues to mean "a Bot-bound
  credential". A service key is deliberately not one: it cannot claim a Bot's
  identity, but a service account with e.g. `bot.invoke` may still invoke a Bot
  as an account action.

## 4. API and audit

Routes and required key:

| Route | Key | Notes |
|---|---|---|
| `GET /v1/accounts/{id}/keys` | `account.manage` | metadata only |
| `POST /v1/accounts/{id}/keys` | `account.manage` | one-time plaintext |
| `DELETE /v1/accounts/{id}/keys/{keyId}` | `account.manage` | idempotent |

The handlers resolve the account in the caller's tenant, require
`kind=service`, refuse a disabled account for issuance, and return 404 for a key
that belongs to another account (same shape as the Bot-key path). They also
require a **human browser session**: a Bot key or service key is refused with
403 `human_session_required` even when `account.manage` and a tenant scope are
held. Permission is necessary, not sufficient, because a machine credential
could otherwise mint a credential outside its own Harness/account narrowing. The access
gate's tenant boundary is the `account.manage` key; the handler adds the target
account check.

`auth_events` kinds: `account_key.issued` and `account_key.revoked`. Detail:
`key_id`, `key_prefix`, `label`, `action`, target `account_id`; never plaintext
or hash.

## 5. Atomic create-with-key

`POST /v1/accounts` with `kind=service` + `issueKey=true` calls one store method
that, in one transaction:

1. inserts the account row;
2. inserts the `account_api_keys` row (selecting only a `service` account);
3. writes `account.created` and `account_key.issued`; when the actor is a
   super admin it also writes the `superadmin.action` row here.

The handler mints the plaintext before the transaction, so the response can
return it after commit. A duplicate username, failed insert or audit write rolls
everything back; retrying the request with the same username is safe. No
compensating delete is needed because there is no cross-transaction side effect.

Standalone `POST .../keys` writes the key and its audit event in one store
transaction too, so a successful issue cannot lose its audit row.

`issueKey` is refused for `human` and `bot` kinds: a human uses a password and a
bot-kind identity only gets a Bot-bound key through its Bot.

## 6. UI flow

### New account dialog

- 用户: unchanged (temporary password).
- 服务: `createAccount({ kind:"service", issueKey:true })`; the success face
  shows `keel_svc_...` once, with copy and "closing loses it" guidance, plus
  "查看账号".
- 精灵: calls `createBot` with inline `account` + `persona` and a chosen
  default model (the Bot must be runnable), then `issueBotKey`. The success face
  shows the `keel_bot_...` key. If key issuance fails, the face says the Bot was
  created but no key was issued and offers "重新签发"; this is the explicit
  compensation path for the two-call flow.
- Success text never claims a credential exists when it does not.

### Account detail

The 安全 section adds a service-key panel for `kind=service`:
issue (label optional), list (prefix/label/created/last used/revoked), revoke,
and the five states. Human accounts show no key surface; bot-kind accounts
point to the Bot page. Keys are loaded on detail open and refreshed after
issue/revoke. The plaintext only exists in the issue dialog and is cleared when
it closes.

## 7. Rotation and lifecycle

- Rotate = issue a new key and revoke the old one; both operations are
  independent and immediate.
- Disabling the account makes every key 401 without a per-key revoke.
- Deleting the account cascades its key rows (`ON DELETE CASCADE`).
- `last_used_at` is monotonic (never moves backwards) and is best-effort; a
  failure to touch does not fail authentication.

## 8. Tests

- Store (SQLite always; PostgreSQL when `KEEL_TEST_DSN` is set): create/lookup/
  revoke/cross-tenant/disabled/duplicate hash, non-service rejection, atomic
  create-with-key rollback.
- Auth: `keel_svc_` success with no BotID and `IsSuperAdmin=false`; revoked,
  disabled, tenant mismatch and non-service 401; `keel_bot_` regression.
- HarnessAPI: issue/list/revoke permissions, one-time plaintext only on create,
  bot-kind refusal, audit rows.
- TUI: service success face shows key; closing loses it; account page lists and
  revokes; sprite creates a Bot and returns a bot key.
- `go test -tags sqlite ./internal/store ./internal/auth ./internal/harnessapi
  ./cmd/keel`, `nsh check`, targeted `nsh test --target tui`.

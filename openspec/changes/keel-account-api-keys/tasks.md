# Tasks: keel-account-api-keys

## 1. Store

- [x] 1.1 Add `account_api_keys` to PostgreSQL `internal/store/schema.sql`:
      tenant/account binding, 32-byte hash check, unique hash, revoked and
      last-used columns, account FK with cascade; register the table in
      `rlsTenantTables` and the identity table catalog.
      Evidence: `go test -tags sqlite ./internal/store -run
      TestIdentitySchemaMigratesWithRLS` (PG when `KEEL_TEST_DSN` is set);
      SQLite schema test sees the table.
- [x] 1.2 Add SQLite tenant schema v14 with the same table and indexes; add it
      to the adapter's required table list.
      Evidence: `internal/store/sqliteadapter` schema test green; a fresh
      tenant file has `account_api_keys`.
- [x] 1.3 Implement `AccountAPIKey` store methods: create (service-only SQL
      predicate), lookup by global hash, get, list by account, revoke
      (idempotent), touch (monotonic), plus an audited create and an audited
      revoke inside one transaction.
      Evidence: `go test -tags sqlite ./internal/store -run
      TestAccountAPIKeys`.
- [x] 1.4 Implement `CreateAccountWithAPIKeyAudited`: account + key +
      `account.created` + `account_key.issued` in one transaction; rollback on
      duplicate username, non-service kind or bad key material.
      Evidence: SQLite atomic rollback test (success, duplicate, invalid kind).
- [x] 1.5 PostgreSQL parity for every new method; SQLite dispatch interface
      updated.
      Evidence: PG test runs when `KEEL_TEST_DSN` is available; interface
      compile check via `go test -tags sqlite ./internal/store`.

## 2. Authentication

- [x] 2.1 Add `keel_svc_` mint/hash/looks-like helpers and
      `PrincipalService`/`IsService()`; keep `keel_bot_` helpers unchanged.
      Evidence: `go test ./internal/auth -run TestMintServiceKey`.
- [x] 2.2 Implement `AuthenticateServiceKey`: live key, tenant match, enabled
      service account, no BotID, `IsSuperAdmin=false`, monotonic last-used.
      Evidence: SQLite auth test with success/revoked/disabled/tenant mismatch/
      bot-account refusal.
- [x] 2.3 Dispatch machine credentials by prefix in `cmd/keel/auth.go`;
      service keys skip CSRF and the browser auth surface except `whoami`, and
      never claim a Bot identity.
      Evidence: `go test ./cmd/keel` auth middleware tests.

## 3. API and authorization

- [x] 3.1 Add the three account-key routes to the access gate matrix and the
      identity endpoint catalog under `account.manage`.
- [x] 3.2 Implement issue/list/revoke handlers with tenant/account checks,
      service-kind enforcement, one-time plaintext and metadata-only lists.
- [x] 3.3 Extend `POST /v1/accounts` with `issueKey` for `service` and the
      atomic create-with-key response; refuse `issueKey` for human/bot kinds.
- [x] 3.4 Audit issue/revoke with actor, target account, key id and prefix;
      no plaintext or hash in `auth_events`.
      Evidence: harnessapi tests assert the audit rows and the refusal paths.
- [x] 3.5 Bridge: service principals get no super-admin shortcut and no Bot
      Harness narrowing; add `AuditAccountKey`.

## 4. Web data layer

- [x] 4.1 Add `AccountKeyView`, `IssuedAccountKeyView`, `CreateAccountResult`
      types and parsers; extend `CreateAccountInput` with `issueKey`.
- [x] 4.2 Extend `IdentityApi`, `KeelHttp`, the fixture transport and
      `identityAccess` with create-with-key, list/issue/revoke account keys and
      the five-state signals.
- [x] 4.3 Fixture: service account creation issues a `keel_svc_...` key;
      bot-kind accounts cannot use the account-key route; sprite create + bot
      key mirror the server.

## 5. Web UI

- [x] 5.1 服务 success face shows the one-time key with copy/save guidance;
      closing loses it and the account page can re-issue.
- [x] 5.2 精灵 path creates a real Bot (inline account + persona + model) and
      issues a Bot key; failure after Bot creation offers re-issue and never
      claims a working credential.
- [x] 5.3 Account 安全 section gains the service-key panel: issue, list,
      revoke, loading/empty/error/permission/success, i18n en + zh-CN.
- [x] 5.4 Bot-kind accounts point to the Bot key page; human accounts show no
      key surface.

## 6. Tests and evidence

- [x] 6.1 Go: `go test -tags sqlite ./internal/store ./internal/auth
      ./internal/harnessapi ./cmd/keel` green.
- [x] 6.2 TUI: service account creation shows `keel_svc_`, close loses it,
      account page lists/revokes; sprite creation yields a Bot and `keel_bot_`.
- [x] 6.3 `nsh check` and targeted TUI suites green.
- [x] 6.4 PostgreSQL tests recorded as run/skipped with the environment fact.

## 7. Documentation

- [x] 7.1 `docs/HARNESS.md`: key format, permissions, lifecycle, rotation,
      audit, UI, Alpha zero compatibility.

## Evidence log

- Go (SQLite build, full requested set): `go test -tags sqlite ./internal/store
  ./internal/auth ./internal/harnessapi ./cmd/keel` → all ok.
- Go (PostgreSQL, temp database `keel_account_keys_test`):
  `KEEL_TEST_DSN=postgres://localhost:5432/keel_account_keys_test?sslmode=disable
  go test ./internal/store ./internal/harnessapi ./internal/accesswire ./cmd/keel`
  → all ok; `TestIdentityRLSIsolatesTenants` also green with the new table.
- Store SQLite: `TestSQLiteAccountAPIKeys`, `TestSQLiteAccountAPIKeyAudit`,
  `TestSQLiteCreateAccountWithAPIKeyIsAtomic`,
  `TestSQLiteAccountKeyDetailNeverStoresPlaintext` — pass.
- Store PostgreSQL: `TestAccountAPIKeysStore`,
  `TestCreateAccountWithAPIKeyIsAtomicPG` — pass.
- Auth: `TestMintServiceKeyFormat`, `TestLooksLikeServiceKeyRejectsForeignShapes`,
  `TestSQLiteServiceKeyAuthentication`, `TestSQLiteServiceKeyTenantAndKindBoundaries`,
  `TestSQLiteServiceAccountCannotPasswordLogin` — pass; the existing
  `TestSQLiteBootstrapAndBotKeyAuthentication` regression stays green.
- Edge: `TestServiceKeyEdgeBehaviour` proves service key acceptance, no Bot,
  whoami metadata, browser-auth refusal and `X-Bot-ID` refusal.
- Store: `TestSQLiteSuperAdminCreateWithKeyAuditIsAtomic` proves a failed
  super-admin audit rolls account and key back; the plugin approval suite adds
  a service-key 403.
- HarnessAPI: `TestAccountKeysHTTPSurface` — pass (issue/list/revoke,
  `account.manage`, bot/human refusal, `issueKey` refusal, audit rows, one-time
  plaintext). `TestAccountKeyManagementRejectsMachinePrincipals` proves Bot and
  service keys holding `account.manage` get 403 `human_session_required`.
  `TestInlineBotCreateDefaultsHarnessAndCreatorCanIssueKey` proves a real HTTP
  inline create without `harness` succeeds and the non-super-admin creator can
  read and issue the first key. `TestSuperAdminCreateWithKeyAuditsInTransaction`
  proves the super-admin row rides the same transaction.
- Bridge: `TestBridgeResolvesPrincipalAndNarrowsByHarness` covers the service
  principal (no Bot, no Harness narrowing, no super-admin).
- Web: `nsh check` exit 0; `nsh test src/data/identity.test.ts` 10/10,
  `fixture-identity.test.ts` 4/4, `http.identity.test.ts` 11/11,
  `identity-access.test.ts` 3/3.
- TUI: `books.tui.test.tsx` 31/31 (service key success/close/reissue/revoke,
  real-Bot sprite key, plus the identity P1 snapshot/grant-gate tests);
  `bots-teams.tui.test.tsx` 29/29 (identity P1 four-key gate and structured
  error tests included).
- Known gap: no browser-host screenshots were run in this worktree; the TUI
  text assertions are the recorded UI evidence, matching the identity change's
  own testing style.

## 8. Independent review fixes

- [x] P0-1 Account-key list/issue/revoke and `createAccount`'s `issueKey`
      branch require a human browser session. Bot and service keys get 403
      `human_session_required` even with `account.manage`.
      Evidence: `TestAccountKeyManagementRejectsMachinePrincipals` (bot and
      service principals, all four routes).
- [x] P1-1 `POST /v1/bots` defaults a missing Harness to `{}`; real-HTTP create
      without `harness` succeeds.
      Evidence: `TestInlineBotCreateDefaultsHarnessAndCreatorCanIssueKey`.
- [x] P1-2 Inline Bot creation adds the creator's `bot` `owner` relation in the
      same transaction; a non-super-admin tenant admin can read/manage/issue
      the new Bot's first key.
      Evidence: same real-HTTP test (GET Bot + POST keys as Alice).
- [x] P1-3 Super-admin `account.create` audit is written inside the
      account+key transaction; a failed audit rolls both rows back.
      Evidence: `TestSuperAdminCreateWithKeyAuditsInTransaction`,
      `TestSQLiteSuperAdminCreateWithKeyAuditIsAtomic`.
- [x] P1-4 Plugin lifecycle approval rejects every machine credential, not only
      Bot keys.
      Evidence: `TestPluginApprovalServiceKeyCannotAnswer` and the existing bot
      test.
- [x] P2 Service accounts are key-only: password login/change/reset (HTTP and
      `keel admin reset`) and password-bearing creation are refused.
- [x] P2 Account switch clears key metadata/plaintext; closing the create
      success face clears its plaintext immediately.
- [x] P2 Records page maps `account_key.*` to account events; en locale has no
      Chinese text; fixture Bot keys use `keel_bot_` and validate the
      account/profile chain.
- [x] P2 Edge service-key coverage: browser surface refusal, `X-Bot-ID`
      refusal, whoami/edge principal metadata.
- [x] P2 SQLite cross-file hash precheck and single-process boundary are
      documented in `docs/HARNESS.md`.
- [x] P2 Board protocol has no machine actor kind; a service key maps to a
      person actor (documented in `docs/HARNESS.md`).

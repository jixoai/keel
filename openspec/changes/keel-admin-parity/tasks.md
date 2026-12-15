# Tasks: keel-admin-parity

> 基线 `origin/main` @ `781efebe`。无 schema 变更、无新表、无新权限键。
> 任务顺序按「先补真的缺的 → 再收紧审计发现的语义空洞 → 再补文档/门禁」。

## 1. 账号 PATCH（本 change 的主干）

- [x] 1.1 `internal/store/auth_events.go`：新增 `AuthEventAccountUpdated = "account.updated"`。
      验证：`go build ./internal/store`。
- [x] 1.2 `internal/store/identity_sqlite_dispatch.go`：在 `sqliteIdentityStore` 接口登记
      `updateAccountDisplayNameAudited(context.Context, uuid.UUID, uuid.UUID, string, uuid.UUID)`
      方法（接口只列方法集，不引入驱动类型）。
- [x] 1.3 `internal/store/bootstrap.go`：`UpdateAccountDisplayNameAudited`
      （PG 分支：一个事务内 `UPDATE accounts SET display_name` +
      `INSERT INTO auth_events (kind=account.updated, detail={username,display_name})`；
      `s.identity != nil` 时委派 SQLite）。沿用既有 `identityWriteError` /
      `nullableUUID(actor)` / 提交后返回 record 的形态。
      验证：`go build ./internal/store`。
- [x] 1.4 `internal/store/sqlite_identity.go`：`updateAccountDisplayNameAudited`
      （`withTenantWriteTx` 内 `UPDATE ... RETURNING` + `auth_events` 插入，
      `created_at = microsNow()` / `actorID` 为 `nil` 当 `uuid.Nil`）。
      验证：`go build ./internal/store`。
- [x] 1.5 `internal/harnessapi/accounts.go`：`accountUpdateRequest`（`DisplayName *string`）
      与 `updateAccount` handler：
      `identityReady` → `requireKey(account.manage)` → `pathUUID(id)` →
      `decodeBody`（`DisallowUnknownFields` 兜底未知字段）→ 缺字段即 400 →
      `GetAccount` 取现有记录（404 走 `writeStoreError`）→ 用
      `botteam.Account` 校验 `displayName`（`writeValidationError` 输出
      `fields[].code=missing_display_name`）→ `UpdateAccountDisplayNameAudited` →
      超管额外 `AuditSuperAdmin("account.rename")` → `identityChanged(accounts)` →
      `{"account": accountViewOf(record)}`。
      验证：`go build ./internal/harnessapi`。
- [x] 1.6 `internal/harnessapi/identity.go`：`s.mux.HandleFunc("PATCH /v1/accounts/{id}", s.updateAccount)`
      与 `identityEndpointCatalog` 增加
      `{Name: "PATCH /v1/accounts/{id}", RequiredKey: access.KeyAccountManage}`。
      验证：`go test ./internal/harnessapi -run TestIdentityEndpointCoverageGate`。
- [x] 1.7 `internal/accessgate/matrix.go`：在 accounts 段加
      `route(http.MethodPatch, "/v1/accounts/{id}", ModeKey, access.KeyAccountManage)`。
      验证：`go test ./internal/httpapi -run TestEveryV1RouteHasPermissionDeclaration`
      （启动门禁会在缺声明时失败，这个测试是 CI 那一半）。

## 2. Bot 凭证面的语义收紧（审计发现）

- [x] 2.1 `internal/harnessapi/bots.go` 的 `issueBotKey`：在 `archived` 检查之后、
      `MintBotKey` 之前，`GetAccount(tenantID, owner)` 并在 `DisabledAt != nil` 时返回
      409 `account_disabled`（与 `issueAccountKey`（`accounts.go:324`）同一 code 与措辞）。
      验证：新增测试里「禁用 owner 的 bot 签发 → 409 `account_disabled`」，且 `bot_api_keys`
      无新行、无 `bot_key.issued` 审计行。
- [x] 2.2 `internal/store/bot_keys.go` 新增 `RevokeBotAPIKeyAudited`（PG `FOR UPDATE`
      与 SQLite `withTenantWriteTx` 同事务：仅 `revoked_at IS NULL` 时更新并写
      `bot_key.revoked`），并在 `internal/store/identity_sqlite_dispatch.go` 登记、
      `internal/store/sqlite_identity.go` 实现；`internal/harnessapi/bots.go` 的
      `revokeBotKey` 不再预判 `RevokedAt`，校验 key 属于本 bot 后直接调用该原子方法。
      验证：重复吊销两次 → 两次 200，`auth_events` 里 `bot_key.revoked` 恰好 1 行；
      并发 DELETE → 全部 200 且审计恰好 1 行（SQLite 与 PG 各一条用例）。

## 3. 测试（PG + SQLite）

- [x] 3.1 PG（`internal/harnessapi/identity_accounts_pg_test.go`，沿用 `newIdentityEnv`）：
      新增 `TestPatchAccountDisplayName`：
      - alice（tenant-admin）改名 → 200，响应 `account.displayName` 是新值，
        `username` 不变、`kind` 不变；
      - 幂等：同一值再 PATCH → 200，终态一致，`account.updated` 恰好 2 行；
      - `limited`（无 `account.manage`）PATCH → 403 + `missing_grant`
        （`wantReason`）；
      - `env.otherAcct.ID`（另一租户）→ 404 `not_found`；
      - `uuid.Nil` → 400 `invalid_account_id`；
      - 空/纯空白 `displayName` → 400 且 `fields[].code == missing_display_name`；
      - `{"username":"x"}` → 400（未知字段）；
      - 响应与 `auth_events.detail` 不含 `password`/`passwordHash`/`token`；
      - 超管 PATCH → 额外 1 条 `superadmin.action`，detail `action == account.rename`。
      验证：`KEEL_TEST_DSN=... go test ./internal/harnessapi -run TestPatchAccountDisplayName`。
- [x] 3.2 SQLite（新文件 `internal/harnessapi/accounts_sqlite_test.go`，沿用
      `newSQLiteIdentityAPI` 形态 + `accesswire.EnsureBuiltinGroups`）：同一矩阵的
      核心子集（200、幂等、403、404、`uuid.Nil`、空值、未知字段），
      并断言 `auth_events` 与 `accounts.display_name` 在同一事务内可见（无半写）。
      验证：`go test ./internal/harnessapi -run TestPatchAccountDisplayNameSQLite`（无外部依赖）。
- [x] 3.3 Bot 凭证负向，拆两处（SQLite 必跑 / PG 需 DSN）：
      `internal/harnessapi/identity_bots_keys_sqlite_test.go` 的
      `TestBotKeysRefuseDisabledOwnerSQLite`（禁用 owner → 409 `account_disabled`、
      不落 key 行、不写 `bot_key.issued`）、
      `TestBotKeyRevokeIsIdempotentInAuditSQLite`（重复吊销 → 两次 200、
      `bot_key.revoked` 恰好 1 行、`revokedAt` 不被改写、列表无 `plaintext`/`keyHash`）、
      `TestBotKeyConcurrentRevokeWritesOneAuditSQLite`（并发 DELETE → 全部 200、
      `bot_key.revoked` 恰好 1 行）、`TestBotKeyIDEdgesSQLite`（`uuid.Nil` → 400
      `invalid_key_id`、随机 id → 404、不存在的 bot → 403 `missing_relation`）；
      `internal/harnessapi/accounts_admin_pg_test.go`
      的 `TestBotKeyCrossTenantAndDisabledOwnerPG`（另一租户的 bot → 404 `not_found`，
      真实 PG 上的禁用 owner 与顺序重复吊销）与
      `TestBotKeyConcurrentRevokeWritesOneAuditPG`（PG 并发 DELETE 只留一条审计）。
      验证：`go test ./internal/harnessapi -run 'TestBotKey'`（无 DSN 时 PG 用例 skip）。
- [x] 3.4 `go test -race -count=1 ./internal/harnessapi -run 'TestPatchAccountDisplayName|TestBotKey'`
      与 `go test -race -count=1 ./internal/store -run 'TestUpdateAccountDisplayNameAudited'`
      均通过（前者在真实 PG 上跑过，后者覆盖 SQLite 分支）。
- [x] 3.5 `internal/store/account_display_name_audited_test.go`：
      `UpdateAccountDisplayNameAudited` 的 SQLite 与 PG 各一条（trim 后改名、审计行与 actor、
      空/纯空白 → `ErrInvalid`、`uuid.Nil` 租户 → `ErrInvalid`、跨租户 → `ErrNotFound`
      且不写事件）。PG 用例走 `readyTestStore(t)`（无 `KEEL_TEST_DSN` 即 skip）。

## 4. Web 数据层（让管理端能调，不改 UI 屏）

- [x] 4.1 `web/src/data/http.ts`：`updateAccount(accountId, displayName)` →
      `PATCH /v1/accounts/{id}` `{displayName}`，返回 `parseAccount(...account)`。
      与既有 `setAccountDisabled` / `resetAccountPassword` 相邻，同一错误处理路径。
- [x] 4.2 `web/src/data/identity-api.ts` 声明可选 `updateAccount?`，
      `fixture.ts` 转发、`fixture-identity.ts` 实现（空名 → 400 `missing_display_name`，
      与 Keel 同一字段码）。验证：`nsh test --target tui` 的 `http.identity` 与
      `fixture-identity` 用例通过。

## 5. 文档与门禁

- [x] 5.1 `docs/HARNESS.md` 账号行：`GET/POST/PATCH` 覆盖 `/v1/accounts/{id}`，
      写明 PATCH 只写 `displayName`。
- [x] 5.2 `site/docs/core/agentapi.md` 与 `site/docs/zh/core/agentapi.md`：账号行补
      `PATCH /v1/accounts/{id}`（只改显示名）。
- [x] 5.3 `node site/scripts/check-citations.mjs`：先跑，有 STALE 按事实重锚再 `--update`。
      新增/移动的引用必须是「仍指向被引用行」的锚点。
- [x] 5.4 `gofmt -l .` 对本 change 改动的 Go 文件无输出；`go vet ./...` 通过。
      既有 `internal/store/sandboxes.go` 在 `origin/main` 上就未格式化（`git show
      HEAD:` 复现），不属本 change，未顺手改动。
- [x] 5.5 `go test -count=1 ./internal/harnessapi ./internal/store ./internal/accessgate
      ./internal/httpapi ./cmd/keel` 通过；PG 套件用临时 socket-only 集群（每个包一个独立
      数据库，避免共享库上的 `40P01 deadlock` 假失败）运行，跑完已 `pg_ctl stop` 并删除目录。
      无 `KEEL_TEST_DSN` 时 PG 用例报 `SKIP`（不假绿），SQLite 用例照常真跑。
- [x] 5.6 `openspec validate keel-admin-parity --strict` 通过。
- [x] 5.7 `cd web && nsh test --target tui`：目标数据的 identity/http 用例全部通过
      （整套 630+ 用例无 ✗；本机整套超出 shell 超时，分批观察到的段落全部 ✓）。

## Workflow follow-up

- 合并后归档到 `openspec/specs/identity-access/spec.md`。
- omni/BFF 仓另立 change：把 `PATCH /api/admin/accounts/:id` 与
  `GET/POST/DELETE /api/admin/bots/:id/keys` 接到本 change 的路由
  （BFF 侧两处 typed 501 可以删掉）。

# Proposal: keel-admin-parity

> 立项：2026-12-16（issue jixoai/keel#389）。基线：`origin/main` @ `781efebe`。
> Owner 裁决（2026-12-16）：管理员改账号要做；Bot 密钥「CLI 能做的 HTTP 必须能做，不一致即缺陷」。

## Why

omni 管理端（`apps/bff`）有两块写面被 typed 501 挡住，理由是「Keel 没有对应路由」：

- `PATCH /api/admin/accounts/:id`（改名）→ `handleAdminAccountUnsupported`
  （`fde2e-omni-v2/apps/bff/routes/admin.mjs:274`）；
- `GET/POST/DELETE /api/admin/bots/:id/keys`（凭证面）→ `handleAdminBotUnsupported`
  （同文件 `:368-375`），批注写着「Bot key 由 Keel TUI/CLI 的凭证面签发」。

第二条批注与事实不符：`/v1/bots/{id}/keys` 早在 `d47845f0`（2026-11-22,
"feat(api): wire accounts, permission groups, bots, team bots and bot keys to access"）
就挂到了 `internal/harnessapi`，并在 `internal/accessgate/matrix.go` 有资源级声明。
（下文引用这些路由时给出的是**本 change 合入后**的行号：`identity.go:510-512`、
`matrix.go:467-469`；change 之前分别是 508-510、463-465，因为 accounts 段插入了
PATCH 一行、identity 段插入了路由一行而各下移两行。）
第一条是真的：`PATCH /v1/accounts/{id}` 确实不存在，而 store 层 `UpdateAccountDisplayName`
（`internal/store/accounts.go:188`）从 SQLite parity 那一轮起就已在双方言实现里。

所以本 change 的真实内容是：**补账号 PATCH，并把「Bot 凭证 CLI/HTTP 对等」从传闻变成可核对的结论**。

## What Changes

- 新增 `PATCH /v1/accounts/{id}`：
  - 唯一可写字段 `displayName`（`username`/`kind`/`isSuperAdmin` 一律不可经此路由修改）；
  - 权限 `account.manage`（与 `POST /v1/accounts`、`POST /v1/accounts/{id}/disable` 同一把键，
    同为租户级 `RelationNone` 键，scope `tenant | all`）；
  - 空 `displayName`、纯空白、未知字段 → 400；`uuid.Nil` / 非 UUID → 400；
  - 回应 `{"account": accountView}`，与 `GET /v1/accounts/{id}`、`disable` 同一投影；
  - 幂等：同一 `displayName` 再 PATCH 一次仍是 200 且状态不变（写是 `UPDATE ... SET
    display_name`，不是 CAS —— 与 Bot/TeamBot 的 CAS 不同，理由见 design）；
  - 审计：非超管走 `account.updated`（`auth_events`，无敏感 detail）；超管额外一条既有
    `superadmin.action`（`account.rename`），与账号创建/禁用/重置的现有超管审计一致。
- 不新增表、不新增列、不新增权限键。SQLite 与 PostgreSQL 都走既有
  `updateAccountDisplayName` 双分支。
- Bot 凭证面：**本 change 不新增 HTTP 路由**，只做审计、收紧两处语义空洞、并补齐缺失的测试
  与文档（详见下面「差集审计」）。
- omni 侧接线不在本仓（BFF 是另一个仓），本 change 只负责让 Keel 的 HTTP 面足以支撑它。

## 差集审计：CLI/TUI 账号与 Bot 凭证子命令 vs HTTP 面

审计口径：`cmd/keel` 下所有能签发/列举/吊销凭证或改账号的子命令，逐条对照
`internal/harnessapi/*.go` 的路由与 `internal/accessgate/matrix.go` 的权限声明。

### 账号

| CLI 面 | CLI 实现 | HTTP 面 | 权限键 | 结论 |
|---|---|---|---|---|
| `keel admin bootstrap`（一次性 setup token 为首个超管） | `cmd/keel/admin.go:203`，直接写 store | 无 | — | **不适合 HTTP**（见下） |
| `keel admin reset --username`（临时密码 + 吊销全部会话 + 强制改密） | `cmd/keel/admin.go:287`，直接写 store | `POST /v1/accounts/{id}/password-reset` 已有，语义相同（`internal/store/bootstrap.go:542` 的注释逐字写明「同样是 CLI reset 语义」） | `account.credential.reset` | 已对等 |
| 无（CLI 没有改显示名） | — | **本 change 新增 `PATCH /v1/accounts/{id}`** | `account.manage` | 补 |
| 无（CLI 没有建账号/禁用） | — | `POST /v1/accounts`、`POST /v1/accounts/{id}/disable` 已有 | `account.manage` | HTTP 更全，无差集 |

**排除项（CLI 有、HTTP 故意没有）**

- `keel admin bootstrap` 与 `keel admin reset` 的**本地**形态：两者都在宿主机上以
  `--project`/`--config` 选中的存储凭据直接写库。bootstrap 的唯一意义是「部署还没有任何可用
  凭证时把第一把交出去」，它必须能在没有会话的前提下运行；一旦有 HTTP 等价物，就等于给
  「无凭证」开了一个网络入口，与 `openspec/specs/identity-access/spec.md:37`「认证可选但不得
  成为公网后门」直接冲突。`reset` 的 HTTP 版已经存在（管理员会话 + `account.credential.reset`），
  CLI 版保留为超管被锁在门外时的恢复路径 —— 两者不是差集，是两条互补的路。
- `keel admin tenant create` / `quota set` / `usage show`：租户供给与配额不在「账号」范围，
  且 `POST /v1/admin/tenants`（operator 凭证）已覆盖 create；quota 的 HTTP 面只有
  `GET /v1/quota`（租户读自己的配额），写面没有任何 readiness 要求。归入「不属本 issue 范围」，
  不在此 change 展开。

### Bot 凭证

| CLI 面 | CLI 实现 | HTTP 面 | 权限 | 结论 |
|---|---|---|---|---|
| `keel bot keys <botId>` | `cmd/keel/bot.go:566` → `GET /v1/bots/{id}/keys` | 同名路由（`internal/harnessapi/identity.go:510`） | 资源级 `bot.manage` + bot 关系（`matrix.go:467`） | 已对等 |
| `keel bot key-create <botId> [--label]` | `cmd/keel/bot.go:607` → `POST /v1/bots/{id}/keys` | 同名路由（`identity.go:511`，`matrix.go:468`） | `bot.manage` + 关系 | 已对等 |
| `keel bot key-revoke <botId> <keyId>` | `cmd/keel/bot.go:643` → `DELETE /v1/bots/{id}/keys/{keyId}` | 同名路由（`identity.go:512`，`matrix.go:469`） | `bot.manage` + 关系 | 已对等 |
| 无 | — | `GET/POST/DELETE /v1/accounts/{id}/keys`（`account.manage`，仅 `kind=service`，且要求人类会话） | `account.manage` | HTTP 更全；CLI 无对应子命令 |

**结论：Bot 凭证面 HTTP 已经与 CLI 对等**，omni 的 501 是 BFF 侧未接线，
不是 Keel 缺路由。CLI 的 `--json` 与三个 HTTP 路由共享 6 个核心字段
（`keyId`/`prefix`/`label`/`createdAt`/`revokedAt`/`lastUsedAt`，`cmd/keel/bot.go:557`）；
HTTP 投影（`internal/harnessapi/bots.go:1177`）是它的超集，额外带管理端需要的 `accountId`/`botId`。
契约按实际对等面收敛，不给 CLI 补这两个字段，理由是本 change 不改用户可见输出且 CLI 调用已由参数/上下文限定 bot。

审计同时发现三处**语义空洞**，本 change 就地收紧（都是小改，不加表）：

1. **已禁用账号的 Bot 仍可签发新 key**。`POST /v1/bots/{id}/keys` 原先只检查 `archived`
   （`bots.go:1253-1256`），不检查 owner account 的 `disabled_at`；而账号级 key 的对应路径是
   查的（`accounts.go:324-328`，`account_disabled` 409）。结果是一条「已禁用账号还能拿到
   新凭证」的裂缝。补 `account_disabled` 409（`bots.go:1261-1270`），与账号级 key 同一 code 与措辞。
2. **重复/并发吊销的幂等与审计原子性**。`revokeBotKey` 先 `GetBotAPIKey`（`bots.go:1330`），
   再校验 `key.BotID` 是否匹配（`:1336`）。原实现在 handler 里按 `RevokedAt` 短路后单独调用
   `RevokeBotAPIKey` + `AuditBotKey`：两个并发 DELETE 可各写一条 `bot_key.revoked`；若吊销成功
   而审计写失败（500），重试又短路成 200，审计永久缺失。
   改为 store 的 `RevokeBotAPIKeyAudited`（`internal/store/bot_keys.go:145`，SQLite
   `internal/store/sqlite_identity.go:1673`）：PG `FOR UPDATE`、SQLite `withTenantWriteTx`，
   锁定行后只在 `revoked_at IS NULL` 时更新并同事务写 `bot_key.revoked`；handler 不再先判，
   直接调用该原子方法（`bots.go:1344`）。并发/顺序重试测试断言审计账本只有一条记录且
   首次吊销时间不被改写。
3. **缺跨租户与 `uuid.Nil` 的负向测试**。现有 `TestBotKeysHTTPSurface`
   （`identity_bots_pg_test.go:245`）只测了「另一个 bot 的 key」与「无权账号 403」，
   没有其他租户的 bot、没有 `keys/{keyId}` 传 `uuid.Nil`。补上。

### 字段/错误码对齐

| 场景 | 错误码 | HTTP 状态 | 来源 |
|---|---|---|---|
| 缺 `displayName` / 纯空白 | `invalid_request`（+ `fields[].code=missing_display_name`） | 400 | 新增，与 `POST /v1/accounts` 的 `writeValidationError` 同形 |
| 未知字段（如 `username`）| `invalid_request` | 400 | `decodeBody` 的 `DisallowUnknownFields` |
| 路径 id 非 UUID / `uuid.Nil` | `invalid_account_id` | 400 | 既有 `pathUUID` |
| 账号不在本租户 | `not_found` | 404 | 既有 `writeStoreError`（`ErrNotFound`） |
| 缺 `account.manage` | `denied` + `missing_grant` | 403 | 既有 `requireKey` |
| 未装配 identity | — | 503 | 既有 `identityReady` |
| Bot key 目标 bot 已归档 | `bot_archived` | 409 | 既有 |
| Bot key 目标账号已禁用 | `account_disabled` | 409 | **新增** |
| Bot key 绑到非 owner 账号 | `key_account_mismatch` | 403 | 既有 |
| `keyId` 非 UUID / `uuid.Nil` | `invalid_key_id` | 400 | 既有 `pathUUID` |

## Capabilities

### New Capabilities

（无。不引入新的行为域：PATCH 账号属于既有的账号写面；Bot 凭证面已存在。）

### Modified Capabilities

- `identity-access`：账号写面补齐 `PATCH /v1/accounts/{id}`（唯一可写字段、权限、错误码、
  幂等、审计）；Bot 凭证面补「禁用账号不得签发」与「吊销与审计同事务、重复/并发吊销不重复写审计」
  两条约束。

## Impact

- `internal/harnessapi/accounts.go`（新 handler `updateAccount`）
- `internal/harnessapi/identity.go`（路由、`identityEndpointCatalog`）
- `internal/harnessapi/bots.go`（`issueBotKey` 的禁用检查、`revokeBotKey` 改调原子吊销）
- `internal/accessgate/matrix.go`（PATCH 的 `ModeKey` 声明）
- `internal/store/bot_keys.go` + `internal/store/sqlite_identity.go`
  （新增 `RevokeBotAPIKeyAudited` 双侧实现）
- `internal/store/bootstrap.go` + `internal/store/sqlite_identity.go`
  （新增 `UpdateAccountDisplayNameAudited` 双侧实现，并在
  `internal/store/identity_sqlite_dispatch.go` 登记接口方法）
- `internal/store/auth_events.go`（新增 `AuthEventAccountUpdated = "account.updated"`）
- `internal/harnessapi/audit.go`（`auditKindRawKinds.account` 与 `auditObjectOf` 收进新 kind）
- `web/src/data/http.ts`（新增 `updateAccount`，供管理端改名；不改 UI 屏）
- `docs/HARNESS.md`、`site/docs/core/agentapi.md`、`site/docs/zh/core/agentapi.md`
- 不改：omni/BFF 仓、账号删除语义（仍是不硬删）、`keel admin bootstrap`/`reset` 的本地定位、
  任何 schema。

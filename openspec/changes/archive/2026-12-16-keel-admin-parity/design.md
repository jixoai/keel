# Design: keel-admin-parity

## Context

见 `proposal.md` 的差集审计。落地状态（本 change 之前）：

- `/v1/bots/{id}/keys` 三条路由已在 `internal/harnessapi/identity.go` 挂载，并在
  `internal/accessgate/matrix.go` 声明为资源级 `bot.manage` + `bot` 的 `path:id` 关系。
  也就是说 Bot 凭证面的 HTTP 对等**已经成立**；omni 的 501 是 BFF 侧还没接线
  （`handleAdminBotUnsupported` 的批注「由 Keel TUI/CLI 的凭证面签发」是基于旧事实的误判）。
- `PATCH /v1/accounts/{id}` 不存在。`internal/store/accounts.go` 的
  `UpdateAccountDisplayName` 在 PG 分支和 SQLite 分派
  （`internal/store/sqlite_identity.go` 的 `updateAccountDisplayName`）都已实现，
  但从 `POST /v1/accounts` 起就没有任何路由使用它 —— 一个已实现但不可达的 store 方法。
- 账号写面的既有形态：`POST /v1/accounts`（`account.manage`）、
  `POST /v1/accounts/{id}/disable`（`account.manage`）、
  `POST /v1/accounts/{id}/password-reset`（`account.credential.reset`）。
  三者都是 `requireKey`（租户级 `RelationNone` 键），不是 `requireResource`
  —— 账号不是关系元组的主体类型，`access.Resource` 里没有 `account` 的 relation。
- 审计：账号生命周期写走 `auth_events`（`account.created`/`account.disabled`/
  `account.enabled`/`password.reset`），在 store 事务里与行变更一起提交；超管动作**额外**写一条
  `superadmin.action`（`accesswire.Bridge.AuditSuperAdmin`），在 HTTP handler 里、
  主写成功之后。这条「store 内审计 + handler 超管审计」的分工是本 change 要延续的既有形态。

## Goals / Non-Goals

- Goal：`PATCH /v1/accounts/{id}` 只写 `displayName`，权限、错误码、审计、幂等与既有账号写面对齐。
- Goal：把审计发现的两处 Bot 凭证语义空洞收紧，并补上缺失的负向测试。
- Goal：双方言（PG/SQLite）同一条 store 路径，无 schema 变更。
- Non-goal：账号删除（`DELETE /v1/accounts/{id}` 仍是 501/无路由；停用是唯一停机面）。
- Non-goal：`username`、`kind`、`isSuperAdmin` 经 PATCH 写入 —— 三者都是身份事实，
  用户名还有租户内唯一性约束，改名会让已发出的审计行、Bot 用户名引用和登录名错位。
- Non-goal：给 `keel admin bootstrap`/`reset` 加 HTTP 形态（见 proposal 排除项）。
- Non-goal：BFF/BFF 测试（另一个仓）。

## Decisions

### 1. 只接受 `displayName`，且用一个专用请求体

```go
type accountUpdateRequest struct {
    DisplayName *string `json:"displayName"`
}
```

`*string` 而不是 `string`，是为了把「字段缺席」和「显式传空」分开：缺席 → 400
（不是 200 的空操作），显式空/纯空白 → 400（`display_name` 在 PG schema 里是
`text NOT NULL`，空名会让账号在 UI 上无法辨认）。未知字段由 `decodeBody` 的
`DisallowUnknownFields` 兜底成 400 —— 这正是 `username`/`kind`/`isSuperAdmin`
进不来的机制，不需要在 handler 里再写一遍白名单。

### 2. 校验用 `botteam.Account.Validate()`，不手写

`POST /v1/accounts` 已经在做这件事（`internal/harnessapi/accounts.go` 的 `createAccount`
在写库前构造 `botteam.Account` 并 `Validate()`），沿用它可以保证
`displayName` 的空值码是 `missing_display_name`，与创建路径逐字一致。PATCH 的差别只是
不校验 `accountId`/`username`/`kind`（那三项不参与写入），所以构造 domain 对象时从现有记录填充。

**注意 `Validate()` 对 `displayName` 只有一条规则：非空**（`internal/botteam/validate.go:214`）。
128 字符上限与控制字符/空格规则只作用于 `username`（同文件 `:207-213`）。
所以 PATCH 不做长度拒绝 —— 加上它会与创建路径不一致（创建允许长名，改名却拒绝），
那才是需要解释的行为差异。空/纯空白经 `Normalized()` 的 `TrimSpace` 后由同一条
`missing_display_name` 覆盖。

### 3. 权限键 = `account.manage`，不是新键

改显示名是普通账号编辑（`KeyAccountManage` 的 display name 就是 "Manage accounts"，
risk `high`），不是 `account.credential.reset`（risk `critical`，只给密码重置）也不是
`account.permission.grant`（只给组/授权）。给它单独开一把键会把「能不能改显示名」
从「能不能管账号」里拆出来，管理端要多授一次权，收益为零。

### 4. 不用 CAS（`expectedUpdatedAt`），与 Bot/TeamBot 的 PATCH 不同

Bot/TeamBot 的 PATCH 是 CAS，因为它们的写入会**替换整个 Harness/Roster 文档**：
两个并发编辑器各自只改一半，后写的会把前一半吞掉。账号 PATCH 只写一个标量字段，
两次并发 PATCH 的结果与顺序无关（后写者赢，且两者写的都是用户看见的那个值）。
加一个 CAS 参数会让管理端每次改名都得先 GET 一次拿 `updatedAt`，换不来任何正确性。
幂等因此是自然的：同一 `displayName` 重复 PATCH 走同一条 `UPDATE`，响应相同。

### 5. 审计：事务内 `account.updated` + handler 内超管动作

新增 `AuthEventAccountUpdated = "account.updated"`，在 store 事务里与
`UPDATE accounts SET display_name` 一起提交（新方法
`UpdateAccountDisplayNameAudited`，PG 与 SQLite 双侧实现，经
`identity_sqlite_dispatch.go` 分派）。detail 只放 `username` 与新 `display_name`
—— 两者都是非敏感事实，且是审计页要显示的（`auditObjectOf` 已把
`account.*` 一律映射到「账号」对象，这里只需把新 kind 收进 switch）。

超管再写一条既有的 `superadmin.action`（action `account.rename`），
与 `account.create`/`account.disable`/`account.password_reset` 的现有超管审计同形。
两条审计的分工不变：事务内那条是「发生了什么」，超管那条是「谁以部署级身份做了什么」。

### 6. Bot 凭证面：收紧两处，不加路由

**(a) 禁用账号不得签发。** `issueBotKey` 已有 `BotOwnerAccount` 的 owner 与 `archived`
两个事实，但没有 owner 的 `disabled_at`。补一次 `GetAccount` 并复用账号级 key 的
`account_disabled` 409 —— 同一语义、同一 code，管理端不需要两套错误处理。
位置在 `archived` 检查之后、mint 之前（mint 之后拒绝会浪费一次随机数与一次
可能的审计往返）。

**(b) 吊销幂等且与审计原子。** `RevokeBotAPIKey` 本身幂等（
`internal/store/bot_keys.go` 的注释与 `COALESCE(revoked_at, now())` 都在说这件事），
但 handler 原先在 `GetBotAPIKey` 读到 `RevokedAt != nil` 时短路、否则先
`RevokeBotAPIKey` 再单独 `AuditBotKey`：两个并发 DELETE 可各写一条 `bot_key.revoked`，
而吊销成功、审计失败（500）后的重试会短路成 200，让审计永久缺失。
改为 store 的原子方法 `RevokeBotAPIKeyAudited`：PG 在事务里
`SELECT ... FOR UPDATE`，SQLite 在 `withTenantWriteTx` 内读行；
仅当 `revoked_at IS NULL` 时 `UPDATE ... RETURNING` 并同事务插入 `bot_key.revoked`。
handler 不再先判，直接调用该方法（`GetBotAPIKey` 只留作校验 key 属于本 bot）。
失败时整个事务回滚，下一次重试同时完成吊销与审计；并发/顺序重试都只留一条审计。

「谁是第一个吊销者」的信息因此保留在账本里，而「重试了几次」不进账本 —— 这是审计账本
应有的语义。

### 7. 测试矩阵

| 维度 | 覆盖方式 |
|---|---|
| 缺权限 403 | `identityEnv` 的 `limited` 账号（无 `account.manage`）PATCH → 403 `missing_grant` |
| 跨租户 404 | 用 `env.otherAcct.ID` 作为路径 id，本租户管理员 PATCH → 404（`ErrNotFound`，与「不存在」不可区分） |
| `uuid.Nil` 400 | 路径 `/v1/accounts/00000000-0000-0000-0000-000000000000` → 400 `invalid_account_id`（`pathUUID` 显式拒绝 Nil） |
| 幂等 | 同一个 `displayName` PATCH 两次，两次 200、`updatedAt` 单调、`auth_events` 恰好 2 行（每次一条 `account.updated`），账号终态一致 |
| 校验失败 400 | 空、纯空白、未知字段（`{"username":"x"}`）各一例 |
| 脱敏 | 响应体不含 `passwordHash`/`password_hash`；`auth_events` 的 detail 不含密码或 token；PATCH 不产生任何新凭证 |
| Bot 密钥明文只出现一次 | issue 响应有 `plaintext`；随后 GET 列表无 `plaintext`、无 `keyHash` |
| 审计摘要 | `account.updated` 经 `auditEventViewOf` 显示「修改账号显示名 <username>」，不是裸 kind 串 |
| 并发 | `go test -race` 覆盖新 handler 与 store 事务；并发 DELETE 同一 Bot key 只写一条 `bot_key.revoked` |
| 双方言 | PG 套件（`KEEL_TEST_DSN` 缺失即 `t.Skip`，不假绿）+ SQLite 套件（无外部依赖，必跑） |

PG 侧沿用 `newIdentityEnv`（真实 bridge、真实 store、按请求注入 principal）；
SQLite 侧沿用 `newSQLiteIdentityAPI` 形态，因为 PATCH 的正确性依赖事务内的
`updated_at` 与 `auth_events` 一起落地，SQLite 能观察到这一点而不需要 PG。

## Risks / Trade-offs

- **`updated_at` 的语义**：SQLite 的 `updateAccountDisplayName` 用 `microsNow()`，
  PG 用 `now()`。同一毫秒内的两次 PATCH 在 SQLite 上 `updated_at` 可能相等，
  「幂等」测试不能断言 `updatedAt` 严格递增，只能断言终态与审计行数。已按此写测试。
- **重复吊销返回 200 而非 409**：客户端无法区分「我刚吊销的」和「早就吊销的」。
  这是刻意的：吊销的目标状态是「不再可用」，而它已达成；返回 409 只会让重试逻辑
  多一个必须特殊处理的分支。审计行数的差异就是真实的操作者差异。
- **不给 `username` 改名**：如果将来要支持，那是一个独立的、需要处理唯一性与历史的
  change，不是 PATCH 加一个字段。

## Migration

无 schema 变更、无数据迁移、无开关。`PATCH /v1/accounts/{id}` 是新路由，
旧客户端不受影响；`account.updated` 是新 kind，审计页的 `auditKindRawKinds.account`
收进它，`auditKindView` 的前缀匹配（`strings.HasPrefix(raw, "account.")`）本来就会
把它归到 `account` 桶，所以没有客户端需要同时升级。

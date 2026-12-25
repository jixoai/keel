# identity-access Delta

> Change `keel-admin-parity`（issue #389）。基线 `origin/main` @ `781efebe`。
> 只改账号写面的一条新增能力，以及 Bot 凭证面两条既有约束的显式化；
> 不新增权限键、不新增身份类型、不改 schema。

## ADDED Requirements

### Requirement: 账号显示名可经 HTTP 修改

系统 MUST 提供 `PATCH /v1/accounts/{id}`，且它 MUST 是唯一可经 HTTP 修改账号显示名的入口。
请求体 MUST 只接受 `displayName` 一个字段；`username`、`kind`、`isSuperAdmin` MUST NOT
经该路由写入，未知字段 MUST 返回 400 而不是被忽略。写入 MUST 走 `account.manage`
（与 `POST /v1/accounts`、`POST /v1/accounts/{id}/disable` 同一权限键），
MUST NOT 要求新的权限键。扩展 MUST 同时适用于 PostgreSQL 与 SQLite 后端，且不引入 schema 变更。

#### Scenario: 管理员改显示名

- **GIVEN** 账号 A 属于租户 T，调用者持有 T 的 `account.manage`
- **WHEN** 调用者 `PATCH /v1/accounts/{A}` 发送 `{"displayName":"Owner Two"}`
- **THEN** 返回 200，`account.displayName` 为 `Owner Two`
- **AND** `account.username`、`account.kind` 与调用前一致
- **AND** `auth_events` 新增一条 `account.updated`，detail 含 `username` 与新 `displayName`

#### Scenario: 缺权限被拒

- **GIVEN** 调用者在本租户没有任何 `account.manage` 授予
- **WHEN** 调用者 `PATCH /v1/accounts/{A}`
- **THEN** 返回 403，`reason` 为 `missing_grant`（不是 404，也不泄露账号是否存在）

#### Scenario: 跨租户与非法 id 被拒

- **WHEN** 调用者用一个属于另一租户的账号 id `PATCH`
- **THEN** 返回 404 `not_found`，与本租户不存在的账号同一响应
- **WHEN** 路径 id 是 `00000000-0000-0000-0000-000000000000` 或非 UUID
- **THEN** 返回 400 `invalid_account_id`

### Requirement: 账号显示名的校验与响应投影

显示名 MUST 非空：字段缺席、空串或纯空白一律 400，字段错误码 MUST 与
`POST /v1/accounts` 的创建路径一致（`missing_display_name`）。PATCH MUST NOT 对显示名施加
`username` 的长度与控制字符规则 —— 创建路径不施加，改名施加会让同一份数据「建得成、改不成」。

响应 MUST 是既有的账号投影
（`{"account": {accountId, username, displayName, kind, isSuperAdmin, disabledAt,
createdAt, updatedAt}}`），MUST NOT 携带密码哈希、盐、会话或任何凭证。

#### Scenario: 空值与未知字段被拒

- **WHEN** 请求体是 `{}`、`{"displayName":""}`、`{"displayName":"   "}` 或 `{"username":"x"}`
- **THEN** 均返回 400
- **AND** 空值用例带 `fields[].code == missing_display_name`
- **AND** 账号行的 `display_name` 保持原值

#### Scenario: 显示名不受 username 的长度规则约束

- **WHEN** 管理员先对一个 200 字符的显示名 `POST /v1/accounts`（成功），再 `PATCH` 同一值
- **THEN** 两次都成功
- **AND** 长度与控制字符限制只作用于 `username`

#### Scenario: 响应投影不含凭证

- **WHEN** 任何一次成功的 PATCH 返回
- **THEN** 响应体不含 `passwordHash`、`password_hash`、`salt`、`token` 或会话字段
- **AND** 账号投影的键集合与 `GET /v1/accounts/{id}` 的 `account` 对象一致

### Requirement: 账号显示名写入幂等且无 CAS 前态

写入 MUST 幂等：同一 `displayName` 重复 PATCH MUST 每次都返回 200 且账号终态一致；
它 MUST NOT 要求 compare-and-swap 的前态参数（显示名是标量，并发写入的结果与顺序无关）。

#### Scenario: 同一值重复提交是幂等的
- **GIVEN** 账号 A 的显示名已经是 `Owner Two`
- **WHEN** 同一调用者再次 `PATCH` 同一 `{"displayName":"Owner Two"}`
- **THEN** 返回 200 且账号终态不变
- **AND** 每次调用各产生一条 `account.updated`（审计记录操作次数，不是状态差异）

### Requirement: 账号显示名写入的审计

每次实际写入 MUST 在同一存储事务内追加一条 `account.updated` 审计事件，detail 只含
`username` 与 `displayName`，MUST NOT 含密码或凭证。调用者是超级管理员时 MUST 额外写一条
既有的 `superadmin.action`（action `account.rename`）。

#### Scenario: 响应与审计都不含凭证
- **WHEN** 任何一次成功的 PATCH 返回
- **THEN** 响应体不含 `passwordHash`、`password_hash`、`salt`、`token` 或会话字段
- **AND** 同一事务写下的 `account.updated` detail 只含 `username` 与 `displayName`

#### Scenario: 超管动作留双份证据
- **GIVEN** 调用者是部署超级管理员
- **WHEN** 它 `PATCH` 一个账号的显示名
- **THEN** 除 `account.updated` 外，另有一条 `superadmin.action`
- **AND** 该事件的 detail 标明 `action == account.rename` 与目标账号 id

## MODIFIED Requirements

### Requirement: Bot 账号使用绑定到 Bot 的 API key

Bot 账号 MUST 使用 API key 认证，MUST NOT 登录浏览器 UI。每个 key MUST 绑定到
`(account_id, bot_id)`；认证后系统 MUST 以该 Bot 的身份行动，有效权限 = 该 Account 权限
∩ Bot Harness permissions。key 明文 MUST 只在签发时返回一次，MUST NOT 落库、落日志或回读；
key MUST 可轮换、可吊销，吊销 MUST 即时生效。触发器、Webhook 与后台任务 MUST 使用 Bot key。

Bot 凭证的签发 MUST 拒绝 owner 账号已被禁用的 Bot：`POST /v1/bots/{id}/keys` MUST 在
Bot 归档之外同时检查其 owner account 的 `disabled_at`，命中时 MUST 返回 409
`account_disabled`（与账号级 `POST /v1/accounts/{id}/keys` 同一错误码），
MUST NOT 持久化 key 行、MUST NOT 写 `bot_key.issued` 审计事件。

吊销 MUST 幂等，且重复吊销 MUST NOT 追加审计：对一把已吊销的 key 再次
`DELETE /v1/bots/{id}/keys/{keyId}` MUST 返回 200 `{revoked:true}`，
MUST NOT 新增 `bot_key.revoked` 事件，MUST NOT 改写首次吊销时间。
吊销与其 `bot_key.revoked` 审计 MUST 在同一存储事务内提交：若吊销写入成功而审计写入失败，
吊销 MUST 回滚，下一次重试 MUST 同时完成二者；对同一把 key 的并发吊销 MUST 只为实际发生
状态变化的那一次写一条审计。审计账本记录的是「发生过一次吊销」，不是「客户端重试了几次」。

Bot 凭证的管理 MUST 只经 HTTP 存在：签发、列举、吊销三条路由 MUST 由 CLI/TUI 与任何
管理端共用，MUST NOT 存在只有 CLI 能执行的凭证操作。CLI 的 `--json` key 投影与 HTTP 投影
MUST 共享 6 个核心字段（`keyId`/`prefix`/`label`/`createdAt`/`revokedAt`/`lastUsedAt`），
名称与含义 MUST 一致；HTTP 投影 MUST 允许额外携带管理端字段 `accountId`/`botId`，
CLI 输出 MUST 保持既有 6 字段不变（收敛契约到实际对等面，不改用户可见输出）。

#### Scenario: Bot key 只能以绑定 Bot 身份行动
- **GIVEN** key K 绑定到 Account A 的 Bot X
- **WHEN** 用 K 调用 `/v1/bots/{id}/invoke` 且 id 是 Bot Y
- **THEN** 返回 403，K 不能冒充 Y

#### Scenario: 吊销即时生效
- **WHEN** 管理员吊销 K
- **THEN** K 的下一个请求返回 401

#### Scenario: 禁用账号的 Bot 不能拿到新凭证
- **GIVEN** Bot X 的 owner 账号 A 已被禁用
- **WHEN** 持有 `bot.manage` 的调用者 `POST /v1/bots/{X}/keys`
- **THEN** 返回 409 `account_disabled`
- **AND** 没有新增 key 行，也没有 `bot_key.issued` 事件

#### Scenario: 重复吊销只留一条审计

- **GIVEN** key K 已经被吊销一次
- **WHEN** 调用者再次 `DELETE /v1/bots/{X}/keys/{K}`
- **THEN** 返回 200，`revoked` 为 `true`
- **AND** `auth_events` 中该 key 的 `bot_key.revoked` 仍然只有一条
- **AND** K 的 `revokedAt` 是第一次吊销的时间

#### Scenario: 并发吊销只留一条审计

- **GIVEN** key K 尚未吊销
- **WHEN** 多个 `DELETE /v1/bots/{X}/keys/{K}` 并发到达
- **THEN** 每个请求都返回 200，`revoked` 为 `true`
- **AND** `auth_events` 中该 key 的 `bot_key.revoked` 只有一条
- **AND** K 的 `revokedAt` 是唯一实际执行吊销那次的时间

#### Scenario: 吊销与审计同事务

- **GIVEN** 吊销操作在同一事务内写 `bot_key.revoked`
- **WHEN** 审计写入失败使事务回滚
- **THEN** key 保持未吊销，下一次重试同时完成吊销与审计

#### Scenario: CLI 能做的 HTTP 都能做

- **WHEN** 一个管理端只有 HTTP 访问（没有宿主机 shell）
- **THEN** 它可以列出、签发、吊销 Bot 凭证
- **AND** 明文凭证只在签发响应里出现一次，列表与吊销响应都不含明文或哈希

# identity-access Specification

## Purpose
Define Keel's single identity and authorization model: Account is the login and permission
subject; Bot is a runnable AI employee owned by an Account; TeamBot is a mission and roster,
not a permission subject; Sessions belong to a Bot and therefore an Account. Permissions are
the intersection of Account grants and Bot Harness narrowing, resources use ReBAC-lite
relations, and every high-risk action and denial is auditable. The spec covers password and
Bot-key authentication, permission groups, Bots, TeamBots, session ownership/sharing,
runtime tool authorization, and the retired single-passphrase/Agent surfaces.

## Requirements

### Requirement: 账号是唯一的登录与权限主体

系统 MUST 以 Account 作为登录主体与权限主体。每个 Account MUST 属于一个 tenant；
用户名在租户内 MUST 唯一。Account MUST 支持 `human`、`bot`、`service` 三种 kind。
密码登录 MUST 使用 Argon2id 哈希与每账号随机 salt；明文密码 MUST NOT 落库、落日志或回显。
登录成功 MUST 建立服务端可吊销的会话；登出、改密、禁用账号 MUST 立即使会话失效。

#### Scenario: 账号密码登录
- **WHEN** 一个启用的账号用正确用户名与密码调用 `POST /v1/auth/login`
- **THEN** 返回 200 并设置 HttpOnly/Secure/SameSite 会话 cookie
- **AND** 响应体不包含密码哈希、盐或会话签名密钥

#### Scenario: 错误凭据不泄露账号存在性
- **WHEN** 用户名不存在或密码错误
- **THEN** 两种情况返回相同的 401 响应形状与耗时量级
- **AND** 失败写入 `auth_events`

#### Scenario: 禁用账号即时失效
- **GIVEN** 账号 A 已登录且持有有效会话
- **WHEN** 管理员禁用 A
- **THEN** A 的下一个请求返回 401
- **AND** 该账号的所有 `auth_sessions` 被标记吊销

### Requirement: 认证可选但不得成为公网后门

系统 MUST 支持 `required`、`local-only`、`off` 三种认证模式。`local-only` 与 `off` MUST 只
接受 loopback 访问；绑定非 loopback 地址且认证关闭时，进程 MUST 拒绝启动。`local-only`
下**本地入口处于 enabled 状态**（默认）时，未登录的回环请求 MUST 映射为内置
`local-admin` 超管；显式退出或切换到密码账号后本地入口 MUST 变为 disabled，此后匿名
回环请求 MUST 返回 401（登录/退出/session/本地会话入口除外），直到显式
`POST /v1/auth/local-session` 重新进入。`off` MUST 需要显式不安全开关，并保留
"匿名回环始终是 local-admin"的开发语义。任何非 loopback 请求在主体解析前 MUST 被拒绝，
MUST NOT 因伪造 `Host`、`X-Forwarded-*`、cookie 或 bearer 而获得本机管理员身份。
旧的 `KEEL_SERVE_PASSWORD` 单口令登录 MUST 删除，旧 cookie MUST 失效。

#### Scenario: 公网绑定拒绝无认证启动
- **WHEN** `keel serve` 绑定 `0.0.0.0` 且认证模式为 `local-only` 或 `off`
- **THEN** 进程启动失败并输出明确错误

#### Scenario: 旧口令不再可用
- **WHEN** 客户端用 `Authorization: Bearer <旧 KEEL_SERVE_PASSWORD>` 请求 `/v1`
- **THEN** 返回 401，不建立会话

#### Scenario: 显式退出后匿名回环不再自动成为本机管理员
- **GIVEN** `local-only` 部署已通过 `POST /v1/auth/local-session` 进入本机管理员
- **WHEN** 客户端调用 `POST /v1/auth/logout`（reason=logout）后再次匿名请求 `/v1/sessions`
- **THEN** 返回 401 `authentication_required`
- **AND** 进程重启后该状态仍然成立（不静默恢复）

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

### Requirement: 首个超级管理员通过一次性 token 创建

系统 MUST 在没有任何超级管理员时要求 bootstrap。bootstrap MUST 通过本机 CLI
`keel admin bootstrap` 生成一次性 setup token（容器可由 `KEEL_BOOTSTRAP_TOKEN` 传入），
token MUST 有短 TTL、一次性使用。浏览器 MUST 用 token 设置用户名与密码，首次登录 MUST
强制改密。忘记密码 MUST 只能通过本机 CLI 恢复，MUST NOT 提供公网重置端点。

#### Scenario: 无超管时拒绝匿名进入
- **GIVEN** 数据库没有超级管理员
- **WHEN** 客户端访问 `/v1`
- **THEN** 返回 503/401 并提示执行 bootstrap
- **AND** 不存在“第一个访问者自动成为超管”的路径

#### Scenario: setup token 一次性
- **WHEN** setup token 已被使用
- **THEN** 再次使用返回 401

### Requirement: 超级管理员是部署级全权主体

系统 MUST 支持部署级超级管理员。超级管理员 MUST 拥有全部 permission-key 与全部 scope，
MAY 跨租户操作，MUST 能管理账号、权限组、Bot 与 TeamBot。超级管理员 MUST 不可删除、
不可禁用；系统 MUST 始终保留至少一个超级管理员。超级管理员的每次跨租户操作、授权、
改密与 impersonation MUST 写入审计。普通 API MUST NOT 创建或提升超级管理员。

#### Scenario: 超管不可删除
- **WHEN** 任何请求尝试删除或禁用最后一个超级管理员
- **THEN** 返回 409/403，账号保持启用

#### Scenario: 超管操作可追溯
- **WHEN** 超级管理员读取另一个租户的会话或修改其权限
- **THEN** `auth_events` 记录操作者、目标租户、动作、时间与结果

### Requirement: 产品领域只使用 Bot 与 TeamBot

产品内部、API、CLI、UI、文档与数据库表 MUST 使用 `Bot` 与 `TeamBot`，MUST NOT 使用
`Agent` 或 `TeamAgent` 指代产品实体。Bot MUST 由 Profile、ModelKind、默认模型与 Harness
组成：Profile 提供 Account 与 Role；ModelKind 表示模型类型；默认模型给出 provider/model；
Harness 提供工具与上下文（Instruction + permissions）。运行时 MUST 允许用参数覆盖默认模型；
Session/Run 快照 MUST 记录实际解析出的模型。Role MUST 只提供身份与灵魂，MUST NOT 授予权限。
Account MUST 拥有多个 Bot；TeamBot MUST 由多个 Bot 组装，但 MUST NOT 成为权限主体。

#### Scenario: 旧词汇入口被删除
- **WHEN** 客户端请求 `/v1/agents` 或执行 `keel agent`
- **THEN** 返回 404/未知命令，不存在重定向或别名

#### Scenario: Role 不授予权限
- **GIVEN** 一个 Bot 的 Role 文本声明“可以管理密钥”
- **WHEN** 该 Bot 尝试调用密钥管理工具
- **THEN** 权限判定只看 Account 与 Harness permissions，Role 文本不产生授权

#### Scenario: 默认模型可被覆盖
- **GIVEN** Bot 的默认模型是 M1
- **WHEN** 一次调用带参数指定模型 M2
- **THEN** 本次运行使用 M2
- **AND** Session/Run 快照记录 M2

#### Scenario: TeamBot roster 由 bot.invoke 决定
- **GIVEN** TeamBot T 的 owner 没有 Bot X 的 `bot.invoke`
- **WHEN** T 尝试把 X 放进 roster 或调用 X
- **THEN** 返回 403
- **WHEN** T 的 owner 持有 X 的 `bot.invoke`
- **THEN** 允许放入 roster 并调用
- **AND** X 仍以自己的 Account/Harness 权限执行，T 不获得 X 的权限

### Requirement: 人类与 Bot 的权限对称

人类账号能做的事，Bot 账号在拥有相同 permission-key 与 scope 时 MUST 也能做。
系统 MUST NOT 定义 Bot 专属权限或人类专属权限（登录方式除外）。`grant ⊆ own` MUST 对
人类账号与 Bot 账号同样生效。一个拥有 `bot.create`、`team_bot.manage`、`permission.manage`
等 key 的 Bot MUST 能创建 Bot、创建 TeamBot、配置权限组并启动团队，不需要任何 Bot 专属
代码路径。

#### Scenario: 管家 Bot 创建并启动团队
- **GIVEN** 管家 Bot 的账号持有 `bot.create`、`team_bot.manage`、`permission.manage`
- **WHEN** 用户要求它组建一个团队
- **THEN** 它创建成员 Bot、创建带 Mission/Roster 的 TeamBot、在 `grant ⊆ own` 内配置权限
- **AND** 它启动团队，成员 Bot 各以自己的 Account/Harness 权限工作
- **AND** 全过程写入审计，运行 DAG 可查询

### Requirement: permission-key 是功能的唯一权限词汇

系统 MUST 维护一份代码内唯一的 permission-key registry。每个 HTTP 路由、工具、CLI 子命令
与 UI 动作 MUST 声明其所需 permission-key。CI MUST 枚举这些入口并拒绝缺失或未知 key。
permission-key MUST 采用 `domain.action` 命名；scope MUST 独立建模为
`own | team | tenant | all`，MUST NOT 烘进 key 名。高危域（secret/plugin/account/permission）
MAY 使用更细的 key。

#### Scenario: 未登记 key 的路由使 CI 失败
- **WHEN** 新增一条 `/v1` 路由但没有声明 required permission-key
- **THEN** 权限覆盖率测试失败并指出该路由

#### Scenario: 未知 key 使启动失败
- **WHEN** 账号或权限组引用 registry 中不存在的 key
- **THEN** 写入被拒绝，进程启动时配置校验失败

### Requirement: 权限只做加法

有效权限 MUST 是账号直接 grant 与所有权限组 grant 的并集；同一 key 的多个 scope MUST 取
最大 scope（`own < team < tenant < all`）。系统 MUST NOT 支持显式 deny，MUST NOT 支持权限组
嵌套。授予者 MUST 只能授出自己持有的 `(key, scope)`；超级管理员除外。
**scope 是授权/委托的广度，不是资源可见性的替代品**：任何资源级 key 的单资源判定 MUST
同时满足 key 与关系元组；scope 为 `tenant`/`all` 也不能替代 relation。列表/聚合端点 MUST
使用引擎提供的可见性过滤器，MUST NOT 在 handler 里用 scope 跳过关系。

#### Scenario: 多组取并集（tenant 级 key）
- **GIVEN** 账号 A 属于组 G1（`account.read` + tenant）与 G2（`account.read` + all）
- **WHEN** A 读取账号目录
- **THEN** 允许，且有效 scope 为并集最大者 `all`

#### Scenario: 资源 key 的 tenant scope 不替代关系
- **GIVEN** 账号 A 持有 `session.read` + tenant
- **AND** 会话 S 属于账号 B，A 与 S 没有 viewer/editor/owner 关系
- **WHEN** A 读取 S
- **THEN** 返回 403；scope 不替代 relation

#### Scenario: 授予不得超过自己
- **GIVEN** 账号 A 只有 `session.read` + own
- **WHEN** A 尝试给账号 B 授予 `secret.read` 或 `session.read` + tenant
- **THEN** 返回 403，grant 不写入

### Requirement: 资源访问由关系元组判定

系统 MUST 用通用关系元组判定资源级访问：
`(resource_type, resource_id, relation, subject_type, subject_id)`。关系词表 MUST 固定为
`owner / team_member / viewer / editor`，MUST NOT 递归重写。动作权限与资源关系 MUST 同时
满足；handler MUST NOT 手写 owner/team 判断。资源创建时 MUST 自动写入创建者的 `owner` 关系。

#### Scenario: 有 key 但无关系仍拒绝
- **GIVEN** 账号 A 持有 `session.read` + tenant
- **AND** 会话 S 属于账号 B，且 A 与 S 没有 viewer/editor/owner 关系
- **WHEN** A 读取 S
- **THEN** 返回 403

#### Scenario: 显式分享后可读
- **WHEN** S 的 owner 给 A 写入 `viewer` 关系
- **THEN** A 读取 S 成功；A 仍不能写入，除非另有 `editor`

### Requirement: Session 属于 Bot，Bot 属于 Account

每个 Session MUST 属于且只属于一个 Bot；每个 Bot MUST 属于且只属于一个 Account。
Session MUST 记录 `bot_id`、所属 `account_id` 与 `created_by_account_id`。默认可见性 MUST
只授予 Bot 的 Account；跨账号共享 MUST 通过显式关系元组。删除 Bot MUST NOT 删除已有
Session；Bot 归档后 MUST 拒绝新 Session。

#### Scenario: 默认私有
- **GIVEN** 账号 A 的 Bot 创建 Session S
- **WHEN** 同租户账号 B（无关系）读取 S
- **THEN** 返回 403

#### Scenario: 共享后撤销
- **GIVEN** A 给 B 写入 S 的 `viewer` 关系
- **WHEN** A 撤销该关系后 B 再次读取 S
- **THEN** 返回 403

### Requirement: 调用 Bot 是能力授权

调用 Bot MUST 需要 `bot.invoke`，按 Bot 或关系授予。通过授权后，被调用 Bot MUST 以自己的
`Account 权限 ∩ Harness permissions` 执行，MUST NOT 与调用者权限求交集，也 MUST NOT 沿
调用链收窄。`bot.invoke` MUST 被视为高危权限：授予、撤销与每次调用（调用者、被调用 Bot、
结果状态）MUST 审计。超级管理员权限 MUST NOT 委托给 Bot。无人值守运行（定时、Webhook、
后台任务）MUST 以 Bot 账号权限运行；创建绑定与触发器 MUST 受 `grant ⊆ own` 约束。

#### Scenario: 有 invoke 权限即可使用 Bot 自己的能力
- **GIVEN** 用户 A 持有 Bot X 的 `bot.invoke`
- **AND** Bot X 的账号拥有 `secret.read`
- **WHEN** A 调用 X 并要求读取密钥
- **THEN** X 以自己的权限执行并返回结果
- **AND** 审计记录调用者 A、被调用 Bot X 与结果状态

#### Scenario: 没有 invoke 权限被拒绝
- **GIVEN** 用户 A 没有 Bot X 的 `bot.invoke`
- **WHEN** A 调用 X
- **THEN** 返回 403，X 不启动

### Requirement: 触发器注册必须绑定 Bot

每个 Trigger MUST 声明 `botId`。注册 MUST 校验 Bot 存在、未归档且属于 trigger 的 tenant；
tenantless 的 manual/webhook trigger 在 fire 时按调用者 tenant 解析 `botId`，MUST NOT 存在
部署级或跨租户的全局 Bot。Bot 缺失、归档或与 trigger tenant 不一致时注册 MUST 拒绝；
没有 Bot 归属 seam 的部署 MUST fail closed，MUST NOT 允许触发器注册一个无主目标。

#### Scenario: 归档 Bot 不能注册
- **GIVEN** 一个已归档的 Bot
- **WHEN** 插件装配一个 `botId` 指向该 Bot 的 trigger
- **THEN** 注册被拒绝并给出 Bot 归档的诊断，trigger 不出现在运行面

### Requirement: 触发器 fire 以 Bot 身份运行

fire MUST 在同一事务创建 Session 的 `bot_id/account_id/created_by_account_id` 归属与
owner 关系，并在提交的 `user.message` 中写 `selection.botId`。手动 fire 的
`created_by_account_id` MUST 是调用者 Account；`schedule` 与 `webhook` fire MUST 记录
Bot 自己的 Account 作为无人值守发起人。Bot 缺失、归档或 Session 归属冲突时 fire MUST
返回 403/409，MUST NOT 写入 Session 或 turn，且拒绝 MUST 进入触发器审计。

#### Scenario: fire 以 Bot 身份创建 Session
- **GIVEN** 一个声明了 `botId` 的 webhook trigger
- **WHEN** 调用者手动 fire 它
- **THEN** 新 Session 的 `bot_id/account_id` 来自该 Bot 的 Profile，`created_by_account_id`
  是调用者，且 owner 关系与输入 `selection.botId` 一致

#### Scenario: 归档 Bot 拒绝 fire
- **GIVEN** 一个 trigger 的 Bot 在注册后被归档
- **WHEN** 再次 fire
- **THEN** 返回 409，不创建 Session，不写 `user.message`，审计记录 `refused`

### Requirement: Alpha 零兼容

本 change MUST NOT 为旧口令登录、旧 cookie、旧 API key 角色、旧 `agents`/`agent_teams`
模型、旧 `/v1/agents` `/v1/teams` 路由或旧 CLI 词汇保留兼容层、双读、重定向或迁移垫片。
启动时发现旧 schema MUST 拒绝启动并输出重建指令；旧 sessions/agents/teams 数据 MUST
清空重建（L19），MUST NOT 写旧格式读取或迁移代码。

#### Scenario: 旧 schema 拒绝启动
- **WHEN** 数据库存在旧 `agents` 表且没有新 `bots` 表
- **THEN** `keel serve` 启动失败并提示重建数据库

#### Scenario: 旧路由不存在
- **WHEN** 客户端请求 `/v1/agents` 或 `/v1/teams`
- **THEN** 返回 404，不返回旧数据

### Requirement: First boot provisions an Owner Bot

A deployment with no Bots MUST provision one independent `Owner Bot` for the
first admin, so the operator can create further Bots and TeamBots without first
assembling an Account, Role and Profile by hand.

The Owner Bot MUST:
- be owned by its own `kind=bot` Account, not by the human super-admin Account;
- have a Role and Profile, the stable handle `owner`, and the display name
  `Owner Bot`;
- belong to the built-in `tenant-admin` permission group and carry every
  tenant-scope permission in its Harness narrowing;
- carry the deployment's complete default model and the tools its assembly
  serves at provisioning time;
- never receive the super-admin flag or cross-tenant authority.

Provisioning MUST be idempotent and MUST NOT overwrite an operator-created Bot
with the handle `owner`. A Bot this seed created (identified by the
deterministic Account/Profile ids) MAY be reconciled on boot: its tool and
permission snapshots and reserved Role instruction follow the current assembly,
and an incomplete or zero-config fake model is replaced by the complete current
default. A different Profile/Account under the same handle is operator-managed
and stays untouched. Archived Owner Bots stay archived. A deployment without a
complete default model MUST leave the Owner Bot unprovisioned, report why, and
retry on a later boot after model configuration.

#### Scenario: first boot with a default model
- **WHEN** a tenant has a first admin and a complete default model but no `owner` Bot
- **THEN** the next serve/boot creates the Owner Bot account, Role, Profile,
  group membership and Bot, and the Bot is visible through `GET /v1/bots`
- **AND** its account is a Bot account, not the super-admin account
- **AND** its effective permissions are the tenant-admin grants ∩ its Harness

#### Scenario: no default model
- **WHEN** the tenant has no complete default model at boot
- **THEN** the Owner Bot is not created and the boot stays available for admin
  configuration
- **AND** a later boot after a default model is configured retries the same
  idempotent provisioning

#### Scenario: operator-created owner Bot
- **WHEN** a Bot with handle `owner` exists with a Profile other than the
  deterministic seed Profile
- **THEN** provisioning leaves that Bot and its account/profile unchanged

#### Scenario: seeded owner Bot upgrade
- **WHEN** the deterministic seeded Owner Bot exists from an earlier assembly
- **THEN** the next boot reconciles its Harness tools, tenant permissions,
  instruction and (when incomplete) default model
- **AND** the Bot's name, Profile, Account and any complete custom model are
  preserved

### Requirement: Owner Bot has a model-callable roster path

The deployment MUST register a product-extra aggregate tool named `owner` whose
closed actions are `create_bot`, `update_bot`, `archive_bot`, `create_team`,
`update_team`, `archive_team`, `list_bots`, `list_teams`, `list_permissions`,
`configure_cu` and `list_sessions`.
The tool MUST resolve the caller from the session ownership tuple (never from
model-supplied tenant/account fields) and MUST gate every action through the
permission registry: `create_bot` needs the account/Role/Profile/Bot creation
keys plus `account.permission.grant`; `update_bot`/`archive_bot` need
`bot.manage` (and `account.permission.grant` when permissions change);
`create_team`/`update_team`/`archive_team` need `team_bot.manage`;
`list_bots` needs `bot.read`; `list_teams` needs `team_bot.read`;
`list_permissions` needs `permission.read`; `configure_cu` needs
`cu.configure`; `list_sessions` needs `session.read`.

`create_bot` MUST create an independent `kind=bot` Account, Role, Profile and
Bot, plus the creator's owner relation. All validation and permission checks
MUST happen before the first write. The new Bot's model defaults to the caller
Bot's complete default model; its tool list defaults to the builtin surface the
deployment actually serves. Because an empty Harness permission narrowing is
deny-all (not inheritance), `create_bot` MUST derive the keys its declared
tools need when `permissions` is omitted and `tools` is non-empty, MUST refuse
a derived key the caller does not hold, and MUST refuse explicit empty
permissions while tools are declared. A tool outside the builtin catalog
(media/plugin extras) has no derivable key: `create_bot` MUST refuse that
derivation request and require the permissions to be listed explicitly.
Every explicitly requested permission key
MUST already be held by the caller at its effective scope, and the new grant
MUST use that scope capped at tenant; the tool MUST refuse an unknown key or a
key the caller does not hold. A Bot MUST never receive cross-tenant (`all`)
authority, even when a deployment super admin calls the tool.

`update_bot` MUST repair a Bot in place without minting a new `botId`: omitted
fields keep stored values, a supplied tool list is validated against the served
surface, and a supplied permission list goes through the same derivation,
grant-subset-of-own and scope-clamp rules as create, with the same audit rows.
Replacing grants edits the Profile Account's direct grants, so `update_bot`
MUST refuse a permission change when that Profile/Account is not exclusive to
the Bot (a shared profile, another Profile on the same Account, or a non-bot
account), naming the shared profile and refusing without writing any grant.
The exclusivity check MUST be authoritative and run inside the same transaction
as the grant write: it MUST NOT treat a bounded list page as proof, MUST count
Bots/Profiles without a LIMIT, and MUST lock the Profile row so a concurrent
create cannot interleave. The complete new Harness MUST validate (including
tool/permission coherence) before any grant change, and the grant replacement
and Harness write MUST commit together: a refused or failed repair leaves the
old grants and the old Harness in place. The caller's authority MUST be
re-read immediately before that transaction; a revocation between resolution
and write MUST refuse, not persist.
`archive_bot` MUST retire a Bot one-way.

`list_bots` MUST return each visible Bot's `tools` and its effective permission
set (Account grants ∩ Harness). When that effective set cannot be read it MUST
mark the permissions unavailable instead of echoing the Harness list.
`list_permissions` MUST return the closed
permission catalog with each key's display name, risk and allowed scopes joined
with the caller's own held subset (optionally only held keys).

`create_team` MUST accept only existing, non-archived Bots whose `bot.invoke`
the caller holds, MUST require at least one captain, and MUST seal the TeamBot
content before the write. `create_team` and `update_team` MUST return per-member
diagnostics `{botId, effectiveTools, unusableTools}` and MUST refuse a roster
whose members are all unusable. A member with no declared tools MUST be treated
as unusable (it cannot do team work), and an unreadable effective-authority
source MUST fail the preflight closed rather than substituting the Harness list.
`update_team` MUST preserve the revision/content
hash compare-and-swap: the stored document is rebuilt and re-sealed so revision
advances strictly, and a stale `expectedRevision` is a conflict.
`archive_team` MUST retire a TeamBot one-way.

#### Scenario: list_sessions returns only related sessions
- **WHEN** the Owner Bot calls `owner` with `action=list_sessions` and a `botId`
- **THEN** only sessions the caller holds a viewer/editor/owner relation on are returned
- **AND** invisible session ids and titles are absent

#### Scenario: list_sessions refuses without relation
- **WHEN** the caller lacks `session.read`, or has no relation on any matching session
- **THEN** the result is a typed `permission_denied`, not an empty list

#### Scenario: Owner Bot creates a worker Bot
- **WHEN** the Owner Bot calls `owner` with `action=create_bot`, a name and a
  subset of its own permissions
- **THEN** a new independent bot account, Role, Profile and Bot are created
- **AND** the caller becomes an owner of the new Bot
- **AND** the new Bot's Harness permissions equal the requested subset and its
  grants use the caller's effective scopes

#### Scenario: permission escalation is refused
- **WHEN** `create_bot` requests a key the caller does not hold, or an unknown
  key
- **THEN** no account, Role, Profile, Bot or grant is written
- **AND** the model receives a typed `permission_denied` or
  `invalid_arguments` result

#### Scenario: omitted permissions are derived from tools
- **WHEN** `create_bot {name, tools:["read","write","bash"]}` omits
  `permissions` and the caller holds the derived keys
- **THEN** the new Bot holds `file.read`, `file.write` and `shell.exec`
- **AND** the same request from a caller missing one of them is
  `permission_denied` naming that key

#### Scenario: explicit empty permissions never creates a deny-all Bot
- **WHEN** `create_bot` sends `tools:["write"]` with `permissions: []`
- **THEN** the request is `invalid_arguments` saying the Bot would be unable to
  use any declared tool
- **AND** the message names `file.write`; no Bot row is written

#### Scenario: a misconfigured Bot is repaired in place
- **WHEN** `update_bot` adds `file.write` to a Bot that declared `write`
- **THEN** the Bot's `write` call changes from denied to allowed
- **AND** the grant/revoke audit rows use the same shape as `create_bot`
- **AND** a grant outside the caller's own set is still refused

#### Scenario: shared profile grants are never replaced
- **WHEN** `update_bot` changes permissions on a Bot whose Profile/Account is
  also used by another Bot
- **THEN** the call is `invalid_arguments`, naming the shared profile and the
  other Bot
- **AND** neither Bot's grants change

#### Scenario: Owner Bot creates a TeamBot
- **WHEN** the Owner Bot calls `owner` with `action=create_team`, a mission and
  a roster of Bots it may invoke
- **THEN** a sealed TeamBot with that roster is created and the caller owns it
- **AND** an archived or non-invocable roster member is refused
- **AND** the answer carries each member's `effectiveTools`/`unusableTools`
- **AND** a roster whose members are all unusable is refused

### Requirement: Owner Bot 可按 botId 枚举可见 Session

`owner` 工具闭合 action 集 MUST 包含 `configure_cu` 与只读的 `list_sessions`。
`list_sessions {botId?, limit?, includeArchived?}` MUST 返回调用者可见的会话（按 botId
过滤时只返回该 bot 的；`includeArchived` 默认 false；`limit` 默认 50、上限 200 并有界）。
每个候选 MUST 经 `access.Visible(session.read, "session", ids)` 关系过滤，MUST NOT 用
scope 绕过关系：缺 `session.read` 或对候选无关系 MUST 返回 typed `permission_denied`（不
是空列表），且 MUST NOT 泄露不可见会话 id 或标题。

#### Scenario: 只返回可见会话
- **WHEN** Owner Bot 调用 `list_sessions {botId:"<bot>"}`，该 bot 有可见与不可见会话
- **THEN** 仅可见会话出现在结果中，含 sessionId/title/botId/createdAt/updatedAt
- **AND** 不可见会话的 id 与标题均不出现

#### Scenario: 缺关系拒绝
- **WHEN** 调用者持有 `session.read` 但对所有匹配会话都没有 viewer/editor/owner 关系
- **THEN** 返回 `permission_denied`（`missing_relation`），不是空列表

#### Scenario: 缺权限键拒绝
- **WHEN** 调用者不持有 `session.read`
- **THEN** 返回 `permission_denied`，`permission=session.read`，不返回任何会话

#### Scenario: 有界输出
- **WHEN** 可见会话数超过 `limit`
- **THEN** 结果按 `limit` 截断并标记 `truncated=true`

### Requirement: 本机密码恢复适用于项目存储后端

忘记密码的本机恢复 MUST 在项目选择的 SQLite core 上工作：`keel admin reset` MUST 设置一次性
临时密码、在同一存储事务内撤销该账号全部 `auth_sessions`、写入 `password.reset` 审计事件，
并保持下次登录强制改密。命令 MUST 通过存储层语义接口完成，MUST NOT 直接修改 SQLite 文件或
绕过会话吊销。`core_mount` 指向 PostgreSQL mount 的项目 MUST 在配置加载阶段以 typed
`storage.core_mount` 错误拒绝，不打开 PostgreSQL 连接。

#### Scenario: SQLite 项目恢复

- **WHEN** SQLite 项目的管理员账号忘记密码
- **THEN** `keel admin reset --project <dir> --username <name>` 成功
- **AND** 旧密码立即失效，该账号原有会话全部被吊销
- **AND** 使用临时密码的下一次登录被要求改密

#### Scenario: PostgreSQL 项目不回退

- **WHEN** PostgreSQL 项目执行同一个 reset 命令
- **THEN** 配置加载以 typed `storage.core_mount` 错误拒绝 core mount 为 PostgreSQL
- **AND** 不打开 PostgreSQL 连接，也不绕过 SQLite-only 的内核约束

### Requirement: 报告签核与发布是两个可分别授予的产品动作键

permission-key registry MUST 包含 `report.signoff` 与 `report.publish`。两键 MUST 的 domain 为
`report`，risk 分别为 `high` 与 `critical`，relation MUST 为无资源关系，allowed scope MUST 为
`tenant | all` 的闭集。两键描述消费方产品对报告的动作，Keel MUST NOT 因新增键而存储报告或
定义报告状态机。

#### Scenario: 两键在目录中
- **WHEN** 调用方读取 registry 元数据
- **THEN** `report.signoff` 显示名为 `Sign off reports`、risk 为 high、无 relation、scope 为 tenant/all
- **AND** `report.publish` 显示名为 `Publish reports`、risk 为 critical、无 relation、scope 为 tenant/all

#### Scenario: 拒绝越界 scope
- **WHEN** 任一报告键被授予 `own` 或 `team` scope
- **THEN** 写入被拒绝，错误为无效 grant

#### Scenario: 不放宽为资源键
- **WHEN** 调用方尝试把报告键声明为资源关系动作
- **THEN** 该声明不属于本目录的键语义；两键始终是无 relation 的租户级动作

### Requirement: 报告键遵守既有授权模型，不引入身份类型

部署超级管理员 MUST 由 `Authorize` 短路持有全部 registry 键（含两个报告键），无需 grant。
普通账号（含 reviewer）MUST NOT 默认持有任一报告键；只有被显式授予后，对应单键动作 MUST
被允许。两键 MUST 互不蕴含：持有 `report.signoff` MUST NOT 授权 `report.publish`。系统 MUST NOT
新增身份类型、MUST NOT 新增 `is_super_admin` 式权限键、MUST NOT 为 reviewer 预设默认授予。

#### Scenario: 超级管理员无需授予
- **GIVEN** 部署超级管理员账号
- **WHEN** 它请求任一报告键的动作
- **THEN** 判定允许，effective scope 为 all

#### Scenario: 普通账号未授予即拒绝
- **GIVEN** 普通账号没有任何报告键 grant
- **WHEN** 它请求签核或发布
- **THEN** 判定为 missing_grant，不产生 grant 读取以外的副作用

#### Scenario: 逐项授予后可授权且不连带
- **GIVEN** 超级管理员通过 `account.permission.grant` 只授予 reviewer `report.signoff` + tenant
- **WHEN** reviewer 请求签核
- **THEN** 判定允许，scope 为 tenant
- **AND** 同一账号请求发布仍为 missing_grant

#### Scenario: Bot Harness 仍收窄
- **GIVEN** Bot 的账号被授予 `report.publish` + tenant
- **AND** 该 Bot 的 Harness permissions 不含 `report.publish`
- **WHEN** 该 Bot 请求发布
- **THEN** 判定为 missing_key

### Requirement: Native 壳免密进入本机管理员且没有退出登录

打包的 NSH 原生壳（launcher 授予 `KEEL_AGENT_URL`、无 web host、平台非 `web`）
MUST 以本机管理员身份自动进入：客户端在 `auth=local-only`/`off` 且服务端提供本地
入口时 MUST 通过 `POST /v1/auth/local-session` 取得真实会话，MUST NOT 渲染用户名/
密码表单；已存在的非本机管理员 bearer MUST 被本机管理员会话覆盖；旧的
`local.logout-pending` 标记 MUST NOT 阻止或延迟这次进入。原生壳 MUST NOT 渲染
"退出登录"或"退出 / 切换账号"控件，设置页身份 MUST 标注为"本机管理员"。

判定 MUST 来自启动契约（无 host、平台非 `web`、launcher 授予的 `KEEL_AGENT_URL`），
MUST NOT 接受查询参数、`host.params`、请求头等用户可控输入作为 native 信号。
服务端身份仍以会话/主体为准；原生壳 MUST NOT 因任何客户端头改变身份。

#### Scenario: Native 首次启动直接进入
- **GIVEN** 原生壳由 launcher 启动，服务端 `auth=local-only` 且本地入口可用
- **WHEN** 客户端探测 `GET /v1/auth/session` 得到未认证
- **THEN** 客户端调用 `POST /v1/auth/local-session`（带
  `X-Keel-Local-Session: 1`）并进入主界面
- **AND** 不出现 `login-gate` / 用户名 / 密码输入
- **AND** 设置页账号卡显示"本机管理员"且没有退出/切换账号控件

#### Scenario: Native 残留密码会话被覆盖
- **GIVEN** 原生壳的存储里留有其他账号的 bearer，或旧版本留下的
  `local.logout-pending` 标记
- **WHEN** 应用启动
- **THEN** 客户端先取得本机管理员会话，再进入主界面
- **AND** 不调用 `POST /v1/auth/logout`，不停在登录门

#### Scenario: Web 访问保持登录面
- **GIVEN** 同一份 bundle 由浏览器页面加载（存在 web host，`platform.os = web`）
- **WHEN** 部署为 `local-only` 或 `auth=required`
- **THEN** 浏览器保留登录门（本地模式含"以本机管理员继续"）
- **AND** 设置页账号卡保留"退出登录"或"退出 / 切换账号"

#### Scenario: Native 没有本地入口
- **GIVEN** 原生壳连接的部署不提供本地入口（`auth=required`）
- **WHEN** 应用启动
- **THEN** 不渲染用户名/密码表单
- **AND** 显示"本机管理员入口不可用"及重试，而不是 Web 登录门

#### Scenario: 伪造头不能改变 Native 身份
- **GIVEN** `auth=local-only` 的回环请求携带伪造的 `X-Account-ID`、
  `X-Tenant-ID`、`X-Bot-ID` 或 `X-Forwarded-User`
- **WHEN** 请求 `/v1/auth/whoami` 或 `POST /v1/auth/local-session`
- **THEN** 服务端返回的主体仍是内置 local-admin（租户/账号由服务端注入）
- **AND** 一个形如 `keel_sess_*` 但无法验签的 bearer 返回 401，不回落到 local-admin
- **AND** `auth=required` 下同样的伪造头与匿名请求仍返回 401，
  `POST /v1/auth/local-session` 返回 409 `local_session_unavailable`

### Requirement: Bot 的默认思考档是可写的身份事实

Bot MUST 携带可选的 `defaultReasoning`：统一思考档词汇
（`off|minimal|low|medium|high|xhigh|max`）之一；空值表示未设置。
`PATCH /v1/bots/{id}` MUST 接受并持久化该字段：字段缺席或 `null` 表示「不变」，
显式空字符串 `""` 表示清除。
`GET /v1/bots/{id}` 与列表 MUST 投影它。只携带 `defaultModel` 的 `PATCH` MUST NOT 清空
已存思考档。写入 MUST 拒绝词汇外的取值；当 Bot 的默认模型在当前模型目录中可解析时，取值
MUST 同时属于该模型声明的 `options.reasoningLevel.values`，否则 MUST 以字段级错误拒绝。

#### Scenario: Bot 级思考档写入与读回
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"defaultReasoning":"high"}`
- **THEN** 返回 200，`GET /v1/bots/{id}` 的 `bot.defaultReasoning` 为 `high`
- **AND** 随后只携带 `{"defaultModel":{...}}` 的 `PATCH` 不清空该值

#### Scenario: 非法档位被拒
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"defaultReasoning":"extreme"}`
- **THEN** 返回 400，字段级错误码为 `invalid_reasoning_level`，存储不变

### Requirement: Bot 默认思考档参与新会话解析，输入永远优先

解析（新会话与每次 attempt）MUST 遵守 `input fact > Bot 默认 > tenant 默认 > 模型默认`。
输入事实未携带 `reasoningLevel` 且使用该 Bot 的默认模型（或未指定模型）时，Bot 的
`defaultReasoning` MUST 成为该次解析的档位。输入事实携带档位时 MUST 胜出；输入指定了另一个
模型且未携带档位时 MUST NOT 把 Bot 的档位强加到该模型。tenant 文档声明的档位同样是字段级
缺省：它 MUST 仅在输入事实命名 tenant 自己的默认模型（或未命名模型）时补位，MUST NOT 强加到
另一个模型（该模型按自身默认解析，未声明即 fail-closed）。解析结果 MUST 写入 run summary
（`run.finished` 的 `reasoningLevel`），使「这一次用了哪个档」可审计。

#### Scenario: 新会话解析到 Bot 默认档
- **GIVEN** Bot 的 `defaultModel` 为 `demo/demo-llm`、`defaultReasoning` 为 `high`
- **WHEN** 为其新建会话，并在输入事实不带 `reasoningLevel` 时运行一次 attempt
- **THEN** 该 attempt 以 `high` 执行，`run.finished.reasoningLevel` 为 `high`

#### Scenario: 输入档位覆盖 Bot 默认
- **WHEN** 输入事实携带 `{"reasoningLevel":"low"}`
- **THEN** 该 attempt 以 `low` 执行，Bot 默认不覆盖输入

#### Scenario: 另一个模型不继承 Bot 档位
- **GIVEN** Bot 的默认模型是 M1、默认档位是 `high`
- **WHEN** 输入事实指定模型 M2 且未携带档位
- **THEN** 该 attempt 使用 M2 自身的默认档位，不把 `high` 强加到 M2

#### Scenario: tenant 档位不跨越模型
- **GIVEN** tenant 文档声明默认模型 T 与档位 `high`
- **WHEN** 输入事实只命名模型 X（不是 T）且未携带档位
- **THEN** 该 attempt 使用 X 自身的默认档位，不因 tenant 的 `high` 被硬性拒绝
- **WHEN** 输入事实只命名 T 且未携带档位
- **THEN** 该 attempt 使用 tenant 声明的 `high`

### Requirement: Bot 的头像是一个随 Bot 生命周期的跨端产品事实

Bot MUST 携带可选的 `avatar` 文档：`{kind:"text"|"image"|"mascot", fileId?, text?,
preset?, nonce?}`。`text` MUST 携带 1–8 个字符的 `text` 与可选的非负 `preset`；
`mascot` MAY 携带非负 `nonce`。不属于该 kind 的字段 MUST 被拒绝，MUST NOT 静默忽略。
`PATCH /v1/bots/{id}` MUST 接受 `avatar`（`null` 清除），`GET /v1/bots/{id}` 与列表 MUST
投影它。头像 MUST 与 Bot 行同生命周期：它由 Bot 行持久化，不依赖任何进程内覆盖层。

#### Scenario: 文字与吉祥物头像
- **WHEN** 发送 `{"avatar":{"kind":"text","text":"K","preset":2}}` 或
  `{"avatar":{"kind":"mascot","nonce":3}}`
- **THEN** 返回 200 并按写入值读回；`preset`/`nonce` 的 0 值 MUST NOT 被省略

#### Scenario: 跨 kind 字段被拒
- **WHEN** 发送 `{"avatar":{"kind":"text","text":"K","fileId":"<uuid>"}}`
- **THEN** 返回 400 的字段级错误，头像不保存

#### Scenario: 清除头像
- **WHEN** 发送 `{"avatar":null}`
- **THEN** 返回 200，后续 `GET` 不再出现 avatar

### Requirement: Bot 图片头像必须引用同租户已完成上传的图片 blob

`image` 头像 MUST 通过 `fileId` 引用本租户一个已完成上传（`complete=true`）的 `image/*`
blob。不存在的、未完成的、非图片的或跨租户的 `fileId` MUST 以字段级 400 拒绝而不是保存。

#### Scenario: 图片头像往返
- **GIVEN** 本租户已完成上传一张 PNG 并取得 `fileId`
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"avatar":{"kind":"image","fileId":"<id>"}}`
- **THEN** 返回 200，`GET /v1/bots/{id}` 与列表返回同一个 avatar
- **AND** 读回文档不夹带任何未写入的字段

#### Scenario: 不存在的文件被拒
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<unknown-uuid>"}}`
- **THEN** 返回 400 的字段级错误，Bot 的 avatar 保持原值

#### Scenario: 未完成上传被拒
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<metadata-only upload>"}}`
- **THEN** 返回 400 的字段级错误（`avatar.fileId`），不写入

#### Scenario: 跨租户文件被拒
- **GIVEN** 另一个 tenant 已有同一内容的完整图片 blob
- **WHEN** 本 tenant 的 Bot 引用该 `fileId`
- **THEN** 返回与不存在文件相同的 400 字段级错误，不泄露该 blob 的存在性

#### Scenario: 缺 kind 的头像被拒
- **WHEN** 发送 `{"avatar":{}}` 或 `{"avatar":{"kind":"   "}}`（create 或 PATCH）
- **THEN** 返回 400，`fields[0].field="avatar.kind"`、`code="missing_avatar_kind"`
- **AND** PATCH 时已存头像保持原值；create 时不产生 Bot 行

### Requirement: Bot 的媒体模型引用是可选执行事实

Bot 的组成事实 MUST 在 Profile、ModelKind、默认模型与 Harness 之外，允许两个可选的
媒体模型引用：图片（`image`）与视频（`video`），各自 `providerId + modelId`。
它们是**执行事实**而非权限事实：MUST NOT 授予任何权限，MUST NOT 影响 Bot 的有效权限集
（Account grants ∩ Harness permissions）。引用为空时 MUST 等价于今天的行为（媒体家族回落
到租户默认解析，规则属运行时规格）。

媒体引用 MUST 只可指向 family 与引用一致的模型（`image` 家族只接受
`providerType: image`，`video` 家族只接受 `providerType: video`），且目标 provider MUST
executable、目标模型 MUST 存在、enabled 且 executable；否则写入 MUST 失败（校验只覆盖
请求实际写入的家族，存量引用见 `bot-media-models`）。

#### Scenario: 媒体引用不改变权限
- **GIVEN** 一个 Bot 的 Harness permissions 不含 `media.invoke`
- **WHEN** 管理员为它设置 `media.image`
- **THEN** 写入可以成功（引用不是权限），该 Bot 有效权限集不变，运行时仍按 Harness 收窄

#### Scenario: 引用为空等价旧行为
- **GIVEN** 一个 `media` 未设置的 Bot
- **WHEN** 它发起一次要求图片生成的会话
- **THEN** 媒体家族的解析与今天一致，不因本规格新增的字段而产生新行为

#### Scenario: 媒体引用与文本默认模型独立
- **WHEN** `PATCH` 只修改 `media.video`
- **THEN** `defaultModel`、`modelKind` 与 Session/Run 快照的文本模型记录不受影响

### Requirement: Lens 域动作是五个独立的可授权键

permission-key registry MUST 包含 `source.read`（normal）、`source.manage`（high）、
`bid.read`（normal）、`bid.manage`（normal）与 `report.handoff`（high）。五键的 relation
MUST 为无资源关系，allowed scope MUST 为 `tenant | all` 的闭集。它们描述消费方产品对数据源、
标书与报告交接的动作；Keel MUST NOT 因此存储这些对象或定义其状态机。`bid.read` MUST 只覆盖
读路径（项目、分析、评审、响应与导出），MUST NOT 覆盖任何写入分析或持久化的路径。

#### Scenario: 五键在目录中
- **WHEN** 调用方读取 registry 元数据
- **THEN** `source.read` / `source.manage` / `bid.read` / `bid.manage` / `report.handoff`
  的风险分别为 normal / high / normal / normal / high
- **AND** 五键均无 relation，scope 均为 tenant/all

#### Scenario: 拒绝越界 scope
- **WHEN** 任一 Lens 域键被授予 `own` 或 `team` scope
- **THEN** 写入被拒绝，错误为无效 grant

#### Scenario: 不放宽为资源键
- **WHEN** 调用方尝试把任一 Lens 域键声明为资源关系动作
- **THEN** 该声明不属于本目录的键语义；五键始终是无 relation 的租户级动作

### Requirement: Lens 域键逐键独立且不跨域推导

五键 MUST 互不蕴含，也 MUST NOT 由 `session.read`、`report.read`、`report.signoff` 或
`report.publish` 推导。持有 `source.read` MUST NOT 授权 `source.manage`；持有 `bid.read`
MUST NOT 授权 `bid.manage`；持有任一报告键 MUST NOT 授权 `report.handoff`，反之亦然。
部署超级管理员 MUST 由 `Authorize` 短路持有五键；普通账号 MUST NOT 默认持有，只有被显式
授予后对应单键动作才 MUST 被允许。

#### Scenario: 只读数据源不能改
- **GIVEN** 普通账号只被授予 `source.read` + tenant
- **WHEN** 它读取数据源
- **THEN** 判定允许，scope 为 tenant
- **AND** 它请求 `source.manage` 为 missing_grant

#### Scenario: 只读标书不能改
- **GIVEN** 普通账号只被授予 `bid.read` + tenant
- **WHEN** 它请求创建或分析标书项目
- **THEN** 判定为 missing_grant

#### Scenario: 只读标书不含分析写入副作用（Lens 侧义务）
- **GIVEN** 普通账号只被授予 `bid.read` + tenant
- **WHEN** 它请求导出（`export`）或读取分析（analysis）而该项目尚无分析
- **THEN** 该请求 MUST 只读：MUST NOT 触发 `analyzeBid` / 分析持久化，MUST NOT 产生任何
  持久化副作用
- **AND** 消费方 MUST 返回不可用（404/409），分析写入只能经 `bid.manage` 的 `POST /analyze`

#### Scenario: 发布不蕴含交接
- **GIVEN** 普通账号只被授予 `report.publish` + tenant
- **WHEN** 它请求把报告 handoff 给外部系统
- **THEN** 判定为 missing_grant

#### Scenario: 超级管理员无需授予
- **GIVEN** 部署超级管理员账号
- **WHEN** 它请求任一 Lens 域动作
- **THEN** 判定允许，effective scope 为 all 且不读取 grant 源

#### Scenario: Bot Harness 仍收窄
- **GIVEN** Bot 的账号被授予 `source.manage` + tenant
- **AND** 该 Bot 的 Harness permissions 不含 `source.manage`
- **WHEN** 该 Bot 请求管理数据源
- **THEN** 判定为 missing_key

### Requirement: Lens 域键不引入新身份类型且覆盖率门只警告

授权模型 MUST 保持不变：MUST NOT 新增身份类型、MUST NOT 新增 `is_super_admin` 式权限键、
MUST NOT 为任何角色预设默认授予这些键。Keel 路由目录没有五键的真实入口时，权限覆盖率门
MUST 将它们列为 unused-key 警告且 MUST NOT 因此失败，也 MUST NOT 为其伪造 Keel 路由。

#### Scenario: 覆盖率门不因无路由失败
- **WHEN** 路由目录不含五键任一的真实入口
- **THEN** coverage report 为 OK()，五键出现在 UnusedKeys 警告中

#### Scenario: 内置预设自动收敛
- **WHEN** 部署完成种子
- **THEN** `super-admin` 与 `tenant-admin` 预设经 registry 枚举自动包含五键，无需手写清单

### Requirement: Bot 工具声明与权限收窄在保存边界自洽

任何创建或修复 Bot Harness 的入口（`POST /v1/bots`、`PATCH /v1/bots/{id}`、owner 工具的
`create_bot`/`update_bot`）MUST 在写入前校验“声明的工具 ⊆ 权限收窄能覆盖的键”。判定 MUST
由 `internal/botteam` 的共享实现完成，MUST NOT 在各入口重复实现或产生不同语义。该校验覆盖
builtin 工具目录；目录外工具（plugin/media/owner）没有 builtin 键，其运行时键由 toolauth
在调用时判定。owner 工具在 `permissions` 省略且声明目录外工具时 MUST 拒绝并要求显式
permissions；HTTP POST/PATCH 不做这种推导，显式权限由调用者提供（MUST NOT 被描述为在所有
保存面都拒绝目录外工具）。

已存 Bot 的普通读取 MUST 仍走形状校验（`Validate`），历史配置 MUST NOT 因新规则变得不可读；
新规则只作用于保存/修复边界。

#### Scenario: 历史配置仍可读取

- **WHEN** 已存 Bot 的 Harness 由旧规则写入，普通读取发生
- **THEN** 读取仍走形状校验（`Validate`）并成功
- **AND** 不因新的保存期一致性规则而不可读

### Requirement: Builtin 工具展开全部 action 键

每个 builtin 工具 MUST 展开它的全部 action 键；任一 action 键缺失时该工具 MUST 被判为
不可用；不允许“声明了却只能用一个 action”的 Harness 通过保存。domain 侧的 tool→key 目录
MUST 与 `internal/toolsurface` 的运行时目录逐行一致，并由测试双向守卫；副本漂移 MUST 使
测试失败。

#### Scenario: builtin 工具的动作键映射

- **WHEN** 一个保存请求声明 `read`、`write`/`edit`、`bash`、`mcp`、`skills`、`tasks`、
  `agent`、`approve`、`notify` 或 `creation`
- **THEN** 它们分别展开为 `file.read`；`file.write`；`shell.exec` + `file.write`（checkpoint）；
  `mcp.use`；`skill.read`/`skill.manage`；`task.read`/`task.write`；`bot.invoke`；
  `approval.read`/`approval.write`；`notification.read`/`notification.write`；
  `plugin.invoke` + `plugin.lifecycle.install`/`plugin.lifecycle.uninstall`
- **AND** 缺失任一键时该工具不可用，保存被拒绝

#### Scenario: 声明了工具但缺键
- **WHEN** 一个保存请求声明 `tools:["read","write"]`、`permissions:["file.read"]`
- **THEN** 写入被拒绝，错误字段为 `harness.context.permissions`、code 为
  `incoherent_harness`
- **AND** 响应点名缺失的 `file.write`，存储行不变

#### Scenario: aggregate 工具必须全 action 覆盖
- **WHEN** `tools:["tasks"]` 且 permissions 只有 `task.read`
- **THEN** 保存被拒绝并点名 `task.write`
- **AND** 只授 `task.read` 的 `tasks` 不被视为可用

#### Scenario: 完整覆盖通过
- **WHEN** `tools:["read","write"]`、`permissions:["file.read","file.write"]`
- **THEN** 保存成功；同一文档经 `ValidateHarnessCoherence` 不报错

### Requirement: 本机模式默认以本机管理员进入且无需凭证表单

`local-only` 模式下，本机传输（loopback 监听、`Host` 与 TCP peer）
MUST 能通过 `POST /v1/auth/local-session` 获得内置本机管理员的真实会话，身份 MUST 是
super admin（whoami 的 `isSuperAdmin` 为 true、权限键为 `all`）。
Web/TUI 客户端在本机模式下启动 MUST 直接进入主界面，无需先填写用户名/密码；显式退出后
的登录门 MAY 同时提供密码表单用于切换到密码账号。本机管理员的每次进入/退出 MUST 写入
审计事实（`local.session.claimed` / `local.session.opted_out`），且能被
`GET /v1/audit/events` 与密码账号的 `login.succeeded`/`logout` 区分。

本机模式的信任边界是回环传输所在的本机进程：同源插件页面可以设置
`X-Keel-Local-Session: 1`，MUST 视为已在本机信任域内。插件来源隔离是非目标，由后续
change 处理。

#### Scenario: 本机启动直接进入
- **WHEN** 全新安装以 `keel start` 启动，浏览器/native 访问 `http://127.0.0.1:<port>`
- **THEN** 首屏是主界面，没有用户名/密码表单
- **AND** `GET /v1/auth/session` 报告本机管理员；客户端取得会话 token 后
  `can("app.read")` 等为管理员
- **AND** 本地会话响应携带 `token`、`sessionId`、`expiresAt`、`localAdmin:true` 与 `mode`

#### Scenario: 本机管理员会话只在本机传输上可得
- **WHEN** 非回环 peer 或非回环 `Host` 请求 `POST /v1/auth/local-session`
- **THEN** 返回 403 `loopback_only`，不铸造会话、不返回 token

#### Scenario: 跨站请求不能重新开启本机入口
- **WHEN** 回环传输上的 `POST /v1/auth/local-session` 缺少 `X-Keel-Local-Session: 1`，
  或携带跨站 `Origin` / `Sec-Fetch-Site`
- **THEN** 返回 403 `local_session_preflight_required`，不铸造会话、不改变入口状态

#### Scenario: 审计区分本机管理员与远程账号
- **WHEN** 本机管理员进入后再用密码账号登录
- **THEN** 审计出现 `local.session.claimed`（account=local-admin）与
  `login.succeeded`（account=密码账号）
- **AND** 两个事实的 account/username 不同，记录页可区分

### Requirement: 显式切换与退出（本地模式）

本地模式 MUST 提供显式退出/切换：`POST /v1/auth/logout` MUST 撤销当前会话并记录
`local.session.opted_out`（reason=logout）；`POST /v1/auth/login` 成功 MUST 记录
`local.session.opted_out`（reason=password_login）并撤销本机管理员会话。此后刷新页面
MUST 停留在登录门（`authenticated:false`、`localEntryAvailable:true`），MUST NOT
静默恢复本机管理员。恢复 MUST 只能通过显式 `POST /v1/auth/local-session`。`auth=required`
（Web/访客）部署 MUST NOT 暴露该入口（409 `local_session_unavailable`），其登录/访客身份
区分 MUST 保持不变。opt-out 无法持久化时 MUST 返回 500 `local_opt_out_failed`，MUST NOT
回答成功。

#### Scenario: 切换到密码账号后刷新不回落
- **GIVEN** 本机模式，已在本机管理员会话中
- **WHEN** 用户以密码账号登录并刷新页面
- **THEN** 仍以该密码账号进入；若 bearer 失效则停在登录门
- **AND** 不会静默变成 local-admin

#### Scenario: 显式恢复本机管理员
- **GIVEN** 本地模式已退出（本地入口 disabled）
- **WHEN** 用户在登录门选择"以本机管理员继续"
- **THEN** `POST /v1/auth/local-session` 返回新会话与本机管理员身份
- **AND** 主界面恢复，审计新增 `local.session.claimed`

#### Scenario: 退出与显式进入并发
- **GIVEN** 一个 `POST /v1/auth/local-session` 已铸造会话但尚未 claim
- **WHEN** logout 或密码登录先完成
- **THEN** 该 claim 不生效，响应 409 `local_session_superseded`
- **AND** 刚铸造的会话被撤销，入口保持 opted-out（重启后仍为 opted-out）

#### Scenario: opt-out 无法持久化
- **WHEN** logout 或密码登录时 `auth_events` 写入失败
- **THEN** 返回 500 `local_opt_out_failed`，客户端不得显示"已退出"

#### Scenario: Web 模式不受影响
- **WHEN** `auth=required` 部署收到 `POST /v1/auth/local-session`
- **THEN** 返回 409 `local_session_unavailable`
- **AND** 用户名/密码登录与访客身份区分保持不变

### Requirement: DELETE /v1/bots/{id} 的授权与响应

`DELETE /v1/bots/{id}` MUST 要求 `bot.manage` 权限与 Bot 的 `owner` 关系。未持有该权限/
关系的调用者（即使 Bot id 不存在或属于另一租户）MUST 统一回 403 `missing_relation`，
MUST NOT 用 404 泄露存在性；仅当授权已通过、行随后被并发删除时 MAY 回 404。成功 MUST 回
200 `{"botId":"<id>","deleted":true}`。身份面未接线 MUST 回 503。

#### Scenario: 成功响应
- **WHEN** 具 `bot.manage` 且为 owner 的调用者删除已存在 Bot
- **THEN** 返回 200 `{"botId":"<id>","deleted":true}`

#### Scenario: 权限与租户隔离
- **WHEN** 调用者无 `bot.manage`/owner 关系，或 Bot id 不存在/属于另一租户
- **THEN** 统一返回 403 `missing_relation`，Bot 未被删除（不泄露存在性）

### Requirement: Bot 硬删除的事务级联与历史保留

删除 MUST 在单事务内删除 `resource_relations` 行，级联 `bot_api_keys`、`project_members`、
`bot_sandboxes`，并释放无人引用的 image avatar blob。MUST NOT 删除历史 Session（保留
`sessions.bot_id`）；MUST NOT 删除 Profile/Role，且 Bot 行消失后既有 Profile/Role 删除
路由 MUST 成功。删除 MUST 发 bots 失效事件，超级管理员 MUST 写 `bot.delete` 审计。

#### Scenario: 级联删除并解锁 Profile/Role
- **GIVEN** Bot 带有 owner/viewer relation、API key、project membership、bot sandbox
  grant 与历史 Session
- **WHEN** `DELETE /v1/bots/{id}` 成功
- **THEN** 相关 relation/key/membership/grant 消失，历史 Session 仍可读
- **AND** 既有 `DELETE /v1/profiles/{id}` 与 `DELETE /v1/roles/{id}` 返回成功

#### Scenario: 头像 blob 释放
- **WHEN** 被删 Bot 的 image avatar blob 已无其他 project logo 或 Bot avatar 引用
- **THEN** 该 blob 被标记过期并可被既有回收器回收

### Requirement: Bot 硬删除的安全拒绝

Bot 仍拥有 Sandbox（`sandboxes.owner_bot_id`）时 MUST 拒绝 409 `bot_owns_sandboxes`。
任一 TeamBot roster 点名该 Bot 时 MUST 拒绝 409 `bot_in_team_roster`。拒绝 MUST 零写入，
保持 Bot、Profile 与 Role 原样。

#### Scenario: Sandbox owner 拒绝
- **WHEN** `sandboxes.owner_bot_id` 等于该 Bot
- **THEN** 返回 409 `bot_owns_sandboxes`，Bot 仍在

#### Scenario: TeamBot roster 拒绝
- **WHEN** 任一 TeamBot roster 条目点名该 Bot
- **THEN** 返回 409 `bot_in_team_roster`，Bot 仍在

### Requirement: 删除守卫与引用写入必须串行

`DeleteBot` MUST 在事务内锁定 Bot 行后再读取 Sandbox/roster 守卫；创建 Sandbox owner 与
写入 TeamBot roster 的写者 MUST 在各自事务内锁定同一 Bot 行。若删除先提交，引用写者 MUST
失败且 MUST NOT 落库悬空引用；若引用写者先提交，删除 MUST 看到新引用并回 409。

#### Scenario: 并发创建 Sandbox owner
- **WHEN** 删除事务已锁定 Bot 且守卫读到零 Sandbox，另一事务并发创建 owner 为该 Bot 的
  Sandbox
- **THEN** 写者等待删除事务；删除提交后写者失败，不留下悬空 `owner_bot_id`

#### Scenario: 并发添加 TeamBot roster
- **WHEN** 删除事务已锁定 Bot 且守卫读到空 roster，另一事务并发把该 Bot 写入 roster
- **THEN** 写者等待删除事务；删除提交后写者回 Bot 不存在，roster 不含已删 Bot

### Requirement: 身份图片引用维护 blob 生命周期

`POST/PATCH /v1/bots/{id}`、`DELETE /v1/bots/{id}` 与 Project create/update/delete 对 image
`fileId` MUST 在同一事务维护 `resource_blobs` 引用并释放旧 blob；wire 仍只传 `{fileId,...}`，
MUST NOT 暴露新字段。写入时新 blob 已被 retention sweep 删除时 MUST 回滚并返回 409
`blob_not_found`。

#### Scenario: PATCH 头像刷新引用
- **WHEN** `PATCH /v1/bots/{id}` 写入 image avatar
- **THEN** Bot 行、`resource_blobs` 行与 blob 保留状态同事务提交

#### Scenario: 头像/图标已被 sweep
- **WHEN** 写事务发现新 blob 已被并发 sweep 删除
- **THEN** 返回 409 `blob_not_found`，Bot/Project 行与引用不变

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

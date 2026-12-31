# identity-access delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 本机密码恢复适用于项目存储后端

忘记密码的本机恢复 MUST 在项目选择的 SQLite core 上工作：`keel admin reset` MUST 设置一次性临时密码、在同一存储事务内撤销该账号全部 `auth_sessions`、写入 `password.reset` 审计事件，并保持下次登录强制改密。命令 MUST 通过存储层语义接口完成，MUST NOT 直接修改 SQLite 文件或绕过会话吊销。`core_mount` 指向 `engine = "postgres"` mount 的项目 MUST 在配置加载阶段以 typed `storageengine.ErrUnknownEngine` 错误拒绝，不打开任何文件。

#### Scenario: SQLite 项目恢复

- **WHEN** SQLite 项目的管理员账号忘记密码
- **THEN** `keel admin reset --project <dir> --username <name>` 成功
- **AND** 旧密码立即失效，该账号原有会话全部被吊销
- **AND** 使用临时密码的下一次登录被要求改密

#### Scenario: PostgreSQL 项目不回退

- **WHEN** 项目配置的 core mount 是 `engine = "postgres"`
- **THEN** 配置加载以 typed `storageengine.ErrUnknownEngine` 错误拒绝（提示只支持 sqlite）
- **AND** 不打开任何连接或文件，也不绕过 SQLite-only 的内核约束

### Requirement: 账号显示名可经 HTTP 修改

系统 MUST 提供 `PATCH /v1/accounts/{id}`，且它 MUST 是唯一可经 HTTP 修改账号显示名的入口。请求体 MUST 只接受 `displayName` 一个字段；`username`、`kind`、`isSuperAdmin` MUST NOT 经该路由写入，未知字段 MUST 返回 400 而不是被忽略。写入 MUST 走 `account.manage`（与 `POST /v1/accounts`、`POST /v1/accounts/{id}/disable` 同一权限键），MUST NOT 要求新的权限键。扩展 MUST 在唯一引擎 SQLite 上生效，且不引入 schema 变更。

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

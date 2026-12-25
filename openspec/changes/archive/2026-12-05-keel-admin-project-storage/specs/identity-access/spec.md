## ADDED Requirements

### Requirement: 本机密码恢复适用于项目存储后端

忘记密码的本机恢复 MUST 在项目选择的 SQLite 与 PostgreSQL 后端上保持同一语义：
`keel admin reset` MUST 设置一次性临时密码、在同一存储事务内撤销该账号全部
`auth_sessions`、写入 `password.reset` 审计事件，并保持下次登录强制改密。命令 MUST
通过存储层语义接口完成，MUST NOT 直接修改 SQLite 文件或绕过会话吊销。

#### Scenario: SQLite 项目恢复

- **WHEN** SQLite 项目的管理员账号忘记密码
- **THEN** `keel admin reset --project <dir> --username <name>` 成功
- **AND** 旧密码立即失效，该账号原有会话全部被吊销
- **AND** 使用临时密码的下一次登录被要求改密

#### Scenario: PostgreSQL 项目不回退

- **WHEN** PostgreSQL 项目执行同一个 reset 命令
- **THEN** 临时密码、会话吊销与强制改密行为与变更前一致

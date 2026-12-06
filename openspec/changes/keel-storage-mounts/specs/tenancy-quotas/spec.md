# Spec delta: tenancy-quotas（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: 行级安全

启用 RLS 的 PostgreSQL mount MUST 对租户表使用 `FORCE ROW LEVEL SECURITY`；应用连接 MUST 是
非 owner 角色，并在事务内设置 `app.tenant_id`。跨租户查询 MUST 返回 0 行。SQLite mount
MUST 以“一租户一文件 + `tenant_meta` + 数据库触发器”提供等价的数据库级隔离；它不是 RLS，
MUST NOT 被描述为 RLS。一个部署的 tenant catalog 只属于 core mount；board/superagent
mount 的租户行不改变 tenant placement。

#### Scenario: 越权读取
- **GIVEN** RLS 已启用，连接角色非 owner
- **WHEN** 查询他租户的 session
- **THEN** 返回 0 行（对外表现为 404）

#### Scenario: SQLite 租户文件隔离
- **GIVEN** core mount 是 SQLite，两个租户各有一个 tenant 文件
- **WHEN** 一个租户的查询试图读取另一个租户的行
- **THEN** 文件边界与 guard trigger 拒绝该访问
- **AND** 该能力不被报告为 `row_level_security`

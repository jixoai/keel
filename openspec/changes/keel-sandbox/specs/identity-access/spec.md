# Spec delta: identity-access (keel-sandbox)

## ADDED Requirements

### Requirement: Sandbox 是三个独立的租户级权限键

permission-key registry MUST contain `sandbox.read` (normal), `sandbox.manage`
(high) and `sandbox.run` (high). Each key MUST be a tenant-level action
(`RelationNone`) with the closed scope set `tenant | all`; `own`/`team` grants MUST be
refused. The keys MUST be independent: `sandbox.read` MUST NOT authorize a run or a
definition write; `sandbox.manage` MUST NOT authorize a run; `sandbox.run` MUST NOT
authorize a definition write. A Bot's Harness narrowing MUST apply to all three keys
like every other key.

#### Scenario: 只读不能运行
- **GIVEN** 普通账号只被授予 `sandbox.read` + tenant
- **WHEN** 它请求 `sandbox.run`
- **THEN** 判定为 `missing_grant`

#### Scenario: 管理不能运行
- **GIVEN** 普通账号只被授予 `sandbox.manage` + tenant
- **WHEN** 它请求在沙盒内执行命令
- **THEN** 判定为 `missing_grant`

#### Scenario: 运行不能改定义
- **GIVEN** 普通账号只被授予 `sandbox.run` + tenant
- **WHEN** 它请求创建或更新沙盒
- **THEN** 判定为 `missing_grant`

#### Scenario: 拒绝 own/team scope
- **WHEN** 任一 sandbox 键被授予 `own` 或 `team` scope
- **THEN** 写入被拒绝，错误为无效 grant

#### Scenario: 超级管理员短路
- **GIVEN** 部署超级管理员账号
- **WHEN** 它请求任一 sandbox 动作
- **THEN** `Authorize` 短路允许

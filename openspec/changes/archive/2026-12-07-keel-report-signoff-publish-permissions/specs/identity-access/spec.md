# Spec delta: identity-access（keel-report-signoff-publish-permissions）

## ADDED Requirements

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

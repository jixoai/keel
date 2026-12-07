# Spec delta: identity-access（keel-report-read-key）

## ADDED Requirements

### Requirement: 报告读取是独立的可授权产品动作键

permission-key registry MUST 包含 `report.read`。该键 MUST 的 domain 为 `report`，display name
为 `Read reports`，risk 为 `normal`，relation MUST 为无资源关系，allowed scope MUST 为
`tenant | all` 的闭集。该键描述消费方产品对报告的查看动作，Keel MUST NOT 因新增键而存储报告
或定义报告状态机。

#### Scenario: 读取键在目录中
- **WHEN** 调用方读取 registry 元数据
- **THEN** `report.read` 显示名为 `Read reports`、risk 为 normal、无 relation、scope 为 tenant/all

#### Scenario: 拒绝越界 scope
- **WHEN** `report.read` 被授予 `own` 或 `team` scope
- **THEN** 写入被拒绝，错误为无效 grant

#### Scenario: 不放宽为资源键
- **WHEN** 调用方尝试把 `report.read` 声明为资源关系动作
- **THEN** 该声明不属于本目录的键语义；该键始终是无 relation 的租户级动作

### Requirement: 报告读取不蕴含签核或发布

`report.read` MUST 与其他报告键相互独立。持有 `report.read` 的账号 MUST 只能读取报告，
MUST NOT 因此获得 `report.signoff` 或 `report.publish`；反之，只持有签核或发布的账号也
MUST NOT 因此获得 `report.read`。部署超级管理员 MUST 由 `Authorize` 短路同时持有三者。
普通账号 MUST NOT 默认持有 `report.read`，只有被显式授予后该单键动作才 MUST 被允许。

#### Scenario: 只读账号不能审或发
- **GIVEN** 普通账号只被授予 `report.read` + tenant
- **WHEN** 它请求读取报告
- **THEN** 判定允许，scope 为 tenant
- **AND** 它请求签核或发布均为 missing_grant

#### Scenario: 审签账号不因此可读
- **GIVEN** 普通账号只被授予 `report.signoff` + tenant
- **WHEN** 它请求读取报告
- **THEN** 判定为 missing_grant

#### Scenario: 超级管理员无需授予
- **GIVEN** 部署超级管理员账号
- **WHEN** 它请求读取报告
- **THEN** 判定允许，effective scope 为 all 且不读取 grant 源

#### Scenario: Bot Harness 仍收窄
- **GIVEN** Bot 的账号被授予 `report.read` + tenant
- **AND** 该 Bot 的 Harness permissions 不含 `report.read`
- **WHEN** 该 Bot 请求读取报告
- **THEN** 判定为 missing_key

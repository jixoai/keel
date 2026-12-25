# Spec delta: identity-access（keel-lens-domain-keys）

## ADDED Requirements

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

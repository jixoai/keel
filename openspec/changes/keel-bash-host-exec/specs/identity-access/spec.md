# Spec delta: identity-access (keel-bash-host-exec)

## MODIFIED Requirements

### Requirement: 权限只做加法

有效权限 MUST 是账号直接 grant 与所有权限组 grant 的并集；同一 key 的多个 scope MUST 取
最大 scope（`own < team < tenant < all`）。系统 MUST NOT 支持显式 deny grant，MUST NOT 支持
权限组嵌套。授予者 MUST 只能授出自己持有的 `(key, scope)`；超级管理员除外。
**scope 是授权/委托的广度，不是资源可见性的替代品**：任何资源级 key 的单资源判定 MUST
同时满足 key 与关系元组；scope 为 `tenant`/`all` 也不能替代 relation。列表/聚合端点 MUST
使用引擎提供的可见性过滤器，MUST NOT 在 handler 里用 scope 跳过关系。
**范围限定**：本条约束对象是 permission-key grant（授权只增不减）；可执行策略
（`PermissionPolicy`，类型化资源视图规则）不属于 grant，不授予任何 key，其 `deny`
规则仅在可执行文件视图内拒绝命令，MUST NOT 被实现为负向 grant 或从 grant 表扣减权限。
`PermissionPolicy` MUST 是一等权限数据结构：按 subject（`tenant|account|bot|session`）
存储；对一条命令，链 `session → bot → account → tenant` 中每个有策略的 scope 按匹配规则模式
（deny > guardian > allow）或 `default` 决定，跨 scope 取最严（deny > guardian > allow），
仅当无任何 scope 有策略时用部署默认全开（`default: allow`，无规则）；运行时从实时声明求值
（不拷贝到子 subject）；其模式与优先级
（deny > guardian > allow > default、别名先解析到目标）MUST 与 sandbox 的
`CommandPolicy` 共用同一求值器，MUST NOT 存在第二套规则引擎（sandbox 定义的
`DefaultAllowAcknowledged` 仅约束虚拟注册表命令视图，会话宿主策略因 Owner 默认开放裁决
不设该确认项；两者都拒绝无任何非 deny 规则的 `default:"deny"` 策略）。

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

#### Scenario: 策略 deny 不是负向 grant
- **GIVEN** 账号 A 持有 `shell.exec` + tenant，且租户策略 `{default:"allow", rules:[{mode:"deny", name:"vite"}]}`
- **WHEN** 检查 A 的有效 grant 集合
- **THEN** `shell.exec` 仍在有效集合内；`vite` 只在可执行文件视图被拒绝，其他 key 的授权不变

#### Scenario: 缺省策略全开且不落子行
- **WHEN** 租户、账号、Bot、会话都没有 `shell.host_exec` 策略行
- **THEN** 有效策略为部署默认 `{default:"allow", rules:[]}`，且不自动创建任何子 subject 策略行

## ADDED Requirements

### Requirement: shell.exec.policy 是独立的租户级权限键

权限键注册表 MUST 新增 `shell.exec.policy`（RiskHigh、`RelationNone`、scope
`tenant|all`），用于读取与写入可执行策略文档。它 MUST 与 `shell.exec` 独立：
`shell.exec` 决定 `bash` 工具能否执行，`shell.exec.policy` MUST NOT 授权一次 shell
执行；`shell.exec` MUST NOT 授权策略读取或写入。`tenant-admin` 预置组 MUST 持有该键
（tenant scope），`bot-operator` MUST NOT 持有。键总数 MUST 同步更新
`internal/access/keys.go`、`web/src/data/permission-catalog.ts` 与目录总数断言。

#### Scenario: 未知键导致装配失败
- **WHEN** 权限目录声明 `shell.exec.policy` 但注册表未登记该键
- **THEN** `ValidatePermissionCatalog` 在 host 装配期失败

#### Scenario: 只持策略键不能执行命令
- **GIVEN** 主账号只被授予 `shell.exec.policy` + tenant
- **WHEN** 它调用 `bash {action:"run"}`
- **THEN** 返回 `permission_denied`，点名 `shell.exec`

#### Scenario: 只持执行键不能改策略
- **GIVEN** 主账号只被授予 `shell.exec` + tenant
- **WHEN** 它调用策略写接口
- **THEN** 返回 403 `forbidden`，点名 `shell.exec.policy`

#### Scenario: 预置组分工
- **WHEN** 检查内置权限组
- **THEN** `tenant-admin` 持有 `shell.exec.policy`（tenant），`bot-operator` 不持有

### Requirement: 可执行策略写入需要审批且必须审计

创建、更新或删除 `shell.host_exec` 策略 MUST 校验单策略语法（default、规则模式、
name/pattern/alias/executable、根目录 containment）；写入 MUST 按该 subject 的有效链
写入前 vs 写入后（候选替换该行）逐可解析可执行名比较，任一名称的决定变宽（deny >
guardian > allow）即构成 loosening，MUST 需要与变更绑定的 operator 审批句柄；删除策略
仅在至少一个名称变宽时才构成 loosening（否则中性）；自签句柄 MUST 被拒绝。每次拒绝或
获批的放松 MUST 写入审计（actor、subject、before/after revision、reason）；收紧写入
在持 `shell.exec.policy` 时直接生效并审计。

#### Scenario: 无句柄放松被拒
- **GIVEN** 租户策略 `default:"deny"`，调用者持有 `shell.exec.policy`
- **WHEN** 调用者把 default 改为 `allow` 且不带审批句柄
- **THEN** 写入被拒为 `policy_not_approved`，策略不变，并记录拒绝审计

#### Scenario: 自签句柄不算同意
- **WHEN** 调用者在请求体中提供自己生成的 consent 标识
- **THEN** 写入仍被拒为 `policy_not_approved`

#### Scenario: 收紧策略直接生效
- **GIVEN** 全开策略，调用者持有 `shell.exec.policy`
- **WHEN** 调用者新增 `{mode:"deny", name:"vite"}`
- **THEN** 写入成功，revision 递增，审计记录 actor、subject 与前后变更

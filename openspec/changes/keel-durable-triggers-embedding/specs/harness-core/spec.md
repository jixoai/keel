# harness-core delta (keel-durable-triggers-embedding)

## MODIFIED Requirements

### Requirement: 触发器去重与漏跑补偿

同一幂等键 MUST 只提交一条 `user.message`；进程内重复投递返回 `deduped`，跨重启由 kernel
requestId 去重。interval/cron MUST persist the last processed scheduled window on backends
that provide a durable catch-up cursor (v1: PostgreSQL only). On those backends a restart
MUST catch up from last-run, bounded by both a count limit and a lookback limit; overflow
MUST be merged/skipped with an audit and MUST NOT create a restart storm. A backend without
that cursor (v1: SQLite) MUST report `triggers.catchup=false` through `/v1/capabilities`,
mark definition status `catchup=unsupported`, MUST NOT fabricate catch-up or skipped audit,
and MUST resume from the current window with unchanged CRUD/fire semantics.定义 MUST 以数据库为唯一来源；引擎在启动时装载并在 create/update/
delete/enable-disable 时增量生效，MUST NOT 依赖进程内插件注册。每租户至多一个 scheduler
MUST 持有带心跳的 durable lease；lease 丢失 MUST 立即停止调度。在有 durable catch-up
cursor 的后端（v1: PostgreSQL）新持有者 MUST 从同一 `trigger_state` 继续；无 cursor 的
SQLite 从当前窗口继续。短暂重叠仍由幂等键保证至多一次提交。

#### Scenario: 重启后按 last-run 追赶但有界
- **WHEN** 进程停机跨越 K 个 interval/cron 窗口后重启
- **THEN** 至多补跑配置上限内的最近窗口，其余以 skipped 审计合并；同窗口不会产生第二条
  `user.message`

#### Scenario: SQLite restart has typed limitation
- **WHEN** a SQLite-backed process restarts across K scheduled windows
- **THEN** `triggers.catchup=false` is reported, scheduling resumes at the current window,
  and no catch-up or skipped audit is fabricated

#### Scenario: 重复投递不产生第二回合
- **WHEN** 同一个已成功的 webhook 幂等键在进程内被再次投递
- **THEN** 返回 `deduped:true`，账本仍只有一条 `user.message`

#### Scenario: 定义变更即时生效
- **WHEN** 运行中禁用一条 definition
- **THEN** 不再产生新窗口，手动 fire 被拒绝为 disabled，变更被审计

#### Scenario: lease 接管不重放
- **WHEN** 原 scheduler 停止后另一进程取得租户 lease
- **THEN** 在有 durable cursor 的后端（v1: PostgreSQL）新持有者从 `trigger_state` 继续，
  已处理窗口不产生第二条 `user.message`；SQLite 从当前窗口继续

### Requirement: 触发器并发与归属

每触发器 MUST 有在飞 fire 上限；超限 MUST 显式拒绝（429）或排队，MUST NOT 无界排队或静默
丢弃；拒绝 MUST 审计。一次成功 fire MUST 使目标会话立即可归属：初始任务卡随 fire 创建，
失败可见但不回滚已提交回合。definition MUST 带服务器设置的不可变 owner
（`builtin` / `pack:<id>` / `user:<account>`）、revision 与 Bot 归属；客户端 MUST NOT 选择
owner。manifest 的 `provides.triggers` id 在 v1 仅作静态清单，MUST NOT 自动生成定义；
`plugin:<id>` owner MUST NOT 在 v1 写入。

#### Scenario: 并发超限可解释
- **WHEN** 同一触发器已有 `maxConcurrent` 个 fire 在飞，第 N+1 个到达
- **THEN** 返回 429 + `Retry-After`（或明确的排队语义），并记录 throttled 审计

#### Scenario: 触发会话起步即有卡
- **WHEN** 一次 trigger fire 为没有任务的会话提交了第一条输入
- **THEN** 该会话的初始任务卡已存在，响应携带 `taskCardId`

#### Scenario: owner 不可伪造
- **WHEN** create 请求携带 owner 字段
- **THEN** 服务器忽略该字段并按调用者记录 `user:<account>`

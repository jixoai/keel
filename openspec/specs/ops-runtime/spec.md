# ops-runtime Specification

## Purpose

Keel 单机运行时的部署与运维契约：2GB 内存档、1000 会话/并发 run 的资源边界、drain/handoff、SIGKILL 恢复与运维可观测口径。

## Requirements

### Requirement: CI 绿门

每次推送 SHALL 运行：`go build ./...`、`go vet ./...`、`go test -race ./...`、web 构建和
容器构建。集成测试 MAY 使用 PG 18 服务容器来覆盖 `postgres` 引擎；默认构建和默认
`keel start` MUST 不要求 PG 服务。

#### Scenario: PR 检查
- **WHEN** 提交 PR
- **THEN** 上述门全部通过才可合并

### Requirement: 健康与就绪

系统 SHALL 提供 `/v1/health`（进程存活、bootId）与 `/v1/ready`（core mount 可达、迁移完成、
已启用模块的命名空间已打开）。就绪失败 MUST 返回 503。

#### Scenario: 数据库不可达
- **WHEN** core mount 或某个已绑定并启用的命名空间不可达
- **THEN** `/v1/ready` 返回 503，负载均衡器摘除实例
- **AND** 未绑定的 mount 不可达只报告 degraded，不使 readiness 失败

### Requirement: 指标

系统 SHALL 提供 Prometheus 文本指标，固定基数：流/队列/租约/mount/运行时；
MUST NOT 以 streamId/sessionId 作为标签。storage 指标 MUST 带 `mount` 和 `engine`
标签，且标签值来自配置中的有限集合。

#### Scenario: 抓取
- **WHEN** Prometheus 抓取 `/metrics`
- **THEN** 返回当前计数与直方图，series 数不随会话数增长

### Requirement: 优雅排水

关闭时服务 SHALL 先向 SSE 客户端发送 `event: drain`（含 `retry_after_ms`），
按速率关闭连接，再停止接受新连接；MUST NOT 一刀切断开。

#### Scenario: 发布
- **WHEN** 实例收到 SIGTERM
- **THEN** 客户端在数秒内收到 drain 并重连到其他实例，不丢事件

### Requirement: Product shell readiness applies its schema contract

`keel serve` / `keel start` MUST apply every schema its `/v1/ready` contract checks,
including the handoff audit tables, before the process can report ready. A fresh product
database MUST reach `/v1/ready` 200 without first running `cmd/runtime` or a manual
migration. When the migration fails, boot MUST fail with the schema error instead of
serving a permanently unready process.

#### Scenario: fresh product database
- **WHEN** `keel serve` starts against a database without `runtime_instances` or `handoffs`
- **THEN** it applies the handoff schema, starts serving, and `/v1/ready` returns 200

#### Scenario: existing database
- **WHEN** `keel serve` starts against a database that already has the handoff tables
- **THEN** the idempotent migration succeeds and readiness is unchanged

#### Scenario: migration failure
- **WHEN** the handoff schema cannot be applied
- **THEN** boot fails with a `handoff migrate` error and the process does not report
  ready

### Requirement: 运维命令按项目配置选择存储

`keel admin` 的本地运维子命令（`bootstrap`、`reset`、`tenant`、`quota`、`usage`）MUST 接受
`--project <dir>` 与可选 `--config <path>`，并用与 `keel serve` 相同的分层配置加载器
解析 `<dir>/keel.toml` 和 `<dir>/keel.local.toml`。存储 MUST 由生效文档的
`storage.core_mount` 指向的 mount 决定；该 mount MUST 是 SQLite，打开 control 数据库与
tenant 目录。`core_mount` 指向 `postgres` mount 时 MUST 在配置加载阶段以 typed 错误拒绝，
不打开任何连接或文件。

提供 `--project` 时 MUST NOT 回退到 `KEEL_DSN` 或本机开发 PostgreSQL；项目没有
`[[storage.mounts]]` 时 MUST 以非零码退出并说明缺少存储选择。未提供 `--project` 时 MUST
读取 `$KEEL_HOME/config.toml` 的同一 mount 模型；没有配置 MUST 失败。命令 MUST 通过存储层
语义接口读写，MUST NOT 在 CLI 中拼接 SQL 或直接修改数据库文件。

#### Scenario: SQLite 项目

- **WHEN** 项目配置 `storage.core_mount = "local"` 且 `local` 是 SQLite mount，执行
  `keel admin reset --project <dir> --username <name>`
- **THEN** 命令打开该项目的 SQLite control 数据库与对应 tenant 文件
- **AND** 不连接 PostgreSQL，也不要求 `KEEL_DSN`

#### Scenario: PostgreSQL 项目

- **WHEN** 项目配置的 core mount 是 PostgreSQL 且 `dsn_env` 能解析出 DSN
- **THEN** admin 命令在配置加载阶段以 typed `storage.core_mount` 错误非零退出
- **AND** 不打开 PostgreSQL 连接，也不回退到旧 `KEEL_DSN` 路径

#### Scenario: 项目缺少存储配置

- **WHEN** `--project` 指向的文档没有 `[[storage.mounts]]` 或没有 `core_mount`
- **THEN** 命令以非零码退出并报告缺少存储选择
- **AND** 不静默使用本机开发数据库

#### Scenario: 项目默认租户

- **WHEN** 项目设置 `[server] tenant` 且命令未显式给出 `--tenant`
- **THEN** bootstrap/reset 使用该租户 UUID

### Requirement: Health publishes the install identity

`GET /v1/health` MUST report the running process's `pid` (unchanged) and, on a
single-user desktop deployment, `homeId` (the absolute, cleaned `KEEL_HOME`)
and `version`. A deployment that is not locally owned MUST omit both. The
endpoint remains unauthenticated and always 200; the two new fields are
optional so an older peer answers the same shape.

#### Scenario: desktop instance
- **WHEN** a `keel start` desktop instance answers `/v1/health`
- **THEN** the body carries `pid`, `homeId` and `version`

#### Scenario: multi-tenant deployment
- **WHEN** a non-desktop deployment answers `/v1/health`
- **THEN** the body has no `homeId`/`version` field

### Requirement: The runtime publishes a graceful stop

`POST /v1/runtime/stop` MUST begin a shutdown drain (SSE streams flush, new
writes answer 503), MUST acknowledge before the process ends, and MUST then
call the host's stop path. It stays reachable during the drain. A deployment
with no stop path MUST answer 501 rather than pretending. A
locally-owned desktop instance MUST accept a loopback caller without
`KEEL_ADMIN_KEY`; every other deployment MUST keep the operator credential
(the route is operator-mode in the permission matrix). The in-app update path
and `POST /v1/runtime/drain` are unchanged.

#### Scenario: desktop upgrade stop
- **WHEN** a loopback caller posts `/v1/runtime/stop` to a desktop instance
- **THEN** the shutdown drain begins, the response is 200, and the process
  drains and exits

#### Scenario: daemon project
- **WHEN** a deployment wires no stop path
- **THEN** the route answers 501

#### Scenario: non-local caller
- **WHEN** a request without the operator key reaches the route on a deployment
  that is not locally owned
- **THEN** it is refused (401/503), never accepted

### Requirement: Liveness is separate from readiness

系统 SHALL 提供 `GET /v1/live` 作为 liveness 探针：只要进程与 HTTP 栈存活就返回
200，MUST NOT 访问 store、连接池或任何持久化依赖。`GET /v1/ready` 保留 store 就绪语义
（可达 + 运行 schema 已应用），失败 MUST 返回 503。`/v1/health` 的输出与行为 MUST NOT
改变。`/v1/live`、`/v1/health`、`/v1/ready` 在路由权限矩阵中 MUST 为 public，且在 auth
边、drain 拒绝与请求日志豁免中与 health 同等对待：容器/LB 探针在任何凭据存在之前
MUST 可达。draining 时 `/v1/live` MUST 仍返回 200（进程仍存活并在执行排水）。

#### Scenario: store down, process alive
- **WHEN** store 检查器返回连接失败，`GET /v1/live` 与 `GET /v1/ready` 同时被调用
- **THEN** `/v1/live` 返回 200 且不调用 store 检查器
- **AND** `/v1/ready` 返回 503 + `Retry-After`

#### Scenario: draining
- **WHEN** 进程进入 draining
- **THEN** `/v1/live` 仍返回 200，`/v1/ready` 返回 503 且 body 带 `draining:true`

### Requirement: Readiness probes are cached briefly and collapsed

`/v1/ready` 的 store 探针结果 SHALL 在成功时缓存 1.5s（窗口常量固定、时钟可注入），
失败时最多缓存 200ms；同一时刻 MUST 至多有一个真实探针在飞，并发请求共享其结果
（singleflight）。缓存与单飞 MUST 是并发安全的（`go test -race`）。首个调用方断连
MUST NOT 取消等待者依赖的那次探针。缓存 MUST NOT 掩盖真实故障：失败窗口过后，下一次
请求 MUST 真实探测；恢复的 store MUST 在下一次请求即报告就绪。检查器 panic MUST 仍发布
结果（`internal`）并清空单飞槽位，后续请求 MUST NOT 阻塞。

#### Scenario: cached success
- **WHEN** 一次真实探针成功，1.5s 内再次请求 `/v1/ready`
- **THEN** 不再调用 store 检查器，返回同一结果
- **AND** 1.5s 之后的下一次请求真实探测

#### Scenario: failure is not masked
- **WHEN** 一次真实探针失败，200ms 之后 store 已恢复并再次请求
- **THEN** 下一次请求执行真实探针并报告就绪，不等成功 TTL

#### Scenario: concurrent burst
- **WHEN** N 个请求在同一时刻未命中缓存
- **THEN** store 恰好被调用 1 次，N 个请求返回同一结果

### Requirement: Store probes are parallel and merged

`store.ProbeReady` SHALL 并行执行可达性（ping）与一次合并的 schema 查询，后者同时检查
必需表（锚定 `public`）与迁移列（跟随 `current_schema()`）；总预算 MUST 由最慢探针决定。
验收语义 MUST 与既有契约一致：缺必需表失败，缺迁移列或版本不匹配失败。`store.CheckReady`
MUST 保留（作为 `ProbeReady` 的包装）以保持既有调用方语义。SQLite profile MUST 报告同一
状态词汇，且其版本 PRAGMA 与表检查是两次独立往返，MUST 分别计时；PostgreSQL 的合并查询
MUST NOT 把 schema 耗时复制成 migration 耗时。`ReadyReport.Measured` MUST 列出本次真实计时
的步骤，供 HTTP/metrics 层只上报真实观测。

#### Scenario: missing table
- **WHEN** 某必需表不存在
- **THEN** 探针失败，`ready_state` 为 `schema`

#### Scenario: missing migrated column
- **WHEN** 表齐全但少一个迁移列（例如 `runs.loadout_generation`）
- **THEN** 探针失败，`ready_state` 为 `migration`

#### Scenario: sqlite states
- **WHEN** SQLite 控制库分别处于健康、版本不符、缺表、句柄关闭
- **THEN** 状态分别为 `ok`、`migration`、`schema`、`ping`（无 PG 依赖的测试覆盖）

#### Scenario: parallel bound
- **WHEN** ping 注入 150ms、合并查询注入 100ms
- **THEN** 总耗时为约 150ms（最慢者），而不是 250ms（两者之和）

### Requirement: Readiness reports state and cost, never internals

`GET /v1/ready` 的响应 SHALL 无条件包含 `ready_state` 与 `durations_ms`
（`ping`/`schema`/`migration`/`total`）。`ready_state` 来自封闭词汇
（`ping`|`schema`|`migration`|`ok`|`starting`|`draining`|`internal`）：`starting`
表示冷进程的等待者未及拿到首个探针结果（可重试），`draining` 表示正在排水（未探测
store），`internal` 表示检查器自身 panic（缺陷而非库故障）。draining 分支与未接 store
分支同样携带四点 `durations_ms`（全 0）。内部错误细节（主机名、表名）MUST 只进日志，
MUST NOT 出现在响应 body。`durations_ms` 中后端未单独计时的步骤 SHALL 为 `null`
（PostgreSQL 的合并查询不单独计时 migration），不得用其他步骤的耗时伪造。

#### Scenario: failure response
- **WHEN** 迁移列缺失导致 503
- **THEN** body 含 `ready_state:"migration"` 与 `durations_ms`
- **AND** 不含列名/表名/主机名
- **AND** 日志含完整错误

#### Scenario: draining response
- **WHEN** 进程处于 draining
- **THEN** 503 body 含 `ready_state:"draining"` 与全 0 的 `durations_ms`
- **AND** `draining:true`

#### Scenario: unmeasured step
- **WHEN** PostgreSQL 的合并 catalog 查询完成而没单独计时 migration
- **THEN** `durations_ms.migration` 为 `null`，且 `keel_ready_probe_seconds{probe="migration"}`
  不产生观测

### Requirement: Readiness publishes panics and bounded metrics

检查器 panic MUST NOT 遗留 singleflight 槽位：探针结果（`internal`）MUST 仍被发布并唤醒
全部等待者。指标 SHALL 提供 `keel_ready_probe_seconds{probe}` 与
`keel_ready_cached_total{result}`，标签值来自封闭词汇，注册进既有固定 registry；`probe`
只上报本次真实计时的步骤（未计时步骤不得上报 0 值），`result` 为 `hit|miss|shared|stale`
（四者之和等于走缓存路径的应答数）。

#### Scenario: checker panic
- **WHEN** 检查器在探针中 panic
- **THEN** 该次应答 `ready_state:"internal"` 且 503，singleflight 槽位被清空
- **AND** 后续请求（失败窗口过后）正常返回真实探针结果，不阻塞

#### Scenario: scrape
- **WHEN** Prometheus 抓取 `/metrics`
- **THEN** 出现 `keel_ready_probe_seconds{probe=...}` 与 `keel_ready_cached_total{result=...}`，
  series 数不随请求数增长

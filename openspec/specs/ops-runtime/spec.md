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

`keel admin` 的本地运维子命令（`bootstrap`、`reset`、`tenant`、`quota`）MUST 接受
`--project <dir>` 与可选 `--config <path>`，并用与 `keel serve` 相同的分层配置加载器
解析 `<dir>/keel.toml` 和 `<dir>/keel.local.toml`。存储 MUST 由生效文档的
`storage.core_mount` 指向的 mount 决定：SQLite mount 打开 control 数据库与 tenant 目录，
PostgreSQL mount 使用该 mount 的 `dsn_env` 解析出的 DSN。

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
- **THEN** admin 命令使用该 DSN，行为与原有 `KEEL_DSN` 路径一致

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

# ops-runtime Specification

## Purpose

Keel 单机运行时的部署与运维契约：2GB 内存档、1000 会话/并发 run 的资源边界、drain/handoff、SIGKILL 恢复与运维可观测口径。

## Requirements

### Requirement: CI 绿门

每次推送 SHALL 运行：`go build ./...`、`go vet ./...`、`go test -race ./...`、
容器构建。集成测试用服务容器（PG 18）。

#### Scenario: PR 检查
- **WHEN** 提交 PR
- **THEN** 上述门全部通过才可合并

### Requirement: 健康与就绪

系统 SHALL 提供 `/v1/health`（进程存活、bootId）与 `/v1/ready`（PG 可达、迁移完成）。
就绪失败 MUST 返回 503。

#### Scenario: 数据库不可达
- **WHEN** PG 连接失败
- **THEN** `/v1/ready` 返回 503，负载均衡器摘除实例

### Requirement: 指标

系统 SHALL 提供 Prometheus 文本指标，固定基数：流/队列/租约/PG/运行时；
MUST NOT 以 streamId/sessionId 作为标签。

#### Scenario: 抓取
- **WHEN** Prometheus 抓取 `/metrics`
- **THEN** 返回当前计数与直方图，series 数不随会话数增长

### Requirement: 优雅排水

关闭时服务 SHALL 先向 SSE 客户端发送 `event: drain`（含 `retry_after_ms`），
按速率关闭连接，再停止接受新连接；MUST NOT 一刀切断开。

#### Scenario: 发布
- **WHEN** 实例收到 SIGTERM
- **THEN** 客户端在数秒内收到 drain 并重连到其他实例，不丢事件

### Requirement: 本地开发数据库 CLI

`keel db` SHALL 统一管理本机开发用 PostgreSQL 18 集群，不依赖 Docker 或 shell 脚本。
子命令 MUST 包含 `start|stop|status|dsn|env|reset --yes`；默认数据目录
`$KEEL_HOME/dev-pg`（未设置时 `~/.keel/dev-pg`），`--dir` 可覆盖。

集群 MUST：

- 只监听 `127.0.0.1`；
- 使用随机密码，密码文件权限 0600；
- 拒绝 PostgreSQL 主版本 <18；
- 在端口被其它进程占用时拒绝启动；
- `reset` 只删除带 `PG_VERSION` 的自有数据目录，MUST NOT 删除其它目录；
- 已初始化后端口/库名/用户名不一致时 MUST 报错，MUST NOT 静默改用新值。

#### Scenario: 冷启动

- **WHEN** 本机还没有集群且执行 `keel db start`
- **THEN** 初始化并启动集群、创建数据库，输出可直接用于 `KEEL_DSN` 的 DSN

#### Scenario: 重复启动

- **WHEN** 集群已在运行且再次执行 `keel db start`
- **THEN** 不重复初始化，幂等输出同一 DSN

#### Scenario: 端口占用

- **WHEN** `127.0.0.1:<port>` 已被其它进程监听
- **THEN** `start` 以非零码退出并提示端口占用，不启动集群

#### Scenario: 重置保护

- **WHEN** `--dir` 指向一个非本工具创建的非空目录
- **THEN** `reset --yes` 拒绝删除并报错

### Requirement: 本地数据库自动初始化

`keel serve` 与 `keel admin` 在 `KEEL_DSN`/`--dsn` 未设置时 SHALL 自动确保本机开发用
PostgreSQL 18 集群可用（缺则初始化、停则启动、缺库则建库）并继续执行；提示只包含数据目录，
MUST NOT 把密码写入日志。

一旦显式设置了 `KEEL_DSN`/`--dsn`，这些命令 MUST 只使用显式 DSN，MUST NOT 自动初始化。
`--no-auto-db` 或 `KEEL_NO_AUTO_DB=1` 时，无 DSN MUST 以清晰错误退出，并提示
`keel db start` 或设置 `KEEL_DSN`。

#### Scenario: 首次 serve

- **WHEN** `KEEL_DSN` 未设置且本机没有开发集群，执行 `keel serve`
- **THEN** 自动初始化并启动本地集群，服务正常启动

#### Scenario: 显式 DSN

- **WHEN** `KEEL_DSN` 指向一个已有 PostgreSQL
- **THEN** 不创建、不启动本地开发集群，直接使用该 DSN

#### Scenario: 关闭自动

- **WHEN** 设置 `KEEL_NO_AUTO_DB=1` 且未设置 `KEEL_DSN`
- **THEN** `keel serve` 以非零码退出并提示设置 DSN 或运行 `keel db start`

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
`[storage] backend` 决定：`sqlite` 打开项目的 control 数据库与 tenant 目录，
`postgres` 使用 `dsn_env` 解析出的 DSN。

提供 `--project` 时 MUST NOT 回退到 `KEEL_DSN` 或本机开发 PostgreSQL；项目没有
`[storage]` 时 MUST 以非零码退出并说明缺少存储选择。未提供 `--project` 时 MUST 保持
原有 `KEEL_DSN` 行为与 PostgreSQL 限定。命令 MUST 通过存储层语义接口读写，MUST NOT
在 CLI 中拼接 SQL 或直接修改数据库文件。

#### Scenario: SQLite 项目

- **WHEN** 项目 `keel.toml` 选择 `storage.backend = "sqlite"` 且执行
  `keel admin reset --project <dir> --username <name>`
- **THEN** 命令打开该项目的 SQLite control 数据库与对应 tenant 文件
- **AND** 不连接 PostgreSQL，也不要求 `KEEL_DSN`

#### Scenario: PostgreSQL 项目

- **WHEN** 项目选择 `storage.backend = "postgres"` 且 `dsn_env` 能解析出 DSN
- **THEN** admin 命令使用该 DSN，行为与原有 `KEEL_DSN` 路径一致

#### Scenario: 项目缺少存储配置

- **WHEN** `--project` 指向的文档没有 `[storage]`
- **THEN** 命令以非零码退出并报告缺少存储选择
- **AND** 不静默使用本机开发数据库

#### Scenario: 项目默认租户

- **WHEN** 项目设置 `[server] tenant` 且命令未显式给出 `--tenant`
- **THEN** bootstrap/reset 使用该租户 UUID
- **AND** 显式 `--tenant` 或 `KEEL_SERVE_TENANT` 仍然优先

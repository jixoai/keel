# Spec delta: ops-runtime（keel-storage-mounts）

## MODIFIED Requirements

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

## REMOVED Requirements

### Requirement: 本地开发数据库 CLI

**Reason**: `keel db` manages an embedded/local PostgreSQL cluster that no longer ships. The default product storage is SQLite; PostgreSQL is an external mount.

**Migration**: Delete `keel db` and its tests. For development against PostgreSQL, run an external PG 18 server and configure a `postgres` mount with `dsn_env`; for local product work use the generated SQLite mount.

### Requirement: 本地数据库自动初始化

**Reason**: `keel serve`/`keel admin` no longer auto-initialize a local PostgreSQL cluster; storage comes only from explicit mount configuration.

**Migration**: Delete `ensureAutoDevDB`, `KEEL_NO_AUTO_DB`, `--no-auto-db` and the legacy `KEEL_DSN` fallback. `keel start` writes/loads a default SQLite mount; `keel serve`/`keel admin` fail with a typed “storage not configured” error when no mount is declared.

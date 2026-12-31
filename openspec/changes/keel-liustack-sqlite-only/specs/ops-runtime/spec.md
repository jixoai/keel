# ops-runtime delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 运维命令按项目配置选择存储

`keel admin` 的本地运维子命令（`bootstrap`、`reset`、`tenant`、`quota`、`usage`）MUST 接受 `--project <dir>` 与可选 `--config <path>`，并用与 `keel serve` 相同的分层配置加载器解析 `<dir>/keel.toml` 和 `<dir>/keel.local.toml`。存储 MUST 由生效文档的 `storage.core_mount` 指向的 mount 决定；该 mount MUST 是 SQLite，打开 control 数据库与 tenant 目录。`core_mount` 指向 `engine = "postgres"` 的 mount 时 MUST 在配置加载阶段以 typed `storageengine.ErrUnknownEngine` 错误拒绝，不打开任何连接或文件。

提供 `--project` 时 MUST NOT 回退到 `KEEL_DSN` 或本机开发 PostgreSQL；项目没有 `[[storage.mounts]]` 时 MUST 以非零码退出并说明缺少存储选择。未提供 `--project` 时 MUST 读取 `$KEEL_HOME/config.toml` 的同一 mount 模型；没有配置 MUST 失败。命令 MUST 通过存储层语义接口读写，MUST NOT 在 CLI 中拼接 SQL 或直接修改数据库文件。

#### Scenario: SQLite 项目

- **WHEN** 项目配置 `storage.core_mount = "local"` 且 `local` 是 SQLite mount，执行 `keel admin reset --project <dir> --username <name>`
- **THEN** 命令打开该项目的 SQLite control 数据库与对应 tenant 文件
- **AND** 不连接 PostgreSQL，也不要求 `KEEL_DSN`

#### Scenario: PostgreSQL 项目

- **WHEN** 项目配置的 core mount 是 `engine = "postgres"` 且带 `dsn_env`
- **THEN** admin 命令在配置加载阶段以 typed `storageengine.ErrUnknownEngine` 错误非零退出
- **AND** 不打开任何连接或文件，也不回退到旧 `KEEL_DSN` 路径

#### Scenario: 项目缺少存储配置

- **WHEN** `--project` 指向的文档没有 `[[storage.mounts]]` 或没有 `core_mount`
- **THEN** 命令以非零码退出并报告缺少存储选择
- **AND** 不静默使用本机开发数据库

#### Scenario: 项目默认租户

- **WHEN** 项目设置 `[server] tenant` 且命令未显式给出 `--tenant`
- **THEN** bootstrap/reset 使用该租户 UUID

### Requirement: Store probes are parallel and merged

`store.ProbeReady` SHALL 并行执行可达性（ping）与 schema 检查（必需表与迁移列）；总预算 MUST 由最慢探针决定。验收语义 MUST 与既有契约一致：缺必需表失败，缺迁移列或版本不匹配失败。`store.CheckReady` MUST 保留（作为 `ProbeReady` 的包装）以保持既有调用方语义。SQLite profile MUST 报告同一状态词汇，且其版本 PRAGMA 与表检查是两次独立往返，MUST 分别计时。`ReadyReport.Measured` MUST 列出本次真实计时的步骤，供 HTTP/metrics 层只上报真实观测。

#### Scenario: missing table
- **WHEN** 某必需表不存在
- **THEN** 探针失败，`ready_state` 为 `schema`

#### Scenario: missing migrated column
- **WHEN** 表齐全但少一个迁移列（例如 `runs.loadout_generation`）
- **THEN** 探针失败，`ready_state` 为 `migration`

#### Scenario: sqlite states
- **WHEN** SQLite 控制库分别处于健康、版本不符、缺表、句柄关闭
- **THEN** 状态分别为 `ok`、`migration`、`schema`、`ping`

#### Scenario: parallel bound
- **WHEN** ping 注入 150ms、schema 检查注入 100ms
- **THEN** 总耗时为约 150ms（最慢者），而不是 250ms（两者之和）

### Requirement: Readiness reports state and cost, never internals

`GET /v1/ready` 的响应 SHALL 无条件包含 `ready_state` 与 `durations_ms`（`ping`/`schema`/`migration`/`total`）。`ready_state` 来自封闭词汇（`ping`|`schema`|`migration`|`ok`|`starting`|`draining`|`internal`）：`starting` 表示冷进程的等待者未及拿到首个探针结果（可重试），`draining` 表示正在排水（未探测 store），`internal` 表示检查器自身 panic（缺陷而非库故障）。draining 分支与未接 store 分支同样携带四点 `durations_ms`（全 0）。内部错误细节（主机名、表名）MUST 只进日志，MUST NOT 出现在响应 body。`durations_ms` 中后端未单独计时的步骤 SHALL 为 `null`，不得用其他步骤的耗时伪造。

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
- **WHEN** 一个步骤未单独计时
- **THEN** `durations_ms` 中该步骤为 `null`，且对应的 `keel_ready_probe_seconds{probe="..."}` 不产生观测

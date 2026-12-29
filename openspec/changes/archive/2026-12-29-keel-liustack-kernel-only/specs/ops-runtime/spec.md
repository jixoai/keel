# ops-runtime delta (keel-liustack-kernel-only)

## MODIFIED Requirements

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

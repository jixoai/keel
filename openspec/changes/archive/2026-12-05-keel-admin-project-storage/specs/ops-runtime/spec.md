## ADDED Requirements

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

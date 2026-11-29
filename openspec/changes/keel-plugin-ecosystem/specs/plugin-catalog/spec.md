# plugin-catalog

## ADDED Requirements

### Requirement: 官方插件目录由包清单生成

仓库 MUST 维护一个机读插件目录 `plugins/catalog.json`（schema
`keel.plugin-catalog/1`），其 `official[]` MUST 由 `plugins/*/plugin.yaml` 生成，
MUST NOT 手工编辑。生成与校验 MUST 复用安装路径的清单解析、字段校验、树校验、
`extensibility.json` 比对与 `engines.keel` 门。

#### Scenario: 包改动未重新生成目录
- **WHEN** 修改任一官方包的 `plugin.yaml`、文件树或版本，但没有运行 `keel plugin catalog --write`
- **THEN** `keel plugin catalog --check` 以非零退出并指出发生漂移的条目 id

#### Scenario: 手工编辑被拒
- **WHEN** 直接修改 `plugins/catalog.json` 的某条 official 条目
- **THEN** `--check` 从包重新生成并与文件逐条比较，报告该条目与清单不一致

### Requirement: 目录条目携带可核对的能力与完整性

每个 official 条目 MUST 包含 `id`、`name`、`version`、`description`、`kind`、
`layer`、`status`（`available|deferred`）、`engines`、`requires`、
`capabilities`（发布后的 tools/hooks/triggers/commands/cli/providers/slots）、
`permissions`、`source` 与 `integrity`；`source.path` MUST 等于 `plugins/<id>`（与
`--plugins` 文件系统根无关）。`source.ref` MUST 是**生成时被 hash 的包树所在的
commit/tag**，MUST NOT 由宿主版本或分支推导；同一目录所有 official 条目 MUST 使用同一个
ref；`source.url` MUST 精确等于该 ref 的 `plugins/<id>` 路径。`integrity` MUST 是包树
SHA-256（`algorithm: sha256`，`scope: package-tree`）。
`capabilities.tools` MUST 是模型实际调用的 wire-safe 发布名，而不是 sidecar 的本地名。

#### Scenario: 发布名进入目录
- **WHEN** 一个 sidecar 包声明本地工具 `search`，包 id 为 `keel.web-search`
- **THEN** 目录的 `capabilities.tools` 是 `keel_web-search_search`，与安装后模型可见名一致

#### Scenario: 未就绪的官方包不冒充可安装
- **WHEN** 官方包声明 `availability: deferred` 并给出 `availability_note`
- **THEN** 目录条目 `status` 为 `deferred`，CLI/API 展示原因，不把它呈现为可安装项

### Requirement: 目录通过 API 与 CLI 可读

`GET /v1/plugins/catalog` MUST 返回目录文档（`official[]` 与 `community[]`），
MUST 复用 `plugin.read` 权限，且 MUST 在没有插件管理器的部署上也可读。
`keel plugin list` MUST 从内嵌目录列出官方条目，MUST 用与 API 相同的规则校验内嵌
目录并在无效时非零退出；`--json` MUST 输出完整目录；`--community` MUST 只列社区
条目；`--all` MUST 列两者。

#### Scenario: 没有安装面也能列出官方包
- **WHEN** 部署没有 plugin manager，调用 `GET /v1/plugins/catalog`
- **THEN** 返回 200 与目录文档，而不是 503/空列表

#### Scenario: CLI 默认只显示官方
- **WHEN** 运行 `keel plugin list`
- **THEN** 只显示 official 条目；`keel plugin list --community` 只显示社区条目并带「不背书」说明

### Requirement: 目录校验版本门与完整性

目录生成与校验 MUST 对每个 official 包执行当前宿主版本的 `engines.keel` 门；
不兼容 MUST 失败并指出包 id、区间与运行版本。`engines.keel` 的**语法** MUST 在
没有宿主版本时也被校验（API 的只读校验路径）。条目 `integrity.digest` MUST 与
重新计算出的包树 hash 一致；不一致 MUST 视为目录漂移。`--write` MUST 要求显式
`--source-ref <tag|commit>`；`--check` MUST 读取目录中记录的 ref 重建并比对，
MUST NOT 从 ref 推导宿主版本。

#### Scenario: 显式 source-ref
- **WHEN** 提交包变更后运行 `keel plugin catalog --write --source-ref $(git rev-parse HEAD)`
- **THEN** 目录的 `source.ref` 是该提交，digest 是该提交树中包目录的 hash；随后提交目录

#### Scenario: 缺少 source-ref
- **WHEN** 运行 `keel plugin catalog --write` 而没有 `--source-ref`
- **THEN** 命令拒绝写入并以用法错误退出，不猜 `main` 或宿主版本

#### Scenario: 版本不兼容
- **WHEN** 用 `--keel-version 2.0.0` 生成一个 `engines.keel: ">=0.1.0 <1.0.0"` 的包目录
- **THEN** 生成失败并指出该包要求 `>=0.1.0 <1.0.0`、宿主是 `2.0.0`

#### Scenario: 完整性漂移
- **WHEN** 包内任一声明文件被修改而目录未重新生成
- **THEN** `--check` 比较条目内容（含 integrity）并失败

### Requirement: 目录不是第二注册表

目录 MUST NOT 取代 `GET /v1/plugins` 的已安装/已启用真源；安装、启用与卸载 MUST 仍只经
既有 `/v1/plugins/*` 生命周期与 durable 审批。DSH 覆盖矩阵
`plugins/keel.plugin-market/catalog.json` MUST 继续只表达能力覆盖，MUST NOT 被当作可安装
插件目录。

#### Scenario: 已安装状态不受目录影响
- **WHEN** 一个官方包被从本机卸载，但其目录条目仍存在
- **THEN** `GET /v1/plugins` 不再列出该已安装插件，而 `GET /v1/plugins/catalog` 仍列出可安装条目

#### Scenario: 覆盖矩阵与安装目录分开
- **WHEN** 查询 DSH 覆盖矩阵或官方安装目录
- **THEN** 两者是不同文件、不同 schema、不同用户入口；一个变化不要求另一个同步生成

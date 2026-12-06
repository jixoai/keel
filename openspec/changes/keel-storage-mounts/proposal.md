# Proposal: keel-storage-mounts

> 立项：2026-12-06。基线：`main` @ `a8731a3e`。
> 定位：**破坏性存储架构变更**。移除内嵌 PostgreSQL 运行时，SQLite 成为内嵌标准存储；
> 引入“引擎类型 → 命名挂载 → 数据域绑定”的多存储模型。不做配置/CLI/发布变体的向下兼容。

## Why

- 单体 PostgreSQL 二进制让发布与首启变重：`keel-full` 归档约 121 MB（PG 资产约 68 MB），
  `keel` 首启还要下载并校验 PG；离线、签名、首启失败面都被它放大。
- 存储层是“单后端替换”：`store.Open` 只选 `postgres|sqlite` 之一，SQLite 是 core 子集，
  大量方法 `ErrUnsupported`；board/superagent 各自维护 backend/DSN/path，没有统一的
  “可用存储、命名挂载、指定使用”模型。
- 目标是把 SQLite 做成默认、可离线、桌面可直接安装的标准存储，同时保留可替换性：
  多个命名存储模块可同时配置，引擎可列出，数据域可绑定到指定模块。

## What Changes

- **BREAKING** 配置：`[storage] backend/profile/dsn_env/sqlite_*` 与
  `[modules.board]`/`[modules.superagent]` 的存储键全部移除；改为
  `[storage] core_mount` + `[[storage.mounts]]`（`name`、`engine`、引擎设置）。
  旧键启动即报错并给出新示例，不翻译。
- **BREAKING** 发布：只发布单一 `keel` 二进制；删除 `keel-full`、`keel-lite`、
  `keel-pg-*`、内嵌/下载 PG 的所有代码与 CI 步骤；`keel db` 删除。
- **新模型**：Engine（`sqlite` 内置默认 / `postgres` 外部）→ Mount（唯一名字的引擎实例）
  → Binding（`core` 固定，`board`/`superagent` 可改绑；`plugins` 不是独立绑定，插件数据
  跟随其所属模块的 mount）。Mount 提供 `core/board/superagent` 三个命名空间。
- **SQLite 标准化**：SQLite 始终编译，成为默认 core 引擎；补齐当前 `accepted-501`
  的用户面能力（transcript search/export、command execution、trigger catch-up、
  subagent/external-session projection、supervisor counters、checkpoint pruning、
  `AddRefTx`），并建立性能基准与驱动替换闸门。
- **CLI/API/UI**：新增 `keel storage engines|mounts|status|test|bind|bindings`；
  `/v1/storage/engines|mounts|bindings|events`；Settings › Storage 页面列出引擎、
  挂载、健康与绑定矩阵，改绑提示重启生效。
- **注册表**：core schema 新增 `storage_bindings`、`storage_meta`、`storage_audit`；
  用库外 `storage-identity.json` 锚点 + 库内随机 deployment UUID 防止 core 误指空库；
  绑定写入带全局 revision 与审计；`keel storage reset-core` 提供显式重置/备份路径。
- **不做**：租户跨 mount 分片、UI 内创建/删除 mount、热切换绑定、跨引擎数据迁移、
  把 CAS/blob 文件纳入 mount、动态插件引擎、把 `plugins` 作为独立绑定域。

## Capabilities

### New Capabilities

- `storage-mounts`: 引擎描述符、命名挂载、数据域绑定、命名空间布局、注册表与
  打开/就绪语义、CLI/API/UI 的列出与选择行为。

### Modified Capabilities

- `deployment-config`: 存储拓扑从单 `[storage]` 后端改为命名 mount 列表 + core mount；
  旧存储键拒绝；mount 校验与路径来源。
- `storage-dialects`: 从“恰好一个后端”改为“多个命名 mount 同时存在、按域绑定”；
  board/superagent 不再各自持有 DSN，而是绑定 mount。
- `release-distribution`: 单一 `keel` 变体；删除 full/lite/PG 资产与体积门。
- `runtime-packaging`: 删除内嵌/下载 PG 运行时；单一二进制只带 web/native client。
- `distribution`: 单体二进制的本地面向从“内嵌 PG + 自动本地集群”改为“内嵌 SQLite +
  mount 配置”；删除 PG 运行树、`keel db` 和自动 dev PG 承诺。
- `ops-runtime`: 就绪/指标/运维命令从“PG 可达”改为“core mount + 已绑定命名空间”；
  删除本地开发数据库 CLI 与自动初始化要求。
- `lite-profile`: SQLite profile 从可选 lite 变体升级为默认产品图；删除 lite 专属发布物要求。
- `tenancy-quotas`: RLS 按 PG mount 生效，SQLite mount 以租户文件 + guard trigger
  提供隔离；跨 mount 不共享租户数据。

## Impact

- 代码：`internal/store`、`internal/store/sqliteadapter`、`internal/deploymentconfig`、
  `cmd/keel`（serve/admin/start/install/bundle/runtime_variant/db/board/superagent）、
  `internal/boardintegration`、`internal/pluginstorage`、`internal/kernel`、
  `internal/placement` 的装配边界；新增 `internal/storageengine`、`internal/storagemount`、
  `internal/storageregistry`。
- 发布：`.github/workflows/release.yml`、`scripts/package-self-contained.sh`、
  `cmd/keel/pgassets/**`、`cmd/keel/pg_embedded*.go`、文档与站点下载页。
- 边界：`cmd/runtime` 继续是独立的 PostgreSQL-only 容器运行时（Docker 入口），不纳入
  桌面 mount 图，也不承诺 `[[storage.mounts]]` 配置；`keel` 产品二进制和它分开演进。
- 数据：旧 SQLite 控制库/租户目录可由新 mount `path` 承接；外部 PG 可作为 postgres mount；
  内嵌 PG 数据目录不再有自带二进制，需外部 PG18 接管或全新开始；不提供跨引擎迁移。
  旧 board/superagent 路径/schema 通过 mount `namespaces` 覆盖承接；启动检测旧路径/旧
  `dev-pg` 并给出可复制的覆盖配置，不静默新建空 namespace。
- 兼容：Alpha 零兼容。旧 TOML、旧变体安装、旧 `keel db`/`--dsn` 全部不保留。

# Storage mounts

Keel 的存储不再是“全局选一个后端”，而是 **引擎（Engine）→ 挂载（Mount）→ 绑定（Binding）**：

- **Engine**：编译期内置的存储实现。v1 有 `sqlite`（内核/core 唯一引擎，内嵌）和 `postgres`（外部 DSN，仅供非 core 命名空间）。
- **Mount**：某个引擎的一个命名实例。名字唯一，持有位置（SQLite 控制库路径 / PostgreSQL
  DSN + schema），可提供 `board`、`superagent` 命名空间；`core` 只能由 SQLite mount 提供。
- **Binding**：把数据域映射到 mount。`core` 固定为 `storage.core_mount`（必须为 SQLite）；`board`、
  `superagent` 默认跟随 core，可改绑其他 mount（含外部 `postgres`），重启后生效。

一个部署只有一个 core mount（SQLite），租户目录/租户文件只属于它。其它 mount 只承载被绑定的模块
命名空间（权限上仅 `board`/`superagent`/plugins）；本轮不做租户跨 mount 分片，也不存在跨 mount 事务。

## 配置

```toml
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "required"
tenant = "<tenant-uuid>"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/var/lib/keel/keel.db"       # 控制库；租户目录默认 <path>.tenants
# tenants = "/var/lib/keel/tenants"  # 可选
busy_timeout = "5s"
wal_limit = 67108864
synchronous = "NORMAL"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEAM_DSN"            # 只写环境变量名，不写值；仅非 core 命名空间
schema = "keel"
profile = "cluster"                  # single|cluster
max_conns = 16
# 接管旧 board/superagent schema 时才需要：
[storage.mounts.namespaces]
board = "keel_board"
superagent = "keel_superagent"
```

规则：

- mount 名 `^[a-z][a-z0-9-]{0,31}$`，全局唯一。
- SQLite 与 PostgreSQL 的设置不能混用：SQLite 用 `path/tenants/busy_timeout/wal_limit/
  synchronous/fail_closed_on_sync_error`；PostgreSQL 用 `dsn_env/schema/profile/max_conns/
  disable_rls`。
- `[[storage.mounts]]` 是数组，按分层配置的数组规则**整体替换**；`keel.local.toml` 只写一个
  mount 会替换掉低层的全部 mount。`core_mount` 指向被替换掉的 mount 时启动失败。
- 两个 mount 不能解析到同一个 `(engine, location, schema)`；同一 mount 内 board/superagent
  不能指向同一文件/schema。
- `storage.core_mount` 必须指向 `engine = "sqlite"` 的 mount；指向 `postgres` 会在配置加载阶段以
  `storage.core_mount: storageengine: postgres cannot be the core mount` 拒绝（typed
  `storageengine.ErrPostgresCoreMount`），不打开任何连接或文件。
- 旧 `[storage] backend/dsn_env/sqlite_control/...` 与 `[modules.board] backend/...` 是破坏性
  删除，不翻译；`deploymentconfig` 的 `rejectLegacyStorageKeys` 按 key 拒绝（`*deploymentconfig.Error{Key:"storage.backend"}`，
  没有底层 sentinel），消息给出新的 `[[storage.mounts]]` 示例。它与 `core_mount` 指向 `postgres`
  的 typed `storageengine.ErrPostgresCoreMount` 是两条独立拒绝路径。裸 `store.Open(postgres://…)`
  会按 DSN 把后端解析为 PostgreSQL 并真的尝试打开 pgx 池、跑迁移（没有 typed 拒绝；`Backend=postgres`
  同），所以生产启动路径都在 `store.Open` 之前守卫：`rejectNonSQLiteLegacyStorage`
  （`cmd/keel/serve.go:637`）与 `cmd/runtime.openRuntimeStore`（`cmd/runtime/main.go:71`）以
  `store.ErrBackendUnsupported` 拒绝 `postgres://`/`Backend=postgres`；`store.resolveBackend` 只在
  矛盾选择（如 sqlite backend + PG DSN）时返回 `ErrBackendUnsupported`。

## 命名空间布局

SQLite mount（`path=/data/keel.db`）：

| 命名空间 | 位置 |
|---|---|
| core | `/data/keel.db` |
| tenants | `/data/keel.db.tenants/` |
| board | `/data/keel.board.db` |
| superagent | `/data/keel.superagent.db` |

PostgreSQL mount（`schema=keel`，仅非 core 命名空间）：

| 命名空间 | schema |
|---|---|
| core | —（core 只支持 SQLite mount，指向 postgres 会被配置校验拒绝） |
| board | `keel_board` |
| superagent | `keel_superagent` |

每个命名空间有自己的 migration ledger；缺失、外来或更新的 ledger 一律 fail closed。
`namespaces.{board,superagent}` 可覆盖，用于接管旧文件/旧 schema。

## 默认本地启动

`keel start` 首次运行使用**内置的 local mount**，在 `$KEEL_HOME/data/keel.db` 建库
（租户目录 `$KEEL_HOME/data/tenants`）；如果 `$KEEL_HOME/config.toml` 不存在，它会写入
一份等效配置（已存在则不覆盖），后续 `keel serve`/`keel admin` 直接复用。等效声明如下，
需要自定义 mount 时改用 `keel serve --project`：

```toml
version = 1
[storage]
core_mount = "local"
[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/Users/you/.keel/data/keel.db"   # keel start 写入绝对路径，不写环境变量
```

它不下载、不启动 PostgreSQL，也不需要 `KEEL_DSN`。需要 PostgreSQL 时，显式配置一个
`postgres` mount，并且**只能把它绑给 board/superagent/plugins 等非 core 命名空间**
（`keel storage bind board team-pg`）；`storage.core_mount` 不能指向 `postgres` mount
（配置加载即报 `storage.core_mount: storageengine: postgres cannot be the core mount`，
内核只绑定 `github.com/liustack/sqlite`）。

## 绑定

首次启动把 `core`、`board`、`superagent` 全部指向 core mount。绑定存在 core store 的
`storage_bindings` 表，带一个全局 `bindings_revision`：

```
keel storage bind board team-pg --project .
# 输出 restart_required=true
```

- 改绑只改变“下次启动打开哪个命名空间”，**不复制/移动/删除数据**。旧 namespace 留在原
  mount；UI 在目标为空时会警告。
- `core` 不可改绑；要换 core mount 只能用 `keel storage reset-core`（见下）。
- 已禁用模块的 binding 不打开命名空间；其 stale binding 只警告，不阻止启动。
- 写绑定用 `expected_revision` 做 CAS；冲突返回 409，不部分写入。

## 身份与防误指

core store 里 `storage_meta` 记录随机 `deployment_id`、`core_mount`、`core_location_hash`
和 `bindings_revision`。库外 anchor `storage-identity.json`（项目默认 `.keel/`，
`keel start` 默认 `$KEEL_HOME/`）记录同一个 `deployment_id`、core mount 和位置哈希。

启动矩阵：

| anchor | core 库 | 行为 |
|---|---|---|
| 无 | 空（无表） | 首启：迁移建表，登记表铸造随机 `deployment_id`，再写 anchor |
| 无 | 有数据（如旧 SQLite 控制库，已有表但无 mount 登记） | 接管（adopt）：先幂等建登记表（旧库没有 `deployment_id` 时铸造一个，已有则沿用），再**以库内身份为权威**回写 anchor（带 core mount 与位置哈希）；数据不搬、不换 ID |
| 无 | 半初始化的登记（有 binding 行但缺 `deployment_id`） | 拒绝（identity mismatch）：不猜测身份，先恢复库 |
| 有 | 空库或零字节文件（SQLite core） | 打开前拒绝：不创建文件、不初始化库 |
| 有 | SQLite 文件是外来库或更新的 schema | 拒绝：`application_id`/迁移 ledger 检查先失败，不改表 |
| 有 | 有，ID/挂载/位置一致 | 正常启动 |
| 有 | 有，ID/挂载/位置不一致（含库内无 `deployment_id`） | 拒绝：把 anchor 与库一起移动，或 `reset-core` |

“空库 + 有 anchor”在打开数据库之前就会被拦下（零字节文件也不会被初始化）；
“无 anchor + 已有数据”是**预期**的接管路径，alpha 阶段旧控制库第一次被 mount 模型打开时
就走它：身份来自库本身（已有 `deployment_id` 则沿用，旧库没有则在登记表初始化时铸造），
anchor 只是按库内身份补写，不是另一套身份。

`keel storage reset-core` 是唯一的显式重置路径：先备份 control/tenants/board/superagent
与 anchor，再生成新 `deployment_id` 并把 `core_mount`/`core_identity` 对齐到**当前**配置
（因此能恢复 core 改名/移动），bindings 与 revision 原样保留。每个 SQLite 库用只读连接
`VACUUM INTO` 做一致快照（备份阶段对运行中的进程也安全）；快照失败即中止，绝不复制 live
WAL；不是 SQLite 库的文件按原样复制。默认备份到
`<project>/.keel/storage-backups/<timestamp>/`（或 `$KEEL_HOME/storage-backups/`），
`manifest.json` 记录每个文件的备份方式。必须 `--yes`。**PostgreSQL core 在配置加载阶段即拒绝**（退出码
4）：Keel 不对文件备份外部数据库，运维先用外部 `pg_dump`，再把新 DSN 指向一个全新部署。
core 库不存在时拒绝（不会新建空库）。写入新身份时应先停掉 serve（成功后会提示
restart_required），否则运行中的进程仍持旧身份。

## CLI

```
keel storage engines
keel storage mounts
keel storage status [mount]
keel storage test <mount>
keel storage bind <core|board|superagent> <mount>
keel storage bindings
keel storage reset-core --project <dir> [--backup <dir>] --yes
```

`keel db` 已删除。`keel start --dsn` / `--no-auto-db` 已删除；存储只来自 mount 配置。

## HTTP API

```
GET  /v1/storage/engines
GET  /v1/storage/mounts
GET  /v1/storage/mounts/{name}
POST /v1/storage/mounts/{name}/probe
GET  /v1/storage/bindings
PUT  /v1/storage/bindings          # {bindings, expected_revision}
GET  /v1/storage/events            # SSE: 首帧 event: snapshot，随后 event: storage
```

- `/v1/storage/events` 需要 super-admin；首帧是当前 mounts+bindings 快照，之后 probe 成功
  或 binding 提交会推送 `{type:"mount"|"bindings", ...}`（只含 mount 名/health/revision/
  scope，不含 DSN）；15s `: ping` 心跳，浏览器走 fetch-stream（EventSource 带不了
  Authorization）。未接线时 503 + `storage_events_unavailable`，`storage.events=false`。

- 需要 super-admin；`storage.manage` 能力位控制 UI 是否可写。
- 响应只返回 `dsn_env` 名、SQLite 路径、PG host/database 的脱敏投影；永不返回 DSN/密码。
- probe 只读（stat / DSN parse / ping），不创建、不迁移未绑定 namespace。
- 绑定写入返回 `restart_required=true`；审计写 `storage_audit`。

## 旧数据怎么接

| 旧 | 新 |
|---|---|
| `storage.backend=sqlite` + `sqlite_control`/`sqlite_tenants` | `[[storage.mounts]] engine="sqlite" path=<control>`；`tenants` 默认 `<control>.tenants` |
| `storage.backend=postgres` + `dsn_env` | **拒绝**，无等价 core 映射。任一旧 `[storage] backend` key 由 `deploymentconfig` 按 key 拒绝（`*deploymentconfig.Error{Key:"storage.backend"}`，`Err == nil`，消息给出 `[[storage.mounts]]` 示例）；新配置里把 `storage.core_mount` 指向 `postgres` 才以 typed `storageengine.ErrPostgresCoreMount` 拒绝；裸 `store.Open(postgres://…)` 会尝试打开 PG 池（无 typed 拒绝），生产启动路径在 `store.Open` 之前以 `store.ErrBackendUnsupported` 拒绝（`rejectNonSQLiteLegacyStorage` / `cmd/runtime.openRuntimeStore`）。外部 `postgres` mount 只能服务非 core 命名空间（board/superagent/plugins） |
| `[modules.board] sqlite_path` | 把 board 绑到同一个/另一个 mount；需要旧文件时用 `namespaces.board` 覆盖 |
| `[modules.board] dsn_env/schema` | 建一个 `postgres` mount，`namespaces.board` 指向旧 schema，`keel storage bind board <mount>` |
| 旧 superagent `schema`/file | 同上，用 `namespaces.superagent` |
| `$KEEL_HOME/dev-pg` | 不再有自带 PG 二进制；用外部 PG18 接管或全新开始，不自动搬迁 |
| `keel-full`/`keel-lite` | 不再发布；重装单一 `keel` |

新二进制首次启动前，先备份 control、tenant 目录、board 文件和 superagent 文件，并验证
restore。旧 board/superagent 路径不会被自动搬迁：要让新进程打开旧文件/旧 schema，就把
它们写进 `[storage.mounts.namespaces]`（或把 scope 绑到承载它们的 mount）；不指向的旧目录
会留在原地，新 mount 打开的是它自己派生的空 namespace。旧配置键（`[modules.board]`/
`[modules.superagent]` 的 `backend`/`dsn_env`/`sqlite_path`/`schema` 等）在加载时按 key
报错并指向 `keel storage bind`，不会静默翻译。

## 备份与恢复

- SQLite：停止进程后复制 control + tenants 目录 + board/superagent 文件；在线可用
  `VACUUM INTO` 生成一致快照（按文件分别执行）。
- PostgreSQL：使用外部 `pg_dump`/物理备份；Keel 不提供跨引擎导出。
- 恢复后保持 anchor 与 core 数据一起移动；只移动数据库不移动 anchor 会被身份检查拒绝。

## 故障排查

| 现象 | 检查 |
|---|---|
| 启动报 core identity mismatch | anchor 与 core 库是否来自同一次部署；是否把 core 指到空库；需要时 `reset-core` |
| 启动报 mount 未配置但仍绑定 | 恢复该 mount，或 `keel storage bind <scope> <other>` 后重启 |
| board 数据“不见了” | 改绑不会搬数据；检查旧 mount 的 board namespace 是否还在 |
| PG mount 不可达 | `dsn_env` 是否设置、网络/权限、`profile` 是否匹配；`keel storage test <mount>` |
| SQLite 写忙 | 单进程模型；不要多进程共享同一 SQLite mount；检查 `busy_timeout` |
| 旧配置启动失败 | 按错误里的 `[[storage.mounts]]` 示例改写；旧键不翻译 |

## 边界

- 不做租户跨 mount 分片；租户目录只属于 core mount。
- 不做跨 mount 事务/外键；board/superagent 是独立命名空间。
- 不做 UI 内创建/删除 mount；mount 是配置文件。
- 不做跨引擎数据迁移。
- CAS/blob 字节不在 mount 内；mount 只管数据库命名空间。
- `postgres` 只作为外部 mount provider 服务 board/superagent/plugins 命名空间，不能作为
  core/内核后端；内核迁移、租约、SSE 唤醒和 placement 全部走 liustack/sqlite。
- `cmd/runtime`/Docker 已改为 SQLite 运行时（`KEEL_DSN=sqlite:/data/runtime.db`，`/data`
  卷），不再使用 PostgreSQL 服务；它仍不使用 `[[storage.mounts]]` 模型。
- 动态/插件式引擎不在 v1；引擎接口为后续扩展保留。

# Storage mounts

Keel 的存储不再是“全局选一个后端”，而是 **引擎（Engine）→ 挂载（Mount）→ 绑定（Binding）**：

- **Engine**：编译期内置的存储实现。v1 只有 `sqlite`（内嵌默认）和 `postgres`（外部 DSN）。
- **Mount**：某个引擎的一个命名实例。名字唯一，持有位置（SQLite 控制库路径 / PostgreSQL
  DSN + schema），可提供 `core`、`board`、`superagent` 三个命名空间。
- **Binding**：把数据域映射到 mount。`core` 固定为 `storage.core_mount`；`board`、
  `superagent` 默认跟随 core，可改绑其他 mount，重启后生效。

一个部署只有一个 core mount，租户目录/租户文件只属于它。其它 mount 只承载被绑定的模块
命名空间；本轮不做租户跨 mount 分片，也不存在跨 mount 事务。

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
dsn_env = "KEEL_TEAM_DSN"            # 只写环境变量名，不写值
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
- 旧 `[storage] backend/dsn_env/sqlite_control/...` 与 `[modules.board] backend/...` 是破坏性
  删除，不翻译；启动会给出新格式示例。

## 命名空间布局

SQLite mount（`path=/data/keel.db`）：

| 命名空间 | 位置 |
|---|---|
| core | `/data/keel.db` |
| tenants | `/data/keel.db.tenants/` |
| board | `/data/keel.board.db` |
| superagent | `/data/keel.superagent.db` |

PostgreSQL mount（`schema=keel`）：

| 命名空间 | schema |
|---|---|
| core | `keel` |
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
`postgres` mount 并把 `core_mount` 指向它（或只把 board/superagent 绑过去）。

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
| 无 | 空 | 首启：写随机 ID + anchor |
| 有 | 空 | 拒绝：疑似把 core 指到新库 |
| 有 | 有，ID/位置一致 | 正常启动 |
| 有 | 有，ID/位置不一致 | 拒绝：移动 anchor 或 reset-core |

`keel storage reset-core` 是唯一的显式重置路径：先备份 control/tenants/board/superagent
与 anchor，再生成新 `deployment_id` 并把 `core_mount`/`core_identity` 对齐到**当前**配置
（因此能恢复 core 改名/移动），bindings 与 revision 原样保留。每个 SQLite 库用只读连接
`VACUUM INTO` 做一致快照（备份阶段对运行中的进程也安全）；快照失败即中止，绝不复制 live
WAL。默认备份到 `<project>/.keel/storage-backups/<timestamp>/`（或
`$KEEL_HOME/storage-backups/`），`manifest.json` 记录每个文件的备份方式。必须 `--yes`；
PG core 拒绝（先用外部 `pg_dump`，再指向全新 DSN）。core 库不存在时拒绝（不会新建空库）。
写入新身份时应先停掉 serve（成功后会提示 restart_required），否则运行中的进程仍持旧身份。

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
| `storage.backend=postgres` + `dsn_env` | `[[storage.mounts]] engine="postgres" dsn_env=<same>` + `core_mount` |
| `[modules.board] sqlite_path` | 把 board 绑到同一个/另一个 mount；需要旧文件时用 `namespaces.board` 覆盖 |
| `[modules.board] dsn_env/schema` | 建一个 `postgres` mount，`namespaces.board` 指向旧 schema，`keel storage bind board <mount>` |
| 旧 superagent `schema`/file | 同上，用 `namespaces.superagent` |
| `$KEEL_HOME/dev-pg` | 不再有自带 PG 二进制；用外部 PG18 接管或全新开始，不自动搬迁 |
| `keel-full`/`keel-lite` | 不再发布；重装单一 `keel` |

新二进制首次启动前，先备份 control、tenant 目录、board 文件和 superagent 文件，并验证
restore。旧 board/superagent 路径如果存在但未通过 `namespaces` 指向，启动会检测并提示，
不会静默新建空 namespace。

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
- `cmd/runtime`/Docker 仍是 PostgreSQL-only 容器运行时，不使用 `[[storage.mounts]]`。
- 动态/插件式引擎不在 v1；引擎接口为后续扩展保留。

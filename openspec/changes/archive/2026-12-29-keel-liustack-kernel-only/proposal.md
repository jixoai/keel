# Proposal: keel-liustack-kernel-only

> 立项：2026-12-28（issue #679，Owner T0 裁决）。基线：`main` @ `1d246e147`。
> 定位：**内核只绑定 `github.com/liustack/sqlite`；PostgreSQL 只能作为外挂存储器
> （非内核命名空间的外部 mount provider）；liustack 的 cdc/queue 高级能力用于生产订阅面。**

## Why

Owner 裁决（2026-12-28）：

> 为什么还有 PG？我不是说过吗？内核只有 liustack/sqlite。PG 只能通过外挂成一个存储器来提供服务。
> liustack/sqlite 直接做成系统级的内部存储，我们所有的数据都往这个去存储。
> 并且它是支持订阅的。liustack/sqlite 有很多 SQLite 没有的高级特性。

main `1d246e147` 违反该裁决的现状：

- 生产内核双后端：`cmd/keel/serve.go` 在 `backend == sqlite` 外仍调用
  `kernel.NewPG`；`cmd/runtime` 是 PostgreSQL-only 运行时；`Dockerfile` 构建它；
  `kernel.NewPG`/`PGStore`、`placement.PGStore` 等仍是生产可执行路径。
- `storage.core_mount` 可指向 `postgres` mount；`storagemount` 仍为 PG core 创建
  schema、打开 core store、管理锚点。
- 生产代码对 `github.com/liustack/sqlite/cdc`、`/queue` 的 import 为 0；会话 SSE
  跨进程唤醒由自建 `PRAGMA data_version` 200ms 探针 + 进程内 event bus 承担。
- `internal/kernel/sqlite.go` 头部仍声称 placement admission/promotion 与
  compaction-task 未实现（实际已在 parity 批次补齐，注释与文档过期）。

## What Changes

### 1. 内核只绑定 liustack/sqlite

- `cmd/keel/serve.go` 始终构造 `kernel.NewSQLite(st, opts...)`，并拒绝任何非 SQLite
  的 core store（typed error）。
- `cmd/runtime` 改为 SQLite 运行时：`openRuntimeStore` 打开 SQLite core（`-dsn` /
  `KEEL_DSN` 支持 `sqlite:<path>`，默认本地路径），拒绝 PostgreSQL DSN（typed
  config error）；内核用 `kernel.NewSQLite`，placement 走 SQLite 租户文件实现。
- `Dockerfile` / `docker-compose.yml` 改为构建 `cmd/runtime`（SQLite）并挂载一个
  `/data` 命名卷；删除 PostgreSQL 服务/依赖与 PG-only 声明。`docker-compose.yml`
  不再启动 PostgreSQL。
- `internal/kernel/pg.go` 的 `NewPG` 重命名为 `NewPGTestOnly` 并明确标注为
  仅遗留 PostgreSQL 集成测试使用的 legacy seam；生产 boot 路径不引用它、不引用
  `PGStore`/`PGOption`。`NewPGTestOnly` 不再是生产入口。
- `internal/placement/wiring` 拒绝非 SQLite store（typed error），不再有 PG 分支。
- 架构门禁：production Go 源码（非 `_test.go`）不得出现 `kernel.NewPG`/
  `kernel.NewPGTestOnly`/`PGOption`/`placement.NewPGStore` 于 `cmd/keel`、
  `cmd/runtime`；`internal/kernel`、`internal/placement`、`internal/placement/wiring`、
  `cmd/keel`、`cmd/runtime` 不得直接 import `github.com/jackc/pgx`。

### 2. PG 只能是外挂存储器

- `storageengine.ValidateMounts` 拒绝 `storage.core_mount` 指向 `postgres` mount，
  返回 typed sentinel `ErrPostgresCoreMount`（配置错误级）。`storagemount.Open` /
  `StoreConfig` 同样拒绝（typed error），不创建任何文件/schema/连接。
- `keel storage reset-core` / CLI 在文档里保留“PG core 已被拒绝”的说明与测试。
- `[[storage.mounts]] engine="postgres"` 仍保留给非内核命名空间：`board` /
  `superagent` / 插件数据命名空间；`internal/storagemount/probe.go`、
  `internal/pluginstorage/postgres.go`、`internal/store/pgadapter` 仅服务这些外部
  mount provider。

### 3. 接入 liustack cdc/queue 作为会话事件订阅/唤醒主通道

- 新增 `internal/store/cdc_watch.go`：每个活跃租户启动一个 cdc follower——
  在 tenant 文件上用专用无 authorizer 连接调用 `cdc.Watch(ctx, db, "events")`，
  `queue.Last` 取位置后 `queue.Follow` 按提交顺序读取每个变化，按变更消息的
  `tenant_id` / `session_id`（events 复合主键）分发给本进程的 SSE 订阅者。
  每个进程独立 `Follow`，因此每个 serve 进程都收到每个会话事件（cdc 的
  `Consume` fan-out 是每条变化只给一个订阅者，不适用）。
- 删除自建方向：移除 `internal/store/event_bus.go` 的进程内 session
  event bus 与 `PublishSessionEvent` 手工唤醒调用；`SubscribeSessionEvents` 保持
  原签名，但由 cdc watcher 通道驱动。`cdc.ErrChangesLost`、`queue.ErrGap`、
  watcher 重启均触发粗粒度 wake（订阅者按事件账本重读）；`Watch` 安装触发器
  先于返回，因此启动后提交的写入一定有变更；watcher 就绪时发布一次基线 wake
  关闭“订阅后、watcher 就绪前”的窗口。
- 保留 `internal/store/tenant_watch.go` 的 `PRAGMA data_version` 探针给 **identity
  SSE**（`SubscribeIdentityEvents`）：identity 行分散在多张身份表上，逐表 cdc
  会产生大量触发器与写放大，且 identity 事件本来就是粗粒度 `all` 失效；探针
  作为单文件粗粒度检测仍是合适工具。理由写入 `design.md`。
- 测试：跨进程（真实子进程）wake、同进程提交延迟、回滚不 wake、watcher 生命周期
  /关闭/冷启动、重启恢复（watcher 在已有队列/触发器文件上重启后继续交付）、
  `cdc.ErrChangesLost`/`ErrGap` 粗唤醒。

### 4. SQLite kernel 补齐与文档修正

- 删除 `internal/kernel/sqlite.go` 过期注释（placement admission/promotion 与
  compaction-task 已实现并有测试）；补齐 `SQLiteStore` 的 `ExternalStore` seam
  （`UpsertExternalSession`/`SetExternalStatus`/`MarkBackendUnavailable`/
  `GetExternalSession`/`ListExternalSessions`），使 SQLite 成为完整内核后端。
- `cmd/runtime` 需要 `usage_ledger` 的 SQLite 实现：tenant schema v34 新增
  `usage_ledger` 表（与 PostgreSQL 同列/约束语义，tenant_id 先行，微秒整数时间），
  `Store.AppendUsage`/`SumUsage` 增加 SQLite 分支（沿用 `record`/`settled` 升级
  语义与 exactly-one-upgrade 条件）。
- 更新 `docs/SQLITE.md`、`docs/STORAGE-MOUNTS.md`、`docs/ARCHITECTURE.md`、
  `README.md`、相关 site docs 的断言、citation lock（仅在确认锚点后更新）。

## Impact

- 生产单二进制 `keel`（以及 `cmd/runtime` 容器镜像）零 PG 进程、零 DSN；所有内核
  数据落在 liustack/sqlite 的 control/tenant 文件。
- 外部 PostgreSQL 仍是 `board`/`superagent`/插件命名空间的合法外挂 mount provider；
  不再提供 PG core。
- 会话 SSE 跨进程延迟由自建 200ms 轮询改为 liustack 内建 ~0.1s poller；同进程
  走 driver 写入唤醒。
- 残余：identity SSE 仍用 data_version 探针（理由见 design.md）；`PGStore` 作为
  legacy 测试缝保留并改名 `NewPGTestOnly`，待 PG 集成测试迁移后再删除。

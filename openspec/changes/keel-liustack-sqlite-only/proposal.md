# Proposal: keel-liustack-sqlite-only

> 立项：2026-12-29。基线：`main` @ `866e182e3`（v0.40.0 合并后 rebase）。Owner 裁决（issue #749）：
> 「这个存储引擎是什么情况，怎么还有 PG，我 TM 都说了 PG 给我删干净，把 liustack/SQLite 作为
> 内置数据引擎充分利用起来听不明白吗？它不是 SQLite，它是私有的 SQLite，有很多高级特性，
> 不是你立即的那样。给我好好对接卧槽。」
> 本 change 取代 `#679`（允许可选外部 PostgreSQL mount 的 `keel-storage-mounts` 口径）：
> **PostgreSQL 彻底删除，alpha 零兼容；`github.com/liustack/sqlite`（v0.8.0）是唯一存储引擎，
> 并把它的高级特性对接进存储/实时/队列面。**

## Why

1. **Owner 裁决**：PostgreSQL 不是「可选外部 mount」而是必须删干净 —— engine、DSN 路径、
   pgx 依赖、内核/placement/board/plugin/handoff/tasklog/oauth/approval/notify 的 PG 实现、
   PG 测试、PG 文档、PG CI service、PG UI 行全部移除。Alpha 阶段零兼容：`engine = "postgres"`
   与旧 PG 键在配置加载阶段即被 typed 拒绝，不做翻译或兼容层。
2. **liustack/sqlite 是私有增强 SQLite，不是普通 SQLite**：它有 cdc（触发器 + 队列同事务
   捕获变更）、`queue`（同库消息队列，支持 Consume/Follow/Retain/Dead/Requeue）、group commit
   写合并、authorizer/limits/defensive mode、`replica`（S3/R2 连续备份）、query cache、
   多进程跨进程唤醒（~0.1s poller）等特性。当前仓库只用了 authorizer/limits/WAL 治理与
   **会话 SSE** 的 `cdc.Watch("events") + queue.Follow`；identity SSE 仍是本地
   `PRAGMA data_version` 探针（不能跨进程唤醒），`jobqueue` 仍是自建表，`replica` 未接。
   既然 PG 已删除，存储面必须把 liustack 这些能力当成内置引擎的正式能力来对接与评估，
   不再以「PG 有多强」为参照。
3. **可信证据**：删除后必须以可复跑的门禁证明「没有 PG」（module graph、源码导入、
   engine 注册表、配置拒绝、文件删除、构建/测试绿灯），并留下 grep / build / test 原始输出。

## What Changes

### 1. PostgreSQL 彻底删除（无兼容层）

- **引擎与配置**：删除 `internal/storageengine/postgres.go`、`internal/storagemount/postgres_core.go`
  与 `postgres_core_test.go`、`dsn_test.go`；`Builtins()` 只登记 `sqlite`；`ValidateMounts` 对
  `engine = "postgres"` 返回 typed `storageengine.ErrUnknownEngine`（supported engines: sqlite）；
  `deploymentconfig` 删除 `ErrPostgresCoreMount`，对 `dsn_env`/`schema`/`profile`/`max_conns`/
  `disable_rls` 按 key 拒绝（`removedPostgresMountKey`）。
- **store 与 pgx**：删除 `internal/store/pgadapter/`、`pgx_escape.go`、`pool_seam.go`、`rls.go`、
  `schema.sql`（2622 行 PG DDL）及 `store.go` 的 `//go:embed schema.sql`；`store.resolveBackend`
  拒绝 `postgres://`/`postgresql://`/未知 backend（`ErrBackendUnsupported`）；`go.mod` 移除
  `github.com/jackc/pgx/v5`、`pgpassfile`、`pgservicefile`、`puddle/v2` 与仅 PG 需要的依赖。
- **内核/放置/任务日志/审批/通知/oauth**：删除 `internal/kernel/pg*.go`（`pg.go`、`external_pg.go`、
  `pg_bounded.go`、`pg_drafts.go`、`pg_range.go`）、`internal/placement/pg.go`、
  `pg_run_adapter.go`、`internal/tasklog/pg.go`、`internal/mcp/oauth/postgres.go`；SQLite 实现
  改名/补齐：`kernel/sqlite_lease_errors.go`、`placement/sqlite_errors.go`、
  `tasklog/projection_sqlite.go`（`SQLiteProjection`）、`mcp/oauth/store.go`、
  `approval/store.go`、`notify/store.go`（`SQLiteStore`）、`harnessapi/session_query_sqlite_seam.go`
  与 `sessions_lister.go`（`SQLiteSessionLister`）、`harnessapi/session_query_sqlite.go`。
- **handoff / storageregistry**：`handoff/registry_db.go` 重写为 SQLite-only（去掉 embed
  schema、`DialectPostgres`、advisory lock、`::uuid`）；删除 `internal/handoff/schema/` 与
  `internal/kernel/schema/*.sql`（PG 迁移文件）；`storageregistry` 只保留 `DialectSQLite`。
- **插件/board/browser-port/file-plugin**：删除 `internal/pluginstorage/postgres.go`、
  `internal/boardintegration` 的 PG store/RLS 路径与全部 `*_pg_test.go`、
  `internal/pluginstore/storeadapter/store_test.go`（PG）、`internal/browserport` 的 PG 路径、
  `internal/fileplugin/manifest_store.go` 的 PG 分支；`fileplugin`、`pluginstore`、`boardintegration`
  只走 SQLite namespace。
- **命令**：`cmd/keel/serve.go` 删除 `--dsn`/`--storage` 兼容与 PG 分支；`cmd/runtime/main.go`
  的 `openRuntimeStore` 对 `postgres://` 返回 `store.ErrBackendUnsupported` 并只打开 SQLite；
  `cmd/r1diff` 只接受 `sqlite:<path>`（PG 重置路径删除）；`cmd/keel/doctor_storage.go` 只报告
  SQLite mount。
- **测试**：全部 `*_pg_test.go`、`KEEL_TEST_DSN` 门控、`-tags pgtest` 与
  `store/ready_probe_*` 的 PG 变体删除；原本仅在 DSN 设定下运行的集成测试改为**每个测试
  打开自己的临时 SQLite 文件**（`internal/httpapi/sqlite_test_store_test.go`、
  `internal/servicehost/sqlite_test_store_test.go`、`internal/usage/sqlite_test_store_test.go`、
  `internal/spillblob/blobstore_test.go`、`cmd/keel` 的 `openCollabTestStore` 等），不再有
  因缺 DSN 而 skip 的测试。
- **UI**：`web/src/data/storage-admin.ts`、`web/src/weights/settings/storage-panel.tsx` 及 TUI/harness 测试只展示
  `liustack/SQLite (embedded)` 引擎卡片与 SQLite mount 片段；`scripts/keel-storage-e2e/e2e.mjs`
  断言页面只出现 SQLite，不出现 PostgreSQL；i18n baseline 只做最小的删除/替换。
- **架构门禁**：`internal/architecture/kernel_sqlite_only_test.go` 重写：生产与测试文件都不许
  import `pgx`/`puddle`；生产源码不许出现 `kernel.NewPG(`、`PGOption`、`placement.NewPGStore`、
  `KindPostgres`、`BackendPostgres`、`DialectPostgres`、`ErrPostgresCoreMount`；删除的 PG
  定义文件不许复现；`Builtins()` 只登记 sqlite 且 `engine = "postgres"` 被拒绝；
  `cmd/keel/serve.go` 与 `cmd/runtime/main.go` 必须实际构造 `NewSQLite`（非空门）。
- **文档/CI/脚本**：`README.md`、`NOTICE`（keel-board v0.3.0）、`docs/SQLITE.md`、
  `docs/STORAGE-MOUNTS.md`、`docs/ARCHITECTURE.md`、`docs/RUNBOOK.md`、`site/docs/**`（EN+ZH）、
  `Dockerfile`/`docker-compose.yml` 清除 PG 声明；`.github/workflows/{ci,chaos,conformance,release}.yml`
  删除 `postgres:18` service、缓存 tar、`pg_isready`、`KEEL_TEST_DSN`、`-tags pgtest`、`KEEL_PG_CTR`；
  `scripts/**` 删除 PG helper（`lib/temp-pg.sh`）、PG lane（notify e2e）、`KEEL_TEST_DSN` 硬依赖
  与 `keel_write_serve_project`/`writeServeProject` 的 `--external-pg-env`/`dsnEnv`；
  `scripts/keel-config-smoke.sh`/`keel-board-phase1-gate.sh`/`board-phase2-gates.sh`/
  `acceptance-all.sh`/`conformance.sh` 改为无 DSN 运行；`site/citations.lock.json` 重新锁定到
  现存文件与行；`openspec/specs/**` 通过本 change 的 delta 去掉 PG 要求。

### 2. liustack 高级特性对接：identity SSE 改用 cdc/queue（本轮落地）

- `internal/store/tenant_watch.go` 完全重写：每个租户的 identity SSE 不再用
  `PRAGMA data_version` 轮询探针，而是拥有独立的 `cdc.Watch` + `queue.Follow` 监视器，跟随
  `identityCDCTables`（24 张身份/项目/沙箱/会话关系表：客户端 `all` 后会重读的投影；devices/
  model_settings/notification_devices/plugin_state/config/auth_events 等不跨进程监视，见
  design.md §3.1）；引用计数：首个 identity 订阅者启动，
  最后一个取消时停止并 `cdc.Unwatch` 触发器；失败按有界退避重试，退出后替换给仍在线的订阅者；
  启动基线与恢复各发一次粗粒度唤醒。
- `internal/store/cdc_watch.go` 抽出通用 `watchTenantCDC(ctx, tenantID, tables []cdcTableSpec,
  counter, beforeLast, onMessage, onWakes)`；会话 SSE 用 `sessionCDCTables = [{events}]`，
  identity 用 `identityCDCTables`；两者各自独立的 cdc 活跃计数与触发集合，互不卸载对方的
  `Unwatch`。`sqliteadapter/watch.go`（`WatchDataVersion`）与 `watch_test.go` 删除。
- 跨进程 wake 由真实双进程测试证明：`internal/store` 的 `TestSQLiteCrossStoreIdentityWakeup`、
  `TestSQLiteCrossStoreSessionEventWakeup`；`cmd/keel` 的 `TestEntityRealtimeCrossProcessSSE`
  （第二 OS 进程写身份表，第一进程 SSE 收到 `all`）。回滚不唤醒（`identity_bus_test.go`）。
- 兼容边界（设计记录）：`When` 不能在 INSERT 触发器上引用 `OLD`，`sessions` 表不设
  `UpdateOf`/`When`（每次事件追加的 session 行 UPDATE 也会唤醒 identity 流）；`identity` 表集合
  固定，不含 `events`（事件流由会话 watcher 负责）；每个进程必须使用同一组 cdc options
  （`cdc_watch.go` 注释已写明）。
- 其余 liustack 高级特性评估（`design.md` 的决策表）：`queue` 作为持久队列 vs `internal/jobqueue`、
  `replica`（R2/S3 连续备份）vs 现有 `VACUUM INTO`/文件复制备份、`event_bus`（进程内 identity
  fanout）、query cache、stats/sql-stats、group commit，本轮保留现状并给出后续 issue/触发条件，
  不假装已完成。

### 3. 证据与门禁（`openspec/changes/keel-liustack-sqlite-only/evidence/`）

- `no-pg-grep.txt`：`git grep -l pgx -- cmd internal | grep -v _test`（空）、
  `go list -m all | grep pgx`（空）、`git ls-files '*_pg*'`（空）、`git grep -n 'postgres' -- cmd internal`
  （仅拒绝路径与注释）。
- `gates.txt`：gofmt/vet/build/CGO_ENABLED=0 build、定向 `go test -count=1`（storageengine、
  storagemount、deploymentconfig、store、harnessapi、architecture、cmd/keel、kernel、placement、
  handoff、tasklog、notify、approval、storageregistry、httpapi）、race 子集、`nsh check`、
  定向 `nsh test --target tui`、Node 门（ui-composition/doctrine/kit/alignment/table-columns/
  i18n/weight/pages-coverage/site citations）、`git diff --check`、OpenSpec strict validate。
- `ui-storage.txt`：存储设置页 DOM/TUI 断言只显示 `liustack/SQLite (embedded)` 与 SQLite
  mount 片段（playwright/Chromium 或 TUI 测试输出）。

## Impact

- **删除**：130 个文件（25 个非测试文件：生产 Go/DDL/schema/script；105 个测试文件含
  `*_pg_test.go`/PG-only 测试）＋ 4 个重命名（`store.go`→`store_sqlite.go` 等）、
  38 个新增（含 OpenSpec change）、397 个修改，共 569 个文件；`go.mod` 少 4 个模块与 2 个间接依赖。
- **行为**：`engine = "postgres"`、`dsn_env` 等配置被拒绝；`postgres://` DSN 被拒绝；无
  PostgreSQL service/DSN 依赖；identity SSE 改为 cdc/queue 跨进程唤醒；所有原 DSN 门控测试
  默认运行在各自临时 SQLite 文件上。
- **未完成/后续**：`jobqueue` 未切到 liustack `queue`（评估与条件见 design）；`replica` R2 备份
  未接（后续 issue）；多进程共享 SQLite 文件仍不在支持 profile（每文件一个写者）；Windows
  实机验收仍属独立门。

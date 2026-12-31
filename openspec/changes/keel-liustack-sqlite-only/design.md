# Design: keel-liustack-sqlite-only

> Issue #749 / Owner 裁决。基线 `main` @ `866e182e3`（v0.40.0 合并后 rebase）；本 change 取代 #679 的「可选外部
> PostgreSQL mount」口径。alpha 零兼容：不保留 PG 兼容层、翻译层或迁移垫片。

## 1. PostgreSQL 面审计与删除计划

### 1.1 源码面（已删除 / 已改 SQLite-only）

| 面 | 处置 |
|---|---|
| `internal/storageengine/postgres.go` | 删除；`Builtins()` 只登记 SQLite；`ValidateMounts` 对 `engine = "postgres"` 返回 `ErrUnknownEngine`（supported engines: sqlite） |
| `internal/storagemount/postgres_core.go`、`postgres_core_test.go`、`dsn_test.go` | 删除；`deploymentconfig` 删除 `ErrPostgresCoreMount`，改为按 key 拒绝 `dsn_env`/`schema`/`profile`/`max_conns`/`disable_rls`（`removedPostgresMountKey`） |
| `internal/store/pgadapter/`、`pgx_escape.go`、`pool_seam.go`、`rls.go`、`schema.sql` | 删除；`store.resolveBackend` 拒绝 `postgres://`/`postgresql://`/未知 backend（`ErrBackendUnsupported`）；`store.go` 去掉 `//go:embed schema.sql` |
| `internal/kernel/pg*.go`（`pg.go`、`external_pg.go`、`pg_bounded.go`、`pg_drafts.go`、`pg_range.go`） | 删除；`sqlite_lease_errors.go` 承接 `claimScanAttempts`/`errClaimCandidateLost`/`errClaimPlacementBlocked`/`isRetryableStorage`；`NewSQLite` 是唯一内核构造器 |
| `internal/placement/pg.go`、`pg_run_adapter.go` | 删除；`placement/sqlite_errors.go` 承接 `errPromotionContention`/`isTransientTx` |
| `internal/tasklog/pg.go` | 删除；`tasklog/projection_sqlite.go` 提供 `SQLiteProjection`/`NewSQLiteProjection` |
| `internal/mcp/oauth/postgres.go` | 删除；`mcp/oauth/store.go` 提供 SQLite `Store`/`NewStore`（进程内 `(tenant, server)` 刷新锁，无 advisory lock） |
| `internal/approval/store.go` / `internal/notify/store.go` | 改为 SQLite-only（`approval` 无 PG 文件；`notify.SQLiteStore`） |
| `internal/harnessapi/session_query_pg.go`、`sessions_pg.go` | 删除/改名；`session_query_sqlite.go` + `session_query_sqlite_seam.go`、`sessions_lister.go`（`SQLiteSessionLister`） |
| `internal/pluginstorage/postgres.go` | 删除；`pluginstorage` 只打开 SQLite namespace |
| `internal/boardintegration` PG store/RLS | 删除 PG 路径与全部 `*_pg_test.go`；board 只走 SQLite `<control>.board.db` |
| `internal/handoff/registry_db.go`、`internal/handoff/schema/0001-runtime-handoff.sql` | 重写为 SQLite-only；删除 embed schema 与 PG 迁移文件 |
| `internal/storageregistry` | 只保留 `DialectSQLite`；`schema.go` SQLite-only DDL；时间值 UnixMicro |
| `internal/browserport`、`internal/fileplugin` 的 PG 分支 | 删除；file-plugin `manifest_store.go` 只写 SQLite `file_manifest`/`session_snapshot` |
| `internal/kernel/schema/0001..0005*.sql` | 删除（PostgreSQL 迁移文件；SQLite 迁移在 `sqliteadapter/schema*.go`） |
| `internal/metrics` `pgxpool_*` | 删除；只保留 `sqlite_*` 引擎指标 |
| `cmd/keel/serve.go`、`cmd/runtime/main.go`、`cmd/keel/doctor_storage.go`、`cmd/keel/main.go` | 无 DSN/PG 分支；`openRuntimeStore` 拒绝 `postgres://`；`r1diff` 只接受 `sqlite:<path>` |
| `go.mod`/`go.sum` | 删除 `jackc/pgx/v5`、`pgpassfile`、`pgservicefile`、`puddle/v2` 及其仅 PG 依赖；`keel-board` 升 `v0.3.0`（其 PG 支持已删除） |

### 1.2 测试面

- 删除全部 `*_pg_test.go`、`*_pg_concurrency_test.go`、`pg_helpers_test.go`、`rls_test.go`、
  `contract_test.go`、`legacy_schema_test.go`、`migrate_test.go` 等 PG 专用测试；删除
  `-tags pgtest` 与 `ready_probe_pgtest_test.go`。
- 原 `KEEL_TEST_DSN` 门控的集成测试改为每测试打开自己的临时 SQLite 存储：
  `internal/httpapi/sqlite_test_store_test.go`（`openHTTPAPIStore`）、
  `internal/servicehost/sqlite_test_store_test.go`、`internal/usage/sqlite_test_store_test.go`、
  `internal/spillblob/blobstore_test.go`（每测试 `sqlite:<tmp>/spillblob.db`）、
  `cmd/keel` 复用 `openCollabTestStore`（`bash_seam_test.go`、`board_superagent_test.go`、
  `mcp_app_bridge_test.go`、`plugin_context_callback_test.go`、`plugins_ui_test.go`、
  `session_owner_test.go`、`settings_test.go`）以及 `admin_test.go`/`archive_input_test.go`/
  `mcp_oauth*_test.go` 等。
- 保留但改名的测试文件：`handoff/registry_sqlite_test.go`、`approval/store_sqlite_test.go`、
  `notify/store_sqlite_test.go`、`boardintegration/storage_sqlite_test.go`、
  `harnessapi/sessions_sqlite_test.go`、`store/sqlite_*_test.go`，以及复审轮去掉 PG 文件名的
  `harnessapi/identity_env_test.go`、`harnessapi/test_helpers_test.go`、
  `wiring/wiring_refuses_non_sqlite_test.go`。

### 1.3 门禁（`internal/architecture/kernel_sqlite_only_test.go`）

- `pgxProductionAllowlist` 为空；`TestProductionCommandsDoNotImportPgxDirectly` 用
  `go/parser` 扫描 `cmd/`、`internal/` 下**全部** `.go`（含 `_test.go`）的 import，拒绝
  `github.com/jackc/pgx*` 与 `github.com/jackc/puddle*`。
- `TestProductionKernelUsesOnlySQLite` 逐非注释行扫描生产源码，拒绝 `kernel.NewPG(`、
  `kernel.NewPGTestOnly`、`kernel.PGOption`、`kernel.WithPlacementAdmission(`、
  `placement.NewPGStore`、`NewPGTestOnly(`、`PGOption(`、`NewPGStore(`、`KindPostgres`、
  `BackendPostgres`、`DialectPostgres`、`ErrPostgresCoreMount`；`removedPGDefinitionFiles`
  禁止 PG 文件复现；并要求 `cmd/keel/serve.go`/`cmd/runtime/main.go` 含 `NewSQLite`（非空门）。
- `TestCoreMountPostgresIsRejected`：`Builtins().Lookup("postgres")` 为 false，
  `ValidateMounts` 返回 `ErrUnknownEngine` 且消息含 `sqlite`；`deploymentconfig/load.go` 必须
  保留 `removedPostgresMountKey` 且不得再出现 `ErrPostgresCoreMount`。
- 路径与行号引用：`internal/store/sqliteadapter/schema.go` 等 SQLite DDL 成为文档锚点；
  PG `schema.sql`/`rls.go` 行号从 `site/citations.lock.json` 全部移除（`--update` 后 1660 条）。

### 1.4 文档 / CI / 脚本 / UI

- 文档：`README.md`、`NOTICE`、`docs/SQLITE.md`、`docs/STORAGE-MOUNTS.md`、
  `docs/ARCHITECTURE.md`、`docs/RUNBOOK.md`、`docs/BACKPRESSURE.md`、`docs/BLOB-LIFECYCLE.md`、
  `docs/HARNESS.md`、`docs/HOST.md`、`docs/KERNEL.md`、`docs/LOADOUT.md`、`docs/MCP-APPS.md`、
  `docs/PI-CONFORMANCE.md`、`docs/PI-PARITY.md`、`docs/PLUGINS.md`、`docs/RELEASE.md`、
  `docs/UPSTREAM.md`、`docs/GBASH-CONTRACT.md`、`site/docs/**`（EN+ZH 全部文件）与
  `site/citations.lock.json`；历史 release notes 保留历史叙述不改写。
- CI：`.github/workflows/ci.yml` 删除 `postgres:18` 缓存/拉取/启动/保存步骤与 `gates` 的
  `-tags pgtest` 步骤、`race` 的 `KEEL_TEST_DSN`、`test-windows` 的 DSN 跳过说明；
  `chaos.yml` 删除 `keel-pg` 容器与 `KEEL_PG_CTR`；`conformance.yml` 删除 `postgres` service
  与 `KEEL_TEST_DSN`；`release.yml` 注释改为 SQLite-only。
- 脚本：`scripts/lib/temp-pg.sh` 删除；`scripts/lib/keel-project-config.{sh,mjs}` 删除
  `--dsn-env`/`--external-pg-*`/`dsnEnv`/`externalPgName`/`externalPgSchema`/`disableRls`；
  `scripts/lib/keel-serve-compat.sh` 拒绝 `postgres://` 与 `--disable-rls`；
  `scripts/keel-config-smoke.sh` 重写 wrapper/generator 断言并删除 PG 外部 mount 段；
  `scripts/acceptance-all.sh` 删除 `KEEL_TEST_DSN`/`psql`/`db_reset`/`dsn`，R1 改为 `-old-dump`
  路径（旧 PostgreSQL 基线不再可跑 live capture）；`scripts/conformance.sh` 删除 DSN 要求；
  `scripts/board-phase2-gates.sh`、`scripts/keel-board-phase1-gate.sh` 删除 DSN 要求；
  `scripts/keel-notify-e2e/{run.sh,report.mjs}` 删除 PostgreSQL 腿；`scripts/layerfs-evidence.sh`、
  `scripts/acceptance-g5.sh` 删除 PG 指标；各 E2E run.sh 把 `pg_stopped` 改 `db_removed` 并更新注释。
- UI：`web/src/data/storage-admin.ts` 只描述 SQLite；`web/src/weights/settings/storage-panel.tsx`（`settings-storage.tsx` 是兼容 re-export）的引擎卡片/片段只
  从 `/v1/storage/engines`（仅 SQLite 描述符）生成；`storage-admin.test.ts`、
  `storage-events.test.ts`、`settings-storage*.test.tsx`、`settings-storage*.harness.tsx`、
  `scripts/keel-storage-e2e/e2e.mjs`、`scripts/keel-storage-e2e/local-start.mjs` 同步。

## 2. liustack/sqlite 高级特性对接表

> 目标：把 liustack/sqlite v0.8.0 的私有能力当作内置引擎的正式能力来评估与对接，而不是
> 继续以「PostgreSQL 有没有」为参照。每一行给出当前机制、目标机制、本轮是否落地与理由。

| 面 | 现机制 | 目标机制 | 本轮/后续 | 理由 |
|---|---|---|---|---|
| 会话事件实时推送（SSE） | `cdc.Watch("events")` + `queue.Follow`（`cdc_watch.go`），每进程每租户独立 watcher，容量 1 合并唤醒 | 保持 | **本轮保持并纳入 identity 复用** | 已用真实双进程测试证明跨进程唤醒（`TestSQLiteCrossStoreSessionEventWakeup`、`TestEntityRealtimeCrossProcessSSE`）；`queue.Follow` 而非 `Consume` 是因为 SSE 要求每个 serve 进程都收到每条变更 |
| 身份 SSE（`GET /v1/identity/events`） | 旧：每租户 `PRAGMA data_version` 轮询探针（`sqliteadapter.WatchDataVersion`），只能进程内，跨进程提交要到下次页面刷新 | **本轮：独立 `cdc.Watch` + `queue.Follow` 监视 24 张身份表**（`identityCDCTables`），引用计数、有界退避、粗粒度 `all` 失效；删除 `WatchDataVersion` 与探针 | **本轮落地**（Owner「充分利用高级特性」的最小高价值切换） | 跨进程唤醒是真实产品需求（多进程 serve/桌面 + CLI）；cdc/queue 是 liustack 的核心能力，复用会话 SSE 同一套代码（`watchTenantCDC`），不新增依赖；`sessions` 表无 `UpdateOf`（`When` 不能在 INSERT 引用 `OLD`），因此事件追加也会唤醒 identity，由客户端 1s 合并/重读兜底 |
| 队列 / 后台作业（`internal/jobqueue`） | 自建 `bash_jobs` 表 + 进程内 goroutine 载体 + 启动收敛（`jobqueue.Manager`）；不跨进程分发 | 评估 liustack `queue`（`Publish` 同事务、`Consume` 重试/死信/`Requeue`/`RetryIn`、`Retain`/`Follow`、`Prefetch`） | **后续**（不本轮切换）；本轮记录触发条件：需要跨进程 job 分发、重试/死信语义或想删除 `bash_jobs` 表时 | 现有 jobqueue 承载的是**进程内** bash 作业（gbash session 不能跨进程 re-attach，重启收敛为 `interrupted`），liustack `queue` 按消息重试/死信，语义不匹配；切换会改变崩溃恢复与输出契约，属独立 change（建议后续 issue：`keel-jobqueue-liustack-queue`） |
| 备份与恢复（`replica`） | `VACUUM INTO` 快照（`storagemount/reset`）、停进程复制 control+tenants+board/superagent、`keel storage reset-core` 备份 | liustack `replica`（`s3://bucket/path?endpoint=…&region=auto`，持续 ~1s 追平、新机器上任、任意时点恢复） | **后续**（不在本轮接 R2；后续 issue：`keel-storage-replica-r2`） | 需要外部 S3/R2 凭据与网络、每个 SQLite 文件一个 replica 实例（control/租户/board/superagent），还要决定 `replica.Start` 在 `Open` 后、任何写入前的接线位置与多文件一致性；alpha 本地 profile 不依赖云。现有 `VACUUM INTO` + 文档已给出安全快照；本 change 不引入新外部依赖 |
| identity 进程内 fanout（`event_bus`） | `identityEventBus`（`identity_bus.go`）：每租户订阅者 map + 容量 1 唤醒通道；`PublishTenantIdentityEvent` 是跨进程 cdc wake 与进程内写路径的共同出口 | 保留；改为由 cdc watcher 唤醒，不再依赖数据版本探针 | **本轮保留**（已随 identity cdc 重写对齐注释与回调） | 业务层需要的只是粗粒度失效；liustack 只提供变更流、不带 hub（`docs/realtime.md` 明确「the library ships no hub」），所以进程内 fanout 仍由 Store 承担，不引入第二套总线 |
| 查询缓存 / 语句缓存（query cache） | 驱动自动缓存只读语句（每连接 64 条）与 write cache；SQLite 适配层用 `database/sql` 池（每租户文件 1–2 连接） | 保持驱动默认 | **本轮保持** | 驱动已自动管理；无需显式接线。文档 `docs/query-cache.md` 的正确性规则由驱动保证；`sqliteadapter` 的预热/PRAGMA 不会破坏缓存（无 ATTACH/临时对象） |
| group commit / 写合并 | 驱动写合并（64 goroutines `synchronous=FULL` 54k writes/s）；适配层另加进程内 FIFO 写协调器 + `BEGIN IMMEDIATE` | 保持 | **本轮保持** | 已由 `internal/store` 的写协调器与 `sqliteadapter` 测试覆盖（WAL governor、busy_timeout）；group commit 需 `synchronous=FULL` 场景，当前默认 NORMAL；后续可按 profile 评估 `FULL` 的吞吐 |
| WAL 治理 / stats / sql-stats | 自建 `sqlite_wal_bytes`/`sqlite_checkpoint_total`/`sqlite_sync_failures_total` + WAL governor 与 sync latch | 评估 liustack `stats`/`sql-stats` 作为补充观测 | **后续**（可选观测面） | 现有固定基数指标已满足需求；`stats`/`sql-stats` 是诊断面（读取开销、语句分布），可在后续 issue 接入为 debug 端点，不影响存储正确性 |
| 多进程跨进程唤醒 | 会话与 identity 都走 `queue.Follow` 的 ~0.1s poller；同进程走驱动 per-file write signal；`cdc.ErrChangesLost`/`queue.ErrGap` 粗粒度重读 | 保持 | **本轮保持** | 已由双进程测试与 `identity_bus_test.go`/`cdc_watch_test.go` 覆盖；孤儿 watch 清理（`cdc_orphan.go`）在 `Store.Open` 重装/清理 |
| replica + 多文件一致性 | 每个 SQLite 文件独立备份/恢复 | 后续评估：control/tenant/board/superagent 各自 replica，恢复顺序与跨文件一致性写入文档 | **后续** | 同上；不本轮假装一致 |

## 3. 关键决策

### 3.1 为什么 identity SSE 用独立 watcher 而不是复用会话 `events` watcher

- identity 表集合（accounts/roles/profiles/bots/permission_*/resource_relations/sessions 等 24 张）
  与会话事件 `events` 表不重叠；若把 identity 表加入会话 watcher，最后一个 identity 订阅者
  释放时的 `cdc.Unwatch` 会误删会话 SSE 需要的 `events` 触发器（`cdc_watch.go` 的
  `watchTenantCDC` 已把 `tables` 作为独立参数，两个 watcher 各自持有自己的触发器集合与
  `cdcActive`/`identityCDCActive` 计数）。
- **跨进程唤醒的表范围（如实记录）**：`identityCDCTables` 是上一轮客户端 `identity-stream.ts`
  实际会因 `all` 重读的投影的后端表（accounts/api keys/auth_sessions/roles/profiles/
  permission_groups+members+grants+grants+policies/bots/bot keys/bot_sandboxes/team_bots/
  resource_relations/sessions/checkpoint policies/projects/members/sessions/pins/pin_sort_state/
  project_sandboxes/session_sandboxes）。旧 `PRAGMA data_version` 探针是整文件粗信号，覆盖
  租户文件里的**所有**表；改为逐表 cdc 后，以下表**不含**在 watcher 里：`devices`、
  `sandboxes`、`model_settings`、`notification_devices`、`plugin_state`/`plugin_config`/
  `plugin_dependency`、`mcp_app_contexts`、`groups`、`blobs`/`resource_blobs`、`auth_events`、
  `tenant_secrets`、`approvals`/`notifications` 等。原因与后果：
  - 这些表的 UI 读取不订阅 `GET /v1/identity/events`（devices panel / sandbox tree 在打开或
    手动刷新时读；models/plugin state 走各自的读路由；`plugins` 库存表在**控制库** control
    schema v4，不在租户文件，任何 watcher 都到不了），且没有 in-process 的 identity 事件
    发布点（`identityChanged` 只覆盖 accounts/permissions/bots/teams/sessions/plugins/
    superagent）；因此它们在旧探针下也只会在下一次手动刷新/重新打开时更新，而不是实时。
  - 跨进程同时写入这些表（CLI/第二个 serve）不会触发 identity SSE 的 `all`；当前产品的这些
    投影不是实时面板，不用假称它们被 replacement probe 覆盖。
  - 后续如果 devices/sandboxes/models 变成实时面板，把对应表加入 `identityCDCTables` 即可
    （每表 3 个触发器；注意上界与 `cdc.Watch` 的选项一致性），属独立 change。
- `queue.Follow` 只读队列，不阻塞写；每个 watcher 打开独立的 `sqliteadapter.OpenCDC` 句柄，
  不经过租户守卫 authorizer（cdc 触发器的 DDL/队列表需要 DDL 权限），且持有租户 LRU 引用，
  防止文件被驱逐。
- 每租户引用计数 + 有界重试：首个订阅者启动，最后一个取消停止；启动失败按
  `identityWatchRetryDelay` 重试最多 `maxIdentityWatchAttempts=5` 次，仍失败则放弃并唤醒在线
  订阅者，后订阅者重新启动。该生命周期与既有 `tenantIdentityWatch` 契约（`tenant_watch_test.go`）
  一致，测试覆盖首订阅、退避、stop-first、关闭、孤儿清理。

### 3.2 为什么删 PostgreSQL 不保留兼容层（alpha 零兼容）

- Owner 裁决明确「PG 给我删干净」；`engine = "postgres"` 走 `ErrUnknownEngine`（不是翻译成
  SQLite mount），旧 `[storage] backend/dsn_env` 走 `rejectLegacyStorageKeys`（按 key 拒绝，
  不翻译），`store.Open(postgres://)` 走 `ErrBackendUnsupported`。没有任何「自动迁移」路径。
- 删除的好处：module graph 不含 pgx/puddle，二进制与依赖面变小；不再有 PG 专用测试与 CI
  service（CI 时间与 flaky pull 风险下降）；单一存储语义（租户文件边界 + 显式 tenant_id +
  guard trigger）不再需要维护 RLS 与 PG 方言分支。
- 代价与残余：`r1diff` 的旧 PostgreSQL 基线不能 live capture（只能 `-old-dump`）；
  `keel-notify-e2e` 的 PG 双实现腿删除；历史文档（`docs/releases/*`）保留历史叙述。

### 3.3 测试改为每测试临时 SQLite 文件（不再因缺 DSN skip）

- `KEEL_TEST_DSN` 原本是「有没有 PG」的门；删 PG 后若保留门，测试将永远 skip，失去覆盖。
  因此所有原 DSN 门控测试改为在 `t.TempDir()` 下打开自己的 `sqlite:<path>` 控制库（每测试
  独立租户目录，无共享库/迁移交错），使 `go test ./...` 完整且可重复。`cmd/keel` 复用
  `openCollabTestStore`；`httpapi`/`servicehost`/`usage`/`spillblob` 各自新增 helper 测试文件。
- 仍保留 `testStore` 命名的地方（`cmd/keel/tenancy_test.go`）原本就是 SQLite 专用 helper，
  未改；`internal/acceptance` 的 e2e/chaos/perf 原本就用 `sqlite:<path>`。

### 3.4 文档与引用的处置

- `site/docs` 中约 60 处 `internal/store/schema.sql:NNN`、`internal/store/rls.go:*`、
  `internal/kernel/schema/*.sql`、`session_query_pg.go` 等死引用全部重指向现存 SQLite DDL/实现
  （`internal/store/sqliteadapter/schema.go:NNN`、`schema_v31.go`、`session_query_sqlite.go`、
  `session_query_sqlite_seam.go`）或口径说明；`site/citations.lock.json` 用
  `node site/scripts/check-citations.mjs --update` 重锁（1660 条，全部锚点非空且存在）。
- 被删除的 `internal/store/schema.sql`、`internal/kernel/schema/*.sql`、
  `internal/handoff/schema/*.sql` 是 PostgreSQL DDL，代码中已无 embed/读取引用后删除。
- **残留的 PG 命名枚举值**：`internal/store/blob.go` 的 `StoragePGChunked int16 = 1` 是
  `blobs.storage_kind` 的持久值（租户 schema，历史 `pg_chunked` 枚举名，site 文档已注明
  「历史枚举名」），不能改数值或改列内容（alpha 也不做数据迁移/重写）；同理 `PGThreshold`
  是 blob 上传阈值字段，`scanTaskCardRowSQLiteOrPG` 是任务卡扫描 helper 名。这些是持久数据
  与内部标识，不是 PostgreSQL 路径；保留以免破坏既有 blob 行。
- `docs/ARCHITECTURE.md` 保留 blob 在 PostgreSQL 18 上实测的历史基线句子（标注历史），
  其余 PG 调参/RLS/DDL 说明改为 SQLite 唯一引擎；`docs/RUNBOOK.md` 删除 PG mount 段、
  PG 测试命令与 PG 容器步骤。

## 4. 后续工作（不在本 change 收口）

1. `keel-jobqueue-liustack-queue`：评估并（若语义匹配）把 `internal/jobqueue` 的持久事实迁到
   liustack `queue`（`Publish`/`Consume`/`RetryIn`/`NoRetry`/`Dead`/`Requeue`），重点验证
   bash job 的进程内载体、重启收敛为 `interrupted` 与输出 blob 引用的契约不变；若不能保持
   现有契约则不改。
2. `keel-storage-replica-r2`：`replica`（R2/S3）连续备份与恢复，覆盖 control/tenant/board/
   superagent 多文件；文档化恢复顺序与多文件一致性边界；需要外部凭据的显式 opt-in。
3. `keel-stats-surfaces`（可选）：把 liustack `stats`/`sql-stats` 作为诊断端点（非生产指标）。
4. 多进程共享 SQLite 文件（非支持 profile）仍不做；orphan watch 清理窗口（#696）文档已记。
5. Windows 实机验收仍独立（本 change 不改 Windows 流程，仅清理 PG 说明）。

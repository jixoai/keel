# 存储与运行

存储决定内存预算的胜负，也是「账本是唯一真值」落地为具体 SQL 的地方。本页覆盖
engine → mount → binding 模型（SQLite 默认、外部 PostgreSQL mount 可选）、blob 层
（库内分块 + 内容寻址溢出）、准入分池、资源预算，以及支撑这些结论的实测数字。

## 1. 存储：engine → mount → binding

部署声明 `[[storage.mounts]]`，并用 `storage.core_mount` 指向其中一个。core mount MUST 是
`sqlite` mount；`postgres` mount 只是非 core 命名空间的外部 provider，指向 core 会被拒绝。v1 有两个引擎：

- **`sqlite`（默认，内嵌；唯一 core/内核后端）**：一个控制库 + 每租户/cell 一个文件，另有 `board`、
  `superagent` 命名空间文件。启动只打开控制库；租户文件按需打开，经引用计数 LRU
  （默认 16）回收，每文件 1–2 个连接。单进程拥有这些文件。
- **`postgres`（外部；仅 board/superagent/plugins 命名空间）**：通过 `dsn_env` 访问的普通 PostgreSQL 18 库；Keel 不内嵌、
  不下载、不启动它。

`board`、`superagent` 是命名空间，默认跟随 core mount，可改绑到另一个已声明的 mount
（`keel storage bind board <mount>`；绑定存 core 库的 `storage_bindings` 表，重启后生效）。
一个部署只有一个 core mount，租户目录/文件只属于它。没有跨 mount 事务，也不做租户跨
mount 分片。完整布局、身份防误指与迁移矩阵见 `docs/STORAGE-MOUNTS.md`；SQLite 的多文件
语义与能力矩阵见 `docs/SQLITE.md`。

### PostgreSQL 隔离

core schema 只使用 SQLite；PostgreSQL mount 是 board、superagent、plugins 等非 core 命名空间的外部
provider。这些命名空间每行带 `tenant_id` 与复合键；board 适配器与插件命名空间存储各自应用
`tenant_isolation` 策略（`internal/pluginstorage/postgres.go:343`）。遗留的 PostgreSQL core catalog
（`internal/store`）现在仅测试使用，沿用同一策略模型——每行 `tenant_id`、行级安全默认开启：
`ENABLE` + `FORCE ROW LEVEL SECURITY`，`tenant_isolation` 策略把 `tenant_id` 与
`current_setting('app.tenant_id', true)` 比较，应用以专用非属主角色连接
（`internal/store/rls.go:327`、`internal/store/rls.go:66`）；运维路径用 `app.bypass_rls = 'on'` 放行
（`internal/store/rls.go:360`）。

PostgreSQL mount 上的 `disable_rls = true`（项目/全局部署配置）是托管集群禁止
`CREATE ROLE` 时的显式逃生门，永远不会被自动关闭。围绕这份 schema 的隔离与配额层见
[多租户](/zh/core/tenancy)。

SQLite 没有 RLS；租户文件就是边界，每条语句仍带 `tenant_id`，数据库 guard trigger
拒绝写入其他租户的行。每文件 LRU 与 1–2 连接上限约束 page cache 内存（见
`docs/SQLITE.md`）。

PostgreSQL 的 schema 分两处：

- `internal/store/schema.sql` —— 基础表；
- `internal/kernel/schema/0001…0005*.sql` —— 内核迁移：fencing、工具调用索引、外部/交接、待读输入、
  loadout revision。迁移在启动时于事务内执行（`SET LOCAL statement_timeout=0`），锁等待由
  `lock_timeout=30s` 兜底并在 `55P03` 上自动重试（`docs/RUNBOOK.md`）。

SQLite 在 `internal/store/sqliteadapter` / `internal/kernel/sqlite.go` 的迁移中承载同一组逻辑
表，并维护自己的 ledger；外来或更新的 ledger 一律 fail closed。租户 schema 当前为 v35
（`internal/store/sqliteadapter/schema.go:94`）：v33 新增 `assistant_drafts` 与四个事件部分索引
（`internal/store/sqliteadapter/schema_v33.go:17`），v34 新增 `usage_ledger`
（`internal/store/sqliteadapter/schema_v34.go:13`），v35 新增 `sessions.access_mode`
（`internal/store/sqliteadapter/schema_v35.go:8`）；控制 schema 当前为 v5，新增 `mcp_app_audit`（可空 tenant/session，单调 `audit_id`）。

| 表 | 用途 | 关键细节 |
|---|---|---|
| `tenants` | 租户行 + `config jsonb` + `config_revision` | revision 是变更身份；不叠加 ETag/mtime 语义 |
| `sessions` | 每会话一行；`next_seq` 分配事件序号 | 同时承载外部标记：`state_owner`、`external_backend`、`external_ref`、`external_status`、`metering` |
| `events` | **账本**：`(tenant_id, session_id, seq)` 主键，`kind`、`payload jsonb`、`dedupe_key` | 部分唯一索引 `events_dedupe`（`(tenant_id, session_id, dedupe_key)`，非空时生效）；`events` 上对 `user.message`/`compaction`/`config.rotated`/`skill.loaded` 的部分索引让有界事实查询走索引（`internal/store/sqliteadapter/schema_v33.go:31`） |
| `assistant_drafts` | 有界流式输出分片（text/thinking/tool），按 `(tenant_id, session_id, attempt_id, seq)` 键控 | 每片 ≤64KiB、每会话 4MiB 上限；仅作恢复证据——永不读入模型上下文、转录、checkpoint 或 SSE 回放（`internal/kernel/drafts.go:54`） |
| `checkpoints` | 压缩摘要，落到 `upto_seq` | 投影，永不是真值源 |
| `submissions` | 请求幂等 `(tenant_id, session_id, request_id)` | 重试的请求只有一条 submission |
| `tasks` | durable 任务行（submission/生成/嵌套工具/结构化输出） | 两端引擎实现同一状态机 |
| `runs` | 每会话一行：`status`、`lease_until`、`attempts`、`cursor_seq`、`last_error`、`pending_input`、`read_watermark`、`loadout_*` | PostgreSQL 用 `FOR UPDATE SKIP LOCKED` 领取；SQLite 每个文件用一个 `BEGIN IMMEDIATE` 事务 |
| `blobs` / `blob_chunks` / `blob_refs` | blob 元数据 + 64KiB 分块行 + 以事件为键的引用计数 | `UNIQUE (tenant_id, sha256)` 去重上传；PostgreSQL 让已压缩字节免于 TOAST，SQLite 使用普通 blob 列 |
| `resource_blobs` | 身份文档 blob 引用（`bots.avatar`、`projects.logo`） | 每个 `(tenant_id, resource_type, resource_id)` 一行；即使 `expires_at` 已过期，sweeper 也排除被它命名的 blob |
| `usage_ledger` | 每次 provider 请求一行，以 runner 生成的 `request_id` 为键 | 刻意**没有价格列**；usage 恢复后把 `unaccounted` 行原地升级 |
| `mcp_oauth_pending` / `mcp_oauth_credentials` | MCP OAuth 状态机与加密凭据 | AES-256-GCM，AAD = tenant+server |
| `model_settings` / `model_settings_history` / `tenant_secrets` | 租户模型文档 + 密钥存储 | 密钥加密存储；配置里只出现引用 |
| `groups` / `session_placement` | 放置容器与每个会话的租约（`epoch` + `lease_until`） | run 槽位按组从 `runs` 计数、租户配额跨组计数，两个 worker 无法超卖同一组（`internal/store/schema.sql:1499`、`internal/store/schema.sql:1540`） |
| `file_manifest` / `session_snapshot` | 文件插件的 path → hash 投影，以及按事件 seq 记录 tree hash | 两者都是投影：`fs.write` 先落账再改 manifest，fork/快照按 tree 物化前缀（`internal/store/schema.sql:1460`、`internal/store/schema.sql:1476`） |
| `task_cards` / `task_events` | 任务面板的卡片行与其事件流 | 卡片是 UI 记忆；durable 的 `tasks` 行才是调度记账（`internal/store/schema.sql:1284`、`internal/store/schema.sql:1321`） |
| `plugins` / `plugin_audit` | 已安装插件清单与 append-only 审计 | 刻意是进程级：插件启用不是租户事实，租户角色在它上面没有任何授权（`internal/store/schema.sql:1001`、`internal/store/schema.sql:1026`） |
| `notifications` | 按租户的通知行 | `push_attempted_at` 是让「只推一次」跨重启成立的 compare-and-set（`internal/store/schema.sql:1384`） |

两处存储侧行为对运行时很重要：

- **追加即唤醒**。在 SQLite 内核上，对租户文件 `events` 表的每次追加都在同一事务内触发
  liustack cdc 触发器；存储层每租户监视器跟随队列（`cdc.Watch("events")` + `queue.Follow`，
  `internal/store/cdc_watch.go:446`），并按 `(tenant_id, session_id, seq)` 路由成每会话容量 1 的
  合并唤醒。`cdc.ErrChangesLost` / `queue.ErrGap` 粗粒度唤醒整个租户；订阅者按自己的游标重读日志
  （`internal/store/cdc_watch.go:25`、`internal/store/cdc_watch.go:26`）。SQLite 的兜底扫描为 30 秒（`internal/httpapi/server.go:1301`），
  心跳 15 秒（`internal/httpapi/server.go:1292`）。崩溃进程遗留的孤儿监视在 `Store.Open` 时经
  `<tenant-file>.cdc.lock` sidecar flock 清理（`internal/store/cdc_orphan.go:33`、
  `internal/store/sqlite_open.go:75`）。identity SSE 改用每租户的 `PRAGMA data_version` 探针
  （`internal/store/tenant_watch.go:7`）。PostgreSQL 的 `AFTER INSERT` 触发器（`pg_notify`，
  `internal/store/schema.sql:503`）与 hub LISTEN 路径为 PostgreSQL 存储保留；生产服务只绑定 SQLite，
  hub 在该处拒绝 LISTEN 监听器（`internal/httpapi/hub.go:216`）。
- **就绪检查深入到 schema，并与存活分离**。`GET /v1/ready` 不只 Ping core mount（SQLite
  控制库），还检查运行 schema（内核迁移 0001/0003/0004/0005 的列、外部会话标记、
  handoff 表）；ping 与一次合并的目录查询并行，总成本是最慢探针而不是两者之和
  （`internal/store/ready.go:302`）。缺任一列的旧库返回 503，而不是假装就绪（`docs/RUNBOOK.md`）。
  `GET /v1/live` 是存活探针：不访问 store 即返回 200，因此库慢或不可达不会让容器重启。成功的
  就绪结果复用 1.5s、失败最多缓存 0.2s，并发请求共享一次在飞探针（`internal/httpapi/ready.go:44`）。

### 数十年长会话的有界内存

当存在可用的 anchored checkpoint 时，一次运行的内存不随会话事件日志总字节数增长：它只读该
checkpoint 摘要与 `kept_from_seq..` 尾部并按页流式解码（`internal/agent/stream.go:5`、
`internal/agent/stream.go:379`）。运行从不把原始事件日志物化为 `[]store.Event`，原始页解码后即释放
（`internal/agent/stream.go:444`）。解码后的消息作为模型上下文保留在内存中：有 checkpoint 时是保留
尾部，checkpoint 缺失、损坏或未读安全校验失败而 fail closed 回退到 `fromSeq = 1` 时是整份解码后的
转录（`internal/agent/stream.go:372`）。

| 机制 | 什么被约束 | 锚点 |
|---|---|---|
| `streamModelView` 运行路径 | 加载最新 anchored checkpoint，经索引探针校验，只按页解码 `kept_from_seq..` 尾部；原始页释放，不为全量日志构造 `[]store.Event`（`TestRunPathDoesNotLoadFullLog`）。无可用 checkpoint 时从 seq 1 按页流式读取，解码后的消息作为模型上下文累积 | `internal/agent/stream.go:379`、`internal/agent/streaming_memory_test.go:307` |
| `kernel.BoundedReader` | 单行查询、索引存在/计数探针与窄事实查询（`LatestEventSeq`、`EventAt`、`LastEventOfKind`、`CountEventsOfKindAfter`、`EventsOfKindAfter`、`ExistsEventKindBetween`、`LatestAssistantAnswerSeq`、`CompactionForRequest`）走 `(tenant, session, seq)` 或部分 kind 索引，而非全量日志切片（`internal/kernel/bounded.go:47`）。`UnreadInputs` 与 `LatestSelection` 是窄查询但并非严格有界内存：`UnreadInputs` 把所有 `user.message` 行扫进 slice，assistant 事实最多翻 200 页后 fail closed（`ErrUnreadInputScanTruncated`）；`LatestSelection` 每次向后翻 100 个候选页 | `internal/kernel/bounded.go:47`、`internal/kernel/sqlite_bounded.go:264` |
| Provider 请求体流式 | 增量 JSON 编码器写入 `io.Pipe` 分块 body（OpenAI/Anthropic），同一时刻只驻留一条消息 | `internal/provider/requeststream.go:295` |
| HTTP 事件列表流式 | `streamingEventList` 一次写一页地写出会话事件列表（首页 ≤200 事件在写响应头前加载以便 404/400 仍能映射；随后每页加载、写出并释放）；`writeJSONStream` 逐节点编码 map/slice | `internal/httpapi/streamjson.go:226`、`internal/httpapi/streamjson.go:52` |
| 流式草案持久化 | `assistant_drafts`：≤64KiB 分片（`draftChunkCut`，按 UTF-8 rune 边界切分）、每会话 4MiB 上限（`PruneDrafts`）；提交/新 attempt 时清除，永不读回上下文/转录/checkpoint/SSE | `internal/agent/drafts.go:31`、`internal/kernel/drafts.go:54` |
| 内存门禁 | `TestRunAttemptHeapBoundedByCheckpointTail`：2,200 轮 / ~190MiB 日志且有 anchored checkpoint；retained growth ~1.2–1.4 MiB，peak growth ~1.9 MiB（上限 32 MiB） | `internal/agent/streaming_memory_test.go:169` |

`writeJSON` 仍编码进缓冲区、在写状态行之前持有完整一份编码响应；它的若干调用方仍可能很大
（`externalList`、`getTenantUsage`、`pendingInputs`、`media/chat raw`），不是流式路径
（`internal/httpapi/server.go:1906`）。只有会话事件列表走 `streamingEventList`。

`TestRangeHundredKEventMemoryBounded`（测试名沿用原 10 万事件目标；夹具为 20,000 轮 × 3 事件 + 1 条
`task.created` 簿记行 = **60,001 个事件**、约 6.2 MiB 日志内容）向后翻 5 页吐出 1,500 个事件；断言比较
扫描前后的 GC 后 `HeapAlloc` 差值（无 peak 采样器），门禁 < 8 MB（`internal/kernel/range_test.go:399`）。
range 读取是逐页经回调吐出的有界 keyset 扫描（`internal/kernel/range.go:22`），所以不物化日志。

## 2. Blob：库内 64KiB 分块 + CAS 溢出

存储选型是**测出来的**，不是猜的（PostgreSQL 18 实测，见 `docs/ARCHITECTURE.md`）：

| 方案 | 结果 | 结论 |
|---|---|---|
| 单行整图 `bytea` | 98.6 TPS（c16），整图 materialize | 否决——1000 并发下内存与吞吐双杀 |
| **64KiB 分块 `bytea`**（PK `(tenant_id, image_id, seq)`） | **1603 TPS (c16) / 1122 TPS (c32)** | 采用 |
| Large Objects（`lo_*`） | 每流占用一个连接 + 事务 | 否决——1000 并发连接不可行 |
| 本地 NVMe 文件 | 比 PG 大 BLOB 快 3–10× | 采用：大图/原图走 CAS |

上传器的规则（`internal/blob/upload.go:40`、`:58`）：

- **≤1MiB** —— spool 到临时文件（内存恒定），SHA-256 去重，然后按 64KiB 分块写入 SQLite core
  mount；
- **>1MiB** —— 移入本地**内容寻址存储**（`CASPath`，sha256 两级目录，`internal/blob/upload.go:25`），
  数据库只存元数据（`storage_kind` = `pg_chunked` | `local_cas`）；
- 上传按 `sha256` 在租户内去重；`ref_count` 由 `blob_refs` 维护，其键包含 owning event，因此不可能
  重复加一；未被引用的 blob 经 `expires_at` 走 TTL 回收。

**读取两端都是流式的**。base64 读取器（`internal/blob/stream.go:116`）按 chunk 序号走 blob，整块
base64 编码（4 个 base64 字符 ≡ 3 个源字节，这正是任意 wire offset 可续传的原因），再用 `io.Copy`
写出。整图永不进内存；读批大小由 `BufferPool` 承载（64KiB × batch）。

**Range 续传由客户端驱动**：客户端上报已收到的 wire offset（`Range: bytes=<off>-`，必须是 4 的倍数），
服务端映射回源偏移（`srcOff = off/4*3`），返回 `206 + Content-Range`，`totalWire = 4·⌈n/3⌉` 取自
元数据。base64 输出**不加换行**，否则 4:3 关系被破坏（`docs/BACKPRESSURE.md:102`）。

### 生命周期：TTL 回收、orphan 扫描、缩略图

回收是「先库后文件」的流水线（`docs/BLOB-LIFECYCLE.md:99`）：

- **候选**是 `ref_count = 0`、`complete = true`、`expires_at` 已过期、没有父 blob 通过
  `thumb_blob_id` 指向它，且没有被 `resource_blobs` 身份引用（Bot avatar / Project logo）命名的行；
  查询用 `FOR UPDATE SKIP LOCKED`，多个 worker 可同时 sweep（`docs/BLOB-LIFECYCLE.md:115`）。
- **删除顺序是严格的**：同一事务内 `blob_refs` → `blobs` → `blob_chunks`，提交后再到事务外做跨租户
  的 `CASBlobExists` 复核并 unlink CAS 文件——同一个 sha256 可能被别的租户共享
  （`docs/BLOB-LIFECYCLE.md:123`）。重复 sweep 幂等（`internal/blob/gc.go:86`）。
- **孤儿靠重试而不是猜**：`SweepOrphanCAS(grace)` 只走两级十六进制目录、跳过新鲜文件，且只有
  `blobs`（`storage_kind = 2`）中没有任何行引用该 sha256 时才删除；`layerfs/` 子树在结构上不在
  扫描范围（`docs/BLOB-LIFECYCLE.md:140`、`internal/blob/gc.go:142`）。默认：TTL sweep 每 `1m`，
  orphan 扫描每 `30m`、grace 固定 1h（`docs/BLOB-LIFECYCLE.md:154`、`docs/BLOB-LIFECYCLE.md:155`）。
- **缩略图是独立 blob**：重新编码的 `image/png` 行（`complete`、`ref_count = 0`，最长边 320px），
  `thumb_status` 走 `pending` → `ready`/`failed`；父行永不被改写（`docs/BLOB-LIFECYCLE.md:170`）。
  `GET /v1/files/{id}/thumbnail` 返回 `200`、`202`（pending）、`404`（none）或 `409`（failed）
  （`docs/BLOB-LIFECYCLE.md:190`）。

文件树同样是投影：`file_manifest` 记录 path → hash，`session_snapshot` 按事件 seq 记录 layerfs 的 tree
hash，`MaterializeSnapshot` 从该 tree 重建目录（`internal/fileplugin/service.go:873`）。写入先提交
`fs.write` 事件、再移动 manifest，账本因此始终是真值（`internal/fileplugin/service.go:377`）。上传、下载、
Range 与缩略图的 HTTP 面见[文件](/zh/core/files)。

**不引入专用存储引擎**。调研结论很明确：Haystack/SeaweedFS/LMDB/bbolt/Badger 的 RSS ≈ 数据量，或
每读一次占 4MB 缓冲，在 1GbE 下没有收益；本地 CAS + 页缓存 + 数据库元数据就是上限
（`docs/ARCHITECTURE.md:245`）。完整权衡研究见 `docs/BLOB-STORAGE-RESEARCH.md`。

## 3. 准入：分池，不排队

请求按尺寸分类——Small <256KiB、Medium <2MiB、Large ≥2MiB——软预约 640/300/60，硬上限 900/400/80。
准入要求本类未超硬上限，**且**为其他类预留未满软额后仍有余量。队列上限 256；溢出立即返回
`429 + Retry-After`，客户端按抖动退避重试（`docs/BACKPRESSURE.md:57`）。

让 SSE 与 JSON 在一个进程里自洽共存的 HTTP 服务器配置（`docs/BACKPRESSURE.md:76`）：

| 字段 | 值 | 理由 |
|---|---|---|
| `ReadHeaderTimeout` | 5s | slowloris |
| `ReadTimeout` | 0 | SSE 会被腰斩；JSON 路由自带读期限（30s） |
| `WriteTimeout` | 0 | 它是整段响应的绝对期限，SSE 必死；写期限改为逐次写 |
| `IdleTimeout` | 75s | keep-alive |
| `MaxHeaderBytes` | 16KiB | |
| 内核 sndbuf | `SetWriteBuffer(64KiB)` | 1000 连接 → 约 128MB 内核内存，而不是数 MB 的自适应默认值 |

慢客户端判定分两级：单次写最多阻塞 4s；15 秒窗口内增量低于 180KB（12KB/s）连续两个窗口即判慢；
总时长只作兜底（`docs/BACKPRESSURE.md:90`）。超时后直接 abort 连接
（`panic(http.ErrAbortHandler)`），而不是往半写的 chunked 帧里写错误页。

## 4. 资源预算

每流内存，按 1000 流计（`docs/BACKPRESSURE.md:108`）：

| 项 | 字节 |
|---|---|
| 读批缓冲（batch=2×64KiB） | 131,072 |
| pgx 解码行（瞬时） | 65,536 |
| base64 输出缓冲 | 87,384 |
| net/http bufw | 2,048 |
| goroutine 栈 | 8,192 |
| handler/header/timer | ~4,096 |
| TLS 记录缓冲 | ~17,408 |
| **每明文流** | **~227KiB** |
| **每 TLS 流** | **~245KiB** |

1000 条活跃流 ≈ **227–245MB 用户态 + 128–160MB 内核** ≈ **~390MB**——且 `GOMEMLIMIT` **不覆盖**
内核 socket 缓冲，两者必须分开记账。塑造预算的运行时开关（`cmd/runtime/main.go:45`）：

```bash
GOMEMLIMIT=1610612736 ./keel-runtime \
  -addr 127.0.0.1:13740 -cas /tmp/keel-cas \
  -streams 2200 -chunk-batch 1 -admit-rate 1200 -runs 64
```

- `-streams` —— 总并发流上限（1000 会话 SSE 加图片流需要 1600–2200）。
- `-chunk-batch` —— 每查询批取块数：`1` ≈150KB/流；`2` 是 1Gbps 模式（查询数减半）。
- `-bandwidth` —— 全局出站字节/秒（0 = 不限；生产按链路 85–90% 设）。
- `-runs` —— 并发 agent run 数；`-no-worker` 只服务 API。

**外部 PostgreSQL mount 的 2GB 档调参**（实测稳定；不适用于默认 SQLite）：
`shared_buffers=384MB`、`max_connections=60`、
`work_mem=4MB`、`maintenance_work_mem=64MB`、`wal_buffers=16MB`、`max_wal_size=1GB`，应用侧
`pgxpool` 24–32 连接（`docs/ARCHITECTURE.md:161`）。连接池设置是设计的一部分：`MaxConns=24`
（朴素的 `max(4,GOMAXPROCS)` 太小，而 c32 实测反而掉 30%）、`MinConns=8`、
`MaxConnLifetime=30m`、`MaxConnIdleTime=5m`、`HealthCheckPeriod=30s`，并在连接上设
`statement_timeout=5s` 与 `idle_in_transaction_session_timeout=3s`（`docs/BACKPRESSURE.md:154`）。
取连接的 ctx 超时 300ms → `503 + Retry-After`，避免网络反压漏成慢查询雪崩。

## 5. 实测结果

2GB / 1000 会话基线，取材自 `README.md:167` 与 `docs/RUNBOOK.md:911`（2026-11-06 与 2026-11-08
终轮；两轮负载构成不同，故都列出）：

| 指标 | 2026-11-06 基线 | 2026-11-08 终轮 |
|---|---|---|
| 并发会话（SSE） | 1000，0 硬错误 | 1000，0 硬错误 |
| 图片 | 800×1MiB 完成（1.12GB base64 出站；200 张按分池返回 429 后被重试） | 998/1000 完成（1853 次 429 重试） |
| 吞吐 | 18.6 MB/s（客户端限速主导） | 23.2 MB/s |
| 延迟 | p50 28.9s / p95 31.4s（= 1.4MB ÷ 50KB/s，服务端附加 ≈0） | — |
| 2GB cgroup 峰值 | 544MB | **640MB（29.8%）**，上限门 1.5GB |
| 双进程 handoff 峰值 | — | 656MB（32.0%） |

`429` 是尺寸分池的预期反压而非流错误；压测工具按 `Retry-After` 重试。`docs/MATURITY.md:23` 定义
GA 规模条件（2GB cgroup、1000 SSE、64 并发 run、周期 1MiB 图片、RSS 峰值 < 1.8GB、0 OOM）。

无状态 E2E 为 **8/8**：跨重启的 `requestId` 幂等、跨重启的 SSE 游标、跨重启的 blob wire-offset 续传、
agent 回复、retry 追加、模型调用中 `SIGKILL`、工具执行中 `SIGKILL`、100 并发会话 × 2000 事件无缺口
（`cmd/e2e/main.go:97`、`docs/LOADOUT.md:183`）。

## 6. 运行运行时

| 面 | 位置 |
|---|---|
| 存活 | `GET /v1/health`（恒 200；用作 k8s liveness） |
| 就绪 | `GET /v1/ready`（core mount + schema；排水中 503；用作 k8s readiness） |
| 指标 | `GET /metrics`（Prometheus text 0.0.4）与 `GET /v1/metrics`（JSON） |
| 排水/接管 | `POST /v1/runtime/drain`、`GET /v1/runtime/status`（仅 `cmd/runtime`；`keel serve` 答 503） |
| 优雅停止 | SIGTERM：停 claim、新 API 请求 503、先补发 SSE、发 `event: drain`、按速率关闭；SIGINT 立即取消 |

指标族刻意保持固定基数——**禁止** tenant/session/run 标签（`docs/RUNBOOK.md:1097`）：
`keel_runs_started_total`、`keel_runs_finished_total{status}`、`keel_run_attempts_total{outcome}`、
`keel_run_attempt_duration_seconds`、`keel_runs_pending`、`keel_streams_active`、`keel_draining`、
`keel_leases_expired_total`、`keel_compactions_total`，外加 Go runtime 与 `pgxpool` gauge。僵尸
attempt（租约被接管或终态已提交）会被 finish 的 `status='running'` + `attempts` 守卫拒绝
（`ErrStaleRun`），计入 `abandoned`，且**不写**终态。

`/metrics`、`/v1/health`、`/v1/ready` **没有鉴权**：绑回环或在代理层限源。完整运行手册（测试套件、
压测、混沌、2GB cgroup 复跑、镜像与 compose 流程）见 `docs/RUNBOOK.md`。

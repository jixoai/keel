# Keel · 架构与决策

> 本文件记录底座的技术判断与**已验证的量化依据**。数字来自 2026-11-05 的实测
> （见 `docs/benchmarks/`，原始报告在 `.agents/reports/`）；未验证的推断都标「待验证」。

## 1. 目标负载（Owner 硬指标）

| 维度 | 目标 |
|---|---|
| 进程内存上限 | **2GB**（Go RSS，含所有租户） |
| 租户数 | 100–200（**逻辑隔离**，不是 200 个进程） |
| 每租户并发 | 5–10 个会话 |
| 总会话 | **1000 个持续会话**（每个都可能带图片） |
| 流式 | 图片：存储 → base64 → HTTP 全程流式；单流缓冲 ≤64KB |
| 无状态 | `kill -9` 后重启，会话继续、不丢不重（SSE `Last-Event-ID`/offset 续传） |

## 2. 进程模型：单进程、无状态、共享存储

```
                    ┌──────────────────────────────────────┐
   HTTP/SSE  ──────▶│  keel (Go, 1 process)  │
   (1000 conn)      │  ┌─────────┐ ┌─────────┐ ┌────────┐  │
                    │  │ API/SSE │ │ Harness │ │ Blob   │  │
                    │  │  lane   │ │ loop    │ │ stream │  │
                    │  └─────────┘ └─────────┘ └────────┘  │
                    └───────┬───────────────┬──────────────┘
                            │               │
                   SQLite core mount        local NVMe CAS
                   events/checkpoints/blobs  originals/large blobs
```

**为什么不是每用户一个进程/容器**：2GB / 200 租户 = 每租户 10MB，Go runtime 自身就要
10–20MB，进程模型从算术上就不可能。逻辑隔离（`tenant_id` + RLS + 配额）是唯一可行解。

**2026-12-06 存储模型（keel-storage-mounts）**：存储不再是“全局选一个后端”，而是
**引擎（Engine）→ 挂载（Mount）→ 绑定（Binding）**。v1 引擎有 `sqlite`（默认，内嵌）与
`postgres`（外部 DSN）；一个部署只有一个 core mount（`storage.core_mount`），board、
superagent 是命名空间，默认跟随 core，可改绑其他 mount。SQLite 采用多文件布局
（control DB + 每 tenant/cell 一个 DB + `board`/`superagent` 命名空间文件），同租户的
session/event/checkpoint/task/run 行在同一文件内，事务不跨文件；只有 control DB 在启动时
打开，tenant 文件按需打开并经 LRU 回收。绑定存在 core store 的 `storage_bindings` 表，
改绑只改变下次启动打开的命名空间，不复制/移动数据。PostgreSQL 是可选的外部 mount，只服务 board/superagent/plugins 等非 core 命名空间，
不是默认、不内嵌、不下载，也**不能**做 core/内核后端（`storage.core_mount` 指向
`postgres` 会被配置校验拒绝；内核只绑定 `github.com/liustack/sqlite`）。
`cmd/runtime`/Docker 已改为自包含的 SQLite 运行时（无 PostgreSQL 服务，`/data` 卷），仍不
使用 `[[storage.mounts]]` 模型。命名空间布局、身份防误指与旧数据接管见 `docs/STORAGE-MOUNTS.md`，SQLite
能力矩阵与多文件约束见 `docs/SQLITE.md`。

## 3. 无状态执行模型（从 TS spike 继承的已验证语义）

TS spike（pi-durable）已用 7 个 E2E 场景证明以下语义可行（报告：
`.agents/reports/hive/2026-11-05-stateless-loop-e2e/`），Go 版按同一语义重做：

- **提交即可见**：未提交的部分不展示；事件日志是唯一真值，checkpoint 是投影。
- **每个 await 点可重入**：工具执行、模型流、生成任务都是持久任务；进程死了由 `resume()` 重放。
- **模型请求 = 已提交消息的纯函数**：重试不依赖进程内计数器。
- **工具执行 at-least-once**：工具结果的执行层可重放，账本层按 `toolCallId` 只落一条
  `tool.result`；框架不承诺 exactly-once，有副作用的工具必须幂等或自带幂等键。
  进程在工具执行中死亡时，恢复后同一调用重新执行（见 `docs/HANDOFF.md` §5）。
- **同一会话串行**：`runs(tenant_id, session_id)` + 租约/fencing 保证同时最多一个活跃
  run；run 进行中到达的 `user.message` 排队，下一次 claim 按 seq 顺序处理。
- **token 级 partial 非持久**：partial 只经进程内 hub 广播到 SSE（无 `id:`，不进事件表，
  不重放）；客户端可见的正文只有已提交的完整 `assistant.message`。自 change
  `keel-streaming-pipeline`（#680）起，流式输出另以 ≤64 KiB 的分片草案行
  （`assistant_drafts`，按 attempt 键控、每会话 4 MiB 上限）增量落库作为崩溃恢复证据；
  草案不进入模型上下文、transcript、checkpoint 或 SSE 回放，消息提交/attempt 结束/新
  attempt 启动时清理，崩溃后旧 attempt 草案被丢弃。
- **请求幂等**：`requestId` 唯一约束，跨进程重投返回同一 submission。
- **断线续传**：SSE `Last-Event-ID` + 事件 offset；客户端缺口用 `before` 边界 + 分页补齐。

**压缩与 checkpoint 回放**（`keel-ga` §1）：

- 上下文超阈值时追加 `compaction` 事件（摘要、保留段边界、token 数），并由有序消费者
  在同一路径写 `checkpoints` 行：`upto_seq` = compaction 事件 seq，`kept_from_seq` =
  保留段第一个事件的 seq，另记录 `tokens_before/tokens_after`、`policy_version` 与手动
  压缩的 `request_id`。事件先提交，checkpoint 后写；checkpoint 保存失败只记日志，
  **不回滚事件**。
- 新 run 读取最新 checkpoint：模型上下文 = 摘要 + `seq >= kept_from_seq` 的后续事件。
  无 checkpoint 或 `kept_from_seq` 未锚定（NULL/0）时回退全量事件，绝不猜截断点。
  投影与已提交事件对不上（compaction 事件缺失、tail 锚点不存在、摘要为空）视为损坏：
  fail closed，忽略该行并回退全量事件重建。
- 切点永远不落在 toolResult 上；最后一条模型尚未看到的 user 不被压缩。
- 策略是 tenant 上限；`session_checkpoint_policies` 存 session 的收窄 override，
  每次读取都经 `NarrowCheckpointPolicy` 重新计算，session 不能突破 tenant。手动压缩
  `POST /v1/sessions/{id}/compact` 在同一 run lease 下走自动路径的切点/失败语义，
  以 requestId 幂等。
- `maxCheckpoints`/`ttlHours` 清理只删 `checkpoints` 投影，最近一个 checkpoint 始终保留；
  事件永不删除。
- 原始事件永不删除、不覆盖，仍可按 seq 读回；`owedTurn`、generation 去重、未读输入等
  事实判定始终以完整日志为真值，但自 change `keel-streaming-pipeline`（#680）起 MUST
  通过**有界/索引 SQL 查询**得到，不得先把全量日志读入内存再扫描。
- **数十年长会话的内存纪律（#680，T0）**：一次 run attempt 的常驻内存 MUST 不随会话
  事件日志总字节数增长。模型上下文只由最新 anchored checkpoint 摘要 + `kept_from_seq`
  之后保留尾部的流式分页解码得到（DB 游标 → `agentcore.Message` → 编码器）；无可用
  checkpoint 时 fail closed 回退到按页流式重建，同样不构造全量 `[]store.Event`。Provider
  请求体增量编码为管道/分块 body；HTTP 响应的会话事件列表逐页流式写回，其余 `writeJSON` 处理器按字段编码后整体缓冲，其中若干大型 handler（`externalList`、`getTenantUsage`、`pendingInputs`、`media/chat raw`）仍无界或体量很大（`ListExternalSessions`/`SumUsage` 无 LIMIT，与 #680 前一致）。回归门禁：
  `TestRunAttemptHeapBoundedByCheckpointTail`（~190 MiB 日志 / retained growth ~1.2–1.4 MiB，peak growth ~1.9 MiB，上限 32 MiB）与
  `TestRunPathDoesNotLoadFullLog`。

## 4. 存储：engine → mount → binding + 分块大对象

存储由三部分组成：**引擎**（SQLite 内嵌默认 / PostgreSQL 外部）、**mount**（命名实例，
持有 SQLite 路径或 PostgreSQL DSN 环境变量 + schema）、**binding**（core 固定为
`storage.core_mount`（必须为 SQLite），board/superagent 默认跟随 core，可改绑）。命名空间布局：

| 命名空间 | SQLite mount（`path=/data/keel.db`） | PostgreSQL mount（`schema=keel`） |
|---|---|---|
| core | `/data/keel.db` | —（core 只支持 SQLite mount） |
| board | `/data/keel.board.db` | `keel_board` |
| superagent | `/data/keel.superagent.db` | `keel_superagent` |
| tenants | `/data/keel.db.tenants/` | —（租户目录只属于 SQLite core） |

每个命名空间有自己的 migration ledger；一个部署只有一个 core mount，租户目录/租户文件只
属于它。不做租户跨 mount 分片，也不存在跨 mount 事务/外键。改绑不搬数据；`namespaces.*`
只用于接管旧文件/旧 schema。core 只能是 SQLite mount；`postgres` mount 只作为外部
provider 承载 board/superagent/plugins 命名空间。会话事件跨进程唤醒使用
liustack/sqlite 的 `cdc.Watch` + `queue.Follow`（每进程都收到每条变更），identity 流保留
`PRAGMA data_version` 粗粒度探针；详见 `docs/SQLITE.md` 与 `docs/STORAGE-MOUNTS.md`。

分块大对象方案在 PostgreSQL 18 上实测验证（2GB 容器，本机 NVMe），SQLite 使用同一套
`blobs`/`blob_chunks` 分块语义（WAL、单写者，详见 `docs/SQLITE.md`）：

| 方案 | 结果 | 结论 |
|---|---|---|
| 单行整图 `bytea` | 98.6 TPS（c16），整图 materialize | ❌ 1000 并发下内存与吞吐双杀 |
| **64KB 分块 `bytea`**（PK `(tenant_id, image_id, seq)`） | **1603 TPS (c16) / 1122 TPS (c32)** | ✅ 采用 |
| Large Objects（`lo_*`） | 每流占用一个连接+事务 | ❌ 1000 并发连接不可行 |
| 本地 NVMe 文件 | 比 PG 大 BLOB 快 3–10× | ✅ 大文件/原图走 CAS |

**分块行定义**（草稿，迁移文件为准）：

```sql
CREATE TABLE blobs (
  tenant_id   uuid NOT NULL,
  blob_id     uuid NOT NULL,
  sha256      bytea NOT NULL,
  size        bigint NOT NULL,
  mime        text NOT NULL,
  storage_kind smallint NOT NULL,   -- 1=pg_chunked 2=local_cas
  lane_class  smallint NOT NULL,    -- 1=small(≤256KB) 2=large
  ref_count   int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz,
  PRIMARY KEY (tenant_id, blob_id)
);
CREATE TABLE blob_chunks (
  tenant_id uuid NOT NULL,
  blob_id   uuid NOT NULL,
  seq       int  NOT NULL,
  bytes     bytea NOT NULL,
  PRIMARY KEY (tenant_id, blob_id, seq)
);
```

- 6 个 chunk 一个 `ReadAt` 窗口（384KB）→ base64 流式输出；**绝不**整图 `make([]byte, size)`。
- `ref_count` 由事件引用维护；`expires_at` 供未引用 blob 的 TTL 回收。
- 原图（>1MB 或非会话必需）写本地 CAS（sha256 两级目录），数据库只存元数据。

**外部 PostgreSQL mount 2GB 调参**（实测稳定）：`shared_buffers=384MB`、`max_connections=60`、
`work_mem=4MB`、`maintenance_work_mem=64MB`、`wal_buffers=16MB`、`max_wal_size=1GB`、
应用侧 `pgxpool` 24–32 连接。

## 5. 图片流式与反压

已验证（Go 1.27.3，本机）：

| 场景 | 吞吐 | 每连接内存 |
|---|---|---|
| SSE 纯文本 1000 连接 | 43.2 MB / 29.4 KB | 稳定 |
| 流式图片 1000 连接 | 798–871 MB/s | 48–62 KB |
| 整图读入内存 | 592–866 MB（OOM 风险） | ❌ |
| 反压生效后 | 1.17 GB 峰值buffer上限 | 稳定 |
| 重连风暴 | 23.1 MB | 稳定 |

设计：

1. **全局带宽预算**：约 1GbE 的 70–80%（≈700–800Mbps），token bucket 在 `io.Copy` 的
   `Write` 路径上扣减；预算耗尽时 `Read` 自然阻塞 → 存储读取被反压。
2. **分道**：控制/SSE 小包走快车道；图片/大文件走慢车道（独立 worker 池 + 独立预算）。
3. **尺寸感知调度**：请求进入调度器时按 `size` 分桶；小请求不排在 1MB 图片后面。
4. **有界 worker**：每类任务固定 `GOMAXPROCS×N` worker；队列满 → 429/503 + `Retry-After`，
   不无限堆 goroutine。
5. **慢客户端**：写超时（如 15s 无进展）+ 进度超时（如 30s 内 <1KB）→ cancel；
   已发送 offset 落数据库，支持 Range 续传。
6. **重试预算**：客户端 429 退避 + 抖动；服务端不自动重放大文件。
7. `GOMEMLIMIT=1.6GiB`、`GOGC=50–100`；RSS 曲线进验收报告。

## 6. 文件协议：先传图，后对话

- `POST /v1/files`（multipart 或 raw body）→ 返回 `file_id` + `url`；数据库元数据先落，chunks
  流式写入。
- 对话消息引用 `file_id`/`url`，**不重复上传**图片字节。
- provider 适配层：支持 OpenAI `image_url` 的 base64/data URL 与 URL 两种形态；
  不支持 URL 的 provider 由本仓在**出站**时流式转 base64（仍不整图进内存）。
- pi 生态的 `ImageContent` 是 base64/data URL 形态，没有独立文件协议——这是我们要补的层。

## 7. pigo 搬运清单

| 模块 | 搬什么 | 怎么改 |
|---|---|---|
| `provider` | OpenAI/Anthropic/OpenRouter/Ollama 协议、流式事件 | 去掉全局配置/环境变量耦合；注入 `http.Client`；预算接入反压 |
| `runtime` | 两层循环、工具轮、停止原因 | 状态外置到存储；每轮可重入；取消用 context |
| `agenttool` | 并行/流式执行、结果裁剪 | 副作用幂等键；超时与重试预算 |
| `compaction` | 上下文压缩 | 压缩事件追加（不覆盖）；token 预算 |
| `agentcore` | text/thinking/toolCall/toolResult/image | 增加 `FileRef` 类型 |

不搬：CLI/TUI/REPL、JSONL session、trust、plugin/pkgmgr、selfupdate、内置 coding 工具。

> 命名边界：产品域包为 `internal/harnessapi`（Harness API）、`internal/harnessext`
> （扩展面）与 `internal/botteam`（Bot/TeamBot 领域）；产品面对外统一 **Bot / TeamBot /
> Account / Role / Profile**，不存在产品概念 `Agent`（旧称，已删除）。`agentcore` / `agentloop` /
> `agenttool` / `internal/agent` 是 PI 的 loop、工具执行与 runner 技术包，作为唯一例外
> 保留原名。

### 身份与归属（keel-bot-identity-access）

产品层的登录主体与权限主体是 **Account**；`Bot = Profile + ModelKind + Harness`，
`Profile = Account + Role`，`TeamBot = Mission + Roster`。Session 属于 Bot、Bot 属于 Account；
TeamBot 不拥有 Session，也不是权限主体。数据表为 `accounts` / `roles` / `profiles` / `bots` /
`team_bots` / `permission_*` / `resource_relations` / `auth_sessions` / `auth_events` /
`bot_api_keys`；`sessions.bot_id` 必填，`account_id` 由 Bot 派生，`created_by_account_id`
记录发起人。

认证：人类账号 + 密码（Argon2id）换 `keel_sess_...` bearer，每个 `/v1` 请求带
`Authorization`；机器客户端用绑定 `(account_id, bot_id)` 的 Bot key。API 不使用 cookie/CSRF；
`keel_plugin_session` cookie 只用于 `/plugins/` WebView 静态资源。旧 `KEEL_SERVE_PASSWORD`、旧 cookie
会话、旧 `api_keys`、旧 `agents`/`agent_teams` 表删除；旧 schema 启动即拒绝，不写迁移（alpha 零兼容）。
权限：permission-key + scope + ReBAC-lite 关系元组，`Account 权限 ∩ Harness permissions`
是 Bot 的有效权限，Role 不授权。术语对表见 `docs/PRODUCT-TERMS.md`。

## 8. 实测结果（2026-11-05）

| 指标 | 结果 |
|---|---|
| 1000 会话（SSE） | 0 异常断开 / 120s |
| 图片 | 1MiB × 2867 张完成；4.0GB base64 出站 |
| 吞吐 | 33.4 MB/s（客户端限速 100KB/s/流；网络未饱和） |
| 延迟 | p50 14.1s / p95 16.0s / p99 22.6s（≈ 1.4MB÷100KB/s，服务端附加≈0） |
| RSS | p50 300MB / p95 431MB / max **437MB**（GOMEMLIMIT 1.6GiB） |
| 429 | 588 次（满容量快速拒绝 + 客户端重试） |
| 无状态 E2E | 4/4 跨 SIGKILL（幂等、SSE 游标、blob 续传、2000 事件无缺口） |

调查结论：
- **专用文件格式/引擎不值得引入**（Haystack/SeaweedFS/LMDB/bbolt/Badger 的 RSS≈数据量或
  每读 4MB 缓冲，1GbE 下无收益）；本地 CAS + 页缓存 + 数据库元数据是上限。
- **pi/pi-durable/pigo 全是 base64-only，没有 file 协议**；平台需自建 blob 层 + 每厂商 adapter。
- **反压**：网络是唯一显式上限；阻塞 Write + token bucket + per-write deadline 三者分工。

待办：
- agent loop 与事件日志的持久任务接线（工具执行/压缩的 resume）。
- provider 文件协议 adapter（Gemini → OpenAI Responses → Anthropic URL → …）。

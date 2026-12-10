# Design: keel-readiness-probe

## 1. Liveness / readiness split

| 端点 | 语义 | 依赖 | 失败含义 |
|---|---|---|---|
| `GET /v1/health` | 进程存活 + 运行时计数 + 安装身份 | 无 | 进程应被重启（不变） |
| `GET /v1/live` | 进程与 HTTP 栈存活 | 无 | 同上；专供 liveness |
| `GET /v1/ready` | store 可达 + 运行 schema 就绪 | store | 实例应摘除，**不应重启** |

`/v1/live` 恒返回 `200 {"live":true}`。它不读 store、不读配置、不建上下文，因此数据库
故障、schema 迁移窗口、连接池耗尽都不会让它失败。`/v1/ready` 保留既有语义：draining
→ 503（带 `Retry-After`），store 探针失败 → 503，成功 → 200。

三者都在 `internal/accessgate` 的矩阵中声明 `ModePublic`（与 `/v1/health` 同一行组），
`cmd/keel` 的 auth 边、`drainAdmits`/`drainExempt` 与请求日志的 `probePath` 都把
`/v1/live` 与 health/ready 同等豁免：探针在任何凭据存在之前就必须可达。

## 2. Cache and singleflight

```
GET /v1/ready ──> readyProbe.probe(ctx)
                    ├─ fresh cached success (age < 1.5s)      → answer, cached_total{hit}
                    ├─ fresh cached failure (age < 200ms)     → answer, cached_total{hit}
                    ├─ in-flight probe exists                 → wait, cached_total{miss}
                    └─ no cache, no in-flight                 → run one probe, cached_total{miss}
```

- 成功缓存 `readySuccessTTL = 1500ms`；失败缓存 `readyFailureTTL = 200ms`。常量固定，
  `now func() time.Time` 注入，测试用假时钟断言「TTL-1ms 命中、TTL+1ms 未命中」。
- singleflight 以 `readyInflight{done chan, result}` 实现：首个未命中请求成为 leader，
  其余请求等待 `done`；N 并发 → 恰好 1 次 checker 调用（成功与失败各有一条测试）。
- leader 的探针使用 `context.WithoutCancel(ctx)` + `readyTimeout = 2s`：调用方断连不得
  取消所有等待者依赖的那次探针（有专门测试）。等待者自身的 `ctx` 取消时，返回上一个已完成
  结果（冷进程则返回 `ping` 未就绪），绝不会阻塞超过一次探针。
- 失败不进入成功缓存：失败窗口一过，下一次请求立即真实探测；恢复的库在下一次请求即报告就绪。

## 3. Parallel + merged store probes

原 `CheckReady`：`Ping` → 表检查 → 迁移列检查，三次串行往返。

新 `store.ProbeReady(ctx) store.ReadyReport`：

- goroutine A：`pool.Ping(ctx)`（状态 `ping`）。
- goroutine B：一次合并查询（状态 `schema` / `migration`）：
  - 必需表：`to_regclass('public.' || name) IS NULL`（与原表探针一致，锚定 public）；
  - 迁移列：`information_schema.columns`，`table_schema = current_schema()`（与原列探针一致）；
  - 一个 `WITH ... UNION ALL` 同时返回缺表与缺列，按 kind/name 排序。
- 总耗时 = 最慢探针，而不是三者之和；`TestProbeReadyRunsProbesInParallel` 注入
  150ms ping + 100ms catalog，断言 total < 串行和 250ms 且 ≈150ms。
- 报告为依赖顺序：ping 失败 → `ping`；缺表 → `schema`；缺列 → `migration`；全过 → `ok`。
  `CheckReady` 保留为 `ProbeReady` 的薄包装（返回同一错误文本），所有既有调用方不变。
- SQLite：`sqliteadapter.ProbeReady` 报告 control 库的 ping / 版本（`migration`）/
  表（`schema`），版本 PRAGMA 与表检查分别计时；`store.sqliteBackend.probeReady` 映射到同一
  `ReadyState` 词汇，并透传 `Measured`。`sqliteSubset` 只保留 `probeReady` 这一个就绪缝，
  旧的布尔 `checkReady` 已删除（alpha 零兼容）。
- 测试缝：`Store.setReadyProbeDelay`（仅包内测试使用）；`readyProbeDelay` 字段在生产为 nil。
- 诚实性：PostgreSQL 的 `migration` 状态存在（缺迁移列），但它与 `schema` 共享一次查询，
  所以 `keel_ready_probe_seconds{probe="migration"}` 不存在；README/PR 明确说明这一点。

## 4. Response shape

```json
{"ready": true, "draining": false, "ready_state": "ok",
 "durations_ms": {"ping": 1, "schema": 6, "migration": null, "total": 7}}
```

失败时同一 shape，`ready=false`，`ready_state` 为失败步骤（`ping|schema|migration`）、
`starting`（冷进程等待者未及拿到首个结果，可重试）、`internal`（检查器 panic，缺陷而非库
故障）或 `draining`（排水，未探测 store），`Retry-After: 1`。draining 与「未接 store」分支
也带全 0 的 `durations_ms`。body 不含任何 store 细节；错误只出现在
`s.cfg.Logger.Warn("readiness probe failed", ...)` 的结构化日志中。

PostgreSQL 的合并查询不单独计时 migration，因此 `durations_ms.migration` 为 `null`；
SQLite 的版本 PRAGMA 与表检查是两次独立往返，两者都有真实耗时。<br>
单飞安全网：leader 用一个 `defer` 同时处理 `recover` 与 `finish`，检查器 panic 时状态为
`internal`，槽位被清空、等待者被唤醒；否则槽位永久占用会让 `/v1/ready` 整体卡死
（handler 阻塞在 `<-inflight.done`，每个请求泄漏一个 goroutine）。

## 5. Metrics

- `keel_ready_probe_seconds{probe}`：histogram，`probe ∈ {ping, schema, migration, total}`，
  桶 1ms…4s。为支持标签，`internal/metrics` 增加 `NewHistogramVec`（family 内每个 series
  持有自己的 `histogramData`；未标签 histogram 语义与输出不变）。只上报本次真实计时的步骤
  （`ReadyReport.Measured`）：PostgreSQL 的 `migration` 没有观测，绝不用 `schema` 的耗时
  复制成第二个 series。
- `keel_ready_cached_total{result}`：counter，`result ∈ {hit, miss, shared, stale}`；未知值
  丢弃。`miss` 只记真正启动探针的那个请求，`shared` 记等待该探针结果的请求，因此
  `hit≈0` 表示缓存不是该窗口的机制，而不是「每个并发请求都算 miss」。
- `probe` 加入 `AllowedLabelNames`；`ReadySet` 由 `cmd/runtime` 与 `cmd/keel` 在各自 boot
  registry 上 `NewReadySet(reg)` 注册（不新建 registry）。

## 6. Non-goals

- 不放宽 `readyTimeout`，不吞掉 store 错误，不把 `/v1/ready` 退化成恒 200。
- 不改 drain/handoff 语义，不改 `/v1/health` 输出。
- 不引入新的持久化状态：缓存只在进程内，重启即失效（冷启动第一个探针真实执行）。

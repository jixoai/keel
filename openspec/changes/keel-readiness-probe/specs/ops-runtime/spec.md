# ops-runtime delta (keel-readiness-probe)

## ADDED Requirements

### Requirement: Liveness is separate from readiness

系统 SHALL 提供 `GET /v1/live` 作为 liveness 探针：只要进程与 HTTP 栈存活就返回
200，MUST NOT 访问 store、连接池或任何持久化依赖。`GET /v1/ready` 保留 store 就绪语义
（可达 + 运行 schema 已应用），失败 MUST 返回 503。`/v1/health` 的输出与行为 MUST NOT
改变。`/v1/live`、`/v1/health`、`/v1/ready` 在路由权限矩阵中 MUST 为 public，且在 auth
边、drain 拒绝与请求日志豁免中与 health 同等对待：容器/LB 探针在任何凭据存在之前
MUST 可达。draining 时 `/v1/live` MUST 仍返回 200（进程仍存活并在执行排水）。

#### Scenario: store down, process alive
- **WHEN** store 检查器返回连接失败，`GET /v1/live` 与 `GET /v1/ready` 同时被调用
- **THEN** `/v1/live` 返回 200 且不调用 store 检查器
- **AND** `/v1/ready` 返回 503 + `Retry-After`

#### Scenario: draining
- **WHEN** 进程进入 draining
- **THEN** `/v1/live` 仍返回 200，`/v1/ready` 返回 503 且 body 带 `draining:true`

### Requirement: Readiness probes are cached briefly and collapsed

`/v1/ready` 的 store 探针结果 SHALL 在成功时缓存 1.5s（窗口常量固定、时钟可注入），
失败时最多缓存 200ms；同一时刻 MUST 至多有一个真实探针在飞，并发请求共享其结果
（singleflight）。缓存与单飞 MUST 是并发安全的（`go test -race`）。首个调用方断连
MUST NOT 取消等待者依赖的那次探针。缓存 MUST NOT 掩盖真实故障：失败窗口过后，下一次
请求 MUST 真实探测；恢复的 store MUST 在下一次请求即报告就绪。

#### Scenario: cached success
- **WHEN** 一次真实探针成功，1.5s 内再次请求 `/v1/ready`
- **THEN** 不再调用 store 检查器，返回同一结果
- **AND** 1.5s 之后的下一次请求真实探测

#### Scenario: failure is not masked
- **WHEN** 一次真实探针失败，200ms 之后 store 已恢复并再次请求
- **THEN** 下一次请求执行真实探针并报告就绪，不等成功 TTL

#### Scenario: concurrent burst
- **WHEN** N 个请求在同一时刻未命中缓存
- **THEN** store 恰好被调用 1 次，N 个请求返回同一结果

### Requirement: Store probes are parallel and merged

`store.ProbeReady` SHALL 并行执行可达性（ping）与一次合并的 schema 查询，后者同时检查
必需表（锚定 `public`）与迁移列（跟随 `current_schema()`）；总预算 MUST 由最慢探针决定。
验收语义 MUST 与既有契约一致：缺必需表失败，缺迁移列或版本不匹配失败。`store.CheckReady`
MUST 保留（作为 `ProbeReady` 的包装）以保持既有调用方语义。SQLite profile MUST 报告同一
状态词汇。

#### Scenario: missing table
- **WHEN** 某必需表不存在
- **THEN** 探针失败，`ready_state` 为 `schema`

#### Scenario: missing migrated column
- **WHEN** 表齐全但少一个迁移列（例如 `runs.loadout_generation`）
- **THEN** 探针失败，`ready_state` 为 `migration`

#### Scenario: parallel bound
- **WHEN** ping 注入 150ms、合并查询注入 100ms
- **THEN** 总耗时为约 150ms（最慢者），而不是 250ms（两者之和）

### Requirement: Readiness reports state and cost, never internals

`GET /v1/ready` 的响应 SHALL 包含 `ready_state`
（`ping`|`schema`|`migration`|`ok`）与 `durations_ms`
（`ping`/`schema`/`migration`/`total`）。内部错误细节（主机名、表名）MUST 只进日志，
MUST NOT 出现在响应 body。指标 SHALL 提供 `keel_ready_probe_seconds{probe}` 与
`keel_ready_cached_total{result}`，标签值来自封闭词汇，注册进既有固定 registry。

#### Scenario: failure response
- **WHEN** 迁移列缺失导致 503
- **THEN** body 含 `ready_state:"migration"` 与 `durations_ms`
- **AND** 不含列名/表名/主机名
- **AND** 日志含完整错误

#### Scenario: scrape
- **WHEN** Prometheus 抓取 `/metrics`
- **THEN** 出现 `keel_ready_probe_seconds{probe=...}` 与 `keel_ready_cached_total{result=...}`，
  series 数不随请求数增长

# Tasks: keel-readiness-probe

> 验收命令见每项。合并前全绿；未完成项必须写明原因。
> 设计来源：issue #73 的 Owner 裁决（quarry49 评论）。

## 1. Liveness / readiness split

- [x] 1.1 `GET /v1/live` handler（无 store 依赖，恒 200）与路由注册。
- [x] 1.2 权限矩阵 `/v1/live` PUBLIC；auth 边、drain 豁免、请求日志豁免同步。
- [x] 1.3 `/v1/health` 行为不变；`/v1/ready` 保留 503 + `Retry-After`。

## 2. Cache + singleflight

- [x] 2.1 `readyProbe`：成功 1.5s / 失败 200ms，时钟注入。
- [x] 2.2 singleflight：并发 N → 1 次 checker；失败风暴同样合并。
- [x] 2.3 共享探针不随首个调用方断连取消；等待者 ctx 取消返回上一个已知结果。

## 3. Parallel + merged store probes

- [x] 3.1 `store.ProbeReady`：ping 与合并 schema/migration 查询并行。
- [x] 3.2 验收语义不变：缺表 → `schema`，缺列 → `migration`，版本不匹配 → `migration`。
- [x] 3.3 `CheckReady` 保留为包装；SQLite control 探针报告同一状态词汇。

## 4. Observability

- [x] 4.1 `internal/metrics` 带标签 histogram（`NewHistogramVec`），未标签输出不变。
- [x] 4.2 `keel_ready_probe_seconds{probe}`、`keel_ready_cached_total{result}` 注册进既有 registry。
- [x] 4.3 `cmd/runtime` 与 `cmd/keel` 注入 `ReadyMetrics`。

## 5. Docs

- [x] 5.1 `site/docs`（英文）与 `site/docs/zh` 更新 liveness/readiness 与缓存契约。
- [x] 5.2 citations 门禁通过。

## 6. Verification

- [x] 6.1 `/v1/live` 在失败/空 store 下 200；`/v1/ready` 仍 503。
- [x] 6.2 缓存 TTL（假时钟逐毫秒 + 墙钟）、失败短窗、singleflight（成功/失败）。
- [x] 6.3 `ready_state` 与 durations 序列化；响应无 store 细节；日志有。
- [x] 6.4 `ProbeReady` 并行上界（注入延迟）、缺表/缺列状态（pgtest）。
- [x] 6.5 权限矩阵覆盖与 `/v1/live` public。
- [x] 6.6 `gofmt -l` 空、`go vet ./...`、
  `go test -race -p 1 -timeout 30m ./internal/httpapi ./internal/store ./internal/accessgate ./internal/architecture -count=1`、
  `openspec validate keel-readiness-probe --strict`、`node site/scripts/check-citations.mjs`。
- [x] 6.7 前后对比写入 PR #156：本地 PG18（1 CPU）+ 3700 张额外表 / 11.4 万 catalog 行 +
  `pg_class` ACCESS EXCLUSIVE 锁模拟 catalog 争用；100 次探测 p50 353ms→1ms、p95 368ms→1ms，
  锁死场景下 503 由「每次等待 2s」变为「一次真实探针 + 其余 ≤200ms 失败缓存」；已在 PR 注明
  这是本地单节点模拟，不是 omni2 生产实例。

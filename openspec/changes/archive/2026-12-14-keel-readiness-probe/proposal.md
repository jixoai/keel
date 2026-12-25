# Proposal: keel-readiness-probe

> 立项：2026-12-11。基线：`main` @ `9cd7d61a`。修复 GitHub issue #73。
> 设计已由 Owner 在 issue 评论中裁决（quarry49），本 change 按该决定实现，不再讨论方向。

## Why

生产 `omni-v2`（Keel pin `1a12ee4c`，PostgreSQL core mount）在业务负载下
`GET /v1/ready` 周期性返回 503，`duration_ms` 2486–18558；同一窗口内登录、聊天 SSE、
任务、素材、管理 API 全部正常。BFF `GET /healthz` 忠实转发 Keel 的 503，导致 20 次采样
9 次不可用，云端 4s 预算仍被超过。

日志显示三种超时轮流出现：

```
WARN readiness probe failed err="store: ready: migration probe: timeout: context deadline exceeded"
WARN readiness probe failed err="store: ready: schema probe: timeout: context deadline exceeded"
WARN readiness probe failed err="store: ready: ping: timeout: context deadline exceeded"
GET /v1/ready status=503 duration_ms=2486
GET /v1/ready status=503 duration_ms=18558
```

根因不是实例不健康，而是 `/v1/ready` 的形态：

1. handler 每个请求都真实执行 store 的三段探针，且串行（ping → schema probe →
   migration probe），总预算被三段叠加，负载下必然超过内部 2s；
2. 探测本身在负载下变慢（catalog/连接争用），但没有缓存与合并，N 个探活请求会放大成
   N 次慢查询；
3. 进程存活（liveness）与存储就绪（readiness）共用一个端点，容器/LB 把「库慢」误判为
   「进程要重启」。

## What Changes

### 1. 轻/重分离

新增 `GET /v1/live`：只证明进程与 HTTP 栈存活，绝不访问 store，恒 200，供容器/LB
liveness 与「进程还活着」观测。`/v1/ready` 保留「store 就绪」语义，只给 readiness。
`/v1/health` 行为不变（仍含 pid/bootId/goroutine/heap/安装身份）。三者都在权限矩阵中
声明 PUBLIC，并在 auth 边、drain 拒绝、请求日志豁免中与 health 同等对待（探针必须无凭据可达）。

### 2. 短 TTL 成功缓存 + singleflight

`/v1/ready` 的 store 探针结果做 1.5s 成功缓存；同一时刻只有一个真实探针在飞
（singleflight），并发请求共享其结果。失败结果只缓存 200ms：真实故障最多 200ms 后
被重新探测，不会被掩盖；连续失败的风暴仍合并为一次探针。探针不随首个调用方断连而取消
（共享探针必须对等待者负责）。时钟可注入，TTL 窗口由测试用假时钟逐毫秒验证。

### 3. 探针并行 + 合并

`store.CheckReady` 原来串行执行 ping → schema probe → migration probe。新的
`store.ProbeReady` 把 schema 与 migration 合并为一次目录/版本查询（必需表锚定
`public`，迁移列跟随 `current_schema()`），ping 与之并行；总预算因此由最慢探针决定，
而不是三者之和。验收语义不变：缺表 → 失败，缺迁移列/版本不匹配 → 失败。
响应新增 `ready_state`（`ping`/`schema`/`migration`/`ok`/`starting`/`draining`/`internal`）
与各段耗时（`durations_ms`）；内部细节（主机名、表名）只进日志。draining 与「未接 store」
分支同样带 `ready_state` 与全 0 耗时；后端未单独计时的步骤（PostgreSQL 的 migration）为
`null`，不以其他步骤的耗时伪造。检查器 panic 被恢复为 `internal` 并照常发布结果、清空单飞
槽位（否则 `/v1/ready` 会永久卡死）。
`CheckReady` 保留为 `ProbeReady` 的薄包装，既有调用方与测试语义不变。

### 4. 可观测

新增 `keel_ready_probe_seconds{probe}`（histogram，`probe=ping|schema|migration|total`，只上报
本次真实计时的步骤）与 `keel_ready_cached_total{result}`（counter，
`result=hit|miss|shared|stale`）。指标注册进既有的固定 registry（`cmd/runtime` 与 `cmd/keel`
各自建一次），不新建 registry；`probe` 进入 metrics 的固定标签白名单，未知值折叠进 `total`，
基数有界。

### 5. 文档

`site/docs`（英文 + 中文）更新 liveness/readiness 分工与缓存契约：容器 liveness 用
`/v1/health` 或 `/v1/live`；readiness 用 `/v1/ready`，其成功结果最多 1.5s 旧、失败最多
0.2s 旧；外部探活不应把单次超时当成进程死亡。文档引用须过 citations 门禁。

## Capabilities

### Modified Capabilities

- `ops-runtime`: 健康与就绪契约增加 `/v1/live`、就绪缓存窗口、并行/合并探针、`ready_state`
  与探针指标。

## Impact

- `internal/httpapi/ready.go`：`readyProbe`（缓存 + singleflight + 时钟注入）、
  `/v1/ready` 新响应、`/v1/live` handler。
- `internal/httpapi/server.go`、`drain.go`、`logging.go`：路由注册与探针豁免。
- `internal/accessgate/matrix.go`：`/v1/live` PUBLIC 行。
- `cmd/keel/auth.go`：auth 边对 `/v1/live` 的免会话豁免。
- `internal/store/ready.go`、`sqlite_backend.go`、`sqlite_subset.go`、
  `sqliteadapter/sqliteadapter.go`：`ProbeReady`（并行 + 合并 + 状态报告），
  `CheckReady` 包装。
- `internal/metrics/metrics.go`、`metrics/ready.go`：带标签 histogram 支持与 ready 指标集。
- `cmd/keel/serve.go`、`cmd/runtime/main.go`：`ReadyMetrics` 注入。
- `site/docs`（英/中）与 citations lock。

不改：`/v1/health` 行为；`/v1/ready` 的 503 + `Retry-After` 契约；drain 语义；权限矩阵中
其余行；任何持久化写入。

# Proposal: keel-test-integrity-b

> 立项：2026-12-16。基线：`origin/main` @ `b3481f53`。两条 test-only 修复，
> 均为只读审计在 `b3481f53` 确认仍然有效的测试完整性问题：
> #92（boardintegration 同步日志测试的共享 buffer 潜在 data race）与
> #168（trigger catch-up E2E 的固定 sleep + 未注入时钟 seam，以及
> `SaveTriggerState` 失败被 warn-only 吞掉）。

## Why

两条测试都不是产品缺陷的暴露点，但都让 CI 门失去判定力：

1. **#92** — `TestSyncLogsCarryNoSecretValue`
   （`internal/boardintegration/sync_runtime_pg_test.go:526` 原址）用一个裸
   `bytes.Buffer` 作为 slog sink。同步 monitor 的 goroutine 每
   `SyncMonitorInterval`（fixture 里 20ms，`pg_helpers_test.go:156`）reconcile 一次并
   通过同一个 handler 写日志，而 `surface.Close()` 只在 fixture 的 `t.Cleanup`
   里执行、晚于测试读取（`:545`）。`bytes.Buffer` 非并发安全，所以“读日志断言”
   与“monitor 写日志”之间没有同步点：`-race` 下是可复现的 data race，非 `-race`
   下是未定义行为。

2. **#168** — `TestTriggerCatchUpUsesDurableCursorE2E`
   （`internal/harnessext/triggers_e2e_test.go:453`）用
   `time.Now()-3500ms` 播种游标、`time.Sleep(300ms)` 采样，然后在 1s 网格上断言
   “重启没有重放已处理窗口”。引擎自带 `Now` seam
   （`triggers.go:308`，默认 `:427`）但测试没注入，于是：(a) catch-up 落在哪一格取决于
   runner 的实际时钟与负载；(b) 1s 网格意味着正常的下一格随时可能在采样窗口内落地，
   产生一条“合法但看起来像重放”的 requestID。CI 已在
   `runs/48598527454` 上失败过一次又在重试时通过。

   同一审计的残余：`triggers.go:1509` 的 `saveCursor` 对 `SaveTriggerState` 失败只
   `Warn`，`Close()`（`:1264-1278`）join 调度 goroutine 但不等 DB commit。也就是说
   持久游标可能“内存已推进、库未落盘”，而测试完全看不见这条 warn。

## What Changes

### 1. #92：把日志 sink 换成带锁的 buffer

`internal/boardintegration/sync_runtime_pg_test.go` 新增 `lockedLogBuffer`
（`sync.Mutex` + `bytes.Buffer`），`Write` 与 `String` 都持锁；测试把
`options.Logger` 指向它，读取时调用 `String()`。这样 sink 自身就是同步点，
不需要在读取前 `Close()` surface，也不需要依赖 monitor 的生命周期。
模式与本仓既有写法一致（`internal/httpapi/realtime_test.go:28` 的 `syncBuffer`、
`internal/mcp/stdio_transport_test.go:132` 的 `lockedBuffer`）。

测试注释明确写清：monitor goroutine 会一直写到此 fixture 的 Cleanup，所以读取
必须经过锁；断言本身是“采样字符串里不含 secret”，不需要 read-after-stop 顺序。

### 2. #168：注入时钟 seam + 条件等待 + 让吞掉的持久化失败可见

`internal/harnessext/triggers_e2e_test.go`：

- **注入 `Now`**：`base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)`，
  `clock := func() time.Time { return base }`；两个引擎都用 `Now: clock`。
  base 比墙钟早一小时，于是 (a) 所有 catch-up 窗口与下一格都是 1s 网格上的确定值；
  (b) 调度器的下一次 timer 是“一小时”，在测试生命周期内不可能触发，彻底移除
  “正常下一格混进断言窗口”的赌注。
- **固定断言值**：两个 catch-up 窗口是 `base-1500ms` 与 `base-500ms`，用
  `sched:e2e.tick:<unix>` 幂等键按窗口逐一 pin，而不是断言“有若干 fire”。
  状态游标必须恰好等于 `base-500ms`（不再是 `After(seed)` 这种宽松比较）。
- **条件等待取代固定 sleep**：原有 `time.Sleep(300ms)` 换成
  `waitForCondition`，等待的是重启后调度器发布 `NextFireAt == base+1s`。
  `NextFireAt` 只在 `schedule()` 里 `resume()`（整个 catch-up 过程）返回之后写入，
  所以它可见即代表“重放决策已是最终态”，不存在“还没重放”与“不重放”的采样歧义。
  另外断言重启后 `Skipped == 0 && Fires == 0`，即完全没有重复的 catch-up 工作。
- **持久化失败可见（审计残余）**：测试注入带锁的 `triggerLogSink`
  （`triggerLogSink` 类型，`Write`/`String` 持锁），并在 `Close()` **之前**等待
  耐久游标真的落到 `base-500ms`——因为 `Close()` 只 join goroutine、不负责 commit，
  这条等待正对着审计指出的那段窗口。新增 `waitForConditionOrWarning`：轮询条件的
  同时检查引擎自己的 `msg="trigger cursor persist failed"`，命中即用该行报错，
  而不是超时。
  代码里写明这是残余项、并留 `TODO(#168)`：是否让引擎返回/暴露持久化失败
  （result 字段或计数）而不是 warn-only，属于产品契约决策，本 change 不擅自改。

## Non-goals

- 不改任何产品行为：`saveCursor` 仍然是 warn-only，`Close()` 的 join 语义不变，
  不新增计数器/字段、不改 HTTP 形状。
- 不放宽断言：不删测试、不加 allowed-failure、不用 `testing.Short()` 跳过；
  #92 的“日志不含 secret”与 #168 的“重启不重放”都是原断言，只是变确定。
- 不本地伪造 PG：本机 `KEEL_TEST_DSN` 未设置时如实声明；本次本地验证用临时
  Docker PostgreSQL（见 tasks 的证据），Windows 分支仍由 CI 的 `test-windows` 覆盖。
- 不关闭 #92/#168：两条 issue 的残余（尤其 #168 的吞错语义与 #92 的同包其它 sink
  扫描）不在本 change 范围内。

## Capabilities

无 spec 增量（`skip_specs: true`）：两条改动都只落在 `_test.go`，不改变任何
requirement、场景或对外契约。仓库既有的 test-only change（如
`archive/2026-11-24-keel-dev-pg`、`archive/2026-12-14-keel-wal-flake`）同样按此处理；
后者仍写了 delta，但本 change 的验收点是测试确定性而非新契约，因此按 `skip_specs`
更贴合。

## Impact

- `internal/boardintegration/sync_runtime_pg_test.go`：新增 `lockedLogBuffer`
  并替换 #92 测试的 sink。
- `internal/harnessext/triggers_e2e_test.go`：`triggerLogSink`、
  `waitForConditionOrWarning`、以及重写的 catch-up E2E。
- `openspec/changes/keel-test-integrity-b/`：本 change。
- 无生产文件、schema、配置、API、指标变化；不需要发版批次。

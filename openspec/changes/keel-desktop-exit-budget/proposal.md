# Proposal: keel-desktop-exit-budget

> 立项：2026-12-09。基线：`main` @ `731af0f7`。关闭 GitHub issue #98 的复核 P1
> （PR #104 的第一版把 grace 调大，但 job 收尾仍可无界阻塞）。

## Why

托盘退出必须在一个有界的预算内跑完整个有序 teardown，并真正执行 `store.Close`
（SQLite WAL checkpoint）。第一版把 `desktopStopGrace` 从 15s 调到 68s，但
`internal/jobqueue.Manager.CloseContext` 只给 `job.done` 的等待加了 timer，随后仍然
无条件 `m.wg.Wait()`；job goroutine 的收尾挂在 `context.WithoutCancel` 上：

- 输出上传用 detached ctx + 30min（`manager.go` 的 `uploadCtx`）；
- background job 的 workspace capture 用 detached ctx + 30s
  （`internal/bashbridge/layerworkspace.go` 的 `settle`）；
- 终态 `FinishBashJob` 也用 `context.WithoutCancel`。

所以真实 session 的 background job 在退出时可以 30s+ 不 settle，`wg.Wait` 越过 58s
预算与 68s grace，又回到 forced `os.Exit(1)`，跳过 WAL checkpoint。复核用
`wg.Add(1)` + 永不关闭的 `job.done` 复现：50ms deadline 后仍阻塞在 `wg.Wait`。

同时归档 change `2026-12-09-keel-desktop-exit` 仍写 15s grace，canonical spec 把
“every closer” 写成统一 deadline，与 store 例外和无 ctx closers 不符；forced 阈值也
应写成 supervisor grace（`desktopStopGrace`）而不是 58s serve budget。

## What Changes

### 1. job 收尾上下文由 manager 生命周期拥有

`jobqueue.Manager` 新增一个 manager 级的 flush cancellation source。每个 job 的
finalization 上下文携带调用方 ctx 的 values（session identity、capture policy），但
取消权归 manager：

- 输出上传、进度持久化、workspace capture、终态写入都从该上下文派生；
- 正常的 timeout/kill 不会取消它（job 的写入仍然要 settle）；
- `CloseContext` 在 `min(CloseWait, 剩余 teardown 预算)` 的正常等待用尽后取消它，
  让阻塞在 upload/capture/final write 的 goroutine 立即返回；
- 随后在同一个 teardown deadline 内 join `m.wg`；join 有界，真正卡死的 goroutine 会被
  记录并放弃，host 仍能走到 store.Close，而不是在 manager 里挂死。

### 2. capture 的取消语义由 close 调用方选择

`bashbridge.Session` 新增 `CloseContext(ctx)`；`Mount.Finish` 接收 settlement ctx。
`Session.Close()`（tool-call 路径）仍然用 `context.WithoutCancel`，保证被 kill/timeout
的 run 仍然 settle 它写过的文件；`Session.CloseContext(ctx)` 把 teardown deadline 一路
传到 `LayerWorkspaces.settle`，所以慢 capture 不再无视 host 的退出预算。`Checkpoint`
保持 detached + captureTimeout 的既有语义。

### 3. 预算与文档对齐

- `serveDrainWindow=3s`，`serveShutdownTimeout=10s`，
  `serveCloserBudget = 2*10s + jobqueue.CloseWait(15s) + serveStoreCloseReserve(10s) = 45s`，
  `serveTeardownBudget = 58s`，`desktopStopGrace = 68s`。
- canonical `desktop-exit` spec 写明：有 ctx 的 closers 共用总 deadline；detached 的 job
  收尾在 bounded wait 结束时取消并 join；`store.Close` 是刻意例外（预算耗尽后仍执行，
  由 10s reserve + grace 余量兜底）；无 ctx 的同步资源关闭必须本身有界；forced 阈值是
  `desktopStopGrace`，不是 58s。
- RUNBOOK / RELEASE 的 “45s closers / 总预算 / forced 阈值” 表述改成上述口径。

## Capabilities

### New Capabilities

None。退出契约本身不变，本 change 只补齐它的执行边界与规范表述。

### Modified Capabilities

- `desktop-exit`：`The exit is ordered, bounded and idempotent` 增加 detached job 收尾的
  取消/join 要求、store closer 例外、无 ctx closer 约束，以及 forced 阈值 =
  supervisor grace。

## Impact

- `internal/jobqueue/manager.go`：manager 级 flush 取消源、`jobFlushContext`、有界
  `CloseContext`/`joinGoroutines`、`runSync`/`runJob`/`progressLoop` 的 detached ctx 改为
  flush ctx、`FinishBashJob` 改为 flush ctx。
- `internal/jobqueue/output.go`：`Close` 在 upload ctx 取消时返回 bounded window，
  不再无限等待 uploader。
- `internal/bashbridge/bridge.go`：`Session.CloseContext`；`Close` 保持 detached 语义。
- `internal/bashbridge/workspace.go`、`layerworkspace.go`：`Mount.Finish` 接收 settlement
  ctx；`settle` 不再用 `WithoutCancel`，Checkpoint 显式保持 detached。
- `cmd/keel/serve.go`：`bashWorkspace` 测试 seam；`hs.Shutdown` 失败后 `hs.Close()`，
  避免 handler 与 store.Close 竞争。
- 测试：`internal/jobqueue/close_context_test.go`（wg-counted 永不 settle）、
  `internal/bashbridge/session_close_test.go`（阻塞 capture / canceled run）、
  `cmd/keel/desktop_exit_e2e_test.go`（真实 session + 阻塞 settle）、
  `cmd/keel/desktop_shutdown_test.go`（58s/68s 具体值与 forced=1）。
- 文档：`docs/RUNBOOK.md`、`docs/RELEASE.md`、`openspec/specs/desktop-exit/spec.md`。
- 归档 change `2026-12-09-keel-desktop-exit` 的 15s 是当时的历史值；本 change 取代它。

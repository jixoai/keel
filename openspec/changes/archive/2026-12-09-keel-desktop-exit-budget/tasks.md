# Tasks: keel-desktop-exit-budget

> 复核 P1：PR #104 第一版的 58s/68s 预算正确，但 job 收尾仍挂在 detached ctx 上，
> `CloseContext` 的 `wg.Wait` 可以越过 grace。本清单记录闭环动作与证据。

## 1. jobqueue 收尾可取消

- [x] 1.1 `Manager` 增加 manager 级 flush 取消源（`flushStopContext`/`cancelFlush`）；
      `jobFlushContext` 用 `context.AfterFunc` 把每个 job 的 detached 收尾挂到它上面，
      并保留调用方 ctx 的 values（session identity / capture policy）。
- [x] 1.2 `startJob`/`runSync` 的输出上传、`progressLoop` 的进度写入、`runJob` 的
      `FinishBashJob` 全部改从 flush ctx 派生；正常 timeout/kill 不取消，manager teardown
      才取消。
- [x] 1.3 `CloseContext`：正常等待 `min(CloseWait, remaining)` → cancelFlush → 有界 join；
      timer 改成 broadcast channel，避免多 job 时后续 select 拿走已消费的 timer 值而挂死。
- [x] 1.4 `outputSink.Close` 在 upload ctx 取消时返回 bounded window，不再无限等 Put。
- [x] 1.5 测试：`close_context_test.go` 增加 wg-counted 永不 settle 的 job，断言
      deadline 内返回且 flush ctx 已取消。
      - 突变（恢复 `m.wg.Wait()` 无界等）→ 测试 red：
        `CloseContext blocked on wg.Wait past the caller's deadline`。

## 2. capture 继承 teardown deadline

- [x] 2.1 `Mount.Finish` 改为 `func(context.Context) error`；`Session.CloseContext(ctx)`
      把调用方 deadline 传给 settle。
- [x] 2.2 `Session.Close()` 继续用 `context.WithoutCancel`：被取消的 run 仍然 settle 写入；
      `LayerWorkspaces.settle` 不再无条件 `WithoutCancel(ctx)`，改为尊重 close ctx +
      `captureTimeout` 上界；`Checkpoint` 显式传 detached ctx 保持原语义。
- [x] 2.3 测试：`session_close_test.go`
      - 阻塞 commit 的 capture：`CloseContext(100ms)` 在 2s 内返回（突变恢复
        `WithoutCancel` → red）；
      - cancelled run + `Close()` 仍会进入并完成 capture（detached 契约不回归）。

## 3. 桌面端到端与预算

- [x] 3.1 `serveOptions.bashWorkspace` 测试 seam；e2e 用真实 `jobqueue.Manager` +
      session identity + `sleep 30` job + 阻塞 settle workspace。
- [x] 3.2 `TestDesktopExitBoundsBlockedJobCapture`：6s 预算、9s grace 下正常返回、
      `store closed`、无 `desktop exit timeout`/`forced=true`，且 serve 返回前 settle
      已结束（writer 不会与 store.Close 竞争）。
      - 突变（job 改用 `Session.Close()` detached 收尾）→ red：
        `serve returned while the background job's settle was still running`。
- [x] 3.3 `TestDesktopStopGraceOutlastsServeTeardown` 锁定具体值：drain 3s、HTTP 10s、
      CloseWait 15s、reserve 10s、closer 45s、budget 58s、grace 68s，
      且 `grace >= budget + reserve`。
- [x] 3.4 `TestDesktopExitTimeoutForceTerminates` 断言 forced host exit code 为 1；
      clean path 断言不调用 host exit。
- [x] 3.5 `hs.Shutdown` 超时后调用 `hs.Close()`，先断开残活连接再让 closers 关 store。

## 4. 规范与文档

- [x] 4.1 canonical `openspec/specs/desktop-exit/spec.md`：有 ctx closers 共用 deadline；
      detached job 收尾在 bounded wait 后取消并 join；store closer 例外；无 ctx closer
      必须自身有界；forced 阈值 = `desktopStopGrace`。
- [x] 4.2 `docs/RUNBOOK.md` / `docs/RELEASE.md`：45s 只指有 ctx closers；58s 是 serve
      budget；forced 阈值写 68s grace；store checkpoint 的例外写明。
- [x] 4.3 本 change 记录 #98 / 58s / 68s / 取消 detached job ctx；归档 change 的 15s
      保留为历史值。

## 5. 验证

- [x] `go test -race ./cmd/keel -run 'TestDesktop(Exit|StopGrace)'`
- [x] `go test -race ./internal/jobqueue ./internal/bashbridge`
- [x] `go vet ./cmd/keel ./internal/jobqueue ./internal/bashbridge ./internal/servicehost`
- [x] `gofmt -l` 为空；`GOOS=windows go build ./cmd/keel`
- [x] `openspec validate keel-desktop-exit-budget --strict`
- [x] `nsh test src/desktop/exit.test.ts`（web/）
- [x] 突变证明：
      - 恢复 settle 的 `WithoutCancel` → `TestSessionCloseContextBoundsCapture` red；
      - 恢复无界 `m.wg.Wait()` → `TestCloseContextJoinsWithinDeadlineWithStuckGoroutine` red；
      - job 恢复 detached `Session.Close()` → `TestDesktopExitBoundsBlockedJobCapture` red。

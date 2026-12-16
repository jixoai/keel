# Tasks: keel-trigger-cursor-drain

> Issue #168 产品侧余项（PR #402 测试确定性修复之后）。基线 `origin/main` @ `75216b2b`。

## 1. 有界关闭排水

- [x] 1.1 `TriggerEngine.CloseContext(ctx)`：先 `closed=true` 停新 fire、关闭调度器停止通道，
      再在调用者 deadline 内（无 deadline 默认 `triggerCloseWait` 5s）排水在飞调度 goroutine
      （覆盖 fire + `saveCursor`），最后 `e.cancel()`。Evidence: `internal/harnessext/triggers.go`.
- [x] 1.2 记录抛弃：`activeGoroutines` 镜像 `wg`，预算耗尽仍存活时 `AbandonedJoins` 递增并
      `Warn("trigger fires abandoned after the teardown budget", err, active)`；不无界等待。
- [x] 1.3 `Close()` 走 `CloseContext(context.Background())` 有界默认；保持幂等。
- [x] 1.4 product closer 传共享 teardown ctx：`func(ctx context.Context) { triggers.CloseContext(ctx) }`
      （复用 #108/#413 的单一总预算模式，不改预算常量）。Evidence: `cmd/keel/serve.go`.

## 2. 测试

- [x] 2.1 Red-green E2E：`TestTriggerCloseDrainsInFlightCursorPersistE2E`。真 PG `trigger_state`；
      包装 store 在 `SaveTriggerState` 延迟 200ms 并检查传入 ctx；等 `saveCursor` 已进入写库后
      调 `Close()`；断言无 `trigger cursor persist failed`、`AbandonedJoins()==0`、持久游标
      窗口为 `base-500ms`、重启不重放。Evidence: `internal/harnessext/triggers_e2e_test.go`.
- [x] 2.2 有界丢弃单测：`TestTriggerCloseContextBoundsAbandonedFire`。卡住 starter 忽略 ctx；
      50ms deadline 下 `CloseContext` 在 deadline+300ms 内返回、`AbandonedJoins()==1`、告警含
      abandoned 记录、rootCtx 已取消、新 fire 被拒。Evidence:
      `internal/harnessext/triggers_close_test.go`.
- [x] 2.3 既有 `TestTriggerCatchUpUsesDurableCursorE2E` 保持权益断言不变（不延长 sleep、不放宽），
      仅把过时的 “Close 不等待在飞 fire commit” 注释改为当前契约描述。
- [x] 2.4 变异证明：把 `CloseContext` 恢复成旧顺序 `e.cancel(); e.drainSchedulers(ctx)`，
      `TestTriggerCloseDrainsInFlightCursorPersistE2E -count=3` 3/3 FAIL，报
      `Close cancelled the in-flight cursor write: ... msg="trigger cursor persist failed" ... err="context canceled"`；
      恢复顺序后 PASS。Evidence recorded in PR body.

## 3. 规格与文档

- [x] 3.1 OpenSpec change `keel-trigger-cursor-drain`（proposal/tasks/spec delta）与
      `openspec validate keel-trigger-cursor-drain --strict`。
- [x] 3.2 诚实契约文档：`docs/HARNESS.md` §3.1 漏跑补偿新增关闭排水；`docs/RUNBOOK.md` 退出语义
      与 `docs/workflow.md` #168 状态同步。
- [x] 3.3 引用校验：`node site/scripts/check-citations.mjs`（若文档未触及 site/docs 则 0 diff）。

## 4. Gates 与交付

- [x] 4.1 `go test -race ./internal/harnessext`（PG 临时容器 + `KEEL_TEST_DSN`）、
      触碰包 `go test ./cmd/keel`（或相关包测试）。
- [x] 4.2 `gofmt -l`、`go vet ./...`、`go build ./...`。
- [x] 4.3 显式路径提交，提交信息含 `🤖jixoai/keel@quarry49⌨️`；开 PR（标题带 marker，
      `Fixes #168`）；不合并、不发版/打 tag。

# Proposal: keel-trigger-cursor-drain

> 立项：2026-12-16。基线：`origin/main` @ `75216b2b`。Issue #168 的产品侧余项：
> PR #402 已修测试确定性并记录 “`TriggerEngine.Close` 先 `e.cancel()` 再 `wg.Wait()`，
> 在飞 fire 的 `saveCursor` 上下文会先被杀，持久化仍可能丢”。

## Why

`saveCursor` 的 context 派生自引擎的 `rootCtx`（5s 超时）。旧 `Close` 在等待调度 goroutine
之前就 `e.cancel()`，于是关闭与一次在飞计划 fire 竞争时，即使该 fire 已在 teardown budget
内提交回合，它的游标窗口也可能因上下文被取消而写库失败；重启后该窗口被再次补跑（依赖
幂等键兜底，但游标保证本身不成立）。同时 `Close` 直接 `wg.Wait()` 没有预算，遇到真正卡死的
fire 会无界阻塞。

## What Changes

- `TriggerEngine.CloseContext(ctx)`：先置 `closed` 停止接收新 fire 并关闭调度器停止通道，
  再在调用者 teardown budget 内（无 deadline 时默认 5s 上限）排水在飞计划 fire 及其
  `saveCursor`；排水完成或预算耗尽后才 `e.cancel()`。预算耗尽仍有 goroutine 存活时记录
  抛弃（`AbandonedJoins` 计数 + `trigger fires abandoned after the teardown budget` 告警）
  并取消上下文，不无界等待。`Close()` 走 `CloseContext(Background)` 的有界默认。
- `cmd/keel/serve.go` 的 product closer 传入共享 teardown `ctx`，复用 #108/#413 的期限排水模式。
- 新增规格增量与文档，明确诚实契约：预算内完成的 fire 游标窗口落库；超预算的 fire/游标写
  被抛弃并记录，不声称已持久化。
- 测试：新增 `TestTriggerCloseDrainsInFlightCursorPersistE2E`（真 PG 行 + 重启不重放）与
  `TestTriggerCloseContextBoundsAbandonedFire`（有界返回、丢弃计数与告警、停止接新 fire）。
  现有 `TestTriggerCatchUpUsesDurableCursorE2E` 保持原断言与时序不变。

## Capabilities

### Modified Capabilities

- `harness-core`: 新增「触发器关闭时在飞游标的有界排水」requirement（追加在
  `specs/harness-core/spec.md` delta），明确预算内落库、超预算抛弃并记录。

## Impact

- `internal/harnessext/triggers.go`: `Close` / `CloseContext` / `drainSchedulers` /
  `AbandonedJoins`、goroutine 计数。
- `internal/harnessext/triggers_close_test.go`、`triggers_e2e_test.go`: 新测试及注释诚实化。
- `cmd/keel/serve.go`: closer 传入 teardown ctx。
- `openspec/changes/keel-trigger-cursor-drain/`、`openspec/specs/harness-core/spec.md` delta、
  `docs/HARNESS.md`、`docs/RUNBOOK.md`、`docs/workflow.md`。

## Non-goals

- 不改 fire/去重/幂等键语义，不改 `saveCursor` 的 warn-only 失败契约，不改 HTTP 形状。
- 不放宽或延长既有 `TestTriggerCatchUpUsesDurableCursorE2E` 的 sleep/断言。
- 不涉及 UI/web、不发版/打 tag、不合并 PR。

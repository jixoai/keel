# harness-core delta (keel-trigger-cursor-drain)

## ADDED Requirements

### Requirement: 触发器关闭时在飞游标的有界排水

关闭/停止触发器引擎 MUST 先停止接收新 fire 并停止调度器，再在调用者的 teardown budget
内等待在飞计划 fire 及其 `saveCursor` 完成，之后才取消引擎上下文。预算内完成的 fire 的
计划窗口游标 MUST 落库，重启后 MUST NOT 重放该窗口。调用者没有 deadline 时排水 MUST 仍有
界（默认 5s 上限）。预算耗尽仍在运行的 fire 或游标写 MUST 被抛弃（MUST NOT 无界等待），
其引擎上下文随即取消，并以 `AbandonedJoins` 计数与告警记录丢弃；该路径 MUST NOT 声称
游标已持久化。

#### Scenario: 预算内完成的在飞 fire 游标落库
- **WHEN** 关闭到达时一次计划 fire 已提交、其 `saveCursor` 仍在写 `trigger_state`
- **THEN** 引擎等待该写完成而不提前取消上下文，游标窗口落库，重启不重放该窗口

#### Scenario: 预算耗尽仍在飞的 fire 被抛弃并记录
- **WHEN** 一次在飞 fire 或其游标写到 teardown budget 仍未结束（包括忽略取消的阻塞）
- **THEN** 关闭在预算内返回、`AbandonedJoins` 递增且告警记录丢弃，引擎上下文被取消，
  不无界等待

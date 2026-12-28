# agent-execution delta (keel-streaming-pipeline)

## ADDED Requirements

### Requirement: 流式输出的可恢复增量落库

模型流式输出（文本、思考、工具输出）MUST 以有界分片增量落库为草案行，最终仍只在
`MessageEndEvent` 提交一条完整的 `assistant.message`。草案 MUST 不进入模型上下文、
transcript、checkpoint 或 SSE 事件回放；提交后 MUST 清理草案，崩溃后新 attempt
MUST 丢弃/忽略旧草案。草案持久化失败 MUST NOT 阻断模型流或改变 attempt 结果。

#### Scenario: 增量落库与提交清理
- **WHEN** 一次模型流产生多 MB 输出后正常闭合
- **THEN** 过程中草案分片 ≤64 KiB 且有每会话上限；`assistant.message` 提交后
  草案被删除；会话回放与重连只含完整消息

#### Scenario: 崩溃后无半条消息
- **WHEN** 进程在 `MessageEndEvent` 之前崩溃并重启
- **THEN** 下一次 attempt 清理旧草案，模型上下文与 SSE 回放中不存在未提交的
  半条消息

## MODIFIED Requirements

### Requirement: 提交即可见

`assistant.message` MUST 在完整消息产生后一次性提交；客户端订阅到的消息
MUST 是已提交的完整消息。token 级 partial MAY 通过非持久旁路广播，也 MAY 以有界
草案行持久化用于崩溃恢复，但 MUST NOT 进入事件表、模型上下文或事件回放。

#### Scenario: 断线期间产生回复
- **WHEN** 客户端断开时模型完成回复
- **THEN** 重连后按 `Last-Event-ID` 收到该完整消息

### Requirement: 压缩不覆盖历史

上下文超阈值时 SHALL 追加 `compaction` 事件并写 checkpoint；原始事件 MUST 仍可按
seq 读回。模型上下文重建 MUST 只读取最新 checkpoint 摘要与保留尾部（流式分页），
MUST NOT 为裁剪而全量加载日志。

#### Scenario: 压缩后回放
- **WHEN** 触发一次压缩
- **THEN** 新 run 从 checkpoint 摘要 + 后续事件重建，历史事件仍在，且重建过程按页
  流式读取

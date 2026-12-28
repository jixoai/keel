# agent-loop-contract delta (keel-streaming-pipeline)

## ADDED Requirements

### Requirement: 长会话上下文按 checkpoint + 尾部流式重建

一次 run 的模型上下文 MUST 由「最新 anchored checkpoint 摘要 + `kept_from_seq`
之后的已提交尾部」重建，并且 MUST 以数据库分页游标边读边解码为
`agentcore.Message`，不得先把全量事件加载到内存再裁剪。checkpoint 缺失、损坏或
未读输入安全校验失败时 MUST fail closed 回退到按页流式重建全量日志。

#### Scenario: 有界尾部重建
- **GIVEN** 一个长会话（10k+ 事件）的最新 checkpoint 有 `kept_from_seq`
- **WHEN** 新 attempt 重建模型上下文
- **THEN** 只读取并解码 `seq >= kept_from_seq` 的事件页（加上 checkpoint 摘要），
  内存只驻留单页 + 已解码消息

#### Scenario: 无 checkpoint 流式回退
- **WHEN** 会话没有可用 checkpoint
- **THEN** 按页读取全部事件并逐页解码，模型上下文与全量回放一致，不构建全量
  `store.Event` 切片

### Requirement: 可持续数十年的上下文内存纪律

契约 MUST 明确：模型上下文内存只与当前请求视图（压缩后的摘要 + 保留尾部 + 本轮
新增消息）相关，MUST 与已提交事件总量解耦；provider 请求编码 MUST 逐消息流式
写入，压缩/记忆卫生 MUST 继续只作用于派生请求视图而不改写账本。

#### Scenario: 流式请求编码
- **WHEN** 一次请求的 transcript 包含多个大工具结果
- **THEN** 编码器逐消息/逐块写入请求体，任意时刻不持有整份请求体副本

#### Scenario: 压缩后长会话内存稳定
- **WHEN** 会话经历多轮自动/手动压缩并持续增长
- **THEN** 每次 attempt 峰值堆保持与保留尾部 + 单页相关，不随累计压缩历史增长

# harness-core delta (keel-streaming-pipeline)

## ADDED Requirements

### Requirement: 数十年长会话的内存与日志总量解耦

后端 MUST 保证一次 run attempt 的常驻内存不随会话事件日志总字节数增长：模型上下文
MUST 只由最新 anchored checkpoint 摘要与其保留尾部（`kept_from_seq..`）构成，
且 MUST 边读边解码（数据库分页游标 → `agentcore.Message` → 请求编码器），
MUST NOT 构造整份 `[]store.Event` 或整份 provider 请求体。无 checkpoint 或
checkpoint 缺失/损坏/未读安全校验失败时 MUST fail closed 回退到按页流式读取
全量日志，同样 MUST NOT 一次性把全量事件或全部 payload 累积进内存。

#### Scenario: 大日志单次 attempt 堆有界
- **GIVEN** 一个会话有 10k+ 事件、数百 MB 的已提交事件日志，且存在一个较早的
  anchored checkpoint
- **WHEN** runner 执行一次 `RunAttempt`
- **THEN** `runtime.ReadMemStats` 测得的 attempt 堆增量只与 checkpoint 尾部 + 单页
  相关，远低于日志总字节数（目标 < 32 MiB 对 ~200 MB 日志）

#### Scenario: checkpoint 损坏时流式回退
- **WHEN** 最新 checkpoint 摘要哈希不符、compaction 事件缺失或 tail 锚点不在
  `user.message`/`assistant.message` 边界
- **THEN** attempt 忽略该 projection，按页流式从 seq 1 重建模型上下文，结果与全量
  日志语义一致，且不产生全量切片

### Requirement: 事实判定使用有界/索引查询而非全量扫描

每次 attempt 前的全量事实判定（未答输入/owedTurn、未读输入、generation 去重基数、
selection、run 快照锚点、待消费 skill pin、最后 seq、自动压缩恢复、checkpoint 锚点
校验）MUST 通过索引 SQL 查询或水位推导得到；MUST NOT 依赖先把整份日志加载到
`[]store.Event` 再线性扫描。既有 durability 语义（unread input、generation 去重、
重试幂等、checkpoint unread-guard）MUST 保持逐字一致。

#### Scenario: 未答输入/消费事实保持
- **WHEN** 最新 assistant 消息为 `stopReason: error|aborted` 或带 toolCall、或存在
  未消费/未撤回 user.message
- **THEN** owedTurn 结论与既有语义一致；未读输入在 checkpoint 的 `kept_from_seq`
  之上时 MUST 继续被呈现给模型

#### Scenario: 重试 generation 幂等
- **WHEN** 同一输入的重试 attempt 推导 generation id
- **THEN** 由有界查询得到的 `u<promptSeq>-a<ordinal>` 与全量扫描推导完全一致，
  kernel 去重不产生第二条答案

### Requirement: 无整包 JSON 物化的请求与响应流式管线

Provider 请求体 MUST 增量编码为管道/分块请求体（DB/上下文 → JSON 编码器 → HTTP
request body），MUST NOT 先把整个请求体 marshal 成 `[]byte`。HTTP 大 JSON 响应
（至少 session events 列表）MUST 逐页/分块写回响应流；SSE 按 keyset 分页流式
保持不变。增量编码器 MUST 与现有整包编码器在相同请求上产生字节一致的输出。

#### Scenario: 大 transcript 请求体流式
- **GIVEN** 一个包含数 MB 工具结果 transcript 的 CompletionRequest
- **WHEN** OpenAI/Anthropic 驱动构造并发送请求
- **THEN** 请求体由流式管道产生，进程峰值堆不按请求体总字节线性增长，且请求体
  字节与 `encodeOpenAIRequest`/`encodeAnthropicRequest` 输出一致

#### Scenario: 事件列表响应流式写回
- **WHEN** `GET /v1/sessions/{id}/events` 返回大量事件
- **THEN** 响应由逐页编码器流式写出，不构建整份 `[]store.Event` 或整包 JSON

### Requirement: 流式输出的可恢复增量持久化

模型流式输出（文本、思考、工具输出）MUST 以有界分片/增量持久化草案行（或
等价有界 spool）方式落库，最终闭合时仍只提交一次完整的 `assistant.message`。
草案行 MUST NOT 进入模型上下文、transcript、checkpoint 或 SSE 事件回放；
只有已提交的完整消息才可见（"提交即可见"不变）。草案 MUST 有每会话字节上限、
在消息提交/attempt 结束/过期时清理，崩溃后新 attempt MUST 丢弃或忽略旧 attempt
的草案行。本 change 实现最小正确版本；将草案恢复到 UI 预览属于后续 follow-up。

#### Scenario: 长流不无限累积且提交后清理
- **WHEN** 一次模型流产生多 MB 文本/工具输出后以 `MessageEndEvent` 闭合
- **THEN** 流过程中草案按 ≤64 KiB 分片持久化且受每会话上限约束；闭合提交
  `assistant.message` 后草案被清理；重连/重启回放只看到完整消息

#### Scenario: 崩溃丢弃未提交草案
- **WHEN** 进程在消息闭合前崩溃，下一次 attempt 启动
- **THEN** 旧 attempt 的草案行被清理或忽略，模型上下文与 SSE 回放不含任何半条
  消息

## MODIFIED Requirements

### Requirement: 内核与 Harness 的边界

内核 MUST 只做「把一个会话的一次 run 跑成可重放账本」；**AgentLoop 包** MUST NOT
感知插件运行时、用户、租户、Group、文件系统。`kernel` layer 插件由内核宿主在装配期
装载，loop 只看到注入能力。Harness MUST 通过注入（工具清单、system sections、
message-parts、invoke 回调）向内核提供一切能力。内核包 MUST NOT import 任何产品层包，
该约束 MUST 由架构测试钉住（沿用 `internal/architecture` 的 `go list -deps` 断言模式）。
内核的读 seam MUST 提供有界（分页/单行/索引事实）读方法供上层使用，不得要求调用方
先把整份会话日志读入内存。

#### Scenario: 内核包 import 产品层即失败
- **WHEN** `internal/loop` 或 `internal/kernel` 直接 import placement/task/fs 包
- **THEN** `go test ./internal/architecture/...` 失败并指出违规 import

#### Scenario: 内核不知道用户
- **WHEN** Harness 为两个不同用户的会话各起一个 run
- **THEN** 内核侧看到的只有会话 id 与注入物，任何事件、日志、span 标签中都不出现用户或租户标识

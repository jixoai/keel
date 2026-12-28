# agent-execution Specification

## Purpose

Keel 的 agent 执行契约：事件溯源的消息模型、run 内注入物不可变、上下文只追加不重写、压缩不覆盖历史（compaction 事件 + checkpoint 回放）、确定性 fake provider，以及一次 run 的完成/失败/恢复语义。

## Requirements

### Requirement: 事件是上下文唯一来源

worker SHALL 只从已提交事件重建模型上下文；MUST NOT 依赖进程内消息缓存。

事件映射：
- `user.message` → `UserMessage`
- `assistant.message` → `AssistantMessage`（含 `stopReason`）
- `tool.result` → `ToolResultMessage`
- `compaction` → 折叠点（其前的事件不再进入上下文）

#### Scenario: 冷启动重建
- **WHEN** 进程重启后领取一个已有会话
- **THEN** 模型收到的消息与崩溃前已提交事件一一对应

### Requirement: 持久 run 与租约

系统 SHALL 用 `runs(tenant_id, session_id)` 表示会话的执行状态，状态为
`pending|running|done|failed`，并带 `lease_until`。worker 用
`FOR UPDATE SKIP LOCKED` 领取 `pending` 或租约过期的 `running` run。

#### Scenario: 崩溃后回收
- **GIVEN** 一个 run 处于 `running` 且 `lease_until` 已过期
- **WHEN** 任一 worker 轮询
- **THEN** 它领取该 run 并从已提交事件继续，不产生重复 user 事件

### Requirement: 同一会话串行

同一会话同时最多一个活跃 run；新的 user 事件在 run 进行中 MUST 排队
（run 完成后再次置 `pending`）。

#### Scenario: 连发两条消息
- **WHEN** 客户端在模型回复前又提交一条消息
- **THEN** 第二条在第一条 run 结束后被处理，顺序与事件 seq 一致

### Requirement: 工具执行 at-least-once

工具结果 SHALL 以 `tool.result` 事件提交。进程在工具执行中死亡时，恢复后该工具
MUST 重新执行；框架 MUST NOT 声称 exactly-once。

#### Scenario: 工具执行中 SIGKILL
- **WHEN** 工具已开始但结果未提交时进程被 kill
- **THEN** 恢复后同一 `toolCallId` 重新执行，最终只提交一条 `tool.result`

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

### Requirement: 确定性 fake provider

无 provider 凭据时系统 SHALL 使用 fake provider：回复是已提交消息的纯函数，
用于本地开发与 E2E。

#### Scenario: 无密钥启动
- **WHEN** 未配置模型密钥
- **THEN** 服务启动成功，输入得到确定性回复，且重复提交不重复回复

### Requirement: 外部运行投影读取

外部会话（`state_owner=external`）的 OAR 记录 MUST 能以一份只读投影交给客户端渲染，
投影文档 MUST 是 `keel.oar.render-projection/1`（与 `internal/oar/projection.go` 同一模型），
客户端 MUST NOT 自行折叠第二套记录模型。

`GET /v1/sessions/{id}/external/projection` MUST：

- 只读、无请求体；会话可见性沿用既有租户/归属校验；
- 从该会话的 backend 会话句柄定位 OAR journal（`session-<ref>.ndjson`），
  返回 `oar.ProjectionJSON`；
- 非外部会话 MUST 404（typed `not_external_session`）；
- 部署未配置 journal 目录 MUST 501（typed `oar_not_wired`），MUST NOT 用空投影冒充可用；
- journal 存在但为空 MUST 返回同 schema 的空投影（`items`/`agents` 为空数组）；
- journal 损坏 MUST 5xx（typed），MUST NOT 静默吞；
- MUST NOT 写任何事件、任务卡或账本行。

#### Scenario: 有记录的外部会话
- **WHEN** 一个外部会话的 OAR journal 已有 call/result/status 记录
- **THEN** 投影接口返回 200 与同 schema 文档；`items` 按 seq 折叠，`agents` 带 rollup，
  `simulated` 与 runtime 原样保留

#### Scenario: 非外部会话
- **WHEN** 调用者对普通 Bot 会话请求投影
- **THEN** 返回 404 `not_external_session`，不返回空投影

#### Scenario: 未接 OAR 的部署
- **WHEN** 部署没有配置 `-oar-journal-dir` / `KEEL_OAR_JOURNAL_DIR`
- **THEN** 返回 501 `oar_not_wired`

#### Scenario: 跨租户
- **WHEN** 调用者用另一个租户的外部会话 id 请求投影
- **THEN** 返回 404，响应体不含该会话的记录

### Requirement: A SQLite desktop run completes through the real fork and policy seams

On the embedded SQLite backend (`keel start` / desktop-local profile), an agent
run MUST read its fork origin and its effective checkpoint policy from the
tenant file instead of a fail-closed Store refusal. The runner MUST receive the
parent ledger prefix when the session has a fork fact, and the attempt MUST be
able to proceed to the provider call. A completed run MUST commit
`assistant.message` and `run.finished` with the repository's success status
`done` (`kernel.RunSummaryDone`), not a provider-less failure. The success
vocabulary MUST NOT be renamed to `success`; existing clients and the event
contract use `done`.

The path MUST be covered by an automated regression that wires the real SQLite
store, `kernel.NewSQLite`, `ForkPrefixes`, `CheckpointPolicies` and the agent
worker together, and by a runnable end-to-end script that starts the real
`keel` binary with an isolated `KEEL_HOME`, a dynamic loopback port and no model
credentials (the deterministic fake provider).

#### Scenario: forked child with an override runs to completion

- **WHEN** a child session has a recorded fork origin and a stored checkpoint
  policy override, and its input is claimed by the worker on SQLite
- **THEN** the provider receives the parent prefix
- **AND** the worker commits `assistant.message`
- **AND** `run.finished` reports `status:"done"` with `stopReason:"end_turn"`

#### Scenario: zero-config desktop binary

- **WHEN** `keel start` runs with an isolated `KEEL_HOME` and no model credentials
- **THEN** the server uses the fake provider
- **AND** `POST /v1/sessions` (`botId:"owner"`) followed by `POST .../input`
  produces `assistant.message` and `run.finished status:"done"`
- **AND** the log contains no SQLite `does not implement QueryRow`, fork-prefix
  or checkpoint-policy failure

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

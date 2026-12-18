# media-jobs Specification

## ADDED Requirements

### Requirement: 外部视频 job 提交

`POST /v1/media/jobs` MUST 接受
`{kind, input:{prompt, duration?, aspect_ratio?, resolution?, image_url?,
reference_image_urls?, seed?, audio?}, clientJobId?, session?}`。第一版
MUST 只接受 `kind:"video"`；其它值 MUST 返回稳定的 `400 unsupported_kind`，且
MUST NOT 创建 job。合法 submit MUST 先把 job 持久化为 `queued`，再返回
`202 {jobId, kind, status, createdAt}`。

#### Scenario: 提交视频
- **WHEN** 调用方提交 `kind:"video"` 且 prompt 非空
- **THEN** 返回 202、`status:"queued"`、稳定 `jobId` 与 `createdAt`，且 job 已落盘

#### Scenario: 不支持的 kind
- **WHEN** `kind` 为 `image`、空字符串或其它值
- **THEN** 返回 400，body `code:"unsupported_kind"`；不落盘、不入队

#### Scenario: 非法输入
- **WHEN** prompt 为空、duration 超出 0..300 或参考图超过 8 张
- **THEN** 返回 400 `code:"invalid_arguments"`；不落盘、不入队

### Requirement: tenant 内 clientJobId 幂等

同一 tenant 的 `clientJobId` MUST 作为幂等键：重复 submit MUST 返回同一
`jobId`，MUST NOT 创建第二份 job 或第二次提交 provider。幂等记录 MUST 在 job
落盘前以原子独占方式写入，避免并发 submit 创建两个计费任务。

#### Scenario: 重复 submit
- **WHEN** 同一 tenant 用同一 `clientJobId` 提交两次
- **THEN** 两次返回同一 jobId，provider 只被提交一次

#### Scenario: 不同 tenant 相同 clientJobId
- **WHEN** 两个 tenant 使用相同 `clientJobId`
- **THEN** 各自得到独立的 job

### Requirement: job 状态读取

`GET /v1/media/jobs/{id}` MUST 返回
`{jobId, kind, status, model?, usage?, artifacts, error?, createdAt, updatedAt}`。
`status` MUST 为 `queued|running|succeeded|failed|cancelled`。成功时 `artifacts`
MUST 是 `mediaadapter.Artifact` 列表（layerfs blobId/MIME/size/尺寸/时长），
`usage` 与 `model` 是 provider/adapter 的客观事实。失败时 `error` MUST 为
`{code, message, retryable, taskId?}`。不存在的 job 或其它 tenant 的 job MUST
返回 404，不泄露存在性。

#### Scenario: 成功
- **WHEN** job 进入 `succeeded`
- **THEN** 响应包含产物引用、model 和 usage；不包含 provider URL 或密钥

#### Scenario: 失败
- **WHEN** provider 返回终态失败或执行报错
- **THEN** `status:"failed"`，`error.retryable` 与 provider 语义一致；
  已有 task id 时 `error.taskId` 保留

#### Scenario: tenant 隔离
- **WHEN** tenant A 读取 tenant B 的 jobId
- **THEN** 返回 404

### Requirement: 执行使用现有 VideoTool 与 tool scope

worker MUST 调用现有 `VideoTool.Execute`，上下文 MUST 携带
`agentcore.WithToolRunScope(tenant, session)`、
`mediaadapter.WithToolCallID(jobId)` 与
`mediaadapter.WithArtifactSession(session)`。job MUST 先持久化再提交 provider；
worker MUST 在调用 provider 前把状态改为 `running`。执行 MUST 有界（worker 数、
队列长度、单 job 超时）。

#### Scenario: 执行上下文
- **WHEN** worker 执行一个 job
- **THEN** provider 的 crash-replay key 是 `(session, jobId)`，产物 retention
  owner 是同一 session

#### Scenario: 队列有界
- **WHEN** 入队时队列已满
- **THEN** job 保持 `queued`，由恢复扫描重新入队；不丢弃、不阻塞 HTTP 请求

### Requirement: 重启恢复且不重复提交

进程重启后 MUST 扫描 journal 中 `queued` 与 `running` 的 job 并重新入队。
`running` job MUST 以同一 `(session, jobId)` 重新执行，使 provider journal 命中
已创建的 task/job id，只继续轮询，MUST NOT 重新提交。`providerTaskId` MUST
持久化在 job journal。优雅关闭 MUST NOT 把进行中的 job 标为失败。

#### Scenario: 重启恢复
- **WHEN** 进程在 job `running` 时退出，随后同一 journal 启动新进程
- **THEN** job 被重新入队并最终进入终态，jobId 不变

#### Scenario: 不重复计费
- **WHEN** 恢复的 job 已有 provider task id
- **THEN** provider 被轮询而不是重新 submit

### Requirement: 取消语义

`POST /v1/media/jobs/{id}/cancel` MUST 只取消尚未开始执行的 `queued` job；
`running` job MUST 返回 `409 cancel_not_supported`，因为 provider 没有取消 API。
已 `cancelled` 的 job MUST 幂等返回。

#### Scenario: 取消 queued
- **WHEN** job 仍为 `queued` 时调用 cancel
- **THEN** 状态变为 `cancelled`，worker 不再执行

#### Scenario: 拒绝取消 running
- **WHEN** job 已 `running`
- **THEN** 返回 409 `cancel_not_supported`，job 状态不变

### Requirement: 权限与凭据隔离

submit 与 cancel MUST 要求 `media.invoke`，读取 MUST 要求 `media.read`；tenant
MUST 来自 `X-Tenant-ID`。错误消息与 job journal MUST 不含 provider URL、API key
或请求体；错误文本 MUST 经凭据形态脱敏。

#### Scenario: 缺 tenant
- **WHEN** 请求没有合法 `X-Tenant-ID`
- **THEN** 返回 401，不读取或创建任何 job

#### Scenario: 无凭据
- **WHEN** tenant 没有可用的 provider 凭据
- **THEN** job 失败为 `missing_credentials`，响应不回显凭据或上游地址

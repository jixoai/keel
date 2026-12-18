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
落盘前以原子独占方式写入，避免并发 submit 创建两个计费任务。若幂等记录存在但
对应 job 从未落盘（claim 后崩溃），记录超过 stale 窗口后 MUST 可被释放并重新
claim，MUST NOT 永久烧掉 `clientJobId`。

#### Scenario: 重复 submit
- **WHEN** 同一 tenant 用同一 `clientJobId` 提交两次
- **THEN** 两次返回同一 jobId，provider 只被提交一次

#### Scenario: 不同 tenant 相同 clientJobId
- **WHEN** 两个 tenant 使用相同 `clientJobId`
- **THEN** 各自得到独立的 job

#### Scenario: claim 后崩溃
- **WHEN** 幂等 claim 已写入而 job 未落盘，且超过 stale 窗口
- **THEN** 下一次 submit 释放旧 claim 并创建新 job，而不是永久 500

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

### Requirement: job 作用域产物读取

`GET|HEAD /v1/media/jobs/{id}/artifacts/{ref}` MUST 只返回该 job 已列出的产物；
`ref` MUST 接受 0-based index 或完整 `sha256:<64 hex>` blob id。响应 MUST 使用
adapter 声明的 MIME，MUST 支持单段 Range 与 HEAD，MUST 流式读取 layerfs 对象
而不是整文件入内存。其它 tenant 的 job、未列出的 blob、或 owner 标记不匹配的
blob MUST 返回 404。`session` 缺省时，owner 是 jobId，调用方 MUST 通过该
job 产物路由读取，而不是伪造一个 session 读回路由。

#### Scenario: 按 index 读取
- **WHEN** job 成功且 `artifacts[0]` 存在，调用方 GET `.../artifacts/0`
- **THEN** 返回 200、adapter MIME 与产物字节

#### Scenario: Range 与 HEAD
- **WHEN** 调用方带 `Range: bytes=0-1` 或使用 HEAD
- **THEN** 分别返回 206（`Content-Range`）与无 body 的 200

#### Scenario: 跨 tenant 或未列出
- **WHEN** 其它 tenant 读取该 job，或 `ref` 不在 job.artifacts 中
- **THEN** 返回 404，不打开 layerfs 对象

### Requirement: session 与 sha256 引用归属

`session` 传入时 MUST 是 UUID，且 MUST 校验该 session 属于当前 tenant 且存在；
不存在或属于其它 tenant MUST 返回 404 `session_not_found`。未传 session 时 MUST
使用 jobId 作为 layerfs owner，且 MUST NOT 通过 session artifact 路由承诺可读。
`image_url` / `reference_image_urls` 中的 `sha256:` 引用 MUST 在 submit 前校验
`(tenant, session)` owner 标记与 retention；不匹配 MUST 返回 400
`invalid_arguments`，MUST NOT 借内容哈希读取其它 tenant/session 的产物。

#### Scenario: 随机 session
- **WHEN** 调用方传入一个不存在或其它 tenant 的 session UUID
- **THEN** 返回 404 `session_not_found`，不创建 job、不写 owner

#### Scenario: 他人 sha256 引用
- **WHEN** 调用方传入不属于该 tenant/session 的 `sha256:` 引用
- **THEN** 返回 400 `invalid_arguments`，provider 不会被调用

#### Scenario: 无 session 的产物
- **WHEN** 调用方未传 session 且 job 成功
- **THEN** 产物只能通过 job 作用域产物路由读取，status 只暴露 blobId/元数据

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
MUST 只恢复 `ServingTenant` 授权给本进程的 tenant；共享 journal 根中的其它
tenant MUST 保持原状，MUST NOT 被本进程 claim 或执行。`running` job MUST 以同一
`(session, jobId)` 重新执行，使 provider journal 命中已创建的 task/job id，只继续
轮询，MUST NOT 重新提交。`providerTaskId` MUST 持久化在 job journal。优雅关闭
MUST NOT 把进行中的 job 标为失败。

#### Scenario: 重启恢复
- **WHEN** 进程在 job `running` 时退出，随后同一 journal 启动新进程
- **THEN** job 被重新入队并最终进入终态，jobId 不变

#### Scenario: 不重复计费
- **WHEN** 恢复的 job 已有 provider task id
- **THEN** provider 被轮询而不是重新 submit

#### Scenario: 共享 journal 的其它 tenant
- **WHEN** 服务 tenant B 的进程扫描到 tenant A 的 queued job
- **THEN** 该 job 仍为 queued，B 的 provider 不被调用，B 的 Get(A) 仍 404

### Requirement: 取消语义

`POST /v1/media/jobs/{id}/cancel` MUST 只取消尚未开始执行的 `queued` job；
`running` job MUST 返回 `409 cancel_not_supported`，因为 provider 没有取消 API。
已 `cancelled` 的 job MUST 幂等返回。已 `succeeded` / `failed` 的终态 job MUST
返回 `409 job_terminal`，MUST NOT 复用 "running" 文案。

#### Scenario: 取消 queued
- **WHEN** job 仍为 `queued` 时调用 cancel
- **THEN** 状态变为 `cancelled`，worker 不再执行

#### Scenario: 拒绝取消 running
- **WHEN** job 已 `running`
- **THEN** 返回 409 `cancel_not_supported`，job 状态不变

#### Scenario: 拒绝取消终态
- **WHEN** job 已 `succeeded` 或 `failed`
- **THEN** 返回 409 `job_terminal`，消息不再声称 job 正在运行

### Requirement: 权限、凭据与 journal 内容

submit 与 cancel MUST 要求 `media.invoke`；status 与 job 产物读取 MUST 要求
`media.read`；tenant MUST 来自 `X-Tenant-ID`。错误消息 MUST 不含 provider URL、
API key；错误文本 MUST 经凭据形态脱敏与 URL 脱敏。job journal MUST 保存恢复所需
的 caller input（请求体上限 1 MiB），因此 MAY 含调用方提供的 `data:` 或预签名
URL；journal 目录 MUST 为 0700、文件 MUST 为 0600，input MUST NOT 出现在 status
响应或日志中。provider URL/API key MUST NOT 进入 journal。

#### Scenario: 缺 tenant
- **WHEN** 请求没有合法 `X-Tenant-ID`
- **THEN** 返回 401，不读取或创建任何 job

#### Scenario: 无凭据
- **WHEN** tenant 没有可用的 provider 凭据
- **THEN** job 失败为 `missing_credentials`，响应不回显凭据或上游地址

#### Scenario: journal 内容
- **WHEN** 调用方提交带 `data:image/...` 或预签名 URL 的 input
- **THEN** 该 input 只以 0600 文件存在于 tenant journal，status 响应不返回 input

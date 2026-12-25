# media-task-jobs Specification

## ADDED Requirements

### Requirement: 异步任务式媒体 wire 的提交

图片/视频 provider MAY 以 `api.wire: "task-job"` 选择异步任务式 wire。submit MUST
恰好发送一次（`POST {base}/images/generations` 或 `POST {base}/videos/generations`，
body 为 `model`+`prompt` 及族相关参数）且 MUST NOT 自动重试。submit 响应 MUST 接受
OpenAI-images 形状（`{"code":200,"data":[{"status":"submitted","task_id":...}]}`）与
扁平形状（`{"status":"submitted","task_id":...}`）。

#### Scenario: 两种 submit 信封
- **WHEN** provider 以任一已支持的信封回 `task_id`
- **THEN** adapter 读取该 task id 并进入轮询

#### Scenario: 缺少 task id
- **WHEN** submit 响应既无 task id 也无错误消息
- **THEN** 返回 `upstream_error`、`retryable:false`，不猜测、不重提

### Requirement: 任务状态轮询与总超时

poll MUST 为幂等 GET `{base}/tasks/{id}`，间隔 MUST 为 5 秒，submit+poll MUST 在
15 分钟总超时内完成。状态 MUST 接受 `pending|processing|completed|failed|cancelled`
（大小写不敏感），未知非终态 MUST 继续轮询。

#### Scenario: processing 继续轮询
- **WHEN** poll 返回 `processing`（progress 50→99）
- **THEN** adapter 继续轮询直到终态或总超时

#### Scenario: 超时保留 task id
- **WHEN** 总超时耗尽而任务仍在 `processing`
- **THEN** 返回 `timeout`（`retryable:false`），错误与工具信封保留 task id，
  submit 计数保持 1、内容下载计数为 0

### Requirement: 完成结果与过期 URL

完成时图片 MUST 取 `result.images[0].url[]` 的第一个非空 URL，视频 MUST 取
`result.videos[0].url[]`。`expires_at`（数字或数字字符串）已过期时 MUST 拒绝下载并
报 upstream 错误。

#### Scenario: 图片完成
- **WHEN** 完成文档带 `result.images[0].url[0]`
- **THEN** provider 返回 URL 型 asset（不含字节），由 adapter 的 SSRF-safe fetcher
  下载并落 layerfs artifact

#### Scenario: 视频完成
- **WHEN** 完成文档带 `result.videos[0].url[0]`
- **THEN** 返回 URL 型 video asset；submit body 含 `model`/`prompt`/`duration`/
  `aspect_ratio`，不发送该 provider 未声明的字段

#### Scenario: 过期 URL
- **WHEN** 结果条目或状态文档的 `expires_at` 早于当前时间
- **THEN** 返回 upstream 错误（带 task id），不下载

### Requirement: 终态失败与轮询错误

`failed` MUST 原样报 provider 的 `data.error.message`（经脱敏与长度限制）并立即
终态。`cancelled` MUST 返回 `cancelled` 终态。401/404 等非瞬时 poll 失败 MUST 返回
带 HTTP status 的 `upstream_error`；429/5xx 与传输错误 MAY 按轮询节奏重试。
provider 控制的 `error.code`/`message`、submit 错误信封与嵌套 `data.error` MUST
使用本 provider 的 API key 脱敏，密钥不得进入错误文本、日志、事件或模型上下文。

#### Scenario: failed
- **WHEN** poll 返回 `failed`（带 `error.message`）
- **THEN** 返回 `upstream_error`、`retryable:false`，不下载、不再 submit，带 task id

#### Scenario: cancelled
- **WHEN** poll 返回 `cancelled`
- **THEN** 返回 `cancelled`、`retryable:false`

#### Scenario: task 路由缺失
- **WHEN** `GET /tasks/{id}` 返回 404
- **THEN** 只发一次 poll，返回带 status 的非重试 `upstream_error`；不降级到其它 wire

### Requirement: 产物与参考图不整文件入内存

完成结果 MUST 只以 URL 交给 adapter，由 SSRF-safe `AssetFetcher` 下载并受 32 MiB
上限约束；生产路径 MUST 为 `HTTPFetcher.FetchTo` → `StreamArtifactStore.PutStream`
的有界流式下载，MUST NOT 把整个产物读成 `[]byte` 再落库；`PutStream` MUST 与
`Put` 一致拒绝零字节产物，空响应不得生成成功 artifact。参考图 MUST 支持 `sha256:` layerfs 引用（经 `base64.NewEncoder` 流式编码
为 data URL 进入 provider 的 `image_urls`）、`https:` 与 `data:`（有界校验后透传）。

#### Scenario: 参考图流式上行
- **WHEN** 图片调用带 `image_url` = `sha256:<hex>`
- **THEN** submit body 的 `image_urls[0]` 是 `data:image/png;base64,...`，字节与原
  layerfs 对象一致

#### Scenario: 提交前拒绝不可流式输入
- **WHEN** 参考图超过 provider 上限，或传 layerfs 引用但没有 artifact store
- **THEN** 在 journal reserve 与 submit 前返回 typed 错误，submit 计数与 journal
  记录数均为 0

#### Scenario: 大结果不整文件入内存
- **WHEN** 结果 URL 返回 32 MiB 级视频且 fetcher/store 为生产实现
- **THEN** 下载经流式写盘完成，32 MiB 级 `TotalAlloc` 低于半个产物体积，且 artifact
  大小与 MIME 正确

#### Scenario: 空结果不落 artifact
- **WHEN** 结果 URL 返回 200 但 body 为零字节，或直接调用 `PutStream` 传空 reader
- **THEN** 返回与 `Put` 一致的 `artifact bytes are empty` 错误，不生成 artifact

### Requirement: 媒体任务的崩溃重放保护

task-job 图片与视频 provider MUST 在输入校验通过后、submit 前原子 reserve
`(session, toolCallId, fingerprint)`，只有 winner 可 POST；task id 建立后 MUST 先写
journal 再轮询。重放/并发同一 tool call MUST 只 resume 已 journal 的 task id，submit
计数保持 1。记录缺 task id、fingerprint 不符、缺 journal 或 call id MUST fail
closed（`config`）。校验失败 MUST NOT 留下 journal 记录。

#### Scenario: 重放只 resume
- **GIVEN** 首次调用已 submit 并 journal 了 task id
- **WHEN** runner 以同一 session+toolCallId 重放
- **THEN** submit 计数仍为 1，重放继续轮询同一 task

#### Scenario: 图片并发重放只 submit 一次
- **GIVEN** 图片 task-job provider 已配置 journal
- **WHEN** 同一 session+toolCallId 的多个调用同时到达
- **THEN** 只有一个 winner submit，其余等待并 resume 同一 task，submit 计数为 1

#### Scenario: 慢 submit 超过短等待预算
- **WHEN** winner 的 submit 阻塞 150ms，而 journal `ReserveWait` 只有 50ms
- **THEN** 等待方因有效 lease 继续等待，看到 task id 后 resume，submit 计数为 1

#### Scenario: 默认等待预算
- **WHEN** journal `ReserveWait` 非正且调用方有 job context deadline
- **THEN** 等待预算使用该 deadline；无 deadline 时为 15 分钟

#### Scenario: 无 lease 超过预算
- **WHEN** journal 只有 creating 记录且没有任何 submit lease，`ReserveWait` 到期
- **THEN** 返回 unknown outcome，submit 计数保持 0

#### Scenario: 校验失败不污染 journal
- **WHEN** 参考图数量超过上限
- **THEN** 返回输入错误，journal 无记录；同一 tool call 修正输入后 submit 计数为 1

#### Scenario: 无 journal
- **WHEN** task-job 图片或视频 provider 没有 journal 与 store
- **THEN** 返回 `config`、`retryable:false`，submit 计数为 0

### Requirement: 媒体失败信封的输入摘要

媒体工具的失败信封 MUST 在 `request.image_inputs` 中为每个已解析输入给出一项：
blob 为 `{source:"blob",mime,bytes}`，data 为 `{source:"data",mime,bytes}`，
url 仅 `{source:"url"}`。`source:"url"` MUST NOT 回显 URL 本身（可能含
token/query），未抓取前 MUST NOT 猜测 mime/bytes；`source:"data"` MUST NOT
回显 payload。

#### Scenario: URL 不回显
- **WHEN** 输入是带 query/token 的 https URL 且请求失败
- **THEN** 信封只含 `{"source":"url"}`，不含 URL、host、query 或 token 文本

#### Scenario: data URL 不回显 payload
- **WHEN** 输入是 `data:image/png;base64,…` 且请求失败
- **THEN** 信封含 `source:"data"`、声明的 MIME 与解码后字节数，
  payload 前缀不出现在信封任意位置

### Requirement: 媒体请求体大小估算

失败信封 MUST 携带 `request.body_bytes_estimate`，成功结果 MUST 在
`tool.result.details.bodyBytes` 携带同一数值。估算 MUST 在发送前由与该 wire
实际发送相同的序列化函数测量，包含 JSON framing 与 base64 膨胀；layerfs blob
MUST 按 `BlobReference.Size` 计算编码后长度，测量 MUST NOT 打开或读取 blob。

#### Scenario: 413 携带 body 大小
- **WHEN** 参考图 `BlobReference{Size:1767653, Mime:"image/png"}` 的 submit 被上游以
  413 拒绝
- **THEN** 失败信封含 `image_inputs:[{"source":"blob","mime":"image/png","bytes":1767653}]`
  与 `body_bytes_estimate ∈ [2.3MB, 2.6MB]`（漏掉 base64 膨胀而落在 ~1.77MB 即失败）

#### Scenario: 成功回填同一数值
- **WHEN** 同一输入成功完成
- **THEN** `tool.result.details.bodyBytes` 等于该请求失败时本应报告的
  `body_bytes_estimate`，且实际序列化 body 字节数与之相等

### Requirement: 请求体诊断不改变流式契约

`internal/mediaadapter/` 中把 sha256 引用写入 body 的路径 MUST NOT 使用
`io.ReadAll` 或一次性 `base64.StdEncoding.EncodeToString`；BlobReference 仍经
`base64.NewEncoder` 流入请求体。诊断字段 MUST NOT 改变 submit/poll/journal
语义与计费行为。

#### Scenario: 流式写入保持
- **WHEN** 带 `sha256:` 参考图的 submit body 被序列化
- **THEN** blob 经 `base64.NewEncoder` 直接写入请求体，期间不构建整文件副本
  或整 base64 字符串

# media-video-jobs Specification

## Purpose

视频生成走 OpenAI videos 异步 job 协议：`POST /videos` 创建任务、`GET /videos/{id}`
轮询、`GET /videos/{id}/content` 下载；同时定义媒体工具输入引用的解析规则
（`sha256:` layerfs 引用、`https:`、`data:`）与大小/类型边界。per-input 模型覆盖与
artifact HTTP 读回不在本规格内；同步 `/videos/generations` 仅作为没有 job 端点时的
兼容回退。

## ADDED Requirements

### Requirement: 视频生成使用异步 job 生命周期

视频 provider MUST 以 OpenAI videos 语义执行一次生成：`POST {base}/videos` 创建 job，
`GET {base}/videos/{id}` 轮询状态，`GET {base}/videos/{id}/content` 下载结果。创建响应
MUST 提供 `id`；状态 MUST 按大小写不敏感处理，`queued`/`in_progress`（以及未知非终态）
MUST 继续轮询，`completed`/`succeeded`/`success` MUST 进入下载，`failed` 与
`cancelled`/`canceled` MUST 作为终态失败返回。轮询与内容下载 MUST 在同一个 job 总超时内
完成；总超时 MUST 覆盖创建、轮询与下载。

job 的模型、时长与尺寸 MUST 取自 provider 响应（缺失时回退请求的 model/duration），
产物 MUST 以持久化引用返回，MUST NOT 把视频字节内联进工具结果。

#### Scenario: 创建、轮询、下载
- **GIVEN** fake provider 的创建响应是 `status:"queued"`，后续状态依次为
  `in_progress`、`completed`
- **WHEN** 调用视频工具
- **THEN** 恰好创建一次 job、轮询直到 `completed`、下载 `/content` 一次，并把字节写入
  artifact store、返回 `sha256:` 引用

#### Scenario: 终态失败与取消
- **WHEN** job 状态变为 `failed`（带 `error.code`/`error.message`）或 `cancelled`
- **THEN** `failed` 返回 `error_type:"upstream_error"`、`cancelled` 返回
  `error_type:"cancelled"`，两者都 `retryable:false`；`error.code` 与
  `error.message` 都 MUST 经凭据脱敏与长度限制后再进入错误，MUST NOT 下载内容、
  MUST NOT 创建第二个 job

### Requirement: 超时不自动重试，避免二次计费

job 创建 MUST 恰好尝试一次。创建请求的超时、网络失败或 5xx MUST NOT 自动重试，也
MUST NOT 回退到其它 wire；返回的错误 MUST 标记 `retryable:false`。轮询与内容下载是
幂等 GET，MAY 在总超时内按轮询间隔重试瞬时失败（传输错误、429、5xx），但 MUST NOT
重新创建 job。

总超时耗尽时 MUST 返回 `timeout` 类型的错误并标记不可重试，错误消息 MUST 说明未重试；
调用方取消（非 deadline）MUST 返回稳定的 `cancelled` 类型并标记不可重试。

#### Scenario: 轮询超时
- **GIVEN** job 永远停在 `in_progress`
- **WHEN** job 总超时耗尽
- **THEN** 返回 `error_type:"timeout"`、`retryable:false`，创建请求计数为 1，
  内容下载计数为 0

#### Scenario: 创建 5xx 不重试
- **WHEN** `POST /videos` 返回 500
- **THEN** 只发出一次创建请求，返回非重试错误，MUST NOT 调用同步
  `/videos/generations`

### Requirement: 崩溃重放与并发不得重复创建计费 job

runner 对未提交 tool call 是 at-least-once 重放，job 创建可计费。create 前 MUST 原子
reserve（如 `O_CREATE|O_EXCL`）认领 (session, toolCallId)：只有一个 winner 可 POST；
loser 等待 jobId 后 resume；只有 creating 无 jobId、journal 读坏或写失败 MUST fail
closed（`config`，不盲 POST）。create 成功后 MUST 先写 jobId 再轮询，记录带
provider/model fingerprint；`Idempotency-Key` 仅第二道防线。

#### Scenario: 创建后崩溃/重放
- **GIVEN** 首次调用创建了 job 并把 job id 写入 journal，随后在轮询阶段超时/崩溃
- **WHEN** runner 以同一 session + toolCallId 重放
- **THEN** 创建请求计数仍为 1，重放继续轮询并下载结果

#### Scenario: 并发同一 tool call
- **WHEN** 两个相同 (session, toolCallId) 的调用同时执行
- **THEN** 只有一个 winner 发出创建请求；另一个等待后 resume 同一个 job，
  创建请求计数为 1

#### Scenario: 有 creating 记录但没有 job id
- **WHEN** journal 中只有一个 creating 记录（上一次创建结果未知）
- **THEN** 返回 `error_type:"config"`、`retryable:false`，创建与轮询请求计数都为 0

#### Scenario: 缺少 journal 或 call id
- **WHEN** job provider 没有 journal，或 context 没有 tool call id/session
- **THEN** 返回 `error_type:"config"`，创建请求计数为 0

### Requirement: A6API/Magpie 兼容的创建形状

创建请求 MUST 使用 `application/json`，字段为 `model`、`prompt`、`seconds`（字符串，
由请求的整数秒转换；0 时省略）、`resolution`（字符串）与可选的
`input_reference.image_url`。MUST NOT 发送 `size`：A6API 对 `size` 返回 400。
图生视频 MUST 把解析后的图片引用放在 `input_reference.image_url`；该 wire 最多接受
一个输入引用，多于一个 MUST 作为请求错误拒绝（不静默丢弃）。

#### Scenario: 秒数是字符串且没有 size
- **WHEN** 工具收到 `duration:5`、`resolution:"768p"`
- **THEN** 创建 body 含 `"seconds":"5"`、`"resolution":"768p"`，不含 `"size"`
  与 `"duration"`

#### Scenario: i2v 输入引用
- **WHEN** 工具收到 `image_url:"sha256:<png>"`
- **THEN** 创建 body 的 `input_reference.image_url` 是
  `data:image/png;base64,...`，且原始字节不出现在工具结果中

### Requirement: 没有 job 端点时只在创建前回退同步 wire

当且仅当 `POST /videos` 返回 404/405（provider 不实现 job 端点）时，provider MAY 回退
到同步 `POST /videos/generations`。回退 MUST 发生在任何 job 存在之前；其它创建失败
（400/429/5xx/超时/网络）MUST NOT 回退或重试。回退请求 MUST 受同一个 job 总超时约束；
总超时耗尽 MUST 返回 `timeout`、`retryable:false`。

#### Scenario: 404 回退
- **WHEN** `POST /videos` 返回 404
- **THEN** 同一调用回退到 `/videos/generations` 并返回其结果，job 创建计数为 1

#### Scenario: 500 不回退
- **WHEN** `POST /videos` 返回 500
- **THEN** 返回创建错误，`/videos/generations` 的调用计数为 0

### Requirement: 内容下载不携带凭据到重定向目标

内容下载 MUST 携带 provider 凭据请求 `/content`。若 provider 以 3xx 重定向到存储
URL，重定向目标 MUST 通过不带凭据的资产抓取器获取（带 SSRF 边界），MUST NOT 把
provider Bearer token 发给重定向目标。内容响应 MAY 是二进制或 JSON（`url`、
`b64_json`/`data`）；两种形式 MUST 受同一字节上限约束。

#### Scenario: 签名存储重定向
- **WHEN** `/content` 返回 302 到 `https://storage.example/asset.mp4`
- **THEN** 视频字节从该 URL 获取，且该请求没有 `Authorization` 头

#### Scenario: JSON base64 内容
- **WHEN** `/content` 返回 `{"b64_json":"..."}`、`{"data":"..."}` 或
  `{"data":{"b64_json":"..."}}`
- **THEN** 三种形状都解码为同一视频字节，MIME 为 `video/mp4`

### Requirement: 媒体引用解析为 provider 可执行的输入

图片与视频工具（i2i/i2v）的 `image_url` 与 `reference_image_urls` MUST 在 provider
调用前解析：

- `sha256:<hex>` MUST 解析为 layerfs 对象句柄（hash/mime/size）：只读有界前缀做类型
  嗅探、用 stat 校验大小，MUST NOT 读取整图或生成完整 base64 字符串；wire MUST 把对象
  流式编码进请求体；
- `https:` URL MUST 原样透传（provider 自行获取）；
- `data:` URL MUST 原样透传，但 MUST 用有界流式解码校验解码后大小与声明 MIME；
- 本地路径（绝对/相对/Windows/家目录）、`http:`、`file:`、`ftp:` 以及其它协议 MUST
  返回 typed 请求错误，字段路径 MUST 指向具体参数（例如
  `reference_image_urls[1]`）。

解析失败 MUST NOT 调用 provider。合法引用 MUST 保持顺序与数量不变。

#### Scenario: sha256 图生视频
- **GIVEN** 一个由图片工具返回的 `sha256:<png>` 引用
- **WHEN** 视频工具把它作为 `image_url` 传入
- **THEN** provider 收到 `data:image/png;base64,...`，wire 请求数为 1

#### Scenario: 本地路径与 http 被拒
- **WHEN** `image_url` 是 `/tmp/a.png`、`C:\a.png` 或 `http://example.com/a.png`
- **THEN** 返回 `invalid_request`，provider 请求数为 0

### Requirement: 媒体输入不得整图进内存

image/video wire 的请求体 MUST 流式构造：layerfs 图片 MUST 通过
`base64.NewEncoder` 从对象直接写入 HTTP body（`io.Pipe`/chunked），MUST NOT 先
`io.ReadAll` 整图、MUST NOT 调用 `base64.EncodeToString` 生成完整 data URL，也 MUST NOT
`json.Marshal` 包含完整 data URL 的请求对象。`data:` URL 的大小校验 MUST 为有界流式
解码，不得为验大小先分配完整解码缓冲。

#### Scenario: 大图流式 i2v
- **GIVEN** 一个 8MiB 的 layerfs PNG 引用
- **WHEN** 视频工具把它作为 `image_url` 创建 job
- **THEN** provider 收到的 `input_reference.image_url` 解码后与对象逐字节一致，
  且实现路径不出现整图 `ReadAll` 或 `EncodeToString`

### Requirement: 引用大小与类型边界

单个引用 MUST 不超过 `mediaadapter.DefaultAssetBytes`（32 MiB），除非部署显式覆盖
更小上限；上限 MUST 同时作用于 layerfs 对象与 `data:` 负载（按解码后的字节数计算）。
layerfs 对象 MUST 通过内容嗅探确认是受支持的栅格图片（png/jpeg/gif/webp）；文本、
视频、SVG 或其它类型 MUST 被拒绝。`https:` 引用在解析阶段无法预读类型与大小，由
provider 侧负责；本规格只要求 scheme/host 合法且不带内嵌凭据。

#### Scenario: 超过上限
- **WHEN** layerfs 对象或 data URL 解码后超过配置上限
- **THEN** 返回 `invalid_request`，不调用 provider

#### Scenario: 非图片对象
- **WHEN** `sha256:` 指向一个文本或视频对象
- **THEN** 返回 `invalid_request`，字段错误说明需要 png/jpeg/gif/webp

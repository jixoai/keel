# media-request-diagnostics delta (keel-media-body-diagnostics)

## ADDED Requirements

### Requirement: 请求体尺寸在发射前测量

媒体 wire MUST 在发送 submit 之前测量其请求体字节数。测量 MUST 复用该 wire 真实的
流式序列化 writer，MUST NOT 用第二套估算公式。Blob 输入 MUST 用
`4*ceil(Size/3)` 加 `data:<mime>;base64,` 前缀的闭式长度，MUST NOT 打开
layerfs 对象或产生整段 base64 字符串；URL 与 data URL MUST 以同一 JSON 转义
writer 计长。测量 MUST 发生在输入校验通过之后、任何 submit 之前。

#### Scenario: 1,767,653 B PNG 的图片 submit
- **GIVEN** `BlobReference{Size:1767653, Mime:"image/png"}` 且 MIME/hash 合法
- **WHEN** task-job 图片或视频 provider 测量其 submit body
- **THEN** 测得的字节数 MUST 至少为 `4*ceil(1767653/3)`（2,356,872），且 MUST
  落在 2,300,000–2,600,000 之间；只算原始字节的实现（约 1.77MB）MUST 被判失败

#### Scenario: 测量不读 blob
- **GIVEN** 一个不在任何 layerfs store 中的合法 hash
- **WHEN** 测量一个 4 MiB blob 的请求体
- **THEN** 测量 MUST 成功且分配 MUST 不超过 1 MiB；同一输入的真实流式写入
  MUST 仍 fail closed

### Requirement: 失败信封携带尺寸与输入事实

媒体工具失败信封的 `request` MUST 携带 `body_bytes_estimate`（发射前测得的整数）
与 `image_inputs`（每个输入一条 `{source,mime?,bytes?}`）。`source` MUST 为
`blob`、`url` 或 `data`。信封 MUST NOT 包含 URL 文本（host/path/query）、
base64 片段或任何输入内联字节；`source:"url"` 的事实 MUST 只有 `source`。
既有字段（`has_image_url`、`reference_images`、`error_type`、`retryable`、
`task_id`）MUST 保持不变，上游 413 的原始文案 MUST 保留。

#### Scenario: 网关 413
- **GIVEN** submit 返回 HTML `413 Request Entity Too Large`
- **WHEN** 工具返回失败信封
- **THEN** `request.body_bytes_estimate` MUST ≥ blob base64 下界，
  `request.image_inputs` MUST 为 `[{source:"blob",mime:"image/png",bytes:1767653}]`，
  `error` MUST 仍包含 gateway 的 413 文案

#### Scenario: URL 与 data URL 不泄漏
- **GIVEN** 输入是带查询串的 https URL
- **WHEN** 信封序列化
- **THEN** 信封 MUST NOT 含该 URL、其 host 或查询串，事实 MUST 为
  `{"source":"url"}`
- **GIVEN** 输入是 `data:image/png;base64,…`
- **THEN** 事实 MUST 为 `{source:"data",mime:"image/png",bytes:<payload 长度>}`，
  信封 MUST NOT 含 payload 片段

### Requirement: 成功结果记录 bodyBytes

成功的媒体 `tool.result` MUST 在 `details.bodyBytes` 记录本次请求体字节数（仅在
大于 0 时）。该值 MUST 与失败信封的 `body_bytes_estimate` 同源。回退到其它 wire 的
路径 MUST 报告实际执行 wire 的测量值，MUST NOT 被未执行的请求覆盖。

#### Scenario: 成功但接近上限
- **WHEN** task-job submit 成功
- **THEN** `details.bodyBytes` MUST ≥ 输入 blob 的 base64 下界

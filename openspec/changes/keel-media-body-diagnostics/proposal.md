# Proposal: keel-media-body-diagnostics

> Issue: jixoai/keel#271（「媒体工具信封缺 body_bytes_estimate：413 无法诊断 body 大小」）。
> 立项：2026-12-13。基线：`main` @ `08430b7f`（v0.17.0-4）。

## Why

2026-12-13 真实 i2v E2E 失败，用户看到的完整错误是：

```json
{"success":false,
 "error":"video.submit: <html><head><title>413 Request Entity Too Large</title>...",
 "error_type":"upstream_error","retryable":false,
 "request":{"prompt":"…","duration":5,"aspect_ratio":"16:9","has_image_url":true}}
```

`has_image_url:true` 不回答「传了多大」，而 413 的唯一含义就是「太大」。已知事实：
源图 1,767,653 B PNG → base64 后 ≈2.36 MB → 加 JSON 封装 ≈2.4 MB body；上游 apib
网关的 nginx 在默认 `client_max_body_size`（1 MB）处 413，未计费。也就是说，
**在需要数字的地方没有数字**。

大小其实在发请求前就是已知的：`mediaadapter.BlobReference` 已携带 `Size`
（`internal/mediaadapter/references.go:52-55`），`data:`/`https:` URL 本身就是
内存里的字符串。缺的是把它序列化成 body 字节数并放进失败信封。

## What Changes

### 1. 发射前的精确 body 尺寸测量（`body_size.go`）

新增 `measureMediaBody(write func(io.Writer) error)`：让提供方**自己的流式 writer**
（`stream_json.go` 的 `jsonObjectWriter` / `writeMediaInputsArray`）对着一个只计数
的 sink 跑一遍，得到与真实发送完全同源的字节数。规则：

- Blob：`4*ceil(Size/3)` 加 `data:<mime>;base64,` 前缀与 JSON 引号（公式精确，
  不读对象）；
- URL：同一个 `writeJSONString` 转义后计长（data URL 含 payload 长度）；
- 文本字段：同一个 writer 正常编码后计长。

`sink` 是 `*bodySizeSink`，`writeMediaInputJSON` 识别它后不再打开 layerfs 对象：
测量不产生第二次 blob 读取，也不产生 `io.ReadAll` 或整段 base64 字符串。

### 2. 失败信封扩展（`tools.go` / `errors.go`）

`ToolFailure.request` 新增两个安全字段：

```json
"image_inputs": [{"source":"blob","mime":"image/png","bytes":1767653}],
"body_bytes_estimate": 2357008
```

`source` 为 `blob|url|data`；`blob` 带 `mime`+原始字节，`data` 带 `mime`+payload
长度，`url` **只写 `{"source":"url"}`**——URL 本身（host/path/query）与任何内联字节
永不进入信封。`Error` 同步携带同名字段，使 adapter 到工具层不丢诊断信息。

### 3. 成功路径也记录（`details.bodyBytes`）

`tool.result.details` 增加 `bodyBytes`。它支持回归比对，也能在「本次成功但接近
上限」时提前告警。

### 4. 覆盖面

task-job 图片/视频 provider（真实故障路径）必改；同步 `HTTPImageProvider`、
`HTTPVideoProvider` 与 `openai-videos` job wire 的请求体构造同样走同一测量点，
一并记录。不改变任何 wire 的 submit/poll/journal 语义，也不改 `references.go`
的流式契约。

## Impact

- 失败信封与成功 details 的字段是**追加**的；既有字段（`has_image_url`、
  `reference_images`、`error_type`、`task_id`）不变。
- 每个 media submit 多一次纯 CPU 的序列化计长（不读 blob；4 MiB blob 的测量分配
  有回归测试约束在 1 MiB 以内）。
- 安全：信封永不包含 URL 与 base64 片段；测试以 host、token、payload 前缀三条断言
  守护。

## Out of Scope

- 不预判/不拦截 413（那是 provider 网关策略）；本 change 只让失败可诊断。
- 不改 `references.go` 的解析与流式契约，不改 task-job 的 submit/poll/journal 语义
  （PR #232 成果），不动任何计费/lease 逻辑。

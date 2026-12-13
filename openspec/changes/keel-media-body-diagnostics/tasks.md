# Tasks: keel-media-body-diagnostics

> Issue: jixoai/keel#271. Base: `main` @ `08430b7f` (v0.17.0-4).

## 1. 测量点（发射前，精确）

- [x] 1.1 `body_size.go`：`bodySizeSink`（`io.Writer` 计数 + `WriteString`）
      与 `measureMediaBody(write func(io.Writer) error)`
- [x] 1.2 `writeMediaInputJSON` 识别 sink：Blob 用
      `4*ceil(Size/3)` + `data:<mime>;base64,` + 引号的闭式长度，绝不打开对象；
      URL/data URL 走同一个 `writeJSONString` 计长
- [x] 1.3 `dataURLPrefix` 成为流式 writer 与尺寸公式的单一前缀来源
- [x] 1.4 测量在 `checkTaskJobInputs`（task-job）与输入装配之后、任何 submit 之前

## 2. 失败信封

- [x] 2.1 `Error` 增加 `BodyBytesEstimate` / `ImageInputs`（reporting-only，
      不改变 Kind/Op/Status/Retryable/TaskID）
- [x] 2.2 `MediaInputFact{Source,Mime,Bytes}`；`source:"url"` 只输出空事实，
      永不写 URL（host/path/query 均不落）
- [x] 2.3 `ToolFailure.request` 增加 `image_inputs` 与 `body_bytes_estimate`；
      `has_image_url` / `reference_images` 保持
- [x] 2.4 `withBodyFacts` 只拷贝事实；已有事实不被覆盖

## 3. 成功路径

- [x] 3.1 `ImageBatch.BodyBytes` / `VideoBatch.BodyBytes` → `ImageResult` /
      `VideoResult` → `tool.result.details.bodyBytes`（仅 >0 时写入）

## 4. Provider 覆盖面

- [x] 4.1 `TaskJobImageProvider.GenerateImage`（校验后测量，defer 落错误/成功）
- [x] 4.2 `TaskJobVideoProvider.GenerateVideo`（同上）
- [x] 4.3 `HTTPImageProvider.GenerateImage`（同步 wire，同一测量点）
- [x] 4.4 `HTTPVideoProvider.GenerateVideo`（同步 wire）
- [x] 4.5 `OpenAIVideoProvider.GenerateVideo` create 路径；fallback 路径保留
      fallback 自己的测量结果，不被 create body 覆盖

## 5. 测试（可红）

- [x] 5.1 `TestMediaBodyEstimateForOversizedImageIncludesBase64Expansion`：
      `BlobReference{Size:1767653,Mime:"image/png"}` → 估计值 ∈
      [2,300,000, 2,600,000] 且 ≥ `4*ceil(size/3)`；忘记 base64 膨胀会落在
      ~1.77MB，必红
- [x] 5.2 `TestMediaBodyEstimateMatchesTheStreamingWriter`：估计值 == 真实
      writer 写出的字节数（blob + https + data 混合、含转义 prompt），
      防两套口径漂移
- [x] 5.3 `TestTaskJobVideoSubmit413ReportsBodyEstimate`：mock 413 →
      失败信封含 `body_bytes_estimate` ≥ blob base64 下界、
      `image_inputs[0]={blob,image/png,1767653}`，且保留 gateway 的 413 文案
- [x] 5.4 `TestTaskJobImageSubmit413ReportsBodyEstimate`：图片 task 同形；保留
      `has_image_url`
- [x] 5.5 `TestMediaRequestEchoDoesNotLeakURLs`：URL 输入 → 信封不含 URL、
      host、token、path
- [x] 5.6 `TestMediaRequestEchoReportsDataURLWithoutPayload`：
      `data:image/png;base64,…` → `{source:"data",mime,bytes}`，信封不含 payload
      前 16 字符
- [x] 5.7 `TestSyncImage413ReportsBodyEstimate`：同步 wire 同字段
- [x] 5.8 `TestMediaToolSuccessRecordsBodyBytes`：成功 details 含 `bodyBytes`
- [x] 5.9 `TestMediaBodySizeIsMeasuredWithoutReadingTheBlob`：空 store 仍可测量；
      真实流式写入同一输入仍 fail closed
- [x] 5.10 `TestMediaBodyMeasurementAllocationStaysBounded`：4 MiB blob 测量
      分配 ≤ 1 MiB
- [x] 5.11 `TestMediaRequestBodyWritersDoNotReadWholeBodies`：源码扫描
      `references.go` / `stream_json.go` / `body_size.go` 无 `io.ReadAll(` /
      `EncodeToString(`

## 6. 验证

- [x] 6.1 `go test ./internal/mediaadapter/... ./internal/mediawiring/...`
- [x] 6.2 `go vet ./...`
- [x] 6.3 `gofmt -l internal/mediaadapter` 为空
- [x] 6.4 `openspec validate keel-media-body-diagnostics --strict`
- [x] 6.5 PR 描述记录真实故障背景、改动点、测试数字与「如何让它变红」

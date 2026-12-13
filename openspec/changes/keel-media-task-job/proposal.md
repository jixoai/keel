# Proposal: keel-media-task-job

> 立项：jixoai/keel#133 follow-up，Owner 2026-12-12 在 issue 中提供并实测新基座
> `apib.ai/v1`。本 change 只补一条媒体 wire 与它的配置选择面；已有 OpenAI-images
> 同步 wire 与 openai-videos 异步 job wire 的行为保持不变。

## Why

Owner 新提供的基座（`apib.ai/v1`，APIMart 派生的网关）不是 OpenAI-images 的响应形状：
`POST /v1/images/generations` 只回 `{"code":200,"data":[{"status":"submitted","task_id":"task_..."}]}`，
结果只能 `GET /v1/tasks/{task_id}` 轮询；视频同理（`POST /v1/videos/generations` →
`task_id` → `result.videos[0].url[]`）。Keel 现有图片 adapter 是同步 OpenAI-images，
读不到产物；现有 openai-videos job 走 `/videos/{id}/content`，也不匹配这套共享
`/tasks/{id}` 任务链。结果是真实图片/视频在 Keel 侧不可用。

## What Changes

1. **通用 task-job wire（mediaadapter）**
   - `TaskJobClient`：submit 一次（不重试，避免重复计费）→ 固定 5s 间隔
     `GET {base}/tasks/{id}` → 15 分钟总超时；解析
     `pending|processing|completed|failed|cancelled`；完成读
     `result.images[0].url[]` / `result.videos[0].url[]`；失败原样报
     `data.error.message`；尊重 `expires_at`。
   - 超时保留 task id、不自动重提；terminal failed/cancelled 立即终态；poll 的
     401/404 等非瞬时失败按 upstream error 报因；瞬时 429/5xx 按轮询节奏重试。
- 内存红线：状态文档由 wire client 有界读取；产物只回 URL，由 adapter 的
  SSRF-safe `AssetFetcher` 下载并落 layerfs；生产路径为 `FetchTo` →
  `PutStream` 的有界流式写盘；参考图从 layerfs 流式 base64，不整文件读入。
   - 结果 URL 只交给 adapter，不交给上层：`ProviderAsset{URL}`。
2. **图片 provider**：`TaskJobImageProvider` 实现 `ImageProvider`，submit
   `/images/generations`（`model`+`prompt`+`size`，`n`），参考图走 provider 文档的
   `image_urls`（provider 允许 9 张，工具上限 8 张），poll，`result.images[0].url[]`。
   图片与视频共用 journal：输入校验 → reserve → 唯一 winner submit → 写 task id →
   poll；顺序/并发重放只 resume，缺 journal/call id/session fail closed。
3. **视频 provider**：`TaskJobVideoProvider` 实现 `VideoProvider`，submit
   `/videos/generations`（`model`/`prompt`/`duration`/`aspect_ratio`/`resolution`），
   poll，`result.videos[0].url[]`；i2v 参考图实现为 `image_urls`（provider 文档明确支持
   https URL、Data URI 与 raw base64；keel 的 `sha256:` 引用被流式编码成 data URL）。
   复用 PR3 的 durable job journal：重放同一 tool call 只 resume 已提交的 task id，
   不再 submit；无 journal 则 fail closed。校验失败发生在 reserve 前，不污染 journal。
4. **配置选择面**（`modelcfg` + `mediawiring`）
   - provider `api` 增加可选 `wire` 字段，唯一接受值 `"task-job"`；缺省/空 = 现有行为。
   - `mediawiring.buildImageTool`/`buildVideoTool` 按 provider 的 `api.wire` 选择 wire：
     缺省仍构造 `HTTPImageProvider` / `OpenAIVideoProvider`；`task-job` 构造
     `TaskJobImageProvider` / `TaskJobVideoProvider`。路由表（Bot 选择 > family 默认）
     与 fail-closed 语义不变。
   - 校验：未知 wire 拒绝；`wire` 只允许出现在 image/video family；类型错误在
     tenant patch 阶段拒绝。
   - 工具 schema 不变（不新增 model/wire 参数）；无 Alpha 兼容层。
5. **真实 E2E**：本 change 记录 Owner 已公布的真实 fact（图片 1024×1024 PNG 852,835 B；
   视频 MP4 2,144,339 B，sha256 `d3e1c3ed…`），并如实标注**不是本次自动 E2E 产生**；
   自动真实 E2E 因 `keel/.env` 缺少 `KEEL_AITEST_MEDIA_BASE_URL`/`KEEL_AITEST_MEDIA_API_KEY`
   而 BLOCKED（Owner 在 issue 中贴的是字面占位符，磁盘无这两个键）。凭据到位后按 1 图 +
   1 视频执行并回填证据。

## Impact

- 新文件：`internal/mediaadapter/task_job.go`、`task_job_test.go`。
- 修改：`internal/mediaadapter/errors.go`（`Error.TaskID`）、`tools.go`（失败信封
  `task_id` + 图片 call id 透传）、`artifact.go`（SSRF-safe 流式下载/落盘）、
  `image.go`/`video.go`（流式优先的产物持久化）；`internal/modelcfg/types.go`
  （`API.Wire` 词汇）、`catalog.go`/`tenant.go`（校验）；
  `internal/mediawiring/mediawiring.go`（wire 选择 + 测试用 poll 间隔 seam）。
- 新增 spec delta：`media-task-jobs`（新能力）、`model-catalog`（`api.wire` 词汇）。
- 不改变：同步 OpenAI-images wire、openai-videos job wire、路由/fail-closed、工具 schema、
  配额与 artifact 读回。

## Non-goals

- 不做 webhook 回调（只轮询）；不在本 change 实现 UI 五态或 omni-v2 侧改动。
- 不引入模型发现（`/v1/models` 的 `category=image` 参数）或新 provider 预设。
- 不实现 per-input 模型覆盖。

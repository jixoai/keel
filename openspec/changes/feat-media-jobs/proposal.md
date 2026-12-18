# Proposal: feat-media-jobs

> 立项：jixoai/keel#487。为外部调用方提供一条 **video-only** 的异步媒体 job API：
> submit 立即返回 job 句柄，轮询时拿终态、产物引用和结构化错误。本 change 只做
> 外部 HTTP 契约与执行外壳，复用现有 `video_generate` 工具与 task-job / videos
> 异步 wire 的计费安全和 journal，不新增 provider、不改模型工具 schema。

## Why

媒体生成（尤其视频）是分钟级、可计费的长任务。现有 `video_generate` 只服务于
模型工具调用：调用方必须持有一次 run 的 tool-call 上下文，HTTP 侧无法 submit
后断开、稍后按 job id 取结果。外部集成方需要稳定的：

- `POST /v1/media/jobs` → `202 {jobId, kind, status:"queued", createdAt}`
- `GET /v1/media/jobs/{id}` → 状态 / 产物 / 错误
- 同一 tenant 的 `clientJobId` 幂等，重复 submit 不重复计费

## What Changes

1. **外部 job API（video-only 第一版）**
   - `POST /v1/media/jobs` body
     `{kind:"video", input:{prompt, duration?, aspect_ratio?, resolution?,
     image_url?, reference_image_urls?, seed?, audio?}, clientJobId?, session?}`。
     `kind != "video"` 稳定返回 `400 unsupported_kind`；API 保留 `kind`
     以便后续扩展 image/audio。
   - `GET /v1/media/jobs/{id}` 返回
     `{jobId, kind, status, model?, usage?, artifacts, error?, createdAt, updatedAt}`。
   - `POST /v1/media/jobs/{id}/cancel`：仅取消尚未开始执行的 `queued` job；
     已 `running` 的 job 返回 `409 cancel_not_supported`。provider 没有取消
     API，本 change 不伪造远端取消。
2. **执行外壳**
   - 有界 worker（默认 2 个、队列 64）从持久化 journal 取 job 执行。
   - 执行 MUST 调用现有 `VideoTool.Execute`，上下文携带
     `agentcore.WithToolRunScope(tenant, session)`、
     `mediaadapter.WithToolCallID(jobId)`、`mediaadapter.WithArtifactSession(session)`。
   - job 先落 journal 再入队；worker 先把状态改为 `running` 再调用 provider。
   - task-job 的 `task_id`（以及 OpenAI-videos job id）从 provider 结果透传到
     journal；进程重启后 worker 重新入队 `running` job，`VideoTool.Execute`
     以同一 `(session, jobId)` 命中 provider journal，只轮询、不重提交。
3. **持久化：tenant 作用域 durable journal**
   - 现有 store 的 `bash_jobs` 是 PostgreSQL + SQLite 双迁移表；新增媒体 job 表
     需要 schema.sql、SQLite tenant schema 版本、RLS 表和两套 store 方法。
     第一版选择与现有层一致的 **文件 journal**：
     `$KEEL_HOME/media-jobs/<tenant>/<job>.json`（无 `KEEL_HOME` 时
     `$KEEL_CAS_DIR/media-jobs`，再退到 temp 并告警），原子写
     （temp + fsync + rename + dir fsync）。
   - `clientJobId` 幂等记录：`idem-<sha256(tenant, clientJobId)>.json`，
     `O_CREATE|O_EXCL` 抢占，job 落盘前先写入，避免重复 submit 产生两个计费任务。
   - 该选择在 `design.md` 记录取舍：单进程文件 journal 满足重启恢复与幂等，
     不满足多节点共享；切换 DB 时 API/执行契约不变。
4. **权限与隔离**
   - submit/cancel 沿用 `media.invoke`，读取沿用 `media.read`；tenant 来自
     `X-Tenant-ID`，tenant 目录隔离。错误文本经 `logsafe.Redact`，不回显
     provider URL、密钥或请求体。
5. **测试**
   - fake video provider + 真实 `VideoTool`/`VideoAdapter`：submit→poll 成功。
   - `clientJobId` 幂等；失败 envelope；tenant 隔离 / auth。
   - journal reload 后恢复 `queued`/`running` job；重启不丢 job。
   - `queued` 取消、`running` 取消拒绝；HTTP 契约（202、400
     `unsupported_kind`、404、409）。

## Impact

- 新增：`internal/mediajobs/`（journal、service、video runner、测试）。
- 新增：`internal/httpapi/media_jobs.go`、`media_jobs_test.go`。
- 修改：`internal/httpapi/server.go`（`Config.MediaJobs`）、
  `internal/accessgate/matrix.go`（3 条路由）、
  `internal/mediaadapter/video.go` / `task_job.go` / `video_job.go` / `tools.go`
  （`TaskID` 从 provider batch 透传到工具结果，`json:"-"`，不进入模型文本）。
- 修改：`cmd/keel/serve.go`（构造 `mediajobs.Service`，Build 当前 generation 的
  `VideoTool`，start/close）、`cmd/keel/media_jobs.go`（wiring adapter）、
  `internal/servicehost/host.go`（只读 `TenantConfig()` 快照）。
- 新增 OpenSpec spec delta：`media-jobs`（新能力）。

## Non-goals

- 不做 image/audio job、webhook 回调、批量 job、job 列表。
- 不做 provider 侧取消；`running` 取消明确拒绝。
- 不改 `video_generate` 工具 schema、模型路由、配额或 artifact 读回。
- 不做多节点共享 journal（见 design.md 取舍）。

# Tasks: keel-media-task-job

## 1. 通用 task-job wire
- [x] 1.1 `TaskJobClient`：单次 submit（不重试）、固定 5s poll、15min 总超时、
  submit/poll 路径与模板
- [x] 1.2 状态解析：`pending|processing|completed|failed|cancelled`、图片/视频
  result URL、`expires_at`、`data.error.message`、两种 submit 信封
- [x] 1.3 失败语义：超时/取消保留 task id 且不重提；terminal 立即终态；401/404 按
  upstream 报因；429/5xx 与传输错误重试
- [x] 1.4 `Error.TaskID` + `ToolFailure.task_id`，超时也能续查同一任务
- [x] 1.5 内存边界：状态文档有界读取；产物只回 URL；submit 前拒绝不可流式的参考图

## 2. 图片/视频 provider
- [x] 2.1 `TaskJobImageProvider`（`ImageProvider`）：`/images/generations` +
  `model/prompt/size/n` + `image_urls` 参考图
- [x] 2.2 `TaskJobVideoProvider`（`VideoProvider`）：`/videos/generations` +
  `model/prompt/duration/aspect_ratio/resolution` + `image_urls`（i2v 与参考图）
- [x] 2.3 视频复用 `VideoJobJournal`：reserve → submit → journal → poll；重放只 resume

## 3. 配置与接线
- [x] 3.1 `modelcfg.API.Wire` 词汇 + `validMediaWire` 校验（未知值、非媒体 family）
- [x] 3.2 `tenant.go` patch 校验 `api.wire` 类型与词汇
- [x] 3.3 `mediawiring` 按 `api.wire` 选择 image/video wire；缺省保持
  `HTTPImageProvider` / `OpenAIVideoProvider` 不变
- [x] 3.4 `Options.TaskJobPollInterval` 测试 seam，零值保持 5s

## 4. 测试
- [x] 4.1 fake provider：submit/poll/complete/processing/failed/cancelled、超时保
  task id、不重复 submit、瞬时重试、非瞬时报因、expiry、结果 URL 下载
- [x] 4.2 fake provider：状态文档体积上限（内存不整读）
- [x] 4.3 fake provider：image_urls 流式参考图 + 无 store fail closed
- [x] 4.4 视频 journal 重放/并发只 resume；缺 journal fail closed
- [x] 4.5 wiring：task-job 选 wire、产物 MIME、凭据不随下载外泄、缺 trait 路由
  报因、缺省 wire 行为逐项不变

## 5. 真实 E2E
- [ ] 5.1 **BLOCKED（凭据未落盘）**：`keel/.env` 缺 `KEEL_AITEST_MEDIA_BASE_URL` /
  `KEEL_AITEST_MEDIA_API_KEY`；Owner 在 issue 中贴的是字面占位符。本 change 记录
  Owner 已验证的真实结果（task id 形状、PNG 1024×1024 852,835 B、MP4 2,144,339 B
  sha256 `d3e1c3ed…`），标注**非本次自动 E2E 产生**
- [ ] 5.2 凭据到位后：1 次图片 + 1 次视频真实提交，记录 task id/usage/sha256/尺寸/
  时长；能复用已有 task/URL 则不新提交（不重复计费）

## 6. 门禁
- [x] 6.1 `gofmt -l .`（空）、`go vet ./...`、`go build ./...`
- [x] 6.2 targeted `go test -race`（mediaadapter / mediawiring / modelcfg /
  harnessapi / cmd/keel / servicehost）
- [x] 6.3 `openspec validate keel-media-task-job --strict`（valid）；site citations
  1500 OK

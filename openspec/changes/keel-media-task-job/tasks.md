# Tasks: keel-media-task-job

## 1. 通用 task-job wire
- [x] 1.1 `TaskJobClient`：单次 submit（不重试）、固定 5s poll、15min 总超时、
  submit/poll 路径与模板
- [x] 1.2 状态解析：`pending|processing|completed|failed|cancelled`、图片/视频
  result URL、`expires_at`、`data.error.message`、两种 submit 信封
- [x] 1.3 失败语义：超时/取消保留 task id 且不重提；terminal 立即终态；401/404 按
  upstream 报因；429/5xx 与传输错误重试
- [x] 1.4 `Error.TaskID` + `ToolFailure.task_id`，超时也能续查同一任务
- [x] 1.5 内存边界：状态文档有界读取；产物只回 URL；生产下载走
  `FetchTo`→`PutStream` 有界流式（不整文件入内存）；参考图流式编码

## 2. 图片/视频 provider
- [x] 2.1 `TaskJobImageProvider`（`ImageProvider`）：`/images/generations` +
  `model/prompt/size/n` + `image_urls` 参考图
- [x] 2.2 `TaskJobVideoProvider`（`VideoProvider`）：`/videos/generations` +
  `model/prompt/duration/aspect_ratio/resolution` + `image_urls`（i2v 与参考图）
- [x] 2.3 图片与视频复用 `VideoJobJournal`：输入校验 → reserve → submit →
  journal → poll；顺序/并发重放只 resume；缺 journal/call id/session fail closed
- [x] 2.4 所有 task-job 错误路径（failed/cancelled、submit/status 信封、
  `error.code`、嵌套 `data.error`）以本 provider API key 脱敏
- [x] 2.5 并发等待预算覆盖 winner submit：journal 默认使用 job context
  deadline（无 deadline 15 分钟）；winner 在 reservation 成功即发布 lease
  （早于 fsync），短 `ReserveWait` 下仍 resume，lease 缺失/过期只报 unknown
  outcome、不二次 submit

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
- [x] 4.3 fake provider：image_urls 流式参考图 + 无 store fail closed；4 MiB
  参考图 `TotalAlloc` 回归（整读 mutation 变红）
- [x] 4.4 图片/视频 journal 顺序与并发重放只 resume；缺 journal/call id/session
  fail closed；校验失败不污染 journal
- [x] 4.5 32 MiB 结果 URL 经 `FetchTo`→`PutStream` 流式落 layerfs 的 `TotalAlloc`
  回归（整读 mutation 变红）
- [x] 4.6 密钥脱敏回归：failed/cancelled 的 code/message、submit 顶层/嵌套错误
  信封均不回显 API key（去 key sanitize mutation 变红）
- [x] 4.7 wiring：task-job 选 wire、产物 MIME、凭据不随下载外泄、缺 trait 路由
  报因、缺省 wire 行为逐项不变
- [x] 4.8 慢 submit 握手：50ms 预算 + 150ms submit 仍 resume；生产默认预算
  5.5s 慢 submit 回归（Windows 行为等价）；fake clock 断言默认跟随 context
  deadline 而非旧 5s；无 lease 的短预算只 unknown、不提交；winner 在
  Reserve 与 BeginSubmit 之间被 gate（task-job 与 legacy video 双 wire）
  仍 resume，证明 reservation 期即发布 lease；Windows CI 下 6 并发 waiter
  以 1ms 轮询会拖慢 winner fsync，并发测试改用 30s 预算与 5ms journal
  轮询（仍远低于生产 15min/25ms），验证的是握手而非 Windows I/O 吞吐；
  lease 读取改为 tri-state，仅 fs.ErrNotExist 才算缺失（Windows 原子
  rename 的瞬时 sharing violation 不得误判 winner 已死）
- [x] 4.9 `PutStream` 直连与 adapter 空结果回归：零字节产物与 `Put` 一样拒绝
- [x] 4.10 失败信封请求体诊断（jixoai/keel#271）：`request.image_inputs`
  （blob/data/url 三种来源；url 不回显 URL、data 不回显 payload）与
  `request.body_bytes_estimate`（发送前用同一 writer 测量，blob 按 base64
  膨胀计算且不读取对象）；成功 `details.bodyBytes` 与失败估算相等；413 回归
  中 1,767,653 B blob → 2.3MB..2.6MB（去掉膨胀 mutation 变红）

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
- [x] 6.4 `go test -race -p 1`（mediaadapter / mediawiring / modelcfg /
  harnessapi / cmd/keel / servicehost）全绿
- [x] 6.5 mutation 验证：绕过图片 journal、强制整读下载、去掉 key 脱敏、参考图
  整读编码四处 mutation 均使对应回归变红，随后还原
- [x] 6.6 二轮 mutation：去掉 submit lease、恢复 5s 默认等待（context-deadline
  fake-clock 回归变红）、放开零字节 `PutStream` 均使对应回归变红，随后还原

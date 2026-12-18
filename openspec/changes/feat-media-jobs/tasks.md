# Tasks: feat-media-jobs

## 1. API 契约
- [x] 1.1 `POST /v1/media/jobs`：video submit，`202` 返回
  `{jobId,kind,status,createdAt}`；`kind != video` → `400 unsupported_kind`
- [x] 1.2 `GET /v1/media/jobs/{id}`：状态、model/usage/artifacts/error 投影
- [x] 1.3 `POST /v1/media/jobs/{id}/cancel`：queued → cancelled；running →
  `409 cancel_not_supported`；终态 → `409 job_terminal`
- [x] 1.4 `clientJobId` 按 tenant 幂等，重复 submit 返回同一 job；stale claim
  10 分钟后可回收
- [x] 1.5 请求校验：prompt 必填、duration 0..300、参考图 ≤8、clientJobId 长度上限
- [x] 1.6 `session` 必须属于当前 tenant 且存在；`sha256:` 引用必须属于
  `(tenant, session)`
- [x] 1.7 `GET|HEAD /v1/media/jobs/{id}/artifacts/{index|blobId}`：tenant
  隔离、owner 校验、MIME、Range/HEAD

## 2. 持久化
- [x] 2.1 tenant 作用域文件 journal：`<root>/<tenant>/<jobId>.json`，原子写
  （temp + fsync + rename + dir fsync）
- [x] 2.2 `idem-<sha256>.json` `O_EXCL` 抢占；job 落盘前写入，失败回滚
- [x] 2.3 journal 只存非敏感字段；session 缺省为 jobId
- [x] 2.4 重启扫描 `queued`/`running` 并重新入队；状态迁移单进程串行
- [x] 2.5 recover/enqueue/claim 三处按 `ServingTenant` 过滤，共享 journal
  根不会跨 tenant 执行
- [x] 2.6 root 优先 per-user cache；目录 0700；`CloseContext` 接受 teardown 预算
- [x] 2.7 全量 5s 扫描记为 follow-up（见 design.md）

## 3. 执行
- [x] 3.1 有界 worker + 队列；队列满时 job 保持 queued，由恢复 ticker 重新入队
- [x] 3.2 `VideoTool.Execute` 上下文：`WithToolRunScope`（tenant+session）、
  `WithToolCallID(jobId)`、`WithArtifactSession(session)`
- [x] 3.3 `VideoBatch`/`VideoResult`/`VideoToolOutput` 透传 `TaskID`（JSON 隐藏），
  journal 持久化 `providerTaskId`
- [x] 3.4 成功写 model/usage/artifacts，失败写 `{code,message,retryable,taskId?}`；
  错误经 `logsafe.Redact` + URL 脱敏
- [x] 3.5 优雅关闭不把进行中 job 标 failed，保留 `running` 供下次启动恢复

## 4. 接线与权限
- [x] 4.1 `httpapi.Config.MediaJobs` seam；未接线时 503
- [x] 4.2 `cmd/keel/serve.go` 用当前 generation 的 `mediawiring.Build` 构造
  `VideoTool`；journal root 取 `KEEL_HOME` / `KEEL_CAS_DIR`
- [x] 4.3 accessgate：POST → `media.invoke`，GET → `media.read`，
  cancel → `media.invoke`，artifact GET/HEAD → `media.read`
- [x] 4.4 启动/关闭生命周期：`Start(ctx)` / `CloseContext(ctx)`；单 serve 进程只服务
  `opts.TenantID`（其它 tenant 403）

## 5. 测试
- [x] 5.1 service + 真实 `VideoTool`/`VideoAdapter`：submit→poll 成功，
  artifacts/usage/model 正确
- [x] 5.2 `clientJobId` 幂等：同一 job、runner 只执行一次
- [x] 5.3 失败 envelope：code/message/retryable/taskId 投影；URL 脱敏
- [x] 5.4 tenant 隔离：另一 tenant GET 404；HTTP 缺 tenant 401
- [x] 5.5 重启恢复：journal reload 后 `running` job 继续执行
- [x] 5.6 queued 取消、running 取消 409、终态取消 409 `job_terminal`
- [x] 5.7 HTTP：202 形状、`unsupported_kind`、GET 投影、cancel、job 产物
  index/blobId/Range/HEAD、session/引用校验
- [x] 5.8 task-job 真实 wire：重启后只 poll 同一 task_1，submit 计数保持 1
- [x] 5.9 共享 journal 根的 A/B tenant：B 不执行 A，A 保持 queued
- [x] 5.10 `go test` 目标包全绿、`go vet`、`go build ./...`

## 6. 证据与收口
- [x] 6.1 `.agents/reports/keel-media-jobs/` 写命令输出、测试日志、关键 JSON
- [x] 6.2 `pnpm exec openspec validate feat-media-jobs --strict`（valid）
- [x] 6.3 commit + PR 正文（行为、file:line、测试输出、风险，`Refs #487`）

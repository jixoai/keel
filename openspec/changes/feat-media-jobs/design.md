# Design: feat-media-jobs

## 1. 为什么先做 video-only

外部集成方当前最缺的是分钟级视频：submit 后断开、稍后取结果。image 已有同步
`/v1/media/images/generate` 与模型工具，第一版把 `kind` 留在契约里但不接受其它值，
避免在未定义 image job 语义（多产物、尺寸、部分失败）时提前承诺。

## 2. 持久化取舍：文件 journal vs DB 表

调查结论：

- PostgreSQL：`internal/store/schema.sql` 新增表 + 索引，并在 `rlsTenantTables`
  等覆盖清单登记；需要 PG store 读写。
- SQLite：tenant schema 有显式版本（当前 v22）与迁移函数；新表要 bump 版本、
  写迁移、补 dialect 测试。
- 两套 store 方法 + 并发/租户/迁移测试，超出第一版时间盒，且 job 的权威状态
  依赖 provider journal（已在 layerfs 下），DB 表并不能单独提供恢复语义。

第一版选择 tenant 作用域文件 journal：

```
$KEEL_HOME/media-jobs/<tenant>/<jobId>.json
$KEEL_HOME/media-jobs/<tenant>/idem-<sha256(tenant, clientJobId)>.json
```

- 原子写：同目录 temp 文件 → `Chmod(0600)` → `Write` → `Sync` → `Rename` →
  best-effort 目录 fsync。
- root 解析：`KEEL_HOME`；否则 `<KEEL_CAS_DIR>/media-jobs`；否则
  `os.UserCacheDir()/keel/media-jobs`；只有用户缓存目录不可用时才退到
  `<tmp>/keel-media-jobs-<user>` 并告警。root 创建/修正为 0700，不再使用固定的
  世界可写 `/tmp/keel-media-jobs`。
- 幂等记录在 job 落盘前写入；若进程在两者之间崩溃，记录超过 10 分钟 stale
  窗口后会被释放并重新 claim，不会永久烧掉 `clientJobId`。
- 单进程假设：serve 进程是 journal 的唯一 writer。多节点共享同一 DB 时该文件
  journal 不是全局幂等；切换到 DB 表时 API 与执行契约不变（见 proposal Impact）。
- 不做 job 列表/清理：记录保留，避免删除后 `clientJobId` 幂等窗口重新打开。
- Follow-up（不阻塞第一版）：每 5s 全量扫描所有历史 job 是 O(history)；后续改成
  `queued/running` 索引或内存 pending 集合。
- Follow-up（不阻塞第一版）：`claims` per-key mutex 在进程生命周期内保留（按
  distinct client key 增长，不按历史 job 数）；后续做引用计数回收。
- Follow-up（不阻塞第一版）：session 校验是 tenant 级（存在且属于该 tenant），
  尚未校验调用者与 session 的 `session.read`/owner 关系；`media.invoke` 目前可绑定
  同 tenant 的他人 session，扩权语义留待后续。

## 3. 状态机

```
submit -> queued --worker claim--> running --provider terminal--> succeeded
                                      |                         \-> failed
                                      \-> shutdown (ctx cancel) -> running (restart resumes)
queued --cancel--> cancelled
running --cancel--> 409 cancel_not_supported
succeeded/failed --cancel--> 409 job_terminal
```

- worker claim 与 cancel 在同一进程互斥（service mutex）：先 claim 则 cancel 看到
  running 并拒绝；先 cancel 则 worker 看到 cancelled 并跳过。
- 关闭时 worker 的 job context 被取消；若 provider 调用尚未返回，`runJob` 不写
  终态，保留 `running`，下次启动重新入队。provider 自己的 15 分钟超时会给出
  timeout/`TaskID`，不会触发重提交。
- `queued` 持久化后才入队；队列满时保持 `queued`，恢复 ticker 重新入队。
- `ServingTenant` 不只限制 submit：recover、enqueue、claim 三处都过滤。一个
  共享 journal root 中的其它 tenant 保持 queued，本进程不会用错模型/凭据执行它。
- `CloseContext` 接收 teardown 预算；provider 调用不响应取消时也不会阻塞
  进程退出，进行中的 job 保留 running 供下次恢复。

## 4. 执行契约

runner 只做一件事：把 job 投影成 `VideoToolArgs`，在既有 tool 边界执行：

```go
ctx = agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
    TenantID: job.TenantID, SessionID: job.Session,
})
ctx = mediaadapter.WithToolCallID(ctx, job.ID)
ctx = mediaadapter.WithArtifactSession(ctx, job.Session)
res, err := videoTool.Execute(ctx, job.ID, args, nil)
```

- `(session, jobId)` 就是 provider `VideoJobJournal` 的 durable key。重启后同一个
  job 再次执行时，`TaskJobVideoProvider` / `OpenAIVideoProvider` 的
  `Reserve` 命中已创建的 task/job id，只 poll，不 POST。
- `TaskID` 同时写进外部 job journal，便于 operator 在 provider journal 之外的
  地方看到句柄；它不是成功响应的公开字段（`json:"-"`）。
- 成功产物是 `mediaadapter.Artifact`（layerfs `blobId`/MIME/size/尺寸/时长）。
  session 缺省为 jobId；显式 session 决定 layerfs retention owner 与可读回路径。
- 显式 session MUST 在 submit 前校验 `(tenant, session)` 存在；随机 UUID 不再
  静默产生孤儿 owner。
- 产物统一走 `GET|HEAD /v1/media/jobs/{id}/artifacts/{index|blobId}`：job 查找
  先按 tenant 隔离，handler 只接受 job 已列出的 blob，再由
  `artifactstore.Reader` 复核 `(tenant, session)` owner 与 retention，最后
  `http.ServeContent` 流式返回（MIME、Range、HEAD）。无 session 的 job 用 jobId
  owner，只能经该路由读回。
- `sha256:` 输入引用在 submit 前用同一 `artifactstore.Reader` 校验
  `(tenant, session)` owner；否则拒绝 400，不能借内容哈希读他人产物。

## 5. 安全

- tenant 目录由 `X-Tenant-ID`（UUID）决定；路径中的 job id 先按 UUID 校验，
  防止路径穿越。
- 错误消息统一 `logsafe.Redact`，并把绝对 http(s) URL 替换为 `[redacted-url]`；
  provider URL/API key 不进入错误响应。
- job journal 必须保存恢复所需的 caller input（请求体上限 1 MiB），因此可能含
  `data:` 或预签名 URL；这是有意的持久化取舍：tenant 目录 0700、文件 0600，
  input 不出现在 status 响应/日志中。provider URL/API key 仍不得进入 journal。
- `kind`/`input` 先校验再落盘；非法输入返回 400，不产生 queued job。

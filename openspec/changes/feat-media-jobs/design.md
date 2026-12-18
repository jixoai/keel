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
  `os.TempDir()/keel-media-jobs` 并告警（与 layerfs Phase A 的 ephemeral 取舍一致）。
- 单进程假设：serve 进程是 journal 的唯一 writer。多节点共享同一 DB 时该文件
  journal 不是全局幂等；切换到 DB 表时 API 与执行契约不变（见 proposal Impact）。
- 不做 job 列表/清理：记录保留，避免删除后 `clientJobId` 幂等窗口重新打开。

## 3. 状态机

```
submit -> queued --worker claim--> running --provider terminal--> succeeded
                                      |                         \-> failed
                                      \-> shutdown (ctx cancel) -> running (restart resumes)
queued --cancel--> cancelled
running --cancel--> 409 cancel_not_supported
```

- worker claim 与 cancel 在同一进程互斥（service mutex）：先 claim 则 cancel 看到
  running 并拒绝；先 cancel 则 worker 看到 cancelled 并跳过。
- 关闭时 worker 的 job context 被取消；若 provider 调用尚未返回，`runJob` 不写
  终态，保留 `running`，下次启动重新入队。provider 自己的 15 分钟超时会给出
  timeout/`TaskID`，不会触发重提交。
- `queued` 持久化后才入队；队列满时保持 `queued`，恢复 ticker 重新入队。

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

## 5. 安全

- tenant 目录由 `X-Tenant-ID`（UUID）决定；路径中的 job id 先按 UUID 校验，
  防止路径穿越。
- 错误消息统一 `logsafe.Redact`；provider URL、API key、请求体不进入 job journal
  或 HTTP 响应。
- `kind`/`input` 先校验再落盘；非法输入返回 400，不产生 queued job。

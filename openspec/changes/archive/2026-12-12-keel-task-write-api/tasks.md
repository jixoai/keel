# Tasks: keel-task-write-api

> 基线：`origin/main` @ `c5b536cc`。每条的验证命令/现象写在条内。
> 合规：Go 1.27.3；`go test ./...`；`openspec validate`；本地真实 curl 链。
> 状态：全部完成（2026-12-10）。归档待 PR 合并后执行（PR 需保留 change 供评审）。

## 1. 任务账本的可幂等建卡

- [x] 1.1 `internal/tasklog`：`CreateInput` 增加可选 `TaskID`，`Create` 用它代替 `newID()`；
      新增 `IdempotentTaskID(tenant, session, key)` 确定性卡 id helper。
      验证：`TestIdempotentCreateConvergesOnOneCard`（真实 PG）——同一 `TaskID` + 同一
      `callID` 两次 `Create` 只有一条 `task.created`、返回同一卡；不同内容同键得
      `kernel.ErrKeyConflict`。以 `KEEL_TEST_DSN` 实跑 PASS。
- [x] 1.2 未提供 `TaskID` 的既有工具路径行为不变。
      验证：`go test ./internal/tasklog ./internal/harnessext` 全绿（tool 路径未改签名）。

## 2. HTTP 写面

- [x] 2.1 新建 `internal/harnessapi/task_write.go`：`TaskWriter` 窄接口、4 条路由、
      请求体/响应体、幂等键解析、错误映射；提取 `taskCardView` 供 `panelView` 与写路由共用。
      验证：`go test ./internal/harnessapi -run TestTaskWrite` 全绿。
- [x] 2.2 `Config.TaskWrites` 接线与 `GET /v1/capabilities` 的 `task.write` 能力位；
      `cmd/keel/serve.go` 注入同一个 `taskLog`。
      验证：`TestTaskWriteCapabilityAndUnwired` 断言未接线时 501（`not_wired`）+
      `task.write=false`，接线时为 true。
- [x] 2.3 `internal/accessgate/matrix.go` 声明 4 条路由：
      `task.write` + `session` 资源 + `path:id`。
      验证：`TestTaskWriteRoutesUseTaskWriteOnTheSession`（allow/deny + 资源提取）；
      本地 serve 启动日志 `route permission matrix verified rules=223 routes=223`。

## 3. 行为测试

- [x] 3.1 handler 测试（真实 `tasklog.Service` + 内存 kernel/projection）：
      合法 create/update/note/close；201/200 状态；卡形状与 `TaskPanelTree` 一致。
      验证：`TestTaskWriteLifecycleAndPanelReadBack`。
- [x] 3.2 幂等/重复：同一 `Idempotency-Key` 两次 create → 一张卡一条事件；
      同键不同 title → 409；update/note 重复 → 一条事件；close 重复 → 一条 closed。
      验证：`TestTaskWriteCreateIdempotency`、`TestTaskWriteUpdateCloseNoteIdempotency`。
- [x] 3.3 越权/租户隔离：`task.write` 缺失 → 403（accessgate 用例）；
      外租户/不存在会话 → 404；缺 `X-Tenant-ID` → 401。
      验证：`TestTaskWriteRoutesUseTaskWriteOnTheSession`、`TestTaskWriteTenantBoundary`。
- [x] 3.4 非法字段：坏 status / 空 title / 坏 taskId / update 无字段 / 空 note → 400；
      不存在 taskId/parent → 404；关闭后再 close → 200 且不新增事件；
      已关闭卡的 update/note → 409 且不新增事件。
      验证：`TestTaskWriteValidation`、`TestTaskWriteLifecycleAndPanelReadBack`（C1 段）。
- [x] 3.5 路由对照：未声明的写路径仍 404。
      验证：accessgate `CheckRoutes` 用例 + 本地 `POST /v1/tasks` → 404 `route not found`。

## 4. 读回与投影一致性

- [x] 4.1 写后 `GET /v1/sessions/{id}/task-panel` 立即含新卡/新事件；
      `GET /v1/sessions/{id}/tasks` 仍只读、形状不变。
      验证：`TestTaskWriteLifecycleAndPanelReadBack`（内存投影）+ 本地 curl 链
      （panel events = created/updated/note/closed，tasks read 返回同一卡）。

## 5. 真实链路验收

- [x] 5.1 本地启动 keel（临时 KEEL_HOME + SQLite mount，loopback 13757），真实 HTTP curl：
      create → update → note → close → task-panel 读回；记录状态码/卡字段/seq。
      验证：见 PR「Live evidence」；证据只含本地临时 id，不含任何凭据。
- [x] 5.2 客户端伪造 `task.created` 仍 400（事件白名单未放开）。
      验证：本地 `POST /v1/sessions/{id}/events` → 400
      `kind "task.created" is not accepted from clients; the edge whitelist is user.message`。

## 6. 门禁与文档

- [x] 6.1 `gofmt -l` 空；`go vet` 改动包空；`go test ./...` 全绿。
- [x] 6.2 `openspec validate keel-task-write-api --strict` 通过。
      `openspec validate --all --strict` 相对 `origin/main` 基线（58 passed / 47 failed）
      为 59 passed / 47 failed：本 change 零新增失败；47 条为 mainline 既有的
      「requirement >500 chars」warning，不在本 PR 范围。
- [x] 6.3 PR 描述含：路由契约、幂等语义、权限、能力位、curl 证据摘要、
      残余/待裁决项（actor 归属、attach/detach）。

## 7. 独立复核修复（2026-12-10）

- [x] 7.1 P1-1：`receipt.Deduped` 时 `Create/Update/Close` 读回 `projection.GetCard`
      （仅当投影已到达该事件 seq）作为响应，不再重放旧事件；投影缺失或落后时才 `project`
      修复；`applyCardChange` 与 PG/SQLite 的 `parent_task_id`/`updated_at` upsert 受
      `updated_seq` 保护。验证：新增 3 个 HTTP 回归（create 重放于 update/close/
      reparent 之后）+ PG/SQLite store 单测（parent 不回退、updated_at 不动）。
- [x] 7.2 P1-2：create/update 拒绝 `status:"closed"` → 400 并指向 `/close`；spec 新增
      requirement/scenario；测试覆盖两种入口与「不追加事件」。
- [x] 7.3 P2-1：keyed close 幂等优先（已关闭卡重复 close 200、不追加、不 409）写入 spec，
      测试用同一 key + 不同 reason 覆盖。
- [x] 7.4 P2-2：权限语义拆成「无 task.write → 403」/「已授权但会话 foreign/missing → 404」；
      新增真实 accessgate + harnessapi 组合测试。
- [x] 7.5 P2-3：HTTP parent 限制在路径会话（`ParentSessionID`），跨会话 parent → 404；
      spec/design/测试同步；子代理/fork 跨会话链接仍走工具面。
- [x] 7.6 P2-4：修正 `validateParent` 深度上限注释（64 层后按安全接受，不谎称 ErrTaskCycle）。
- [x] 7.7 P2-5：幂等键长度改为 UTF-8 字符计数；新增 128/129 CJK 用例。
- [x] 7.8 P2-6：HTTP 建卡 origin = `human`（`tasklog.OriginHuman`）；工具建卡仍 `tool`；
      panel 标签与 Go 测试同步。
- [x] 7.9 P2-7：站点 EN/ZH 文档补 4 条路由与 `task.write` capability；citations 已刷新。
- [x] 7.10 P2-8：design 的 `TaskWrites` 方法数改为实际的 4 个（Create/Update/Close/Note）。
- [x] 7.11 P2-9：测试注释 503→501；补同租户异会话 parent、header+body 同值、
      keyed close、CJK 键等覆盖。
- [x] 7.12 P2-10：commit→projection 崩溃窗口登记为 jixoai/keel#137（不在本 PR 发明第二套账本）。

## Workflow follow-up

- PR 合并后归档本 change：`openspec archive keel-task-write-api`（或等价流程），
  不在 PR 内提前 archive，避免评审期间丢失 proposal/tasks/specs 上下文。
- jixoai/keel#137：tasklog 投影修复窗口（commit 后、projection 前崩溃），留待后续 change。

# Proposal: keel-task-write-api

> 立项：jixoai/keel#54（omni-v2 `/tasks` 写面全 501 的上游缺口）。
> 目标：给「人对任务卡的动作」一条 owner/audit/accessgate 一致的 HTTP 写路径，
> 真值仍走 `tasklog.Service` 的 `Create/Update/Close/Note`，不另造账本。

## Why

Keel 今天只有**读**的任务卡面：`GET /v1/sessions/{id}/tasks`、`/task-panel`、
`/team-tasks`、`/files` 都是真值投影；但写入只存在于 run 内的 `tasks` 工具
（`keel.tasks` 的 8 个工具全部 `Internal`）。插件桥只认已发布工具，
`POST /v1/sessions/{id}/events` 的 `ClassEdge` 白名单只收 `user.message`，
`/v1/tasks*` 无 HTTP 写路由。结果是 omni-v2 能读卡、能把评论降级成
`user.message` 等模型下一轮改卡，却无法代表用户建卡/改值/关闭/写注记，
写面只能诚实 501（`E_KEEL_TASK_WRITE_UNSUPPORTED`）。

## What Changes

- 新增面向人的任务卡 HTTP 写面（route A，issue 推荐）：
  - `POST   /v1/sessions/{id}/tasks` → `tasklog.Create`（title/status/parentTaskId）
  - `PATCH  /v1/sessions/{id}/tasks/{taskId}` → `tasklog.Update`（title/status/parentTaskId）
  - `POST   /v1/sessions/{id}/tasks/{taskId}/close` → `tasklog.Close`（reason）
  - `POST   /v1/sessions/{id}/tasks/{taskId}/notes` → `tasklog.Note`（text）
- 归属由路径会话 + 认证租户推出；HTTP 的 parent 必须属于路径会话（同会话存在性 + 环检查），
  跨会话/跨租户/不存在 parent 一律 404；子代理/fork 的跨会话树链接仍走工具面。
- 权限使用已注册的 `task.write`（resource-scoped，Editor 关系，resource=session），
  与 `tasks` 工具面同键；无 `task.write` 为 403，已授权但外租户/不存在会话为 404。
- `status:"closed"` 只能经 `/close`：create/update 携带 closed 返回 400，关闭只写
  `task.closed`（带 reason/closedSeq）。
- 幂等：`Idempotency-Key` 头（或 body `requestId`，按 UTF-8 字符计数）映射到 tasklog 的
  `callID`；create 由 `(tenant, session, key)` 推导确定性卡 id，重复提交收敛同一事件键；
  同键不同内容由内核 `ErrKeyConflict` 收敛为 409；已关闭卡的重复 close 幂等优先（200，不追加）。
- 重放（`receipt.Deduped`）读回投影当前卡，不再 apply 旧事件；PG/SQLite 的
  `parent_task_id`/`updated_at` upsert 受 `updated_seq` 保护，旧事件不回退 parent。
- 响应回与 `task-panel` 同形的 `TaskPanelTree` 卡（create 201、update/close 200、
  note 201 + note 事件），不引入第二套投影；HTTP 建卡 origin 为 `human`。
- `GET /v1/capabilities` 新增 `task.write` 能力位；未接线时为 false。
- **不**放开 `ClassEdge` 白名单，**不**让客户端伪造 `task.*` 事件；插件桥/命令面保持现状。
- **不**新增 attach/detach 的 HTTP 写面（本次 issue 未要求，留在 run 内工具面）。

## Capabilities

### New Capabilities

- `task-write`: 面向人的任务卡写原语（HTTP 资源面、权限、幂等、错误语义、能力位、审计口径）。

### Modified Capabilities

（无：`task.panel` 读面与 `keel-harness-v2/task-log` 的账本语义不变；本 change 只加写入口。）

## Impact

- 代码：`internal/tasklog`（`CreateInput` 可选卡 id/父会话/origin + 确定性 id helper +
  重放读回）、`internal/harnessapi`（`task_write.go` + Config/Capabilities + 接线）、
  `internal/accessgate/matrix.go`（4 条路由声明）、`internal/store`（PG/SQLite parent/updated_at
  序列保护）。
- API：新增 4 个写路由；读路由形状不变。
- 数据：无 schema 变化；写仍是账本 `task.created/updated/closed/note` 事件 +
  `task_cards/task_events` 投影更新。
- 兼容：Alpha 零兼容；新增能力位与路由，不废弃旧路由。

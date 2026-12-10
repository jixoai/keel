# Design: keel-task-write-api

## Context

- 读面已冻结：`GET /v1/sessions/{id}/tasks`（composer `$` 组，`SessionTaskView`）、
  `GET .../task-panel`（`TaskPanelView`，卡/成员/祖先/附件/事件）、`.../team-tasks`。
- 写面今天只有 run 内 `tasks` 工具：`harnessext.TasksBackend` → `pluginpkg` Internal 工具 →
  `tasklog.Service`。run 外没有 scope，BFF 到不了；`/events` 只收 `ClassEdge`。
- `tasklog.Service` 的 `Create/Update/Close/Note` 已完成校验、账本提交（System lane）、
  投影更新与事件键约定；`kernel.Scope{TenantID, SessionID}` 是唯一归属。
- 权限键 `task.write` 已注册（resource-scoped，RelEditor，resource=session），
  工具面已用它；HTTP 面尚未使用。
- 路由权限矩阵 `internal/accessgate` 是 default-deny：新的 `/v1` 路由若不声明，
  启动期 `CheckRoutes` 失败、运行期 404。

## Goals / Non-Goals

**Goals**
- 一个复用 `tasklog.Service` 的人面写面：create/update/close/note。
- 与既有读投影同形返回卡，避免第二套投影。
- 幂等键收敛重复提交；重放不得把投影回滚到旧事件。
- 权限/租户边界与 `/input`、`/cancel` 同强度；parent 留在路径会话内。
- 部署可发现（capability `task.write`）。

**Non-Goals**
- attach/detach HTTP 写面（本次不改；run 内工具面保留）。
- 放开 `ClassEdge`、插件桥 Internal 工具、commands 面。
- 任务卡 actor 归属/独立 audit 行（事件即审计；账号身份不进 task payload）。
- 工具面 `tasks.update` 的 `status:"closed"` enum 收敛（本 PR 只在 HTTP 面拒绝；
  工具面另立 follow-up）。

## Decisions

### D1. 采用 route A，并把 Close/Note 做成显式子资源

`POST .../tasks` + `PATCH .../tasks/{taskId}` 覆盖 Create/Update；
`POST .../tasks/{taskId}/close` 与 `.../notes` 覆盖 `task.closed` / `task.note`。
不把 close/note 折叠进 PATCH：`task.closed` 带 reason、`task.note` 是事件而非卡字段，
折叠会把两种事件语义藏进一个「字段变更」请求里。替代方案（route B 的受限边缘通道）
被否决：它会把账本方言暴露给客户端，且需要新的 commit class。

### D2. 写 seam 是 harnessapi 自己的窄接口，实现仍是 `*tasklog.Service`

`harnessapi.Config.TaskWrites` 声明 `Create/Update/Close/Note` 四个方法；
`cmd/keel/serve.go` 注入同一个 `taskLog`（`*tasklog.Service`）。
不把 handler 直接绑到 `tasklog.API` 全接口，便于测试替身；不新增服务/进程。
parent 的「必须在本会话」由 `CreateInput/UpdateInput.ParentSessionID` 传入 service
校验，不额外增加读方法。

### D3. Create 的幂等靠确定性卡 id，而不是只靠 callID

`tasklog.Create` 的事件键是 `<taskId>:created:<callSuffix(callID)>`，而 taskId 由
`newID()` 每次新生成——只传 callID 的重复请求会生成两张卡。因此：

- `CreateInput` 增加可选 `TaskID`；`Create` 用它代替 `newID()`；
- HTTP 层在存在幂等键时用
  `uuid.NewSHA1(NameSpaceOID, "keel/task/idempotent/<tenant>/<session>/<key>")` 派生卡 id；
- `callID` 固定为 `http:<key>`（命名空间化，避免与模型 tool-call id 串键）。

重复请求命中内核 `KeyTask` 幂等空间：同内容返回同一 receipt（`Deduped`），不同内容返回
`ErrKeyConflict` → HTTP 409。未带幂等键时保持「每次调用是新事实」。
`Create`/`Update`/`Close` 在 `receipt.Deduped` 时 MUST 读回 `projection.GetCard` 作为响应，
不得重新 apply 旧事件；投影缺失或 `UpdatedSeq` 落后于该事件（commit 与投影之间的崩溃窗口）
才落回 `project` 修复。

### D4. 权限用 `task.write`，资源是会话

`internal/accessgate/matrix.go` 为 4 条路由声明
`ModeResourceKey, Key=task.write, ResourceType=session, ResourceParam=path:id`。
这要求 Editor 关系，与 `/input`、`/cancel`（`session.write` 也是 Editor）同强度，
但允许未来把任务写单独授予/收回。handler 不再重复鉴权（与 task-panel 读路由一致）；
租户边界由 handler 的 `requireSession` 判定（404），先于卡存在性检查。授权失败是 403，
已授权但会话 foreign/missing 是 404。

### D5. 响应复用 `TaskPanelTree`

把 `panelView` 里的 `toTree` 提取为包级 `taskCardView(card, member)`，写路由返回同一函数
转换的卡。note 返回 `{taskId, kind, seq, at, text}`（事件事实），因为 note 不改卡字段。
create 返回 201，update/close 返回 200；重复 create 仍返回 201（内核去重，客户端可用
`taskId` 判断同一卡）。HTTP 建卡的 `origin` 为 `human`（`tasklog.OriginHuman`）；
工具建卡仍是 `tool`。

### D6. parent 限制在路径会话，关闭只走 /close

- HTTP 写面的 `parentTaskId` 必须属于路径会话：handler 设置 `ParentSessionID`，
  service 在 `validateParent` 中把跨会话 parent 答成 `ErrTaskNotFound`（404，与不存在
  不可区分）。子代理/fork 的跨会话树链接仍由工具面 `LinkSubagent`/`ForkCard` 负责。
- HTTP 的 create/update 拒绝 `status:"closed"`（400，指向 `/close`）；关闭只写
  `task.closed` + 可选 reason + `closedSeq`，不允许用 `task.updated` 表达关闭。
  工具面的 closed enum 另立 follow-up，不在本 PR 扩散。
- `Close` 的「已关闭卡」幂等优先：返回 200 且不追加事件，即使幂等键相同而 reason 不同
  也不返回 409（历史已经承载关闭事实）。

### D7. 投影 upsert 的序列保护

`project` 只在 `event.Seq >= card.UpdatedSeq` 时应用变更；旧事件不改 parent/title/status，
也不推进 `updated_at`。SQL 层（PostgreSQL `internal/store/tasks.go` 与 SQLite
`internal/store/sqlite_backend.go`）的 `parent_task_id` 与 `updated_at` 同样受
`EXCLUDED.updated_seq >= task_cards.updated_seq` 保护。这样即使未来有代码重新投影旧
事件，投影也不会回退。

### D8. 错误映射

| 条件 | 状态 |
|---|---|
| 非 UUID taskId / 空 title / 闭集外 status / update 无字段 / task.note 空 text | 400 |
| create/update 的 `status:"closed"` | 400（指向 `/close`） |
| 无 `task.write`（gate 拒绝） | 403 |
| 已授权但会话不存在或外租户（`requireSession`） | 404 |
| taskId 不在路径会话；parent 不存在/跨会话/跨租户 | 404 |
| `validateParent` 环 | 400 |
| 同幂等键不同内容（`kernel.ErrKeyConflict`） | 409 |
| 已关闭卡 `Update`/`Note`（`tasklog.ErrCardClosed`） | 409 |
| seam 未接线 | 501（`not_wired`） |
| 其余后端错误 | 500（经 `logsafe.Redact`） |

### D9. 审计口径

写 = 账本事件；`task.created/updated/closed/note` 的 kind、taskId、seq、payload、时间
随事件持久化。不重复写 audit 表。若未来要「谁写的」，需要 task payload 增加 actor 字段，
属于产品裁决（见 Open Questions）。

## Risks / Trade-offs

- [确定性卡 id 让客户端可通过幂等键预计算卡 id] → id 不作为授权依据；所有写仍先过
  `task.write` + 会话归属，且 SHA1 只从服务端持有的 tenant/session 参与推导。
- [重复 create 返回 201 而非 200] → 与内核去重一致；客户端以响应 `taskId` 判定同一卡，
  不影响「一次事件」的账本事实。
- [parent 只能同会话] → 人面建卡不能直接挂到另一会话的卡；跨会话树链接仍由
  `LinkSubagent`/`ForkCard` 维护，任务树语义不受影响。
- [HTTP 拒绝 status="closed" 与工具面不一致] → 工具面的 closed enum 另立 follow-up；
  在收敛前，HTTP 面先保证关闭只产生 `task.closed`。
- [commit 与 projection 之间崩溃] → 账本是真值，下一次 rebuild/写修复投影；本 PR 不发明
  第二套账本。该窗口已登记为 jixoai/keel#137。

## Migration Plan

1. 服务端先上线：新路由 + capability 位；旧客户端无影响。
2. 客户端（omni-v2 BFF）按 `task.write` 能力位切换 501 分支。
3. 回滚：移除路由/接线即可；已写入的事件是合法账本事实，无需迁移。

## Open Questions

- 写事件是否要携带 actor（account/bot id）？需要扩展 `taskEventPayload` 与投影，
  涉及隐私与审计字段，另行立项。
- attach/detach 是否也开放 HTTP 写面？本 change 不做（issue 只列四种写原语）。

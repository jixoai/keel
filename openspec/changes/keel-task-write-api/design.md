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
- 幂等键收敛重复提交；权限/租户边界与 `/input`、`/cancel` 同强度。
- 部署可发现（capability `task.write`）。

**Non-Goals**
- attach/detach HTTP 写面（本次不改；run 内工具面保留）。
- 放开 `ClassEdge`、插件桥 Internal 工具、commands 面。
- 任务卡 actor 归属/独立 audit 行（事件即审计；账号身份不进 task payload）。
- 已关闭卡的更新策略变更（保持 `tasklog` 既有语义）。

## Decisions

### D1. 采用 route A，并把 Close/Note 做成显式子资源

`POST .../tasks` + `PATCH .../tasks/{taskId}` 覆盖 Create/Update；
`POST .../tasks/{taskId}/close` 与 `.../notes` 覆盖 `task.closed` / `task.note`。
不把 close/note 折叠进 PATCH：`task.closed` 带 reason、`task.note` 是事件而非卡字段，
折叠会把两种事件语义藏进一个「字段变更」请求里。替代方案（route B 的受限边缘通道）
被否决：它会把账本方言暴露给客户端，且需要新的 commit class。

### D2. 写 seam 是 harnessapi 自己的窄接口，实现仍是 `*tasklog.Service`

`harnessapi.Config.TaskWrites` 声明 `Create/Update/Close/Note/Show` 五个方法；
`cmd/keel/serve.go` 注入同一个 `taskLog`（`*tasklog.Service`）。
不把 handler 直接绑到 `tasklog.API` 全接口，便于测试替身；不新增服务/进程。

### D3. Create 的幂等靠确定性卡 id，而不是只靠 callID

`tasklog.Create` 的事件键是 `<taskId>:created:<callSuffix(callID)>`，而 taskId 由
`newID()` 每次新生成——只传 callID 的重复请求会生成两张卡。因此：

- `CreateInput` 增加可选 `TaskID`；`Create` 用它代替 `newID()`；
- HTTP 层在存在幂等键时用
  `uuid.NewSHA1(NameSpaceOID, "keel/task/idempotent/<tenant>/<session>/<key>")` 派生卡 id；
- `callID` 固定为 `http:<key>`（命名空间化，避免与模型 tool-call id 串键）。

重复请求命中内核 `KeyTask` 幂等空间：同内容返回同一 receipt（`Deduped`），不同内容返回
`ErrKeyConflict` → HTTP 409。未带幂等键时保持「每次调用是新事实」。

### D4. 权限用 `task.write`，资源是会话

`internal/accessgate/matrix.go` 为 4 条路由声明
`ModeResourceKey, Key=task.write, ResourceType=session, ResourceParam=path:id`。
这要求 Editor 关系，与 `/input`、`/cancel`（`session.write` 也是 Editor）同强度，
但允许未来把任务写单独授予/收回。handler 不再重复鉴权（与 task-panel 读路由一致）；
租户边界由 handler 的 `requireSession` 判定（404），先于卡存在性检查。

### D5. 响应复用 `TaskPanelTree`

把 `panelView` 里的 `toTree` 提取为包级 `taskCardView(card, member)`，写路由返回同一函数
转换的卡。note 返回 `{taskId, kind, seq, at, text}`（事件事实），因为 note 不改卡字段。
create 返回 201，update/close 返回 200；重复 create 仍返回 201（内核去重，客户端可用
`taskId` 判断同一卡）。

### D6. 错误映射

| 条件 | 状态 |
|---|---|
| 非 UUID taskId / 空 title / 闭集外 status / update 无字段 / task.note 空 text | 400 |
| 会话不存在或外租户（`requireSession`） | 404 |
| taskId / parentTaskId 在本租户不存在（含跨租户） | 404 |
| `validateParent` 环 | 400 |
| 同幂等键不同内容（`kernel.ErrKeyConflict`） | 409 |
| 已关闭卡 `Update`/`Note`（`tasklog.ErrCardClosed`） | 409 |
| seam 未接线 | 501（`not_wired`） |
| 其余后端错误 | 500（经 `logsafe.Redact`） |

### D7. 审计口径

写 = 账本事件；`task.created/updated/closed/note` 的 kind、taskId、seq、payload、时间
随事件持久化。不重复写 audit 表。若未来要「谁写的」，需要 task payload 增加 actor 字段，
属于产品裁决（见 Open Questions）。

## Risks / Trade-offs

- [确定性卡 id 让客户端可通过幂等键预计算卡 id] → id 不作为授权依据；所有写仍先过
  `task.write` + 会话归属，且 SHA1 只从服务端持有的 tenant/session 参与推导。
- [重复 create 返回 201 而非 200] → 与内核去重一致；客户端以响应 `taskId` 判定同一卡，
  不影响「一次事件」的账本事实。
- [update 可改 closed 卡] → `tasklog` 的 C1 契约已固定 closed 卡只读（`ErrCardClosed`）；
  HTTP 面映射为 409，与工具面一致，不在 handler 另立规则。
- [事件即审计没有 actor] → 与 issue 建议的「事件即审计」口径一致；actor 归属需 payload
  扩展，避免本 change 扩散。

## Migration Plan

1. 服务端先上线：新路由 + capability 位；旧客户端无影响。
2. 客户端（omni-v2 BFF）按 `task.write` 能力位切换 501 分支。
3. 回滚：移除路由/接线即可；已写入的事件是合法账本事实，无需迁移。

## Open Questions

- 写事件是否要携带 actor（account/bot id）？需要扩展 `taskEventPayload` 与投影，
  涉及隐私与审计字段，另行立项。
- attach/detach 是否也开放 HTTP 写面？本 change 不做（issue 只列四种写原语）。

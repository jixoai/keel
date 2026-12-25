# task-write Specification

## Purpose

面向人的任务卡写原语：让 UI/BFF 以认证租户与路径会话为归属，对任务卡执行
建卡、改值、关闭与注记，并把每次写落到既有 `tasklog` 账本（`task.created` /
`task.updated` / `task.closed` / `task.note`）。它是 run 外写入口，不是第二套任务状态。

## Requirements

### Requirement: 写路由复用单一任务账本

任务卡的 HTTP 写 MUST 通过 `tasklog.Service` 的 `Create/Update/Close/Note` 执行：
事件先进入所属会话账本，`task_cards` / `task_events` 只作为投影更新。
写路由 MUST NOT 直接写 `task_cards` / `task_events`，MUST NOT 引入第二套账本或第二套状态机。

归属 SHALL 由路径中的会话 id 与认证租户推出（`kernel.Scope{TenantID, SessionID}`）；
请求体 MUST NOT 指定租户或会话归属。

#### Scenario: 建卡立即进面板投影
- **WHEN** 认证客户端向 `POST /v1/sessions/{id}/tasks` 提交合法 `title`
- **THEN** 追加一条 `task.created` 事件，`GET /v1/sessions/{id}/task-panel` 立即包含该卡与该事件

#### Scenario: 不另造写路径
- **WHEN** 任意代码绕过账本直接写 `task_events` / `task_cards`
- **THEN** 一致性测试或代码审查判定失败（写原语只有 `tasklog.Service` 一条）

### Requirement: 建卡与改值路由

系统 MUST 提供 `POST /v1/sessions/{id}/tasks`（`tasklog.Create`）与
`PATCH /v1/sessions/{id}/tasks/{taskId}`（`tasklog.Update`）。
建卡请求体为 `title`（必填）、`status`（可选，缺省 `open`）、`parentTaskId`（可选），成功返回 201；
改值请求体至少含 `title`/`status`/`parentTaskId` 之一，成功返回 200。

#### Scenario: 改值与状态迁移
- **WHEN** `PATCH /v1/sessions/{id}/tasks/{taskId}` 携带 `status: "in_progress"`
- **THEN** 追加 `task.updated`，返回 200 与状态为 `in_progress` 的卡，历史仍可回看

### Requirement: 关闭与注记路由

系统 MUST 提供 `POST /v1/sessions/{id}/tasks/{taskId}/close`（`tasklog.Close`，可选 `reason`）
与 `POST /v1/sessions/{id}/tasks/{taskId}/notes`（`tasklog.Note`，必填 `text`）。
关闭成功返回 200 与已关闭卡；注记成功返回 201 与 note 事件事实。
已关闭卡 MUST 拒绝 `Update`/`Note`（`tasklog.ErrCardClosed`）并返回 409；`Close` 保持幂等。

#### Scenario: 注记与关闭
- **WHEN** 依次调用 `notes`（text）与 `close`（reason）
- **THEN** 追加 `task.note` 与 `task.closed`；`notes` 返回 201 的 note 事件，`close` 返回 200 的已关闭卡

#### Scenario: 关闭幂等
- **WHEN** 对已关闭的卡再次 `close`
- **THEN** 返回 200 与已关闭卡，MUST NOT 追加第二条 `task.closed`

#### Scenario: 已关闭卡只读
- **WHEN** 对已关闭的卡调用 `PATCH` 或 `notes`
- **THEN** 返回 409，账本不追加事件

### Requirement: 写请求校验

写路由 MUST 拒绝闭集外 `status`（如 `"archived"`）、空 `title`、非法 `taskId`、
无字段 `Update` 与空 `text`，返回 400 且不追加事件。
`taskId` 或 `parentTaskId` 不属于本路径会话（不存在、跨会话或跨租户）MUST 返回 404。

#### Scenario: 非法字段
- **WHEN** 请求携带闭集外的 `status`（如 `"archived"`）、空 `title`、非法 `taskId` 或空 `text`
- **THEN** 返回 400，MUST NOT 追加任何事件

#### Scenario: 不存在的卡或 parent
- **WHEN** `taskId` 或 `parentTaskId` 不存在、属于同一租户的另一会话、或属于外租户
- **THEN** 统一返回 404，不泄露卡是否存在或其会话

### Requirement: closed 只能经 /close

`POST /v1/sessions/{id}/tasks` 与 `PATCH /v1/sessions/{id}/tasks/{taskId}` MUST 拒绝
`status:"closed"` 并返回 400，错误提示 MUST 指向 `POST .../close`。
关闭 MUST 只产生 `task.closed`（携带可选 `reason` 与 `closedSeq`），
MUST NOT 用 `task.updated` 表达关闭。

#### Scenario: 用建卡/改值关闭被拒
- **WHEN** 建卡或 `PATCH` 的 body 携带 `status:"closed"`
- **THEN** 返回 400 且不追加事件；卡保持原状态

#### Scenario: 关闭走专用路由
- **WHEN** 客户端调用 `POST .../close`
- **THEN** 追加 `task.closed`，响应卡带 `closedSeq`，随后 `PATCH`/`notes` 返回 409

### Requirement: 卡响应形状与 parent 校验

`Create`/`Update`/`Close` 的成功响应 MUST 携带与 `GET /v1/sessions/{id}/task-panel`
同形的卡（`TaskPanelTree`：`taskId` / `parentTaskId` / `sessionId` / `title` / `status` /
`origin` / 各 seq / 时间），MUST NOT 返回第二套卡投影。`Note` 的响应 MUST 携带
`taskId` / `kind` / `seq` / `at` / `text` 的事件事实。

HTTP 建卡的 `origin` MUST 为 `human`；`tasks` 工具建卡保持 `tool`，初始卡/子代理/分叉的 origin 不变。

HTTP 的 `parentTaskId` MUST 属于路径会话；跨会话或不存在 MUST 返回 404（与不存在的卡不可区分）。
子代理与 fork 的跨会话树链接 MUST 仍由工具面的 `LinkSubagent` / `ForkCard` 负责，不经 HTTP 写面。

#### Scenario: 卡与面板同形
- **WHEN** 建卡成功
- **THEN** 响应卡字段与随后 `task-panel` 中的同一张卡一致（同 `taskId`、`title`、`status`、seq）

#### Scenario: 跨会话 parent 被拒
- **WHEN** `parentTaskId` 属于同一租户的另一会话
- **THEN** 返回 404（与不存在同答），不追加事件

#### Scenario: parent 环
- **WHEN** `Update` 把卡指向自己的后代
- **THEN** 返回 400，不追加事件

### Requirement: 权限与租户边界

写路由 MUST 要求 `task.write` 权限键，资源为该会话（`resource=session`，关系 `Editor`）；
该键与 `tasks` 工具面使用的键一致。缺少 `X-Tenant-ID` MUST 返回 401。

授权在 handler 之前执行：调用者没有 `task.write`（或不是该会话的 Editor）MUST 返回 **403**；
调用者通过授权但会话属于外租户或不存在 MUST 返回 **404**。404 判定 MUST 先于任何卡片存在性检查，
使调用者无法通过写路由探测他租户的卡。

#### Scenario: 无任务写权限
- **WHEN** 调用者持有 `session.write` 但没有 `task.write`（或不是该会话的 Editor）
- **THEN** 所有写路由返回 403，账本不追加事件

#### Scenario: 已授权但会话不存在
- **WHEN** 调用者有 `task.write`，但路径会话属于外租户或不存在
- **THEN** 返回 404；不返回任何卡或事件信息

### Requirement: 幂等与重复提交

写路由 MUST 接受 `Idempotency-Key` 请求头（或等价的 body `requestId`）作为幂等键；
两者同时出现且不一致 MUST 400。幂等键长度 MUST NOT 超过 128 个 UTF-8 字符（rune），
MUST NOT 按字节截断 CJK 键。

同一幂等键的重复提交 MUST 收敛到同一 task 事件键：`Create` MUST 以
`(tenant, session, idempotency key)` 推导确定性卡 id，使重复请求命中内核幂等空间而不新建卡；
`Update`/`Close`/`Note` MUST 以 taskId、事件种类与幂等键（`http:<key>` 命名空间）组成稳定事件键。
同一幂等键配不同内容 MUST 返回 409（内核 `ErrKeyConflict`），不得静默覆盖或丢弃新内容。
未提供幂等键的写是一次新事实（允许创建多张卡/多条事件）。

#### Scenario: 重复建卡
- **WHEN** 同一 `Idempotency-Key` + 同一请求体连续提交两次
- **THEN** 只产生一条 `task.created` 与一张卡；两次响应指向同一 `taskId`

#### Scenario: 键冲突
- **WHEN** 同一 `Idempotency-Key` 第二次提交不同的 `title`
- **THEN** 返回 409，账本与投影都不改变

#### Scenario: CJK 幂等键按字符计数
- **WHEN** 幂等键为 128 个 CJK 字符
- **THEN** 请求被接受；129 个字符返回 400（按 UTF-8 字符而非字节）

### Requirement: Close 幂等优先

对已关闭卡再次 close MUST 返回 200 且不追加事件；同一幂等键配不同 `reason` MUST NOT
返回 409（历史已经承载关闭事实）。未关闭卡的 close 仍受上面的幂等/键冲突规则约束。

#### Scenario: keyed close 幂等优先
- **WHEN** 对同一张已关闭卡用同一幂等键再次 close，且 reason 与首次不同
- **THEN** 返回 200 与已关闭卡，只保留一条 `task.closed`

### Requirement: 重放不得回滚投影

`receipt.Deduped` 的重复提交 MUST NOT 重新 apply 旧事件到投影；写响应 MUST 读回
`projection.GetCard` 的当前卡。更旧的事件 MUST NOT 改回 `title`/`status`/`parentTaskId`，
也 MUST NOT 推进 `updated_at`。只有投影缺失或投影 `updatedSeq` 落后于该事件（commit 与投影
之间的崩溃窗口）时才允许重新投影该事件作为修复，且 MUST NOT 新建第二张卡。

写路由 MUST 在按卡校验之前认证该会话的投影与账本一致（见 task-log「任务事件是账本投影」）；
投影落后时 MUST 先从账本重建该会话投影，再校验、再返回当前卡。该修复 MUST NOT 追加账本事件，
MUST NOT 更改卡的归属会话，也 MUST NOT 引入第二套投影。修复后若卡在账本中已被关闭，
`Update` / `Note` MUST 仍以 `ErrCardClosed` 拒绝（HTTP 409）。

#### Scenario: create 重放于 update 之后
- **WHEN** 卡已更新标题/状态后，用原幂等键重放 create
- **THEN** 响应与 task-panel 都保持更新后的标题/状态，`createdAt`/`updatedSeq` 不回退

#### Scenario: create 重放于 close 之后
- **WHEN** 卡已关闭后重放 create
- **THEN** 响应仍是 closed 卡（带原 `closedSeq`），不重新打开、不新增 `task.created`

#### Scenario: 重放于 reparent 之后
- **WHEN** 卡从 parent A 改挂到 parent B 后，重放携带 parent A 的 create 或旧 update
- **THEN** 响应与 task-panel 的 parent 都是 B，旧事件不把 parent 回退

#### Scenario: 崩溃窗口后的写响应
- **WHEN** 上一条 `task.updated` 已 commit 但未进投影，随后 `PATCH` 同一张卡
- **THEN** 写路由先重建投影再提交；响应与 task-panel 都含两条更新，账本与投影的 seq 逐条相等且无重复

#### Scenario: 崩溃窗口后的已关闭卡
- **WHEN** `task.closed` 已 commit 但未进投影，随后 `PATCH` 或 `notes` 同一张卡
- **THEN** 返回 409（`ErrCardClosed`），账本不追加事件

### Requirement: 能力位与审计口径

`GET /v1/capabilities` MUST 暴露 `task.write`：仅在部署接入了任务写 seam 时为 true，
未接入时为 false 且写路由返回 501（`not_wired`）。

每次写 MUST 以账本事件作为审计事实（kind、taskId、seq、payload 与提交时间随事件持久化）；
本 change MUST NOT 为同一写入重复写独立 audit 表行。

#### Scenario: 未接线部署
- **WHEN** 部署没有任务写 seam
- **THEN** capabilities 的 `task.write` 为 false，写路由返回 501，不产生半写

#### Scenario: 写即审计
- **WHEN** 一次写成功
- **THEN** 会话账本中可读到对应 `task.*` 事件与 seq；该事件即审计记录

### Requirement: 事件端点边界不变

`POST /v1/sessions/{id}/events` 的客户端可写种类 MUST 仍仅限 `ClassEdge` 白名单
（当前为 `user.message`）。本 change MUST NOT 把 `task.created/updated/closed/note`
加入客户端事件白名单，也 MUST NOT 允许插件桥调用 Internal 任务工具来替代本写面。

#### Scenario: 客户端伪造任务事件被拒
- **WHEN** 客户端向 `/v1/sessions/{id}/events` 提交 `task.created`
- **THEN** 仍返回 400（`kind "task.created" is not accepted from clients`）

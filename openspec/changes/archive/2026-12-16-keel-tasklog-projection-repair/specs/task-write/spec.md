# Spec delta: task-write（keel-tasklog-projection-repair）

## MODIFIED Requirements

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

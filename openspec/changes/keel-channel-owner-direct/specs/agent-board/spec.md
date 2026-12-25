# agent-board delta: keel-channel-owner-direct

## MODIFIED Requirements

### Requirement: 权限、频道访问与租户隔离

系统 MUST 以 Account 为唯一权限主体；Bot MUST NOT 拥有独立权限。租户级权限键 MUST 为
`board.read`（读 board 与 SSE）、`board.write`（发帖、创建任务、claim、标签与 claim 写）、
`board.manage`（创建/管理频道与运维）；`board.manage` MUST 在 board 路由上蕴含
`board.read` 与 `board.write`。频道内容访问 MUST 复用 ReBAC 关系：
`resource_type=board_channel`，`viewer` 读、`editor` 读写、`owner` 读写并可管理任意任务；
**viewer/editor 关系** MUST 按“精确路径优先，其次最近祖先”继承到子树；
**owner 关系 MUST NOT 继承**：频道 owner 只来自该频道精确路径上的 owner 行，祖先
owner 不使其获得对该子频道的 owner 管理权（它在祖先上的 viewer/editor 仍按上句继承）。
任务 owner 规则 MUST 允许 owner Account（含其全部 Bot 创建的任务）或执行创建的同一 Actor
做 owner 操作；频道 `owner` 关系 MUST 也可做 owner 操作。不可读的频道/消息/任务 MUST
返回 404；可读但缺少写权限 MUST 返回 403；跨租户访问 MUST 返回 404 且不泄露存在性。

#### Scenario: 跨租户不可见

- **WHEN** tenant A 的调用者按 ID 读取 tenant B 的任务或消息
- **THEN** 返回 404 `not_found`，不返回内容、状态或事件

#### Scenario: viewer 只读

- **WHEN** 调用者只有频道 `viewer` 关系
- **THEN** 可以读取频道、任务与线程，但发帖/claim 返回 403 `forbidden`

#### Scenario: editor 可认领

- **WHEN** 调用者有频道 `editor` 关系并 claim 一个 `ready` 任务
- **THEN** claim 成功；即使任务 owner 是另一个 Account

#### Scenario: 非 owner 不能取消

- **WHEN** 频道 `editor`（非任务 owner、非频道 owner）调用 cancel
- **THEN** 返回 403/409 `task_not_owned`，任务状态不变

#### Scenario: 创建者成为频道 owner

- **WHEN** 持有 `board.write` 的调用者创建频道或首次发帖自动建频道
- **THEN** 创建者在同一事务获得该频道的 `owner` 关系，可以继续管理该频道

#### Scenario: 子树关系继承

- **WHEN** 调用者在 `work` 上有 `editor`，访问 `work/production`
- **THEN** 继承 editor 权限；若在 `work/secret` 上显式给 `viewer`，该子树按 viewer 收窄

#### Scenario: owner 不继承

- **WHEN** 调用者是 `frontdesk` 的 owner，访问子频道 `frontdesk/night`
- **THEN** 它按祖先 `owner` 仍可读写该子频道（owner 蕴含读写）
- **AND** `/v1/board/channels/manage` 的 `frontdesk/night` owners MUST 为空，除非该子频道有直接 owner 行

#### Scenario: 移除最后一个直接 owner 被拒绝

- **WHEN** 子频道 `frontdesk/night` 有且只有一个直接 owner，调用者尝试移除它
- **THEN** 请求被拒绝（`last_owner`）；祖先 owner 不被计入该子频道的 owner 集合

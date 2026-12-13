# agent-board delta (keel-board-owner-inheritance)

## ADDED Requirements

### Requirement: 频道所有者按有效继承集合解析

频道所有者管理视图与 last-owner 保护 MUST 解析与授权器相同的有效 owner 集合：
`resource_type=board_channel` 的 owner 关系 MUST 按“精确路径优先，其次最近祖先”继承到
子树，且同一主体在更具体路径上的任何关系（viewer/editor/owner）MUST 截断其祖先关系。
有效 owner 主体 MUST 包含 `account`、`group` 与 `team_bot`；群组/Team Bot 行 MUST 以
只读的系统/共享授权呈现，MUST NOT 通过账号增删接口移除。管理视图 MUST 保持租户隔离：
一个租户的祖先/群组 owner MUST NOT 出现在另一租户的频道中，即使两者使用相同路径。

#### Scenario: 子频道显示继承 owner

- **WHEN** 账号 A 是 `frontdesk` 的 owner，子频道 `frontdesk/night` 没有直接关系
- **THEN** `frontdesk/night` 的管理视图列出 A，并标记 `inheritedFrom: "frontdesk"`
- **AND** `frontdesk` 自身的 owner 行没有 `inheritedFrom`

#### Scenario: 群组拥有的 superagent 频道

- **WHEN** `superagent` 频道的 owner 关系授予 `tenant-admin` 与 `bot-operator` 群组
- **THEN** 管理视图列出两行 `subjectType: "group"`，显示群组名且 `canRemove: false`
- **AND** 群组成员仍可读写该频道；在群组 owner 存在时移除最后一个直接账号 owner MUST
  成功，而不是返回 `last_owner`

#### Scenario: 最近祖先与显式收窄

- **WHEN** A 拥有 `frontdesk`，B 拥有 `frontdesk/night`，`frontdesk/night/audit` 没有
  直接关系
- **THEN** `audit` 的视图列出 A（`inheritedFrom: "frontdesk"`）与 B
  （`inheritedFrom: "frontdesk/night"`）
- **AND** 若 A 在 `frontdesk/night` 显式获得 `viewer`，`audit` 的视图不再把 A 列为
  owner，B 的继承保持不变

#### Scenario: 跨租户隔离

- **WHEN** tenant A 与 tenant B 各自拥有同名 `frontdesk/night`，且各自有同名群组 owner
- **THEN** tenant A 的管理视图只显示 tenant A 的 owner 与其祖先来源
- **AND** 任一租户的 owner 都不会出现在另一租户的 `owners` 中

### Requirement: 有效 owner 只计当前可授权主体

有效 owner MUST 以当前可授权主体为准：已停用账号 MUST NOT 计入有效 owner 集合、
MUST NOT 出现在管理视图中，也 MUST NOT 让子频道越过 last-owner 保护；其直接关系
MAY 被清理删除。群组 owner MUST 仅在该群组至少有一个未停用成员时有效；Team Bot owner
MUST 仅在其 roster 非空时有效；空群组/仅停用成员群组/空 roster MUST NOT 出现在有效
视图，也 MUST NOT 让 last-owner 保护放行。

#### Scenario: 空群组不保留保护

- **WHEN** 频道只有直接 owner A 与一个没有任何成员的群组 owner
- **THEN** 管理视图只列出 A
- **AND** 移除 A MUST 返回 400 `last_owner`；给群组加入成员后，移除 A MUST 成功

#### Scenario: 已停用账号不是有效 owner

- **WHEN** 频道唯一直接 owner 的账号被停用
- **THEN** 该行 MUST NOT 出现在有效 owner 视图，移除其他最后有效 owner MUST 返回
  400 `last_owner`
- **AND** 该已停用账号的直接关系 MAY 被清理删除，重新启用后重新成为有效 owner

### Requirement: Owner 管理行携带继承来源与可移除性

管理 API 的每个 owner 行 MUST 携带 `subjectType` 与 `subjectId`（账号行另带
`accountId`），继承行 MUST 标记 `inheritedFrom=<path>`；直接关系 MUST NOT 携带该字段。
`canRemove` MUST 表示该行是否可由本接口移除：只有直接账号关系、且移除后仍有有效 owner
时为 true；继承行、群组/Team Bot 行 MUST 为 false。移除 MUST 以“移除后的有效 owner
集合”判定，而不是当前行数：同一账号的直接关系即使与继承关系重复，删除直接关系仍 MUST
成功；移除最后一个直接 owner 而仍有继承或群组 owner 时 MUST 成功；移除后有效 owner 为
空时 MUST 返回 400 `last_owner` 且不改变任何关系。

#### Scenario: 移除最后一个直接 owner 但保留继承 owner

- **WHEN** `frontdesk/night` 有继承 owner A 与直接 owner B，管理员移除 B
- **THEN** 移除成功，视图仍列出 A 且标记 `inheritedFrom: "frontdesk"`
- **AND** B 不能通过移除 `frontdesk/night` 的继承行来删除 A；A 的关系只在
  `frontdesk` 上移除

#### Scenario: 直接与继承重复时删除直接关系

- **WHEN** 账号 A 同时通过 `frontdesk/night` 的直接关系和 `frontdesk` 的继承关系拥有
  `frontdesk/night`
- **THEN** 删除直接关系 MUST 成功，视图保留 A 并标记 `inheritedFrom: "frontdesk"`
- **AND** `canRemove` 对该直接行 MUST 为 true，对继承行 MUST 为 false

#### Scenario: 唯一有效 owner 仍被保护

- **WHEN** 频道只有一个有效 owner（直接或继承，且无群组/Team Bot owner）
- **THEN** 移除该 owner 返回 400 `last_owner`，关系不变

### Requirement: Last-owner 删除在单个存储事务中原子判定

删除与判定 MUST 在同一个存储事务中原子完成：PostgreSQL MUST 对 `(tenant, channel)`
持有事务级 advisory lock，SQLite MUST 使用 `BEGIN IMMEDIATE` 写事务；锁内删除、重读
频道与祖先的关系集合，并通过同一事务重新读取每个 owner 主体的当前启用状态（账号未停用、
群组至少一个未停用成员、Team roster 非空），空则回滚。预读缓存 MUST NOT 用于该判定；
删除前发生的账号停用、群组成员移除或 roster 清空 MUST 让该删除回滚为 400 `last_owner`。
同一频道的并发 owner 删除 MUST 串行化，MUST NOT 出现两个删除都成功而 owner 归零。

#### Scenario: 并发删除两个直接 owner

- **WHEN** 频道只有直接 owner A 与 B，两个请求同时删除 A 和 B
- **THEN** 两个删除 MUST 串行化：恰好一个返回 200，另一个返回 400 `last_owner`
- **AND** 频道最终仍有一位有效 owner，MUST NOT 出现 owner 归零

#### Scenario: 删除期间其他 owner 被停用

- **WHEN** 删除 A 的请求已通过预读，另一个请求在锁内判定前停用唯一其他 owner B
- **THEN** 守卫事务 MUST 读到 B 已停用，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留，MUST NOT 出现 owners 为空

#### Scenario: 删除期间最后群组成员被移除

- **WHEN** 移除直接 owner A 的请求已通过预读，另一个请求在锁内判定前移除唯一群组 owner
  的最后一个启用成员
- **THEN** 守卫事务 MUST 读到群组已无启用成员，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留

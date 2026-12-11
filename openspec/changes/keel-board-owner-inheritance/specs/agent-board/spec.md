# agent-board delta (keel-board-owner-inheritance)

## ADDED Requirements

### Requirement: 频道所有者管理使用有效继承集合

频道所有者管理视图与 last-owner 保护 MUST 解析与授权器相同的有效 owner 集合：
`resource_type=board_channel` 的 owner 关系 MUST 按“精确路径优先，其次最近祖先”继承到
子树，且同一账号在更具体路径上的任何关系（viewer/editor/owner）MUST 截断其祖先关系。
管理 API 的 `owners` 行 MUST 标出继承来源 `inheritedFrom=<path>`；直接关系 MUST NOT
携带该字段。只有直接 owner 关系可以在子频道移除；继承项 MUST 在持有它的父路径移除。

移除 owner MUST 以有效 owner 集合判定：当子频道仍有继承 owner 时，移除最后一个直接
owner MUST 成功；当频道恰好只有一位有效 owner 时 MUST 返回 400 `last_owner` 且不改变
任何关系。管理视图 MUST 保持租户隔离：一个租户的祖先 owner MUST NOT 出现在另一租户的
频道中，即使两者使用相同路径。

#### Scenario: 子频道显示继承 owner

- **WHEN** 账号 A 是 `frontdesk` 的 owner，子频道 `frontdesk/night` 没有直接关系
- **THEN** `frontdesk/night` 的管理视图列出 A，并标记 `inheritedFrom: "frontdesk"`
- **AND** `frontdesk` 自身的 owner 行没有 `inheritedFrom`

#### Scenario: 移除最后一个直接 owner 但保留继承 owner

- **WHEN** `frontdesk/night` 有继承 owner A 与直接 owner B，管理员移除 B
- **THEN** 移除成功，视图仍列出 A 且标记 `inheritedFrom: "frontdesk"`
- **AND** B 不能通过移除 `frontdesk/night` 的继承行来删除 A；A 的关系只在
  `frontdesk` 上移除

#### Scenario: 唯一有效 owner 仍被保护

- **WHEN** 频道只有一个有效 owner（直接或继承）
- **THEN** 移除该 owner 返回 400 `last_owner`，关系不变

#### Scenario: 最近祖先与显式收窄

- **WHEN** A 拥有 `frontdesk`，B 拥有 `frontdesk/night`，`frontdesk/night/audit` 没有
  直接关系
- **THEN** `audit` 的视图列出 A（`inheritedFrom: "frontdesk"`）与 B
  （`inheritedFrom: "frontdesk/night"`）
- **AND** 若 A 在 `frontdesk/night` 显式获得 `viewer`，`audit` 的视图不再把 A 列为
  owner，B 的继承保持不变

#### Scenario: 跨租户隔离

- **WHEN** tenant A 与 tenant B 各自拥有同名 `frontdesk/night`
- **THEN** tenant A 的管理视图只显示 tenant A 的 owner 与其祖先来源
- **AND** 任一租户的 owner 都不会出现在另一租户的 `owners` 中

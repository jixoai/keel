# agent-board delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Last-owner 删除在单个存储事务中原子判定

删除与判定 MUST 在同一个存储事务中原子完成：SQLite MUST 使用 `BEGIN IMMEDIATE` 写事务；锁内删除、重读频道与祖先的关系集合，并通过同一事务重新读取每个 owner 主体的当前启用状态（账号未停用、群组至少一个未停用成员、Team roster 非空），空则回滚。预读缓存 MUST NOT 用于该判定；删除前发生的账号停用、群组成员移除或 roster 清空 MUST 让该删除回滚为 400 `last_owner`。同一频道的并发 owner 删除 MUST 串行化，MUST NOT 出现两个删除都成功而 owner 归零。PostgreSQL 的 advisory lock 已随 issue #749 删除。

#### Scenario: 并发删除两个直接 owner

- **WHEN** 频道只有直接 owner A 与 B，两个请求同时删除 A 和 B
- **THEN** 两个删除 MUST 串行化：恰好一个返回 200，另一个返回 400 `last_owner`
- **AND** 频道最终仍有一位有效 owner，MUST NOT 出现 owner 归零

#### Scenario: 删除期间其他 owner 被停用

- **WHEN** 删除 A 的请求已通过预读，另一个请求在锁内判定前停用唯一其他 owner B
- **THEN** 守卫事务 MUST 读到 B 已停用，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留，MUST NOT 出现 owners 为空

#### Scenario: 删除期间最后群组成员被移除

- **WHEN** 移除直接 owner A 的请求已通过预读，另一个请求在锁内判定前移除唯一群组 owner 的最后一个启用成员
- **THEN** 守卫事务 MUST 读到群组已无启用成员，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留

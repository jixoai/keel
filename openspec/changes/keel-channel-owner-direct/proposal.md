# Proposal: keel-channel-owner-direct

## Why

Owner 在 #231 第 5 条明确：「频道 Owner 继承我不知道这是底层逻辑还是应用层优化，总之我觉得非常不自然……我也没说过要做这个。」核对来源：继承条款是 `keel-board-v1`（2026-11-28，归档 change）引入的 `agent-board` spec 文本，并非 Owner 要求。当前实现让子频道自动继承祖先 owner，管理面把继承行显示为 owner，last-owner guard 也按 effective 集合判定，导致「给子频道加 owner 后无法真正移除」的直觉错位。

## What Changes

- **回退为直接 owner 语义**：`resource_type=board_channel, resource_id=<exact path>` 上的 owner 关系是该频道唯一的 owner 来源；祖先 owner 不再被解析为该频道的 owner。
- **权限判定保持 authorizer 的既有继承**（viewer/editor 的「精确路径优先、其次最近祖先」不变）——本次只回退 **owner 管理面与 last-owner guard**，不动读写授权，避免把一次体验修正扩大成权限模型重写。
- **spec 同步**：`agent-board` 的继承要求改写为「读写关系按最近祖先继承；owner 关系不继承」，并新增 scenario。
- **管理面**：`/v1/board/channels/manage` 的 owners 只列直接行；`inheritedFrom`/`canRemove` 对 owner 不再产生继承行；删除 owner 按直接行数判定（最后一个直接 owner 不可移除）。
- **迁移**：无需数据迁移（不改存储）；`keel-board-owner-inheritance` 的 change 标记为 superseded，其证据保留。

## Impact

- `internal/boardintegration/{authorizer.go,channel_owners.go,channel_admin.go}`：owner 解析路径与 guard。
- `openspec/specs/agent-board/spec.md`：继承 requirement 收窄。
- 测试：`channel_owner_inheritance_*_test.go` 改为断言「祖先 owner 不出现在子频道 owners」，并保留 viewer/editor 继承用例。

## Non-goals

- 不改 `keel-board` 上游模块；不改读写继承；不删历史证据；不加新表。

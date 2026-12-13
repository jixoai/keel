# Tasks: keel-channel-owner-direct

## 1. Owner resolution

- [x] 1.1 `ChannelOwnerSet.resolve` 只解析 exact-path owner 行（祖先行仅用于 viewer/editor 授权，不产出 owner 条目）；`inheritedFrom` 对 owner 不再填充。
- [x] 1.2 `channel_admin` 的 remove re-evaluation 使用直接 owner 集合；最后一个直接 owner 的移除返回 `last_owner`（不再被祖先 owner 放行）。
- [x] 1.3 `authorizer.channelRelation` 保持读写继承不变（owner 的读写能力经由祖先 owner 行仍生效）。

## 2. Tests and evidence

- [x] 2.1 `channel_owner_inheritance_test.go` / `_pg_test.go` 改断言：祖先 owner 不出现在子频道 owners；viewer/editor 继承用例保留。
- [x] 2.2 新增 scenario 测试：直接 owner 可移除；移除唯一直接 owner 被拒；祖先 owner 不影响 guard。
- [ ] 2.3 记录 before/after：同一租户 `frontdesk` + `frontdesk/night` 的 manage owners 输出（JSON）。

## 3. Spec and bookkeeping

- [ ] 3.1 `openspec/specs/agent-board/spec.md` 收窄继承 requirement（archive 时合并）。
- [x] 3.2 `keel-board-owner-inheritance` 标记 superseded（保留证据，不删）。
- [ ] 3.3 独立复核 + CI；不 archive 前不关 #231/#203。

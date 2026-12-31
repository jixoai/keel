# harness-core delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 设备订阅表是持久事实

系统 MUST 在租户 schema 中持久化 Web Push 设备订阅，至少包含 tenant_id、account_id、device_id、platform、endpoint、p256dh、auth、user_agent、created_at、last_seen_at、disabled_at。SQLite（tenant schema v28）是唯一引擎（issue #749 删除了 PostgreSQL）且 MUST 保持同一语义，所有读写 MUST 带 tenant_id 谓词。

`(tenant_id, device_id)` MUST 是主键，`(tenant_id, endpoint)` MUST 唯一。同一 device 重复订阅 MUST 更新而非新增；同一 endpoint 换 device/账号 MUST 重绑到最新订阅者。

#### Scenario: 首次订阅与重复订阅

- **WHEN** 已认证账号提交 deviceId、platform、endpoint 与合法的 p256dh/auth
- **THEN** 系统创建一行活跃订阅并返回设备视图
- **AND** 同一账号用同一 deviceId 再次提交只更新该行，不产生第二行

#### Scenario: 同一 endpoint 换设备

- **WHEN** 同一租户内一个已存在的 endpoint 以新的 deviceId 重新订阅
- **THEN** 原行被重绑到新 deviceId，endpoint 仍只有一行

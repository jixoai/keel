# Spec Delta: blob-lifecycle（keel-bot-avatar-refs）

## MODIFIED Requirements

### Requirement: 身份图标 blob 的生命周期

Project logo 与 Bot image avatar 引用的 blob SHALL 纳入显式资源引用与既有 TTL 生命周期：

- `resource_blobs` SHALL 以 `(tenant_id, resource_type, resource_id)` 唯一行记录本租户
  身份文档引用的 `blob_id`（`resource_type` 为 `bot` 或 `project`），并对
  `blobs (tenant_id, blob_id)` 持有外键；身份文档写入 image `fileId` 时 MUST 在同一事务
  upsert 该行并清除该 blob 的 `expires_at`（活跃引用）。
- Project logo 被替换或清除、Project 被删除、Bot image avatar 被替换/清除/切换为
  非 image kind 或 Bot 被删除时，MUST 在同一事务删除（或改写）旧 `resource_blobs` 行；
  如果旧 blob 不再被本租户任何 `resource_blobs` 行或 Project logo/Bot avatar 文档引用，
  MUST 把旧 blob 的 `expires_at` 标记为当前时间，使既有 `ReleaseExpired` reaper 回收；
  如果仍有其他用户文档引用它，MUST NOT 标记过期（内容 dedupe 得到的共享 blob 不得
  因任一引用者替换而提前回收）。
- `ReleaseExpired` 的候选选择 MUST 排除仍被 `resource_blobs` 命名的 blob（即使保留策略
  已把 `expires_at` 标记为过去）；回收缩略图前 MUST 同样检查 `resource_blobs`，不得借
  父行回收仍被身份文档引用的共享 blob。
- 该切换 MUST 与身份文档写入在同一事务完成；PostgreSQL MUST 在写入引用、引用检查与
  过期标记前按稳定顺序锁定涉及的 blob 行，使并发 attach/detach/sweep/身份写与删除
  串行化；替换写锁后发现新 blob 已被并发回收时 MUST 回滚事务，MUST NOT 提交悬空身份
  引用。事件引用仍由既有 `ref_count` 保护，MUST NOT 新增并行 GC。
- PG `schema.sql` 与 SQLite tenant schema v30 MUST 建表并按已有 `projects.logo` /
  `bots.avatar` 回填本租户真实存在的 blob 引用。

#### Scenario: 替换 Project logo
- **WHEN** Project 的 logo 从 blob A 替换为 blob B
- **THEN** blob B 保持活跃，blob A 在无其他引用时被标记过期
- **AND** 运行既有 reaper 后 blob A 的 metadata/chunks 被回收，blob B 保留

#### Scenario: 删除或清除 Project logo
- **WHEN** 清除 Project logo（`{}`）或删除 Project
- **THEN** 原 logo blob 在无其他引用时被标记过期并被 reaper 回收

#### Scenario: 替换或清除 Bot avatar
- **WHEN** Bot image avatar 从 blob A 替换为 blob B、清空（`null`）或切换为 mascot
- **THEN** 旧 `resource_blobs` 行消失，blob A 在无其他引用时被标记过期并被 reaper 回收

#### Scenario: 删除 Bot 释放头像引用
- **WHEN** 删除带 image avatar 的 Bot
- **THEN** 该 Bot 的 `resource_blobs` 行消失，旧 blob 在无其他引用时可被 reaper 回收

#### Scenario: 激进保留 sweep 不回收活跃头像
- **WHEN** Bot image avatar 已 attach，随后保留策略把该 blob 的 `expires_at` 设为过去
  并运行 `ReleaseExpired`
- **THEN** 该 blob 未被回收，`resource_blobs` 行仍在

#### Scenario: 共享图标的引用保护
- **WHEN** 两个 Project 或 Bot（或 Project 与 Bot 共用）引用同一个 icon blob，其中一个
  替换、清除或删除引用
- **THEN** 该 blob MUST NOT 被标记过期或回收
- **AND** 最后一个引用被移除后它才进入可回收状态并被 reaper 回收

#### Scenario: 并发替换与 sweep
- **WHEN** 头像替换事务与 `ReleaseExpired` 并发运行
- **THEN** 替换持锁期间 sweep 不回收新头像；替换提交后旧 blob 被回收、新 blob 保留；
  若 sweep 先删除新 blob，则替换回滚，保留旧头像与旧引用

#### Scenario: 并发 Bot 删除与头像写
- **WHEN** `DeleteBot` 与头像写并发运行
- **THEN** 两者在 Bot 行锁上串行化；删除先提交时写入失败且不留 `resource_blobs` 行，
  写入先提交时删除释放新头像引用，不提前回收仍被写入使用的 blob

# blob-lifecycle delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 身份引用并发串行化

身份写 MUST 与身份文档在同一事务更新引用；SQLite 是唯一引擎（issue #749），每个租户文件的 `BEGIN IMMEDIATE` 事务在写引用、引用检查与过期标记前锁定涉及的 blob 行。首次 attach 或替换时若新 blob 已被并发 sweep 删除（写入影响 0 行），MUST 回滚整个身份写，MUST NOT 提交悬空引用。

#### Scenario: 首次 attach 与 sweep 并发
- **WHEN** HTTP 校验通过后、写事务提交前，sweep 删除了新 avatar blob
- **THEN** 身份写回滚，Bot/Project 行与引用 MUST NOT 落库，HTTP 返回 `blob_not_found` 冲突

#### Scenario: 替换与 sweep 并发
- **WHEN** avatar 替换事务与 `ReleaseExpired` 并发
- **THEN** 替换持锁期间 sweep 不回收新头像；替换提交后旧 blob 可回收、新 blob 保留
- **AND** sweep 先删除新 blob 时替换回滚，保留旧头像与旧引用

#### Scenario: Bot 删除与头像写并发
- **WHEN** `DeleteBot` 与头像写并发
- **THEN** 两者在 Bot 行锁上串行化；删除先提交时写入失败且不留 `resource_blobs` 行
- **AND** 写入先提交时删除释放新头像引用，不提前回收仍被写入使用的 blob

### Requirement: 身份引用 schema 与迁移

SQLite tenant schema v30 MUST 创建 `resource_blobs`（唯一资源行、`blob_id` 外键、`(tenant_id, blob_id)` 索引）并按已有 `projects.logo`/`bots.avatar` 回填本租户真实存在的 blob；悬空 `fileId` MUST NOT 生成引用行。PostgreSQL 的 `schema.sql` 已随 #749 删除。`resource_type/resource_id` 不设 bots/projects 外键，删除身份行的同一事务 MUST 删除引用。

#### Scenario: schema 升级
- **WHEN** 既有租户升级到 v30
- **THEN** 有效 logo/avatar 获得 `resource_blobs` 行，悬空 fileId 被跳过，身份行保持不变

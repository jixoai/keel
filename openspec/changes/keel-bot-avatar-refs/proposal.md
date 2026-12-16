# Proposal: keel-bot-avatar-refs

> 立项：2026-12-16 · Issue: [jixoai/keel#139](https://github.com/jixoai/keel/issues/139)
> 基线：`origin/main` @ `75216b2b` · 分支 `task/keel-139-avatar-refs`
> 相关：`keel-icon-blob-lifecycle`（#326，既有 `expires_at` 生命周期）、`keel-bot-delete`（#415，Bot 硬删除）

## Why

Bot image avatar 与 Project logo 的 `fileId` 由身份行持有，不是事件；因此事件驱动的
`blob_refs`/`ref_count` 不会为它们增加引用。既有 #326 在 attach 时清除 `expires_at`、
detach 时扫描身份文档并设置 `expires_at=now()`，但没有把身份资源作为显式引用交给
`ReleaseExpired`：当保留策略在 attach 之后把上传标记过期（或未来更激进的 sweep 忽略
文档扫描）时，活跃 Bot 头像仍可能被回收。替换/清除头像释放旧 blob 的路径也必须与并发
sweep/删除串行化，不能留下悬空引用或提前回收。

## What Changes

- 选中 **option 1（显式资源引用表）并保留既有 TTL 可回收性**：
  - 新表 `resource_blobs`（PG `schema.sql`；SQLite tenant schema v30）以
    `(tenant_id, resource_type, resource_id)` 唯一记录一个身份资源（`bot` / `project`）
    的 `blob_id`，对 `blobs` 有复合外键与 `(tenant_id, blob_id)` 索引；PG 与 SQLite v30
    按现有 `projects.logo` / `bots.avatar` 回填（仅本租户真实存在的 blob）。
  - `syncIdentityResourceBlob` 在身份文档写事务内同步引用并保留/释放 blob：
    `POST/PATCH/DELETE /v1/bots/{id}`、Project create/update/delete；替换/清除/切换
    non-image/删除删除旧引用，旧 blob 无其他引用时设置 `expires_at=now()`。
  - `ReleaseExpired` 的 PG/SQLite 候选选择（含 SQLite 写事务内重验）与缩略图回收检查
    `NOT EXISTS resource_blobs`；即使保留策略事后标记过期也不回收活跃头像/logo。
  - PostgreSQL 锁按 blob UUID 排序；替换写锁后发现新 blob 已被并发回收时回滚事务（
    `ErrNoBlob`），不提交悬空头像引用。
- 文档：`docs/BLOB-LIFECYCLE.md` 记录选型与候选谓词；`docs/SQLITE.md` 记录 v30 表。
- OpenSpec：本 change 的 `blob-lifecycle` delta 修订身份图标生命周期要求。
- 无 wire-contract 变化：`bots.avatar` 仍是 `{kind:"image", fileId}` / `{kind:"mascot"}`。

## Capabilities

### Modified Capabilities

- `blob-lifecycle`：身份资源引用 `resource_blobs`、sweep 排除、替换/清除/删除释放、
  并发串行化与迁移回填。

## Impact

- Schema：`internal/store/schema.sql`（`resource_blobs`）、
  `internal/store/sqliteadapter/schema.go`（tenant schema v30）。
- Store：`internal/store/identity_blob_lifecycle.go`、`blob_lifecycle.go`、
  `sqlite_blobs.go`、`projects.go`、`bots.go`、`bot_grants.go`、
  `sqlite_identity.go`、`sqlite_bot_grants.go`、`ready.go`、`rls.go`。
- Tests：`internal/store/resource_blob_lifecycle_{sqlite,pg}_test.go`、
  `internal/store/sqliteadapter/schema_v30_test.go`、
  `internal/harnessapi/bot_avatar_resource_blob_sqlite_test.go`。
- Docs：`docs/BLOB-LIFECYCLE.md`、`docs/SQLITE.md`。

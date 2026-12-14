# Proposal: keel-icon-blob-lifecycle

> 跟进：#326（PR #323 A 轴复核 follow-up）。

## Why

Project logo 与 Bot image avatar 的 blob 只被身份文档里的 `fileId` 引用：

- `projects.logo` / `bots.avatar` 替换或清除（以及删除 Project）时，旧 blob 的
  `expires_at` 仍为 NULL，`ref_count` 又只由事件维护，因此旧 blob 永久留在租户存储里。
- `project.manage` 写 logo 前通过 `BlobMetaOf` 区分「不存在/跨租户」「未完成上传」
  「非 raster/SVG」并返回三段不同错误文案，端点因此成为其他租户 blob 状态的探测口；
  Bot avatar 校验有同样的区分。

## What Changes

- 身份图标 blob 复用现有 `blobs.expires_at` 与 TTL reaper，不新增 GC、不新增表：
  - `projects.logo` / `bots.avatar` 写入新 image `fileId` 时（create/update）清除该
    blob 的 `expires_at`（retain）；
  - 替换、清除、切换非图片 avatar、删除 Project 时，在同一个身份写入事务里，若没有任何
    其他 Project logo / Bot avatar 再引用旧 blob，则把旧 blob 的 `expires_at` 设为当前
    时间（release），由现有 `ReleaseExpired` reaper 回收；仍被其他身份文档引用则保持
    active，避免 dedupe/共享 blob 被提前回收。
  - 事件引用仍由既有 `ref_count` 保护；reaper 未变。
- 统一图标引用的 blob 拒绝文案：Project logo 与 Bot image avatar 对
  「不存在/跨租户」「未完成」「非 raster/SVG」返回同一 field code + 同一 message，
  且拒绝不写身份行；SVG 仍被拒绝，写入路径仍只接受 raster MIME。
- 不新增 schema/迁移，不改成功响应形状，不改路由权限键，不改前端。

## Capabilities

### Modified Capabilities

- `blob-lifecycle`: 身份图标（项目 logo、Bot 图片头像）引用纳入 blob 生命周期；
- `icon-image-storage`（引用性约束，不改其既有语义）：拒绝文案不再区分 blob 状态。

## Impact

- `internal/store/identity_blob_lifecycle.go`（新）：身份图标 blob retain/release 与引用检查。
- `internal/store/projects.go`、`internal/store/bots.go`、`internal/store/sqlite_identity.go`、
  `internal/store/bot_grants.go`、`internal/store/sqlite_bot_grants.go`：在身份写入事务内接入。
- `internal/harnessapi/projects.go`、`internal/harnessapi/bots.go`：统一拒绝文案。
- 新测试文件覆盖替换/清除/删除回收、共享 blob 保护、统一拒绝无副作用、SVG/raster 拒绝。
- 不改：schema/迁移、`projects_sqlite_test.go`、前端与 fixtures。

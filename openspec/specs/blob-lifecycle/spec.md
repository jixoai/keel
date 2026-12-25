# blob-lifecycle Specification

## Purpose

Keel 的 blob 生命周期：事件到 blob 的引用计数、TTL/孤儿回收、缩略图异步生成与去重、共享 blob 保护，以及删除/失败路径不产生悬空引用或跨租户回收。

## Requirements

### Requirement: 引用计数由事件维护

blob 的 `ref_count` SHALL 由引用它的事件（user/assistant/tool.result 中的 blobId）
维护；同一 `(blob, session, eventSeq)` 只计一次。

#### Scenario: 重复引用
- **WHEN** 同一事件被重放处理两次
- **THEN** `ref_count` 只增加一次

### Requirement: TTL 回收

无引用且过期的 blob SHALL 被周期性回收：先删 metadata，再删 chunks/CAS 文件；
回收 MUST 幂等，MUST NOT 删除仍被引用或上传未完成的对象。

#### Scenario: 孤儿清理
- **WHEN** blob `ref_count=0` 且 `expires_at < now()`
- **THEN** 其 chunks 与 CAS 文件被删除，重复回收不报错

### Requirement: 缩略图

系统 SHALL 为图片异步生成最长边 320px 的缩略图；原图保持不变；生成失败
MUST NOT 阻断上传与对话。

#### Scenario: 大图
- **WHEN** 上传 4000px 原图
- **THEN** 原图可下载，缩略图在后台生成并可单独获取

### Requirement: 续传边界正确

base64 续传 SHALL 在任意 4 的倍数 offset 上与全量编码的后缀逐字节一致；
fuzz 测试 MUST 覆盖 0、3 的倍数边界、chunk 边界与文件末尾。

#### Scenario: 随机 offset
- **WHEN** 随机选择 1000 个 4 的倍数 offset
- **THEN** 续传结果与全量 base64 的后缀完全一致

### Requirement: 身份图标 blob 的生命周期

Project logo 与 Bot image avatar 的 blob MUST 由 `resource_blobs` 显式引用并纳入既有 TTL 生命周期；
事件引用仍由 `ref_count` 保护，MUST NOT 引入并行 GC。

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

#### Scenario: 共享图标的引用保护
- **WHEN** 两个 Project 或 Bot（或 Project 与 Bot 共用）引用同一个 icon blob，其中一个引用被移除
- **THEN** 该 blob MUST NOT 被标记过期或回收
- **AND** 最后一个引用被移除后它才进入可回收状态并被 reaper 回收

### Requirement: 图标 blob 拒绝文案不可探测 blob 状态

Project logo 与 Bot image avatar 的写入校验，对「不存在 / 不属于本租户」「上传未完成」
「非 raster 图片 / SVG」MUST 返回相同的 field-level 400 响应（同 field、同 code、同
message），MUST NOT 通过文案区分这些状态，且拒绝 MUST NOT 写身份文档。
SVG 与其他非 raster MIME 仍 MUST 被拒绝；raster 图片（png/jpeg/webp/gif）仍 MUST 接受。

#### Scenario: 不可区分的拒绝
- **WHEN** Project logo 或 Bot image avatar 分别指向未知 id、其他租户的 blob、未完成上传、
  `image/svg+xml` 或 `text/plain` blob
- **THEN** 每类请求返回同一个 400 field 错误（字段名与 message 一致）
- **AND** 不创建/修改 Project 或 Bot 行

#### Scenario: raster 仍通过、SVG 仍被拒
- **WHEN** 写入指向本租户完整 `image/png` blob 的 logo/avatar
- **THEN** 写入成功
- **AND** 指向 `image/svg+xml` 的写入仍返回 400

### Requirement: 身份资源引用写入与清除

身份文档写入 image `fileId` 时 MUST 在同一事务 upsert `resource_blobs`（每个
`(tenant_id, resource_type, resource_id)` 一行）并清除该 blob 的 `expires_at`。替换、清除、
切换为非 image kind 或删除身份行时 MUST 在同一事务删除或改写旧引用。

#### Scenario: 首次 attach Bot avatar
- **WHEN** Bot 从无 avatar 写入 `{kind:"image",fileId}`
- **THEN** 同一事务写入 Bot 行、`resource_blobs` 行并清除该 blob 的过期标记

#### Scenario: 清除头像
- **WHEN** Bot image avatar 被清空（`null`）或切换为 mascot
- **THEN** 该 Bot 的 `resource_blobs` 行消失，旧 blob 进入无引用状态

### Requirement: 身份图标替换与删除后的可回收性

替换/清除 Project logo、删除 Project、替换/清除/切非 image Bot avatar 或删除 Bot 时，旧 blob
若不再被本租户任何 `resource_blobs` 行或身份文档引用，MUST 标记 `expires_at=now()`；仍有其他
引用则 MUST NOT 标记。共享 blob 只在最后一个引用消失后进入可回收状态。

#### Scenario: 替换头像
- **WHEN** Bot avatar 从 blob A 替换为 blob B
- **THEN** 引用行改指 B，A 在无其他引用时被标记过期并被 reaper 回收

#### Scenario: 删除 Bot 或 Project
- **WHEN** 删除带 image avatar 的 Bot 或带 logo 的 Project
- **THEN** 该资源的 `resource_blobs` 行消失，旧 blob 在无其他引用时可被 reaper 回收

#### Scenario: 共享图标
- **WHEN** Project logo 与 Bot avatar 引用同一 blob，其中一个引用被移除
- **THEN** 该 blob MUST NOT 被标记过期或回收
- **AND** 最后一个引用被移除后它才进入可回收状态

### Requirement: 保留 sweep 不回收身份引用 blob

`ReleaseExpired` 的候选选择 MUST 排除仍被 `resource_blobs` 命名的 blob，即使 `expires_at` 已过期；
回收缩略图前 MUST 同样检查 `resource_blobs`。该保护 MUST NOT 依赖身份文档 JSON 扫描；删除引用行
后才可回收。

#### Scenario: 激进保留 sweep 不回收活跃头像
- **WHEN** avatar 已 attach，随后保留策略把 blob 的 `expires_at` 设为过去并运行 `ReleaseExpired`
- **THEN** 该 blob 未被回收，`resource_blobs` 行仍在

#### Scenario: 缩略图去重命中身份 blob
- **WHEN** 一个可回收父行的 `thumb_blob_id` 指向仍被 Bot avatar/Project logo 引用的 blob
- **THEN** 父行可回收，但该共享 blob MUST 保留

### Requirement: 身份引用并发串行化

身份写 MUST 与身份文档在同一事务更新引用；PostgreSQL MUST 在写引用、引用检查与过期标记前按稳定
顺序锁定涉及的 blob 行。首次 attach 或替换时若新 blob 已被并发 sweep 删除（写入影响 0 行），
MUST 回滚整个身份写，MUST NOT 提交悬空引用。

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

PG `schema.sql` 与 SQLite tenant schema v30 MUST 创建 `resource_blobs`（唯一资源行、`blob_id`
外键、`(tenant_id, blob_id)` 索引）并按已有 `projects.logo`/`bots.avatar` 回填本租户真实存在的
blob；悬空 `fileId` MUST NOT 生成引用行。`resource_type/resource_id` 不设 bots/projects 外键，
删除身份行的同一事务 MUST 删除引用。

#### Scenario: schema 升级
- **WHEN** 既有租户升级到 v30 或重新应用 PG schema
- **THEN** 有效 logo/avatar 获得 `resource_blobs` 行，悬空 fileId 被跳过，身份行保持不变

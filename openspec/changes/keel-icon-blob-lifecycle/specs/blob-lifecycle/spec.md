# Spec delta: blob-lifecycle（keel-icon-blob-lifecycle）

## ADDED Requirements

### Requirement: 身份图标 blob 的生命周期

Project logo 与 Bot image avatar 引用的 blob SHALL 纳入现有 TTL 生命周期：

- 身份文档写入一个 image `fileId` 时，MUST 清除该 blob 的 `expires_at`（活跃引用）。
- Project logo 被替换或清除、Project 被删除、Bot image avatar 被替换/清除/切换为
  非 image kind 时，如果旧 blob 不再被本租户任何 Project logo 或 Bot avatar 引用，
  MUST 把旧 blob 的 `expires_at` 标记为当前时间，使既有 `ReleaseExpired` reaper 回收；
  如果仍有其他用户文档引用它，MUST NOT 标记过期（内容 dedupe 得到的共享 blob 不得
  因任一引用者替换而提前回收）。
- 该切换 MUST 与身份文档写入在同一事务完成；PostgreSQL MUST 在引用检查/过期标记前
  按稳定顺序锁定涉及的 blob 行，使并发 attach/detach 与并发 last-detach 串行化。
  事件引用仍由既有 `ref_count` 保护，MUST NOT 新增并行 GC 或新表。

#### Scenario: 替换 Project logo
- **WHEN** Project 的 logo 从 blob A 替换为 blob B
- **THEN** blob B 保持活跃，blob A 在无其他引用时被标记过期
- **AND** 运行既有 reaper 后 blob A 的 metadata/chunks 被回收，blob B 保留

#### Scenario: 删除或清除 Project logo
- **WHEN** 清除 Project logo（`{}`）或删除 Project
- **THEN** 原 logo blob 在无其他引用时被标记过期并被 reaper 回收

#### Scenario: 替换或清除 Bot avatar
- **WHEN** Bot image avatar 从 blob A 替换为 blob B、清空（`null`）或切换为 mascot
- **THEN** blob A 在无其他引用时被标记过期并被 reaper 回收

#### Scenario: 共享图标的引用保护
- **WHEN** 两个 Project 或 Bot 引用同一个 icon blob，其中一个替换或清除引用
- **THEN** 该 blob MUST NOT 被标记过期或回收
- **AND** 最后一个引用被移除后它才进入可回收状态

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

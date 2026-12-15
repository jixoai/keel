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

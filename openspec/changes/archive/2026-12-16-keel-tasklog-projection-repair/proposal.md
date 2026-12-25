# Proposal: keel-tasklog-projection-repair

> 立项：2026-12-16 · Issue: [jixoai/keel#137](https://github.com/jixoai/keel/issues/137)
> 基线：`origin/main` @ `2878dc0e` · 前情：issue #54 / PR #135（HTTP 任务写面）

## Why

任务写的顺序是「先 commit 账本，再写投影」。两者之间进程被杀时，账本已有事实、投影停在
上一版：

- 卡行还是旧标题/旧状态，事件流缺一条已提交的 `task.*`；
- 写响应是「投影卡」，所以下一次写会把旧卡当作当前状态校验（已关闭的卡还能被 update）；
- 面板读只经 `requireCard` 的 not-found 兜底，卡存在但投影落后时不修复，旧值可以一直显示；
- 旧实现只对「这一条事件」在重放时补投影（`replayCard` 落空再 `project`），更早的洞没人补；
  且 `InsertEvent` 与 `UpsertCard` 是两次写，卡行可能落后于自己的事件行——这种状态用
  「投影 seq 是否落后」根本看不见。

约束（issue 原文）：修复必须仍是「从既有账本重建投影」，不得引入第二账本/第二事件存储，
不得新增写路径。

## What Changes

1. **新鲜度探测**：会话级比较「账本里最新 `task.*` 的 seq」与「投影自己最新的 seq」。
   两侧都是索引查询（账本侧 `events_task_seq` 部分索引，投影侧 `task_events` 主键），
   `ProjectedSeq < LedgerSeq` 即落后。
2. **同一把门禁**：`ensureProjectionFresh` 在以下位置运行——`requireCard`（所有按卡校验的
   写与 `Resolve`）、`EnsureCard`、`Panel` 读、以及 `project` 在应用新事件**之前**。
   落后即 `RebuildSession`（`ReplaceSession`：只替换该会话的行，一个事务，幂等）。
3. **写路径原子化**：新增 `Projection.ApplyEvent` / `Store.ApplyTaskProjection`：事件行与
   卡行同一事务落库。于是崩溃只剩「两行都没写」这一种状态，正好被上面的 seq 探测看见；
   「事件在、卡旧」这种探测盲区从结构上消失。
4. **写前门禁而非写后**：写路径在 commit 前经 `requireCard` 认证投影，commit 后经
   `project` 的 `beforeSeq=event.Seq` 认证「新事件以下」的连续性。后面的写不会把前面的洞
   掩埋（否则 head 追平、洞永远不可见）。
5. **无第二账本**：探测只读既有 `events` 与 `task_events`；修复只写 `task_cards` /
   `task_events`。旧 `UpsertCard` 从 `tasklog.Projection` 接口移除，`InsertEvent` 仅留给
   测试夹具造「账本外的投影行」。
6. **审计读数**：`Service.VerifyProjection` 返回 `ProjectionHealth`（两侧 seq、是否重建、
   重建行数），供运维与测试取证；生产分支只看 `Rebuilt`。

## Impact

- 代码：`internal/kernel`（Reader/LogStore + 三种后端）、`internal/store`（PG/SQLite 探测与
  原子 apply、PG schema、SQLite tenant v29）、`internal/tasklog`（门禁、原子 apply、面板/
  `requireCard`/`EnsureCard`）、`cmd/keel/serve.go`（无改动）、测试夹具 6 处。
- 契约：task-log「任务事件是账本投影」增加修复语义；task-write「重放不得回滚投影」增加
  「写前认证 + 写后读回修复后的卡」。
- 延迟：读/写门禁各多两次会话级索引 `MAX`（无扫描、无写）；只有落后时才付一次会话重建
  （`replayChunk=500` 分页读账本 + 单事务替换该会话投影）。稳态写路径的 commit + apply 与
  改动前同为一次账本事务 + 一次投影事务。
- 兼容：Alpha 零兼容，不保留旧的两步投影写；SQLite 租户 schema v29 为纯增量索引。

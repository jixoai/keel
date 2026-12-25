# Design: keel-tasklog-projection-repair

> Issue [jixoai/keel#137](https://github.com/jixoai/keel/issues/137) · 2026-12-16

## 1. 探测：两个 head，不引入任何新状态

```
ledgerSeq  = MAX(seq) FROM events  WHERE tenant, session AND kind IN (六类 task.*)
             [AND seq < beforeSeq]
projectedSeq = MAX(seq) FROM task_events WHERE tenant, session
```

- 投影行只可能由「刚 commit 的事件」写入（`ApplyEvent`/`ReplaceSession`），所以
  `projectedSeq <= ledgerSeq`，且 `projectedSeq < ledgerSeq` 就是「有一次 commit 没进投影」。
- 两侧都能走索引：账本侧用 `events_task_seq`（PG `schema.sql`；SQLite tenant v29），
  投影侧是 `task_events` 主键 `(tenant_id, session_id, seq)`。没有扫描、没有锁、没有计数器。
- 没有「投影水位表」之类的第二状态：水位本身也会在 commit 与水位写之间丢，最终只能回到
  账本。直接问账本就是唯一自洽的答案。

## 2. 运行位置：读/写门禁，且写路径在 commit **前**认证

| 位置 | 目的 | 成本 |
|---|---|---|
| `requireCard`（Update/Close/Note/Attach/Detach/Resolve/Fork 的门） | 卡校验必须基于账本已确认的状态 | 2 次索引 MAX |
| `EnsureCard` | 崩溃过的初始卡不能被再 `task.created` 一次（幂等键会 409） | 2 次索引 MAX |
| `Panel`（产品读面） | 落后时先把该会话从账本重建，再渲染 | 2 次索引 MAX |
| `project`（commit 之后、apply 之前，`beforeSeq=event.Seq`） | 新事件不能把更早的洞掩埋 | 2 次索引 MAX |
| 落后时 | `RebuildSession`：分页读账本 → 单事务 `ReplaceSession` | O(该会话 task 事件)，只替换该会话行 |

为什么写路径不在 commit 之后才探测「整体 head」：commit 已让账本 head = 本事件 seq，
此时 `projectedSeq < ledgerSeq` 恒真，会把每次写都变成重建；而把 `beforeSeq` 设成本事件
seq 后，比较的是「本事件以下是否连续」——这正是空洞检测需要的问题。

为什么读路径也要探测（而不是只让写路径修）：崩溃后如果没人写，投影会一直落后；面板是
唯一会读它的地方，读必须自愈。`Panel` 的结构性只读约束仍然成立：它只为渲染读投影行，
修复只从账本派生投影行、不追加任何账本事实；只接了投影（无 reader）的服务跳过探测。

`List` / `Show` 是 tools 读面，按各自契约直接读投影，不单独跑探测：产品读面（面板）与
按卡门禁已经覆盖崩溃窗口，而给每次列表/单卡读加会话级重建判定，会把分页读拖成会话级工作；
它们读到的落后状态会在下一次门禁（下一次写、Resolve 或面板读）被修复。

## 3. 原子投影写：消除 head 探测看不见的第二种崩溃态

旧 `project` 是 `InsertEvent` + `UpsertCard` 两次写。若在两者之间崩溃：事件行在、卡行旧，
`MAX(seq)` 已经追平，任何 head 探测都看不见，只有「卡不存在」能被 `requireCard` 兜住
（卡存在但旧则永远不修）。

`ApplyTaskProjection`（PG 单事务；SQLite 单 `BEGIN IMMEDIATE` 租户事务）把事件行与卡行作为
**一个事实**落库。崩溃只可能两行都没有 → head 落后 → 探测得到。事件种类 attach/detach/note
不带卡行（`card=nil`），同一事务里只有事件行。

## 4. 重建的边界与幂等

`ReplaceSession` 在一个事务里 `DELETE ... WHERE tenant, session` + 插入从账本折出的行：
只覆盖该会话，其他会话的行不受影响（`TestProjectionRepairIsScopedToOneSession`）。
账本读取按 `replayChunk=500` 分页；重建两次得到相同行；事件行主键 `(tenant, session, seq)`
保证不重复。并发读者同时发现落后时，各自重建的结果相同（同内容事务），最后落库一致；
不需要单飞锁，也不需要第二次重试（下一次门禁会再检查）。

探测/重建与写者之间没有键锁（刻意不做）：写者的事务以 seq 守卫卡行、`ApplyEvent` 的插入
是幂等的；重建跑在写者提交之后的窗口里时，最坏结果是这次重建基于略旧的快照，下一次门禁
（下一次写、Resolve 或面板读）会再看到落后并再修一次，不会死循环、也不会重复行。

## 5. 延迟口径

- 稳态：读/写各 +2 次会话级 `MAX`（索引，O(log n)），无额外写、无锁、无重建。
- 写成功路径：账本 commit（不变）+ `ApplyTaskProjection`（一次事务，替代原来的两次独立写）。
- 落后时：一次会话重建。成本 = 该会话账本分页读取 + 该会话投影行替换；
  与「手工 `RebuildSession`」相同，不是全表重写。
- 不做「每次写都重建」：只有在探测到落后时重建，避免把崩溃修复成本摊到正常写。

本机 PostgreSQL 16 实测（201 条 task 事件的会话，TCP 连接；2026-12-16）：
探测（账本 MAX + 投影 MAX）≈ 190µs/次；`VerifyProjection` 无重建 ≈ 340µs/次；
同会话一次完整重建（分页读账本 + 单事务替换 202 行）≈ 3.4ms。

## 6. 被否掉的方案

- **在 `events` 上维护「投影水位」计数器/新表**：第二份真相，且在 commit 与水位写之间同样会丢。
- **只比较 head、不做原子 apply**：留下「事件在、卡旧」的盲区（见 §3）。
- **只在重放时补这一条事件**：正是 issue 指出的旧行为，更早的洞与中间洞都留着。
- **只让写路径修**：崩溃后没人写时永不修复；面板继续显示旧卡。
- **每次读都重建**：成本与收益不符，且会把正常读拖成 O(session)。

## 7. 测试与证据

- `internal/tasklog/freshness_test.go`（PG）：模拟崩溃窗口（直接 commit、不投影）后，
  面板/写/EnsureCard 自愈；中间洞不被后续写掩埋；重建只影响该会话；探测读数形状。
  移除门禁后这组测试全部失败（mutation 证据，见 `tasks.md`）。
- `internal/tasklog/crash_process_test.go`（PG，kill -9）：子进程真 commit 后阻塞在
  `ApplyEvent`，父进程 SIGKILL；父进程重开 store/kernel/service 后，下一次读（及另一个
  用例中的下一次写）修复，投影 seq 集合与账本逐条相等、无重复。
- `internal/store/task_projection_apply_test.go`（PG+SQLite）：探测边界（非 task 事件不计、
  `beforeSeq` 生效）；原子性（卡行写入失败时事件行回滚）。
- `internal/harnessapi/task_panel_repair_test.go`：HTTP 面板读的修复路径。
- `internal/store/sqliteadapter/schema_v29_test.go`：v28→v29 增量索引。

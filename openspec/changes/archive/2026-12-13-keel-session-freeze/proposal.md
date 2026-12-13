# Proposal: keel-session-freeze

> 立项：2026-12-13。实现 GitHub issue #243（T1）。冻结需求原文与论证见 #195 Owner Q3 答复。

## Why

Project / Bot / Sandbox 是正交的：权限只决定「谁能做什么」，不会改变底层 Bash 已经持有的事实。
一个会话被移交、成员被移出 Project 后，历史仍可被继续写入，这就是「续写漏洞」。权限无法封住它，
冻结是唯一能封住的手段：上锁后会话变为只读，历史仍可读，但不再接受任何写动作。

## What Changes

- **权限**：新增 `session.freeze`（`RiskHigh`，`owner` 关系）。冻结/解冻 MUST 同时持有该 key
  与会话 `owner` 关系；`session.write`、tenant 级 scope 或 tenant-admin 身份都不构成隐式授权。
- **持久事实**：`sessions` 增加 `frozen_at` / `frozen_by_account_id` / `frozen_by_scope` /
  `freeze_reason`；同一事务追加 `session.frozen` / `session.unfrozen` 事件（actor、reason、
  scope、time），并写既有审计流。非空 `frozen_at` 即冻结。
- **显式解冻**：`POST /v1/sessions/{id}/freeze` 与 `/unfreeze`，均要求非空 reason、幂等、
  记录审计。解冻要求 `session.freeze` scope 不低于冻结时记录的 scope，且仍是 owner；
  低权限返回 403 `freeze_authority_insufficient`。
- **唯一写闸**：新增共享 `internal/sessionstate` 守卫，归档与冻结判定放在一起。
  `internal/httpapi` 的 `requireWritableSession` / `CommitClientInput` 与
  `internal/harnessapi` 的唯一写辅助函数都委托给它；禁止 handler 各自判断。
- **全量写路径**：input、retry、run、events、cancel/stop、compact、checkpoint-policy、
  commands、decisions open/answer、task writes、subagent spawn/fork/resume/cancel、
  pending-input edit/withdraw、session-scoped MCP writes、external session
  message/cancel/close 全部经过同一守卫。归档、分享、冻结/解冻本身是元数据动作，不经过
  冻结拒绝。
- **保留而非丢弃**：冻结不取消在途 provider call；其终态结果可提交一次并保留为卡片，
  随后 run 结算，冻结期间不得再开 provider/tool call、消费 pending input 或入队 run。
  pending inputs / open approvals 保留可见但不可操作，不解冻不自动恢复。
- **只读不隐藏**：list/open/search/export/copy/attachment/run-status/realtime 全部保留；
  冻结会话留在列表并带只读标识。
- **UI**：五态（loading / empty / error / permission-insufficient / success）仍是完备集合；
  success 内增加 frozen read-only 变体：无 composer 卡片输入、历史可滚动、锁标识展示
  actor/reason；409 `session_frozen` 与 403 权限不足视觉区分。
- **实时**：`session.frozen` / `session.unfrozen` 进入既有 session 事件流并由
  `PublishSessionEvent` 唤醒；同时发 `IdentityEventSessions` 让列表在秒级更新，无需刷新。

## Decisions

| 问题 | 决定 | 理由 |
|---|---|---|
| 1. 谁能冻结 | `session.freeze`（high）+ 会话 owner 关系；无 tenant 级隐式授权 | 高风险锁必须显式授权且绑定 owner，tenant scope 单独不够 |
| 2. 持久性 | `sessions` 属性 + 同事务 durable event + 审计流 | 重启不丢、可查询、可审计，行与事件不会分叉 |
| 3. 解冻 | 显式动作 + reason + 审计；他人冻结时需同级或更高 scope + owner | 防止低权限 owner 解除高权限安全锁，同时允许同级恢复 |
| 4. 既有 pending/approval | 保留但不可操作；在途 provider 结果保留一次，随后停止写入 | 历史保持真实，不静默丢状态，也不无限续跑 |
| 5. 复制/导出 | 全部读路径保留，冻结会话仍在列表 | 冻结只拒绝写，不拒绝读 |
| 6. 与归档关系 | 两个独立概念；归档=移出列表且已禁写，冻结=列表内只读 | 归档不清除冻结；归档的写拒绝优先，冻结不改变归档语义 |

## Capabilities

### New Capabilities

- `session-freeze`: 冻结权限、持久事实、唯一写闸、读/归档边界、在途与挂起工作语义、
  实时传播与只读 UI 契约。

### Modified Capabilities

（无。既有 `agent-execution` / `client-shell` / `realtime-session-events` 的行为由
`session-freeze` 增量约束，不改写其既有 requirement。）

## Impact

- `internal/access`、`internal/accessgate`：新 key 与路由声明；所有 session 写路由必须
  有冻结守卫覆盖标记，缺漏由启动/测试门失败。
- `internal/sessionstate`（新）：归档/冻结唯一判定；`internal/httpapi` 与
  `internal/harnessapi` 共同委托，禁止 handler 各自判断。
- `internal/store`、`internal/kernel`：PG/SQLite 迁移、原子 freeze/unfreeze、系统事件
  kind、投影字段与实时发布；`internal/agentloop` / `internal/agent` 停止冻结后的后续步骤。
- `web/src/data`、`web/src/screens`、`web/src/embed`：冻结投影、实时翻转、只读五态与
  409/403 视觉区分。
- 测试：`internal/sessionstate`、`internal/httpapi`、`internal/harnessapi`、`internal/store`、
  `internal/accessgate`、`web` 数据/组件测试与 `internal/producte2e` 截图证据。

## Code reality (implementation MUST account for this)

归档写拒绝今天**不在** `internal/harnessapi`：`internal/harnessapi` 只有 `ErrSessionConflict`
这个映射哨兵。真正的判定在 `internal/httpapi/input_commit.go` 的 `requireWritableSession`
与 `CommitClientInput`（`SessionActive`）。`harnessapi` 的多数写路由目前只查存在性或权限，
并不查归档；`commands` 还是 `ModeHeldKey`，MCP 的 session 在 body 里。因此不存在一个已经
覆盖全部写路径的归档闸。实现必须先把归档/冻结收口到同一个共享守卫，再把所有写路径接上，
而不是在 `harnessapi` 里假设已有接缝。

`keel-message-cards` 的 pending-input 实现在主 checkout 尚不可见；其
`PATCH/DELETE /v1/sessions/{id}/inputs/{requestId}` 已纳入本 change 的守卫清单，落地时
必须接上同一守卫。

## Non-goals

- 不改变归档的「移出列表」语义，不增加反归档。
- 不杀 OS 进程、不回滚已经发生的 Bash/外部副作用；冻结只约束 Keel 此后接受的写入。
- 不取消已经在途的 provider call；不改变模型上下文的既有事件映射。
- 不新增 realtime 通道，不改变 30s 兜底扫描。
- 不在本 change 实现代码；本目录只定义规格与任务。
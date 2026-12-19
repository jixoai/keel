# Tasks: keel-durable-run-lifecycle

> 状态：提案（proposal PR），尚未实现。允许破坏性更新；Alpha 零兼容。追踪 `jixoai/keel#538`，替代并保持关闭 `jixoai/keel#516`（不采用其 heuristic 字段）。

## 1. 身份模型与持久化基础

- [ ] 1.1 Task 身份复用 `task_cards`：不新建 `tasks`、不 FK 到 `internal/durable.tasks`；实现 Task↔card 1:1、Task→Run 1:N；`sessions.active_task_id` 指针；Run 创建时校验同 session 卡片存在且未 closed；CI 不变量测试覆盖“每个 Run 命中一张卡”。
- [ ] 1.2 Task id 改为 mint（UUIDv7/随机），删除 `InitialTaskID`/`IdempotentTaskID` 及所有 session 派生；初始卡 partial unique `(tenant, session) WHERE origin='session' AND parent_task_id IS NULL` + 账本 key `<session>:init`；幂等创建用 `task_cards.idempotency_key` + `task.created` payload 字段；并发创建/崩溃重读测试；历史 card id 不重写。
- [ ] 1.3 新 schema（PG `schema.sql` + SQLite tenant migration + mem parity）：`runs`、`run_attempts`、`session_run_queue`、`tenant_stop_epochs`、`stop_batches`、`run_cancels`、`cu_action_ledger`；`sessions`/`task_cards`/`approval_provenance` 新列（decision run_id/attempt_id）；kind/status/queue_reason CHECK；`runs_one_active_per_session`、`run_attempts_one_active`、`run_attempts_lease_epoch` 等 partial unique。
- [ ] 1.4 Run 创建路径统一：每个接受的 user.message/trigger/独立 compaction 在触发事务内创建 Run；subagent/team spawn 在 link 事务创建 queued/spawn placeholder Run、head、`spawn_state=pending`，首个输入 Attach 并 promote/consumed，不再建第二个 Run；guide 能加入 head `pending|running` Run 则不新建，否则按 queue；外部会话不建 Run/Attempt；所有直接 `INSERT INTO runs` 旧路径删除；测试 stop 发生在 link 与第一个输入之间时 placeholder 被取消、`spawn_state=canceled`、输入被 typed 拒绝（即使 head 已清空）。
- [ ] 1.5 会话队列与指针：`head_run_id`（可指向 queued/pending/running/canceling/spawn）、`last_run_id`、`next_run_queue_seq`、`session_run_queue`；会话锁内分配 seq；head 终态同事务取最低非 canceled queue 行晋升或清空；placement queued head 期间新输入只入队、不建 pending 绕过；session/placement/spawn 三种 queued 用 `queue_reason` 区分；同一会话最多一个 `pending|running|canceling` 与一个 active attempt；测试 placement-queued head + new input / promotion after queued head。
- [ ] 1.6 lineage：`root_run_id`/`parent_run_id` 创建冻结；顶层所有 user-turn Run `parent_run_id=NULL/root_run_id=自身`（后续 turn 不是上一 turn 的子节点）；subagent/team 首 Run parent=spawn parent/root=spawn root，后续 child turn parent=NULL/root=spawn root；spawn 事务持久化 `spawn_parent_run_id`/`spawn_root_run_id`/`lineage_root_run_id`；实现 `run`/`root_run`/`session`/`session_subtree`/`tenant` scope，`session_subtree` 以本会话全部 Run 为种子沿 `parent_run_id` 有界递归；fork 不继承 spawn lineage；测试 turn1 root stop 不覆盖 turn2、session_subtree 覆盖两者。
- [ ] 1.7 RLS/readiness/guard：新表加入 `rlsTenantTables`、`ready.go` 表/列探测、SQLite tenant guard trigger；缺表/缺列 fail readiness；跨租户隔离测试。
- [ ] 1.8 保留/清理：非终态永不清理；终态 Run/Attempt/run_cancels 默认 90 天（最小 30）按 tenant 分批；叶子优先，仍有未清理/非终态后代的 Run 不清理；仅当 stop batch 全部目标 Run 及 scope_run_id 指向的 Run 都过保留期才同事务删该批 run_cancels+stop_batches（否则保留 batch），再删不再被引用的 attempts/runs；清 `sessions.head_run_id/last_run_id` 悬空指针；stop_batches 幂等窗口文档化；task card/账本不随 Run 清理删除。

## 2. 事务化停止协议

- [ ] 2.1 `tenant_stop_epochs` 行保证：tenant provisioning + 迁移回填 + 每条 Run 创建路径 idempotent insert；行永不删除。
- [ ] 2.2 PostgreSQL 锁协议：Run 创建使用 `BeginSessionCreatingRun` 先 `INSERT ... ON CONFLICT DO NOTHING` + `SELECT ... FOR SHARE` 读 epoch，再锁 session；非 Run owner commit 不取 epoch；BeginStop 单条 `INSERT ... ON CONFLICT DO UPDATE ... RETURNING` 取排他锁/新 epoch；BeginStop 固定 `READ COMMITTED`；锁顺序 epoch→sessions→runs→attempts；SQLite BeginStop 与所有 Run 创建/输入 append 用 `BEGIN IMMEDIATE` + 有界 busy 重试（deferred 升级失败必须重试）；加 epoch-before-session 死锁测试。
- [ ] 2.3 确定性双连接交错测试（PG 与 SQLite 各一套）：创建先持共享锁 → BeginStop 等待 → 创建提交 → stop 选中该 Run；BeginStop 先持排他锁 → 创建等待 → stop 提交 → 创建读到新 epoch 且不被选中；`created_epoch < E` 目标 / `>= E` 新 Run 的负向断言。
- [ ] 2.4 `BeginStop(request_id, scope)` 幂等：`stop_batches` unique `(tenant, request_id)` + `scope_hash`；重放返回同一 stop_id/epoch/targets，不递增 epoch；同 key 不同 scope 返回 typed conflict；并发同 key 只分配一次 epoch。
- [ ] 2.5 目标选择与变更合一：session 锁内 `SELECT ... FOR UPDATE` 候选 Run（记录 status_before），再按 status 谓词 `UPDATE ... RETURNING`（queued/pending→canceled；running→canceling；canceling 不改），target 只取 affected rows；attempt `FOR UPDATE`：有活租约置 canceling，无活/过期置 abandoned；running 无活 attempt/租约过期直接把 Run 置 canceled；写 `run_cancels`（attempt_id/status_before/status_after）；队列行 canceled；按 head 规则晋升/清空。
- [ ] 2.6 claim 谓词：只选 `sessions.head_run_id` 指向且 `status='pending'`，或租约过期的 running takeover；head 为 queued 时无可 claim；排除 queued/canceling/canceled/done/failed 及任何 `run_cancels`；实现 pending→claim 与 running→finish 分别与 stop 交错的确定性测试，断言无新 attempt/无逃逸副作用。
- [ ] 2.7 lineage scope 测试：root stop 覆盖该 root 的后代但不覆盖同 session 后续 turn；session scope 只含本会话；session_subtree 以本会话全部 Run 为种子沿 parent_run_id 有界递归、只含本会话及子代理、不含父/兄弟，超限 fail closed；fork 独立；spawn 后进程重启仍正确。
- [ ] 2.8 停止事件：注册 `run.cancel_requested`/`run.canceled`（store 常量同步）；payload/dedupe key（`stop-run:<stop_id>:<run_id>`、`run-canceled:<run_id>`）含 status_before/status_after；queued/pending 及无活 attempt 的 running 直接 `run.canceled`；有活 attempt 的 running 先 requested 后 canceled；SSE replay/重放幂等测试；transcript 不消费。
- [ ] 2.9 Stop API：session/run/tenant 路由，必带 requestId；session 路由拒绝 tenant scope；200 全部终态、202 仍有 canceling + `cancelWaitMs`、409 scope 冲突、404/400；只等待本进程 attempt，远程不等待；重复 request 返回同一身份；open decisions 按 target run/attempt 取消，不用 session-wide CancelSession；测试 run stop 保留同 session 新 Run 的 approval。

## 3. 租约、worker 与取消收敛

- [ ] 3.1 `kernel.Lease` 升级为 typed `RunIdentity`+`AttemptIdentity`（task/run/attempt/root/parent/created_epoch/lease_epoch/owner）；删除 `RunScope` 字段袋；`RunIdentity` 不含 `Automatic`/Generation/Latch/Skip/DurableOnly；全仓审计并更新原 `scope.RunID` 使用（approve/notify 用 RunID，`run.finished` 用 AttemptID，plugin context/netbridge/envelope 同步）。
- [ ] 3.2 claim/takeover/renew/finish/release：per-Run `lease_epoch = MAX+1`（Run 行锁内）；旧 attempt 租约过期且无 tombstone 才 takeover，先置 abandoned 再插新 attempt；canceling/tombstone Run 不走 takeover，由恢复置 canceled；active attempt partial unique；所有写入比较 `(attempt_id, lease_epoch)`。
- [ ] 3.3 本地 deadline fail-closed：worker 保存 claim/renew 返回的 deadline；DB renew 失败/超时后 deadline 到期即停止新副作用；长工具调用期间持续续租，租约丢失停止；测试 DB 不可达、长工具、租约到期。
- [ ] 3.4 重复副作用防护：takeover 规则 + attempt-independent `(task_id, logical_action)` 幂等键；禁止 attempt-scoped key 作为副作用幂等键；kill -9 双 worker 测试断言外部副作用最多一次/可去重。
- [ ] 3.5 `Commit` durable fence：owner-scoped 提交在事务内锁 Run 行，校验 attempt fence 与 `run_cancels/status`；canceled/canceling 返回 `ErrRunCanceled`；commit-before-stop 与 stop-before-commit 双交错测试。
- [ ] 3.6 `Finish` 唯一写 `run.finished`：锁 session→run→attempt；final status `done/failed/pending/canceled`；attempt 状态 `settled/failed/canceled/abandoned`；取消的 Run 不回 pending；`run.finished` 用 `KeyAttempt` 且含 run/attempt/task；重复 Finish 幂等；完成 checkpoint 对 canceled 跳过、按 attempt 幂等；公开 `Commit(KindRunFinished)` 拒绝；`Release`/abandon 先校验 attempt fence，遇 canceling/tombstone 终态化 canceled，不退回 pending，stale release no-op。
- [ ] 3.7 `RunControl` 改 `map[attempt_id]`；精确 cancel；本地缺失不谎报 settled；同 session 新 Run 隔离测试。
- [ ] 3.8 canceling 恢复：无活跃 attempt/租约过期的 canceling Run 终态化 canceled、旧 attempt abandoned、写事件、按 head 规则晋升/清空、释放 group slot；恢复扫描幂等；claim/promotion 排除 canceled/canceling；stuck-canceling 测试；正常崩溃仍以同一 Run 新 attempt 恢复。
- [ ] 3.9 placement：槽位计数改为 pending/running/canceling（canceling 仅有活 attempt 时占槽）；queued 不占槽；cancel 终态释放并 promotion；placement promotion 只选 `queue_reason='placement' AND head_run_id=run_id`；placement-queued head 不阻塞新输入入队；promotion 与 stop 条件更新并发只一个生效；ETA/group 统计回归。

## 4. Task、CU 与工具身份

- [ ] 4.1 Task 生命周期：Task 粒度=用户/业务目标；初始卡/新卡创建设置 active 指针；tool-created 子卡不改 active；child session 使用自己的 card（parentTaskId 关联，不继承 parent Task）；close 终态且不取消 Run；`EnsureActiveTask` 在输入前独立事务、会话锁内解析，close 后建 successor（`parentTaskId=closed`、`idempotencyKey=successor:<closed>`）并 rotate active；并发 post-close 输入收敛一张 successor；`ReplaceSession` 重建后 active 指针悬空必须修复；compaction 不 rotate active、fork 用 fork card；禁止 per-turn Task；测试跨多 Run 的 CU task 稳定。
- [ ] 4.2 CU 优先级：durable TaskID 胜出；模型只给 app segment，缺失 segment fail closed `task_id_required`；组合 `<task_id>/<segment>` >128 字符 fail closed；模型传冲突完整 task_id 返回 `task_id_conflict`；`DESK_CU_TASK_ID` 仅显式单任务部署（`KEEL_CU_SINGLE_TASK=1`）；缺失身份 fail closed `task_id_required`；共享 contract v1 wire 不变。
- [ ] 4.3 `cu_action_ledger`：schema/RLS/readiness（owner/owner_epoch/owner_lease_until/fingerprint）；dispatch `prepared→dispatched→succeeded/failed/unknown`；带 key 先按 `(tenant,key)` 查并复用旧行/logical action，新 tool-call id + 旧 key 不生成第二个 key；无 key 按 `(task,action)` 复用或 mint；fingerprint 不一致/同动作不同 key 冲突；崩溃恢复只处理本进程/过期 owner 行，不 blanket unknown；并发重试测试。
- [ ] 4.4 插件/工具上下文：trusted context、netbridge、plugincontext envelope/sign 暴露 RunID+AttemptID+TaskID；缺少 RunID 时 fail closed，不得用 tool call id/attempt id 冒充；child 用 child TaskID；测试断言不存在 session/run/request 冒充 task id，也不存在 attempt id 当 run id。

## 5. 迁移、投影、验收与文档

- [ ] 5.1 迁移：`runs` 旧形状 rename→新 Run/Attempt/Queue；done/failed 保留、pending/running/queued→canceled + reopen reason；复制 cursor/read_watermark/pending_input/group/queue/loadout/attempt_count，`queue_reason=NULL`；补 initial task card；synthetic attempt（done→settled、failed→failed、canceled→canceled）；仅 canceled 迁移行写 `run.canceled`；session 指针 head_run_id=NULL/last_run_id/active_task_id，lineage_root_run_id=迁移 Run root，spawn 指针 NULL；PG/SQLite 幂等迁移与回滚/重跑测试；删除 legacy 表。
- [ ] 5.2 会话列表/摘要：`head_run_id`/`last_run_id` 双 left join；旧 interrupted session 显示 canceled、不重复、不悬空；无 Run 为空；排序/标题/`lastSeq` 回归。
- [ ] 5.3 旧 in-flight 测试：迁移前 running/pending/queued 各一、done/failed 各一；迁移后列表、REOPEN 提示、任务卡关联、placement 槽位（迁移行不占槽）断言。
- [ ] 5.4 状态词汇：DB/attempt/run.finished/UI 映射表实现；`finishStatus` 用 canceled；历史 `cancelled` 读侧映射；`run.finished` validator 接受历史 `cancelled`、拒绝新写 `cancelled`；session 列表/状态接口/SSE 全链路回归。
- [ ] 5.5 删除旧路径：per-session run 行语义、`RunScope`、session-keyed `RunControl`、旧 cancel 路由/响应字段；代码搜索断言无 `Automatic/RunGeneration/LatchState/SkipCancel/DurableOnly`、无时间戳 pre/post、无 `InitialTaskID/IdempotentTaskID`、无第二个 `tasks` 表/FK。
- [ ] 5.6 测试矩阵：同 session 新任务、root/session_subtree/subagent、spawn placeholder stop-before-input、placement-queued head + new input/promotion、自动 retry、lease takeover、promotion/heartbeat、queued/pending/running/canceling、跨进程、kill -9、PG/SQLite/租户隔离、并发 stop、双连接交错、run stop 保留同 session 新 approval、`ReplaceSession` 后 active 指针修复、保留清理；全部断言“旧 Run 无新副作用、新 Run 不被误杀、取消不重试 tool call”。
- [ ] 5.7 文档/API：`docs/HARNESS.md`、架构/数据库/事件/API/迁移文档；OpenAPI/Web/TUI/CLI 同步；access matrix 加入 `/v1/sessions/{id}/stop`、`/v1/runs/{id}/stop`、`/v1/tenants/{id}/stop`，旧 `/sessions/{id}/cancel` 删除、`/subagents/{id}/cancel` 映射 child session_subtree；`site/docs` 中英文；release notes 说明破坏性升级与重开任务。
- [ ] 5.8 验收门：`openspec validate keel-durable-run-lifecycle --strict`；独立子代理复核 P0=0/P1=0（事务隔离、锁顺序、跨进程取消、旧新边界、迁移、TaskID 不冒充、无兼容层）；争议先补证据再合并。

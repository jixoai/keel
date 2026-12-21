# Design: keel-durable-run-lifecycle

## 1. 问题与范围

Keel 当前把“会话”当成“运行”：

- `runs` 表主键是 `(tenant_id, session_id)`；一行同时承载队列状态、`attempts`、`cursor_seq`、`lease_until`、`owner_epoch` 等。一个新用户任务把旧行从 `done`/`failed` 改回 `pending`，旧 Run 的身份就消失了。
- `RunControl` 的本地执行表是 `map[kernel.Scope]*localRun`（key 只有 tenant/session）；worker 的 `RunID` 是随机 UUID，只存在进程内；lease 只有 session scope。
- 取消接口只接受 session scope，因此业务层面对“这个 session 现在有没有旧 run、旧 run 是不是已被新任务替换、自动 retry 是不是同一个任务、另一个 worker 是否还在跑”只能猜测。PR #516（已关闭、未合并）在其自身分支上尝试用 `AttemptID/RunGeneration/Automatic/LatchState/SkipCancel/DurableOnly` 与快照重读解决；main 从未包含这些字段。本 change 不采用这些启发式，也不新增同类字段。
- 停止不是“把 session 状态置为 cancelled”这么简单：停止有一个**时间点/批次**语义——批次之前已经创建的逻辑任务应停止，批次之后创建的新任务不能被误杀；而 retry/takeover 是同一逻辑任务，不能装成新任务逃掉。这个语义只能由持久化身份 + 事务快照提供。
- CU `command.task_id`（`docs/cu-contract.md` §11.7）和逻辑动作幂等台账（§11.8）缺少持久 Task 身份来源。

根因一句话：**Keel 缺少不可变的逻辑执行身份（Task/Run/Attempt），以及在这个身份上原子定义的停止批次；所有取舍都是这个缺失的上层症状。**

非目标：不改 Desk 共享 CU contract v1 的 wire 字段；不实现 Desk 侧事件 supervisor；不在本 change 做 UI 设计。

## 2. 身份模型

### 2.1 Task：复用 `task_cards` 作为唯一身份源

不新建 `tasks` 表。现有 `internal/durable` 的 `tasks` 表（PK `(tenant_id, session_id, task_id)`）是调度 bookkeeping，与逻辑任务身份无关；本 change MUST NOT 复用它，MUST NOT 对其建 FK，MUST NOT 新建第二个 `tasks`。

逻辑 Task 的唯一权威是 `task_cards`（tenant 级 unique `task_id`）：

- 一个 Task ↔ 一个 `task_cards` 行（1:1）；一个 Task 可拥有 0..N 个 Run（1:N）。Run 的 `task_id` 是值引用，不是 SQL FK：`task_cards` 是账本的可重建投影，重建会删除/重插单会话卡片，FK 会把投影修复变成完整性死锁。创建路径在会话锁内校验卡片存在且未 closed；CI 有不变量测试（每个 Run 的 `(tenant_id, task_id, session_id)` 必须命中一张卡）。
- Task 粒度是“用户/业务目标”，不是每个 turn。会话有 durable `sessions.active_task_id` 指针；会话初始卡创建时设置，只有当前 active 卡被 close 后、下一次输入需要新卡时才轮换。tool-created 子卡不会自动成为 active Task。一个 Run 绑定创建时的 active Task；同一 Task 可跨多个 Run/turn/retry，CU `task_id` 因此跨 turn 稳定。
- 每个 session（含 subagent/team/fork child）拥有自己的 Task card；child 的初始卡以 `parentTaskId=parent card` 关联，但 child Run 的 `task_id` MUST 是 child card id，MUST NOT 继承 parent Task。CU `task_id` 在 child 上是 child task id；面板通过 `parentTaskId` 展示父子关系。跨 session 共享一个 Task 不在本模型内。
- Task 创建/关闭归 `internal/tasklog` 所有，走账本：`task.created`/`task.closed`。关闭是终态；关闭不取消正在执行的 Run（取消只由 `BeginStop` 负责）。close 后新输入需要新 active Task：`EnsureActiveTask` 在会话锁内解析；若 active 卡 closed，创建 successor card（`origin='session'`、`parent_task_id=closed_task_id`、`idempotency_key="successor:<closed_task_id>"`）并 rotate `sessions.active_task_id`。successor 的 `idempotency_key` 命中 `task_cards_session_idempotent` unique，并发 post-close 输入只有一个 successor，另一个重读同一行。`EnsureActiveTask` 是输入路径的唯一解析入口，`EnsureCard` 只负责会话初始卡。
  - 事务边界：`tasklog.Service` 不能嵌套进输入/Run 事务，因此 `EnsureActiveTask` MUST 在输入事务**之前**用独立事务完成卡创建/投影/active 指针更新；输入事务在会话锁内只读取 `active_task_id` 并校验卡片非 closed。明确的 crash window 只有“卡已创建、输入未提交”：该卡保持 open，下一次输入复用（无副作用）；MUST NOT 出现“输入已提交、卡不存在”。
- **task_id 生成打破旧派生**：新 Task id 由 `tasklog` mint（UUIDv7/随机 UUID），MUST NOT 由 `session_id`/`run_id`/`request_id` 派生。幂等由 durable 唯一性 + 账本 key 提供，不靠派生 id：
  - 初始卡：partial unique `(tenant_id, session_id) WHERE origin='session' AND parent_task_id IS NULL`；账本 key `<session>:init`。并发两个创建者 mint 不同 id 时，账本 key 让第二个 commit 得到已有事件/冲突；创建路径 MUST 按“会话初始卡”重读赢家并返回，MUST NOT 再插第二张卡。
  - HTTP/tool 幂等创建：新增 `task_cards.idempotency_key text NOT NULL DEFAULT ''`，partial unique `(tenant_id, session_id, idempotency_key) WHERE idempotency_key <> ''`；key 同时写进 `task.created` payload（投影重建可恢复），重试按 key 重读同一行。key MUST 非空、稳定、`<=200` 字符；超长 fail closed，不截断/不哈希。`InitialTaskID`/`IdempotentTaskID` 删除。
  - 已存在的历史 card id 原样保留为 opaque handle，不重写数据；新代码不基于 id 推导任何语义。迁移只校验“一 session 一初始卡”，不为历史卡重新 mint。
- `task_cards` 投影重建（`ReplaceSession`）会 delete/reinsert 单会话卡片；`sessions.active_task_id` 不设 FK。重建事务提交后，`EnsureActiveTask` MUST 先验证指针命中一张卡；若指针悬空（账本缺卡/投影修复），MUST 按初始卡/ successor key 修复并更新指针，MUST NOT 让 Run 绑定空 Task。重建/悬空修复有专门测试。

```sql
-- task_cards additions
ALTER TABLE task_cards ADD COLUMN idempotency_key text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX task_cards_session_idempotent
    ON task_cards (tenant_id, session_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE UNIQUE INDEX task_cards_one_initial
    ON task_cards (tenant_id, session_id)
    WHERE origin = 'session' AND parent_task_id IS NULL;

-- sessions additions (pointers, no FK: task_cards is rebuildable)
ALTER TABLE sessions ADD COLUMN active_task_id uuid;
```

### 2.2 Run：一次逻辑执行，创建后身份不可变

Run 是“一次被接受的逻辑执行请求”：

- 每个被接受的 `user.message`（queue 或 guide 不能加入现有 Run 时）、每次 trigger fire、每个 subagent/team spawn（link 事务创建占位 Run，见 2.6）、以及独立的后台 compaction 执行，创建一个 Run。spawn 后的第一个输入 Attach 到占位 Run，不再新建第二个 Run。
- 同一事务：Run 行与触发它的输入/事实在同一数据库事务创建（kernel `Append` 内）。不允许“先提交输入、稍后 enqueue”的窗口。
- guide 输入：若 head Run 状态为 `pending`/`running`，guide 加入该 Run（只更新 `pending_input`/`read_watermark` 事实，不新建 Run），沿用该 Run 创建时绑定的 Task，MUST NOT 因 active 指针变化而 rotate；若 head 不存在或为 `queued`/`canceling`/终态，guide 按 queue 处理并创建新 Run，此时与 trigger 一样 MUST 在输入事务前经过 `EnsureActiveTask`，closed Task 的 successor 轮换同样适用。
- queue 输入（默认）：若 `sessions.head_run_id` 指向非终态 Run（含 `queued/placement|spawn`），创建 `status='queued', queue_reason='session'` 的新 Run 并写 `session_run_queue`，head 不变；否则创建 `status='pending'` 的 Run 并设 `sessions.head_run_id`。
- compaction：只有当 compaction 作为独立后台执行（不在某个 agent Run 内）时才创建 `kind='compaction'` 的 Run；Run 内触发的压缩属于该 Run 的事件，不新建 Run。独立 compaction Run 绑定当前 active Task（只读解析），MUST NOT rotate `active_task_id`、MUST NOT 建 successor；无 active card 时按初始卡 bootstrap；active card 已 closed 时 MUST fail closed（typed `task_closed`）并跳过本次后台压缩，等待下一次用户输入经 `EnsureActiveTask` 建立 successor 后再运行，MUST NOT 复用 closed Task 或偷偷 rotate。`start_seq=compaction 事实 seq`、`pending_input=false`。
- fork：fork 会话由 `ForkCard` 创建自己的初始卡（`parentTaskId=origin card`）；fork 首个 Run 的 `task_id` MUST 是 fork card，MUST NOT 使用 origin Task；`active_task_id` 指向 fork card。
- 外部会话（`state_owner='external'`）MUST NOT 创建 Run/Attempt，沿用现有拒绝路径；Run 创建事务在写 Run 前检查 `sessions.state_owner`。

Run 身份字段 `run_id, task_id, session_id, kind, parent_run_id, root_run_id, created_epoch` 创建后不可变；`status` 是可变生命周期字段，**不得把 status 当身份**。retry/takeover 只新增 Attempt，不改 Run 身份。

Run 创建时初始化读点是确定的：

- `start_seq` = 触发输入的账本 seq（spawn 占位先为 0，Attach 时写第一个输入 seq；独立 compaction 为 compaction 事实 seq）。
- `cursor_seq = max(start_seq-1, 0)`；`read_watermark = max(start_seq-1, 0)`。
- 触发输入为 `user.message`（queue/trigger/guide-created）时 `pending_input=true`；spawn 占位在 Attach 前置 false、Attach 后置 true；独立 compaction 为 false。
- guide 加入现有 Run 不新建 Run：若 guide seq > `read_watermark`，置 `pending_input=true`；下一次 attempt 读取后按 Finish 规则推进 watermark。
- 不继承前一个 Run 的 `read_watermark`/`cursor_seq`；每个 Run 只对自己的输入负责，前序账本由事件重建读取。第二个 queued Run 在第一个完成后创建时，仍有 `pending_input=true` 和自己的 `start_seq`，不会被前一个 Run 的 watermark 吞掉。

```sql
CREATE TABLE runs (
    tenant_id            uuid NOT NULL,
    run_id               uuid NOT NULL,
    session_id           uuid NOT NULL,
    task_id              uuid NOT NULL,           -- 值引用 task_cards，无 FK（见 2.1）
    kind                 text NOT NULL,
    status               text NOT NULL,
    queue_reason         text,                    -- session|placement|spawn, NULL when not queued
    queue_block_reason   text,                    -- tenant_quota|group_concurrency|group_memory|group_status|placement_unavailable|placement_lease_expired|placement_lease_held|placement_epoch_mismatch, NULL when not blocked
    parent_run_id        uuid,                    -- 直接创建者 Run；顶层为 NULL
    root_run_id          uuid NOT NULL,           -- 全局 lineage 根（subagent/team 继承）
    created_epoch        bigint NOT NULL,
    start_seq            bigint NOT NULL,         -- 触发输入/事实的账本 seq
    cursor_seq           bigint NOT NULL DEFAULT 0,
    read_watermark       bigint NOT NULL DEFAULT 0,
    pending_input        boolean NOT NULL DEFAULT false,
    attempt_count        int NOT NULL DEFAULT 0,
    group_id             uuid,
    queue_seq            bigint,
    memory_bytes         bigint NOT NULL DEFAULT 0,
    last_error           text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, group_id),
    CONSTRAINT runs_kind_check CHECK (kind IN
        ('user_turn','trigger','subagent','team','compaction','migration')),
    CONSTRAINT runs_status_check CHECK (status IN
        ('queued','pending','running','canceling','canceled','done','failed')),
    CONSTRAINT runs_queue_reason_check CHECK
        (queue_reason IS NULL OR queue_reason IN ('session','placement','spawn')),
    CONSTRAINT runs_queue_status_check CHECK
        ((status = 'queued') = (queue_reason IS NOT NULL)),
    CONSTRAINT runs_queue_block_reason_check CHECK
        (queue_block_reason IS NULL OR queue_block_reason IN
            ('tenant_quota','group_concurrency','group_memory','group_status',
             'placement_unavailable','placement_lease_expired','placement_lease_held',
             'placement_epoch_mismatch')),
    CONSTRAINT runs_queue_block_status_check CHECK
        (queue_block_reason IS NULL OR (status = 'queued' AND queue_reason = 'placement'))
);

-- At most one non-queued Run per session; queued heads wait in their queue (session/placement/spawn).
CREATE UNIQUE INDEX runs_one_active_per_session
    ON runs (tenant_id, session_id)
    WHERE status IN ('pending','running','canceling');
CREATE INDEX runs_lineage_root ON runs (tenant_id, root_run_id);
CREATE INDEX runs_lineage_parent ON runs (tenant_id, parent_run_id)
    WHERE parent_run_id IS NOT NULL;
CREATE INDEX runs_scope_session ON runs (tenant_id, session_id, status);
CREATE INDEX runs_task ON runs (tenant_id, task_id, created_at);
CREATE INDEX runs_active_group ON runs (tenant_id, group_id)
    WHERE group_id IS NOT NULL AND status IN ('pending','running','canceling');
CREATE INDEX runs_active_tenant ON runs (tenant_id)
    WHERE status IN ('pending','running','canceling');
CREATE INDEX runs_queued_fifo ON runs (tenant_id, group_id, queue_seq)
    WHERE status = 'queued' AND queue_reason = 'placement';
```

### 2.3 会话队列与 `head_run_id`

```sql
ALTER TABLE sessions ADD COLUMN head_run_id uuid;   -- 当前非终态 head
ALTER TABLE sessions ADD COLUMN last_run_id uuid;     -- 最近创建的 Run（列表投影）
ALTER TABLE sessions ADD COLUMN next_run_queue_seq bigint NOT NULL DEFAULT 0;

CREATE TABLE session_run_queue (
    tenant_id    uuid NOT NULL,
    session_id   uuid NOT NULL,
    seq          bigint NOT NULL,        -- sessions.next_run_queue_seq 在会话锁内分配
    run_id       uuid NOT NULL,
    status       text NOT NULL,          -- queued|promoted|canceled
    created_epoch bigint NOT NULL,
    enqueued_at  timestamptz NOT NULL DEFAULT now(),
    promoted_at  timestamptz,
    PRIMARY KEY (tenant_id, session_id, seq),
    UNIQUE (tenant_id, run_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
    CONSTRAINT session_run_queue_status_check CHECK
        (status IN ('queued','promoted','canceled'))
);
CREATE INDEX session_run_queue_order
    ON session_run_queue (tenant_id, session_id, seq)
    WHERE status = 'queued';
```

排序与 head 规则：

- `sessions.head_run_id` 是会话唯一的 head 指针，可以指向 `pending|running|canceling`，也可以指向 `queued`（session/placement/spawn）的 Run。只有会话没有任何非终态 Run 时才为 NULL。它是 claim/promotion 的唯一权威，不再是“active Run 才指向”。
- 会话锁内 `next_run_queue_seq = next_run_queue_seq + 1` 分配 `seq`；同会话严格按 seq FIFO。每次 Run 创建 MUST 更新 `sessions.last_run_id`。
- 创建新 Run 时：若 `head_run_id IS NULL`，新 Run 直接成为 head（无输入冲突时 `pending`；spawn 见 2.6 为 `queued/spawn`）；若 head 存在且非终态，新 Run MUST 成为 `queued/session` 并写 `session_run_queue`，head 不变。MUST NOT 因 head 处于 `queued/placement` 而新建 pending 绕过它。
- head 进入终态（done/failed/canceled）时，同一事务按 `session_run_queue.seq` 取最小的 `status='queued'` 行（skipped 已 canceled 的行），置该 Run `status='pending'`、`queue_reason=NULL`、`queue_block_reason=NULL`、queue 行 `promoted`，并把 `head_run_id` 指向它；若无 queued 行则清空 `head_run_id`。**placement admission 由 claim 原子验证，不做异步补票**：claim 先取 tenant placement advisory lock，再取 session/run 锁，在同一事务内按 4.6 的完整 placement 合同计数**其它** `pending|running|canceling` Run（排除候选自身，候选尚未占槽）；若 `max_concurrent_runs = 0`（无组上限）或其它 active < `max_concurrent_runs`，且其它合同检查通过，CAS `pending→running` 并插入 attempt；否则 CAS `pending→queued/placement`、写入 `queue_block_reason`、分配 `queue_seq/group_id`、保持 head 不变并结束本次 claim。MUST NOT 存在“pending 已提交、admission 稍后异步完成”的窗口；任何启动路径都必须先通过这次原子 admission。
- 一个 Run 在会话队列中时 `status='queued'`、`queue_reason='session'`、无 `group_id`；进入 placement 队列时 `queue_reason='placement'` 并分配 `queue_seq/group_id`。placement promotion 只选 `queue_reason='placement' AND head_run_id=run_id` 的行；session promotion 只选 `session_run_queue.status='queued'`。
- `runs_one_active_per_session` partial unique 仍保证同一会话最多一个 `pending|running|canceling`；head 可以是 `queued`，因此该索引可以为空但 head 非空。claim 只允许 `head_run_id` 指向且 `status='pending'`（或 `running` 且 attempt 租约过期）的 Run；`queued` head 不可 claim。任何非 head 的 pending 都是不变量违例，必须由一致性测试捕获。
- **queue_reason 不变量**：任何从 `queued` 出去的转换（session/placement/spawn promotion、stop/recovery/timeout 取消）MUST 在同一 UPDATE 置 `queue_reason=NULL`、`queue_block_reason=NULL`，否则 `runs_queue_status_check`/`runs_queue_block_status_check` 会拒绝。`queue_block_reason` 只允许出现在 `status='queued' AND queue_reason='placement'` 的 Run 上，session/spawn queued 不得带 block；`group_id/queue_seq` 在离开 queued 后只作诊断/审计，保留最后 admission 值，不参与 claim/slot；重新进入 queued 时由 admission 覆盖。
- **一个 session 同时最多一个活跃 attempt**：claim 只允许 head Run 且该 Run 无活跃 attempt（partial unique `run_attempts_one_active`）。

### 2.4 RunAttempt 与 lease

```sql
CREATE TABLE run_attempts (
    tenant_id          uuid NOT NULL,
    attempt_id         uuid NOT NULL,
    run_id             uuid NOT NULL,
    owner              text NOT NULL,
    lease_epoch        bigint NOT NULL,     -- per-Run 单调 fencing token, DB 分配
    status             text NOT NULL,       -- running|canceling|settled|canceled|abandoned|failed
    lease_until        timestamptz,
    loadout_id         text NOT NULL DEFAULT '',
    loadout_revision   bigint NOT NULL DEFAULT 0,
    loadout_generation bigint NOT NULL DEFAULT 0,
    outcome            text NOT NULL DEFAULT '',
    started_at         timestamptz NOT NULL DEFAULT now(),
    ended_at           timestamptz,
    PRIMARY KEY (tenant_id, attempt_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    CONSTRAINT run_attempts_status_check CHECK
        (status IN ('running','canceling','settled','canceled','abandoned','failed'))
);
CREATE UNIQUE INDEX run_attempts_one_active
    ON run_attempts (tenant_id, run_id)
    WHERE status IN ('running','canceling');
CREATE UNIQUE INDEX run_attempts_lease_epoch
    ON run_attempts (tenant_id, run_id, lease_epoch);
CREATE INDEX run_attempts_run ON run_attempts (tenant_id, run_id, started_at);
```

- `lease_epoch` scope 是 **per-Run**：claim/takeover 在 Run 行锁内执行 `SELECT COALESCE(MAX(lease_epoch),0)+1`，因此同一 Run 的 attempt 单调递增；不同 Run 独立。写入方比较 `(attempt_id, lease_epoch)`，不跨 Run 比较。
- claim 身份（kernel `OwnerToken`/`ClaimRequest`，不是 Run 身份）MUST 携带 `WorkerID` 与 `PlacementEpoch`，后者来自该 worker 对 `session_placement` 的 adoption/lease；claim admission 用它们与 `session_placement.worker_id/epoch` 比对。`RunIdentity/AttemptIdentity` 不新增 placement 字段。
- claim MUST 在同一事务插入 attempt、把 Run 置 `running`、`attempt_count = attempt_count + 1`，并把 `sessions.head_run_id` 保持指向该 Run。
- retry/takeover 新增 `attempt_id` + 更大 `lease_epoch`，`run_id/task_id/lineage/created_epoch` 不变。
- 一个 Run 同时最多一个 `running|canceling` attempt（partial unique）。takeover 只在旧 attempt 租约已过期且无 cancel tombstone 时发生：同一事务把旧 attempt 置 `abandoned`，再插入新 attempt；旧进程此后任何写入都因 `lease_epoch` 不匹配被拒。带 tombstone 的 canceling Run 不走 takeover，由恢复路径终态化 `canceled`。
- `kernel.Lease` 携带不可变身份：`RunIdentity{TenantID, SessionID, TaskID, RunID, RootRunID, ParentRunID, Kind, CreatedEpoch}` + `AttemptIdentity{RunIdentity, AttemptID, LeaseEpoch}` + `Owner/Until/PendingInput/ReadWatermark`。`Scope` 只作读接口的 tenant/session 边界。

### 2.5 Lineage 与停止 scope

lineage 在创建时冻结，跨进程/重启从行读取，不做业务层猜测：

- `root_run_id`：全局 lineage 根。subagent/team 子 Run 继承父 Run 的 `root_run_id`；顶层 Run 的 root 是自身；fork 是账本分支，不是委派，fork 会话的新 Run 以自身为 root。
- `parent_run_id`：直接创建者 Run。spawn 时持久化到子会话（不是只在进程内传）：

```sql
ALTER TABLE sessions ADD COLUMN lineage_root_run_id  uuid; -- 本会话的全局 root
ALTER TABLE sessions ADD COLUMN spawn_parent_run_id  uuid; -- 创建子会话的 Run（spawn 时写）
ALTER TABLE sessions ADD COLUMN spawn_root_run_id    uuid; -- 父 Run 的 root（spawn 时写）
ALTER TABLE sessions ADD COLUMN spawn_parent_session_id uuid; -- 创建子会话的父 session（spawn 时写）
```

  spawn/link 事务先写这些列并创建 spawn 占位 Run（2.6）；子会话首个输入 Attach 到占位 Run，不再创建第二个；崩溃/重启后创建/Attach 路径读同一行，lineage 不丢。顶层会话的每个 user-turn Run MUST `parent_run_id=NULL`、`root_run_id=自身`（后续 turn 不是前一个 turn 的子节点）；subagent/team 子会话首个 Run 把 `lineage_root_run_id=spawn_root_run_id`、`root_run_id=spawn_root_run_id`、`parent_run_id=spawn_parent_run_id`，后续 user-turn Run `parent_run_id=NULL`、`root_run_id=spawn_root_run_id`（仍属于 spawn root）。`parent_run_id` 只记录直接创建者（spawn parent），不记录对话 turn 链。HTTP 直接创建、没有 ambient Run 的子代理没有占位 Run，其首个输入按普通 Run 创建路径绑定 root；它因此是**普通 session**：仅创建 child session 不构成 stop target，父会话停止后到达的 first input 是新的逻辑任务，不是 pre-stop work，只有 subagent/team spawn 的 placeholder 提供 stop-before-first-input 保护。若请求带已知 parent session，MUST 持久化 `spawn_parent_session_id`（即使没有 placeholder/parent Run），并优先继承 parent session 的 `lineage_root_run_id`，`session_subtree` 通过该 session 边包含它；没有 parent 的 root/standalone 会话明确不进入任何父树，不由快照猜测。`spawn_parent_run_id`/`spawn_root_run_id` 是历史审计指针，retention 后可能悬空；session_subtree 以 `spawn_parent_session_id` 为主边，`spawn_parent_run_id`/`parent_run_id` 只作辅助匹配，指向已清理 Run 时自然不匹配。Run 创建读取 `sessions.lineage_root_run_id` 时 MUST 校验目标 Run 仍存在；若已被清理且本 session 无存活 Run，则以自身为 root 并更新 pointer；若仍有存活 Run，retention 的 root 引用保护保证该 root 存在。
- 停止 scope（`stop_batches.scope_kind`）：
  - `run`：精确一个 Run；
  - `root_run`：`root_run_id = scope_run_id` 的全部 Run；顶层 turn 各自为 root，因此不覆盖同 session 的后续 turn；
  - `session`：`session_id = scope_session_id` 的全部 Run（不含其它 session 的子孙）；
  - `session_subtree`：session 集合从 `{scope_session_id}` 开始；反复把满足任一条件的 session 加入集合：(a) 其 `spawn_parent_session_id` 指向当前集合内 session；(b) 其 `spawn_parent_run_id` 指向当前集合内任一 Run；(c) 该 session 内有 Run 的 `parent_run_id` 指向当前集合内任一 Run。目标 = 集合内**每个 session 的全部 Run**（因此包含 child 的后续 user-turn Run，即使其 `parent_run_id=NULL`）；不含父/兄弟；上限 64；超限 MUST 返回 typed `lineage_too_deep`，不静默漏 target；Desk “停止这个会话”映射到该 scope；
  - `tenant`：租户内全部非终态 Run。
- 目标集合只来自持久 `run_id + lineage 列 + status`，MUST NOT 由时间戳、generation、automatic/latch/skip 或“当前会话快照”推导。

### 2.6 Spawn 占位 Run（关闭 stop-before-first-input 窗口）

subagent/team spawn 不能只写 link 再等第一个输入：link 与第一个输入之间如果没有 Run，stop 的 `session_subtree`/`root_run` 会看不到子会话，第一个输入随后创建 `created_epoch>=E` 的新 Run 逃逸。协议：

```sql
ALTER TABLE sessions ADD COLUMN spawn_state text NOT NULL DEFAULT 'none';
-- CHECK (spawn_state IN ('none','pending','consumed','canceled'))
```

- `spawn_state` 是独立于 head 的 durable spawn 事实：`pending`（link 已写、输入未 attach）、`consumed`（首个输入已 attach）、`canceled`（spawn 被 stop/超时取消）、`none`（非 spawn/fork/HTTP 会话）。即使 stop 把占位 Run 置 canceled 并清空 head，`spawn_state='canceled'` 仍能拒绝之后的第一个输入。

1. **spawn 事务**（写 link 的同一事务）创建 child session 与一个 **spawn 占位 Run**：`kind=subagent|team`、`status='queued'`、`queue_reason='spawn'`、`start_seq=0`、`pending_input=false`、`cursor_seq=0`、`read_watermark=0`、`parent_run_id=spawn parent`、`root_run_id=spawn root`、`task_id=child card`；同一事务写 `sessions.head_run_id=占位 Run`、`sessions.active_task_id=child card`、`sessions.spawn_parent_session_id=parent session`、`sessions.spawn_parent_run_id=spawn parent`、`sessions.spawn_root_run_id=spawn root`、`sessions.lineage_root_run_id=spawn root`、`spawn_state='pending'`。child 初始 Task card MUST 在同一事务之前用独立 `EnsureChildCard`/`LinkSubagent` 事务创建（`parentTaskId=parent card`；card-without-link 是可复用 benign crash window），因为 tasklog 不能嵌套；spawn 事务只原子写 link + 上述四个 session lineage 列 + placeholder Run + head + active_task_id + spawn_state，且 MUST 先取 epoch 共享锁再锁 child session（epoch→session→run）。child Task 属于 child session（见 6.1），不继承 parent Task。
2. **第一个输入 Attach**：StartTurn MUST 在 `BeginSessionCreatingRun` 已持有 epoch 共享锁、随后取得的会话锁内先读 `spawn_state`；该检查 MUST 先于 guide/queue 分支，第一个输入即使是 guide 也不能绕过。Attach、普通 Run 创建与 queue append 共用同一输入入口 helper，所有分支都先 epoch 后 session，MUST NOT 出现 session→epoch 的反向路径。guide/HTTP/trigger/retry 输入都经过同一 helper 和同一 `spawn_state` 检查，不得有绕过 Attach 的旁路：
   - `canceled`：立即返回 typed `run_canceled`，无论 head 是否存在，MUST NOT 创建新 Run；
   - `pending` 且 head 是 `queued/spawn` 且 `start_seq=0`：无 `run_cancels`/非 canceled 时置 `start_seq=input seq`、`cursor_seq=read_watermark=input seq-1`、`pending_input=true`、`status='pending'`、`queue_reason=NULL`、`queue_block_reason=NULL`、`spawn_state='consumed'`，append `user.message`；MUST NOT 再创建第二个 Run；若已被 stop 置 canceled/tombstone，返回 `run_canceled`；
   - `pending` 但 head 不是该占位 Run：按 spawn corruption fail closed（typed），不创建新 Run；确定性失败（corruption、卡片 closed、fence 冲突）MUST 用独立事务把占位 Run 置 `canceled`、`queue_reason=NULL`、`queue_block_reason=NULL`、`spawn_state='canceled'`、写 `run.canceled`（`outcome=spawn_attach_failed`），并在同一事务按 2.3 晋升/清空 `sessions.head_run_id`（若它仍是 head），后续输入永久被拒；可重试的 store 错误则整事务回滚、占位保持 `queued/spawn`，重试仍可 Attach；
   - `none/consumed`：按普通 Run 创建/queue 路径处理。
   - `pending` 的占位 Run 也 MUST 经过 `BeginSessionCreatingRun` 的 epoch 共享锁；不得先锁 session 再尝试补 epoch（会与 BeginStop 形成死锁）。
3. **stop 介于 link 与 input**：占位 Run 已存在、`created_epoch<E`，`session_subtree`/`root_run` 会选中它；`queued` 直接 canceled、写 `run.canceled`、`spawn_state='canceled'`；head 按 2.3 晋升/清空。随后 Attach 因 `spawn_state`/tombstone 被拒绝。
4. **未启动清理**：占位 Run 在可配置窗口内没有 Attach，由恢复扫描终态化 `canceled`（`queue_reason=NULL`、`queue_block_reason=NULL`、`outcome=spawn_timeout`）并置 `spawn_state='canceled'`；若它是 head，同一事务按 2.3 晋升/清空，避免非终态泄漏；child session/card 保留审计。
5. `queue_reason` 词汇为 `session|placement|spawn`；spawn 占位 Run 不占 group slot、不在 `session_run_queue` 中，只由 Attach 晋升。
6. spawn link 按既有 `idempotencyKey/childID` 幂等：重放返回同一 child，不创建第二个占位 Run。若 child 已有非终态 head（例如重放前已输入），后续输入按 2.3 queue/guide 规则处理，MUST NOT 再 Attach 一个新占位。`spawn_state='canceled'` 对该 child delegation 是终态；继续工作需要新的 spawn/child session，不把已取消的 child 重新当作新任务。
7. **卡片顺序（必须改代码路径）**：`EnsureChildCard` MUST 在 spawn link 事务之前由 `SubagentRunner`/fork 路径调用（独立 tasklog 事务，`parentTaskId=parent card`，按 child/request 幂等）；现有 `HookSubagentStarted` 在 `StartTurn` 之后才触发，MUST NOT 再作为卡片创建点，只做 link/验证。`internal/harnessext/subagent.go` 的顺序改为 `EnsureChildCard` → spawn/link transaction（placeholder + 四个 lineage 列）→ `StartTurn` Attach；`internal/harnessext/tasks.go` 的 hook 删除创建逻辑，仅保留可选的 link 校验。测试：crash 在 card 与 link 之间可复用同一 card；crash 在 link 与首个 input 之间仍是可 stop 的 placeholder。

## 3. 事务化停止：StopEpoch / StopBatch

### 3.1 `tenant_stop_epochs` 行与线性化协议（P0-1）

```sql
CREATE TABLE tenant_stop_epochs (
    tenant_id uuid PRIMARY KEY,
    epoch     bigint NOT NULL DEFAULT 0,
    CONSTRAINT tenant_stop_epochs_epoch_check CHECK (epoch >= 0)
);
```

**行保证**：租户 provisioning 时插入；schema 迁移对每个既有 tenant `INSERT ... SELECT tenant_id, 0 FROM tenants ON CONFLICT DO NOTHING`；所有 Run 创建路径再做一次 `INSERT ... ON CONFLICT DO NOTHING`。行永不删除。

**PostgreSQL Run 创建协议**（与触发输入/事实同一事务）：

Run 创建路径 MUST 使用新的 `BeginSessionCreatingRun`（或等价 seam）：在一个事务内先执行步骤 1-2，再锁 session、append 输入/事实并插入 Run。`kernel.Commit` MUST 把所有可能创建 Run 的输入/事实（user.message、trigger/first-input fact）路由到该 seam；MUST NOT 先走现有 `BeginSession`（session-first）再补 epoch 共享锁，否则与 BeginStop 的 epoch→session 顺序形成死锁。非 Run 的 owner commit（assistant.message/tool.result 等）不取 epoch，保持现有 session-first 路径。

1. `INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES ($1, 0) ON CONFLICT (tenant_id) DO NOTHING;`
2. `SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = $1 FOR SHARE;` — 取 `E0`，并持有共享行锁到事务结束。
3. 在会话锁内解析 active Task、lineage、队列位置，插入 `runs.created_epoch = E0`，写 Run/queue/事件。任何失败整体回滚。

**PostgreSQL BeginStop 协议**（与目标选择/更新/事件同一事务）：

0. 先按 `(tenant_id, request_id)` 查重放：存在且 `scope_hash` 相同直接返回历史结果（不递增 epoch），不同返回 `ErrStopRequestConflict`。
1. `SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = $1 FOR UPDATE;` — 不递增地先取排他行锁作为事务第一个行锁（`ensureEpoch` 先幂等 materialize 行）；随后复查 replay，并在排他锁内校验 scope 的 run/session 存在（缺失返回 typed `ErrStopScopeNotFound`，不插 row）。接著 `INSERT INTO stop_batches (..., request_id, scope_hash, epoch NULL) ON CONFLICT (tenant_id, request_id) DO NOTHING`（并发同 request id 返回 0 行时重读并比较 `scope_hash`，同 scope 返回历史结果，不同返回 conflict），再 `INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES ($1, 1) ON CONFLICT (tenant_id) DO UPDATE SET epoch = tenant_stop_epochs.epoch + 1 RETURNING epoch;` 得到 `E`，`UPDATE stop_batches SET epoch=$E`。先取 epoch 排他锁再插 `stop_batches`（其 `scope_run_id`/`scope_session_id` FK 会取 KEY SHARE 锁）保证 retention（shared epoch → session/Run）与 BeginStop（exclusive epoch → session/Run）同一全局锁顺序，且 scope 校验与 insert 之间并发 retention 无法删掉 scope Run。
2. 解析 scope 的目标 session 集合，按 `(tenant_id, session_id)` 升序 `FOR UPDATE` 锁 `sessions`。
3. 在会话锁内用条件 `UPDATE ... RETURNING` 选中并改目标 Run / Attempt（见 3.2）。
4. 写 `run_cancels`、停止事件，提交。

线性化结论：

- **创建先拿到共享锁**：BeginStop 的 upsert 在步骤 1 等待创建事务提交；创建插入 `created_epoch=E0` 的 Run 后提交；BeginStop 随后得到 `E=E0+1`，在 READ COMMITTED 的后续语句里看见该 Run，按 scope 选中它（非终态）。即“创建先 → stop 等待并看见 run”。
- **BeginStop 先拿到排他锁**：创建在步骤 2 `FOR SHARE` 等待到 stop 提交；stop 在提交前看不到未提交的 Run，也不选中它；创建随后读到 `E`，写入 `created_epoch=E`，不可能是本批目标（目标谓词要求 `created_epoch < E`）。即“stop 先 → 创建读到新 epoch”。
- BeginStop MUST 使用 PostgreSQL 默认 `READ COMMITTED`。MUST NOT 使用 `REPEATABLE READ`/`SERIALIZABLE`：旧快照可能漏掉在等待 epoch 锁期间提交的 Run。
- 目标谓词同时带 `created_epoch < E`，作为第二道防线；新 Run 的 `created_epoch >= E`（通常恰为 `E`），不会被误选。

**SQLite**：租户库单写者。BeginStop 与**所有 Run 创建/输入 append 事务** MUST 使用 `BEGIN IMMEDIATE`（事务开始即取写锁），busy 时按有界退避重试整事务。创建事务在写锁内读 `tenant_stop_epochs.epoch` 并插入 Run；BeginStop 在同一写锁内递增 epoch、选目标、更新。两者因此严格串行，不存在“读到旧 epoch 后升级写锁”的窗口。若某调用方已有 deferred 事务，MUST 在读取 epoch 前升级为写锁；升级失败则回滚重试，MUST NOT 在旧快照上继续插入 Run。

### 3.2 `BeginStop` 的目标选择与变更（P0-4）

请求带 durable 幂等键 `request_id`（HTTP 只从 body 的 `requestId` 取；缺失返回 400）：

```sql
CREATE TABLE stop_batches (
    tenant_id        uuid NOT NULL,
    stop_id          uuid NOT NULL,
    request_id       text NOT NULL,
    scope_hash       text NOT NULL,       -- SHA-256(canonical JSON{route, scope_kind, resource_id, tenant_id})
    scope_kind       text NOT NULL,
    scope_run_id     uuid,
    scope_session_id uuid,
    epoch            bigint,              -- 分配前 NULL；唯一索引仅对非 NULL
    reason           text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id),
    UNIQUE (tenant_id, request_id),
    FOREIGN KEY (tenant_id, scope_run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, scope_session_id) REFERENCES sessions (tenant_id, session_id),
    CONSTRAINT stop_batches_scope_check CHECK (
        (scope_kind = 'tenant' AND scope_run_id IS NULL AND scope_session_id IS NULL)
        OR (scope_kind IN ('run','root_run') AND scope_run_id IS NOT NULL AND scope_session_id IS NULL)
        OR (scope_kind IN ('session','session_subtree') AND scope_session_id IS NOT NULL AND scope_run_id IS NULL)
    ),
    CONSTRAINT stop_batches_scope_kind_check CHECK (scope_kind IN
        ('run','root_run','session','session_subtree','tenant')),
    CONSTRAINT stop_batches_epoch_check CHECK (epoch IS NULL OR epoch > 0)
);
CREATE UNIQUE INDEX stop_batches_epoch
    ON stop_batches (tenant_id, epoch) WHERE epoch IS NOT NULL;

CREATE TABLE run_cancels (
    tenant_id       uuid NOT NULL,
    stop_id         uuid NOT NULL,
    run_id          uuid NOT NULL,
    attempt_id      uuid,
    epoch           bigint NOT NULL,
    status_before   text NOT NULL,        -- queued|pending|running|canceling
    status_after    text NOT NULL,        -- canceling|canceled
    reason          text NOT NULL DEFAULT '',
    requested_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id, run_id),
    FOREIGN KEY (tenant_id, stop_id) REFERENCES stop_batches (tenant_id, stop_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, attempt_id) REFERENCES run_attempts (tenant_id, attempt_id),
    CONSTRAINT run_cancels_before_check CHECK
        (status_before IN ('queued','pending','running','canceling')),
    CONSTRAINT run_cancels_after_check CHECK
        (status_after IN ('canceling','canceled'))
);
CREATE INDEX run_cancels_run ON run_cancels (tenant_id, run_id);
```

算法（一个事务）：

1. **幂等插入**：先按 `(tenant_id, request_id)` 查重放（同 scope_hash 返回已有 batch，不改状态/不递增 epoch，scope_hash 不同返回 409）；否则先取 `tenant_stop_epochs` 的排他行锁（`SELECT ... FOR UPDATE`，不递增）作为本事务第一个行锁，再复查重放，然后在排他锁内校验 scope 的 run/session 存在（缺失 typed `ErrStopScopeNotFound`，不插 row；并发的 retention 需要共享 epoch 才能删旧 Run，因此不可能在校验与 insert 之间删掉 scope），再 `INSERT INTO stop_batches (..., request_id, scope_hash, epoch NULL) ON CONFLICT (tenant_id, request_id) DO NOTHING RETURNING stop_id`。
   - 返回 0 行（并发同 request_id 已提交）：重新读 batch。比较 `scope_hash`；相同则按已有 `stop_id` 读 `run_cancels`/`epoch` 返回（不递增 epoch、不改目标），不同则返回 `ErrStopRequestConflict`（409）。
   - 返回新行：继续。
2. **递增 epoch**：按 3.1 的 upsert 得到 `E`（epoch 行锁已持有），`UPDATE stop_batches SET epoch=$E WHERE tenant_id=$1 AND stop_id=$2`。
3. **锁目标 session**：按 scope 只读解析目标 session 集合（`run/root_run` 从 `runs`；`session` 一个；`session_subtree` 按 2.5 的 session-set 规则从 scope session 扩展到后代 session，目标为这些 session 的全部 Run；`tenant` 为非终态 Run 的 distinct session）。按 `(tenant_id, session_id)` 升序 `SELECT ... FOR UPDATE`。锁住后重新用条件更新解析目标 Run；epoch 排他锁保证没有新 Run 能在这些 session 创建。
4. **锁定目标 Run（显式包含已 `canceling`）**：
   - 在已锁 session 下 `SELECT ... FOR UPDATE` scope 内 `created_epoch < E` 且 `status IN ('queued','pending','running','canceling')` 的 Run，记录 `status_before`；这些被锁定的候选全部成为 target，即使后续状态不变。
   - 对候选执行条件 `UPDATE ... RETURNING`：`queued/pending→canceled`、`running→canceling`；已 `canceling` 使用 `SET status=status` 的 no-op `UPDATE ... RETURNING` 进入 affected rows，不得因为“状态没变”而丢失 target；所有从 queued 出去的 UPDATE 同时置 `queue_reason=NULL`、`queue_block_reason=NULL`。
   - target 集 = 上述 locked candidates（已终态行在 session/run 锁与 epoch 下不会进入；与 Finish 的竞争由 Run 行锁线性化）；`status_after` 以第 5 步 attempt 处理后的最终状态为准。
   - scope 谓词只允许 `run_id = scope_run_id` / `root_run_id = scope_run_id` / `session_id = scope_session_id` / `session_id IN (session_subtree session set)` / tenant。
5. **Attempt 处理（仅 running/canceling target）**：对每个 `running`/`canceling` target 先 `SELECT ... FOR UPDATE` 其 `status IN ('running','canceling')` 的 active attempt：
   - 有 active attempt 且租约仍活：attempt 置 `canceling`，Run 保持/成为 `canceling`，`status_after='canceling'`，返回 `attempt_id`；
   - 有 active attempt 但租约已过期或 `lease_until IS NULL`：该 attempt 置 `abandoned`，记入 target，pre-mutation 快照 `outcome=attempt_expired`，Run 终态 `canceled`、清 queue 字段，`status_after='canceled'`；
   - 无 active attempt：按 5.2 选最大 `lease_epoch` 历史 attempt（同 epoch 按 attempt_id）作为快照与 `run_cancels.attempt_id`，但 **MUST NOT 改写该历史 attempt**：`abandoned` 保持 abandoned→`attempt_abandoned`；`settled/failed/canceled` 保持终态→`attempt_terminal`（fail closed）；完全没有 attempt→`attempt_missing`；Run 终态 `canceled`、清 queue 字段；
   - `queued`/`pending` target 不做 attempt 选择、不改写任何历史 attempt，`run_cancels.attempt_id` 为 NULL，outcome=`queued_canceled`；槽位按 Run 状态隐式释放。
6. **队列/指针**：若目标 Run 存在 `session_run_queue` 行则置 `status='canceled'`（直接创建的 pending head 无行则 no-op）；若目标是 `queue_reason='spawn'` 的占位 Run，置 child session `spawn_state='canceled'`（即使 head 被清空，后续输入仍被拒）。若目标就是 `head_run_id` 且被直接终态化为 `canceled`（queued/pending 或无活 attempt 的 running/canceling），按 2.3 取下一个非 canceled 队列头或清空 head；若 head 目标仍为 `canceling`（有活 attempt），保留 head，待 Finish/recovery 终态化后再晋升；已 `canceling` 的 target 同样按此规则保留/晋升。非 head 的 queued 目标 canceled 后，后续 session promotion 自然跳过。
7. **写 `run_cancels`**：每个 target 一行（包括 stop 前已 `canceling` 的 Run），含 `attempt_id`（running/canceling 按 5.2 选择；queued/pending 一律 NULL）、`status_before`（锁定前快照，可能已是 canceling）、`status_after`（第 5 步后的最终状态：canceling/canceled）、reason。重复 stop 同一 Run 允许追加行（PK 含 stop_id）；终态事件只写一次。
8. **写停止事件**（见 5.3）：仍为 `canceling` 且有活 attempt 的 target 写 `run.cancel_requested`（含本批 stop_id；已 canceling 的 target 也写本批事件，dedupe 以 stop_id 区分）；直接终态化为 `canceled` 的 target（含 queued/pending、无活 attempt 的 running/canceling、以及 stop 前已 canceling 但无活 attempt 的 Run）写 `run.canceled`（带 stop_id/epoch、status_before/status_after）。事件写入目标 session 账本，在同一事务内完成。
9. 提交并返回 `StopResult{StopID, Epoch, Targets}`。`Targets` 从 `run_cancels` 读 **历史** `status_before`（锁定前）与 `status_after`（提交时）；响应另带从 `runs` 重新读的当前 `status` 与 `terminal`。重放时历史字段不变，当前字段取重放时的真值。

**返回状态**：`queued/pending` 目标提交时 `canceled`；`running`/`canceling` 有活 attempt 时 `canceling`；`running`/`canceling` 无活 attempt 或租约过期时 `canceled`。不存在“未知/推断”状态。

### 3.3 created_epoch 语义（修正 `>` / `>=`）

- Run 创建读当前 epoch `E0`，写 `created_epoch=E0`。
- 停止批次提交后 epoch 为 `E`；MUST 满足：
  - 本批目标：`created_epoch < E`；
  - 本批之后创建的 Run：`created_epoch >= E`（通常等于 `E`），不在本批目标，也不再被本批的 `run_cancels` 覆盖。
- `created_epoch` 在 retry/takeover/promotion/heartbeat 中不变；`updated_at/created_at` 只做诊断，不参与 pre/post 判断。

### 3.4 正确性论证

**命题 1（旧任务不漏）**：若 Run R 在停止事务前已提交、属于目标 scope/lineage，则 R 的行在 `created_epoch < E` 条件下被同一事务的 `UPDATE ... RETURNING` 锁定并改状态；R 的 `run_id/task_id/created_epoch` 不被新任务覆盖（新任务新行）。本地 attempt 被精确 cancel；跨进程 attempt 在 Commit/Finish/lease renew/工具边界看到 tombstone 后停止；retry/takeover 复用同一 `run_id`，claim/Commit/Finish 均检查 `run_cancels` 并拒绝执行。因此 R 不能再产生新的副作用。

**命题 2（新任务不误杀）**：停止提交后创建的 R' 在 epoch 共享锁下读到 `created_epoch >= E`，且不在停止事务的 RETURNING 集合；即使同 session/同 root/复用 head 指针，`run_id` 独立、无 `run_cancels`、本地取消只按 target run/attempt。因此 R' 不被取消/阻塞。

**命题 3（无时钟/无启发式）**：pre/post 只由 durable epoch + 不可变 run_id 决定；`updated_at`、进程/DB 时钟、promotion/heartbeat/retry 均不参与。`Unknown`/automatic/latch/skip 分类不存在。

**命题 4（跨进程/重启）**：`tenant_stop_epochs`、`runs`、`run_attempts`、`run_cancels` 均在共享 store；另一个 worker/重启后的 worker 在 claim/Commit/Finish/renew 读取同一行。崩溃在任意点，事务保证 Run 要么终态、要么有 durable cancel row；恢复只收敛 canceling → canceled，不猜 target。

### 3.5 锁顺序与死锁论证

全局锁顺序（PostgreSQL）：

1. `tenant_stop_epochs` 行；
2. tenant placement advisory lock（`keel-placement-admission:<tenant>`，仅 claim/promotion 路径）；
3. `sessions` 行（按 `(tenant_id, session_id)` 升序）；
4. `runs` 行（按 `(tenant_id, run_id)` 升序）；
5. `run_attempts` 行（按 `(tenant_id, attempt_id)` 升序）。

各路径遵守：

- Run 创建/输入 append（`BeginSessionCreatingRun`）：epoch（S）→ session（X）→ run；若同一事务内 ensure placement，则 epoch（S）→ tenant placement（X）→ session（X）→ run，preflight `EnsurePlacement` 必须独立事务先行提交；
- 非 Run owner commit（assistant/tool）：session（X）→ run，不取 epoch/placement；
- BeginStop：epoch（X）→ sessions（X，排序）→ runs（X）→ attempts（X）；不取 placement 锁，槽位释放由 Run 状态变化隐式完成；
- claim（首次启动 pending Run）：tenant placement advisory（X）→ session（X）→ run（X）→ attempt（X）；任一 placement 检查不通过时在同一事务把 Run 转 `queued/placement` + block reason；
- takeover/renew/finish/release：session（X）→ run（X）→ attempt（X），不取 placement 锁（running Run 已占槽）；Finish/head promotion 只置 `pending`，admission 留给下一次首次 claim；
- placement promotion：tenant placement advisory → session（如需要）→ run；不反向取 epoch。

因此没有“stop 持 run 等 session”“commit 持 session 等 epoch”或“Finish 持 run 等 placement”的环：需要 placement 的路径都在 session 之前取 tenant placement 锁；不需要的路径只取其后缀。SQLite 由 `BEGIN IMMEDIATE` 单写者消除行锁环。所有多行锁按上述键升序获取。

## 4. 取消收敛与租约

### 4.1 `Commit` 的 durable fence（P1-1）

所有 owner-scoped 提交（`assistant.message`、`tool.result`、`compaction`、`task.*` 在 run 内）在 kernel 事务内执行：

1. 已持有 session 行锁（`BeginSession`）。
2. `SELECT r.status, EXISTS(SELECT 1 FROM run_cancels c WHERE c.tenant_id=r.tenant_id AND c.run_id=r.run_id) FROM runs r WHERE r.tenant_id=$1 AND r.run_id=$2 FOR UPDATE`；同时校验 `(attempt_id, lease_epoch)` 是当前 active attempt。
3. 若 `status IN ('canceling','canceled')` 或存在 `run_cancels`：返回 typed `ErrRunCanceled`，不追加事件。
4. 否则在同一事务 append。

由于 stop 也锁同一 Run 行，Commit 与 stop 在 Run 行上线性化：Commit 先锁 → 事件在 stop 之前提交；stop 先锁 → Commit 看到 tombstone 被拒。worker 的合作不是唯一防线。

取消后**不得**再提交新的 `assistant.message` 或新工具调用。已经开始的工具调用的结果按真实情况记录：若其 `tool.result` 能在此之前通过 fence 则记录；fence 拒绝后由 `Finish` 以 `canceled` 终态收口，未完成的 tool call 不进入新 Run 的自动重试（见 4.2）。

### 4.2 `Finish` 的 durable fence 与最终状态（P1-1/P1-7）

`Finish` 是唯一写 `run.finished` 的路径（worker 不再先 `Commit(run.finished)`）：

1. 锁 session → run（`FOR UPDATE`）→ attempt；校验 `(attempt_id, lease_epoch)` 与当前 active attempt。
2. 读 `run_cancels`/run status：
   - `canceled`：直接按已终态返回幂等成功；
   - `canceling` 或存在 tombstone：Run 终态 `canceled`；attempt 状态 `running|canceling`→`canceled`，`abandoned`→保留 `abandoned`，`settled|failed|canceled`→保留原终态并视为不变量违例（outcome=`attempt_terminal`）；槽位按状态隐式释放，按 2.3 晋升/清空 head；
   - 无 tombstone：按 `finishStatus`：
     - 成功且无未读 guide → Run `done`，attempt `settled`；
     - 成功但有未读 guide（`moreInput`）→ Run 保持 `pending`，attempt `settled`（同一 Run 再 claim 新 attempt）；这不是失败，不消耗 `MaxAttempts` 失败预算，也 MUST NOT 写 `run.finished`；
     - 失败且失败 attempt 数 < `MaxAttempts` → Run `pending`（同一 Run，可再 claim 新 attempt），attempt `failed`；MUST NOT 写 `run.finished`（Run 未终态），重试轮次由 attempt 行与 `attempt_count` 观察；
     - 失败且失败 attempt 数耗尽 → Run `failed`，attempt `failed`。失败预算以该 Run 的 `run_attempts.status='failed'` 行数为准（`run_attempts_run` 索引覆盖），不新增计数字段；`attempt_count` 是 claim 次数诊断，不等于失败预算。
3. **`run.finished` 只由 Finish 在 Run 终态时写**：Finish 驱动的 `done/failed/canceled` 各写一条，payload 含 `runId`、`attemptId`（触发终态的 attempt）、`taskId`、`status`（`done|failed|canceled`）、turns/tokens 等；幂等 key 是 `attempt:<attempt_id>`（`KeyAttempt`）。stop/recovery/spawn/migration/admission 等非 Finish 终态路径按 4.2 终端事件合同写 `run.canceled`/`run.admission_failed` 或 status-only，MUST NOT 写 `run.finished`。`pending` 的继续轮（moreInput 或可重试失败）不写 `run.finished`，避免客户端把重试误判为 Run 完成；同一 attempt 重复 Finish 幂等，且对“已结束但 Run 仍 pending”的 attempt 重放是 no-op，MUST NOT 追加第二个事件或错误地终态化 Run。`MaxAttempts` 只统计 `failed` attempt；`settled` 的 moreInput 轮不占失败预算。
4. 若终态 `canceled`，在同一事务追加 `run.canceled`（dedupe `run-canceled:<run_id>`）。
5. 完成 checkpoint：只有未取消的 attempt 才执行；checkpoint key 为 `attempt:<attempt_id>:completion`，重复调用幂等；取消路径跳过，不使用 `context.WithoutCancel` 绕过 fence。

`Release`/abandon MUST 先校验 attempt fence，且 MUST 绑定一个实际 attempt；没有 attempt 的 release 是 stale no-op，不终态化、不写事件。`canceling` 或带 tombstone 的 Run MUST 在同一事务终态化 `canceled`：attempt `running|canceling`→置 `abandoned`（outcome=`attempt_abandoned`，即使 lease 仍活）；已 `abandoned`→保持（`attempt_abandoned`）；`settled|failed|canceled`→保持终态（`attempt_terminal`，不得改写）；写 `run.canceled`；若存在 `session_run_queue` 行则置 canceled，若它是 `head_run_id` 则按 2.3 晋升最低非 canceled 队列头或清空；MUST NOT 退回 `pending`；stale release 是 no-op。公开的 `Commit(KindRunFinished)` MUST 被拒绝；只有 `Finish` 能在同一事务内以 attempt fence 追加该事件。

最终状态词汇：

| 层 | 值 |
|---|---|
| Run | `queued, pending, running, canceling, canceled, done, failed` |
| Attempt | `running, canceling, settled, canceled, abandoned, failed` |
| `run.finished.status` | `done, failed, canceled` |
| Session 列表 `runStatus` | head Run 的状态；head 为空时取 `last_run_id` 的终态；无 Run 为空 |

**终端事件合同**（所有终态路径必须命中一行；禁止其它路径写 `run.finished`）：

| 路径 | 事件 | attempt 要求 |
|---|---|---|
| Finish done/failed | `run.finished` | 必须有触发 attempt，key `attempt:<attempt_id>` |
| Finish canceled | `run.finished` + `run.canceled` | 触发 attempt（可为 abandoned 状态），仍用 attempt key |
| Stop 直接终态（queued/pending/无活 attempt） | `run.canceled` | 无 attempt 也合法；outcome 见 5.2 决策表 |
| Recovery 终止 canceling | `run.canceled` | attempt 可无；historical terminal→`attempt_terminal`，其它/无 attempt→`recovered`（见 5.2） |
| Release/abandon 终止 canceling | `run.canceled` | attempt 必须存在；attemptless release 是 stale no-op、不写事件 |
| Spawn attach 失败/超时 | `run.canceled` | 无 attempt；outcome=`spawn_attach_failed`/`spawn_timeout` |
| Migration canceled | `run.canceled` | synthetic attempt 仅审计，`attemptId` 从事件省略；outcome=`migration` |
| Migration done/failed | **无执行事件**（status-only import） | 迁移行是审计快照；客户端从 `runs`/session 投影读终态 |
| Claim admission 不可调度（legacy/未知 estimate） | `run.admission_failed` | 无 attempt；run-scoped key，见 5.2 |

Attempt 状态转换表：

| 从 | 到 | 触发 |
|---|---|---|
| running | settled | Finish 成功 |
| running | failed | Finish 失败 |
| running | canceling | stop 命中且租约仍活 |
| running | abandoned | 租约过期/进程退出/takeover 前旧 attempt |
| canceling | canceled | Finish 见 tombstone |
| canceling | abandoned | 恢复扫描/租约过期 |
| settled/failed/canceled/abandoned | — | 终态，不再转换 |

历史日志里的 `cancelled` 只在读侧映射为 `canceled`；新写入一律 `canceled`。UI/投影按同一映射。

### 4.3 Lease / fencing 协议（P1-2）

- **本地 deadline fail-closed**：worker 保存 claim/renew 成功返回的 `Until`；每次工具调用前、每次 Commit 前检查 `now + safetyMargin < deadline`。DB renew 失败/超时不再延长 deadline；deadline 到期后停止启动新副作用。
- **长工具调用**：租约续期 goroutine 在工具执行期间继续续租；工具本身有最大边界。若租约丢失（renew 拒绝/DB 不可达），worker 取消 attempt context，标记 attempt 由 takeover/lease expiry 收敛为 `abandoned`；不能中断的外部工具按真实结果记录，不由旧 attempt 再发布新事实。
- **takeover 条件**：同一 Run、旧 attempt 租约已过期、无 `run_cancels`、Run 非终态；在 Run 行锁内把旧 attempt 置 `abandoned`，分配更大的 `lease_epoch`，插入新 attempt。partial unique 保证不会有两个 active attempt。带 tombstone 的 Run 不走 takeover，由恢复路径终态化 `canceled`。
- **重复副作用防护**：两条同时生效，不是二选一：
  1. takeover 规则禁止在旧 attempt 仍可能执行时启动新 attempt（旧租约未过期不接管）；
  2. 所有有副作用的工具使用 **attempt-independent** 幂等键（Task + logical action），跨 attempt 重试复用同一个键，外部执行核按 receipt 去重。禁止使用 attempt-scoped key 作为副作用幂等键。

### 4.4 Canceling / lease-expiry 恢复与 placement（P1-9）

- **stuck canceling**：Run `canceling` 且无 active `running|canceling` attempt（或全部租约过期）时，恢复扫描在 Run 行锁内按 stop 相同分支处理 attempt：active running/canceling 且 expired/NULL→置 `abandoned`；已 `abandoned`→保持；`settled/failed/canceled`→保持终态（fail closed `attempt_terminal`）；无 attempt→不改写。随后把 Run 置 `canceled`、写 `run.canceled`；槽位按状态隐式释放，若它是 head，按 2.3 晋升下一个非 canceled 队列头或清空 `head_run_id`。该扫描幂等，多个 worker 并发只有一个生效。
- **claim 谓词**：只选 `sessions.head_run_id = run_id` 且 `status='pending'`（首次启动，需先通过 placement admission），或 `status='running'` 且当前 attempt 租约已过期（takeover，已占槽、不再 admission），并且 `NOT EXISTS(run_cancels)` 且 `NOT EXISTS(run_attempts status IN ('running','canceling') 的未过期租约)`。`queued/canceling/canceled/done/failed` 永不被 claim；head 为 `queued` 时本会话没有可 claim 的 Run。
- **placement 槽位**：计数状态为 `pending, running, canceling`；`queued` 不占槽。canceling 有活 attempt 时仍占槽（资源还在），终态 `canceled` 时释放。session promotion 只把 head 置为 `pending`；**claim MUST 在启动前按 4.6 的完整 placement 合同原子 admission**：取 tenant placement advisory lock，再 session→run，复核 placement/组/租户配额/内存/组状态，并按 `max_concurrent_runs = 0`（无组上限）或其它 active < max 判断组槽位；任一检查不通过则 CAS `pending→queued/placement`、写 `queue_block_reason` 并结束，不得启动。placement promotion 只选 `queue_reason='placement' AND sessions.head_run_id = run_id` 且非 canceled/canceling 的行，执行 `UPDATE ... SET status='pending', queue_reason=NULL, queue_block_reason=NULL ... WHERE status='queued'`；stop 对 queued 执行 `status='canceled', queue_reason=NULL, queue_block_reason=NULL`；两者条件更新只有一个生效。placement-queued head 期间新输入 MUST 追加到 session queue，MUST NOT 新建 pending 绕过 head。
- 恢复扫描不续跑 canceling/canceled（见 supervision delta）。

### 4.5 `RunControl` 精确取消

- `RunControl` 改为 `map[attempt_id]*localAttempt`；`BeginRun(AttemptIdentity)` 注册，`Cancel(AttemptIdentity)` 只取消匹配 attempt。
- 本地没有该 attempt 时不报 settled，不触碰同 session 的新 Run；返回 durable 状态或 `canceling`。
- `OnRunStart/OnRunFinish`、hooks、事件、HTTP 响应都带完整 `RunIdentity/AttemptIdentity`。

### 4.6 Placement admission at claim（取代预输入 `GatedCommitter` reservation）

`internal/placement/committer.go` 的 `GatedCommitter.Commit` MUST NOT 在 `edge.Commit`/`BeginSessionCreatingRun` 之前调用 `gate.Admit`/`AdmitRun`，也 MUST NOT 预写 Run/queue/attempt/slot。native `user.message` 直接进入 kernel commit；Run 与触发输入在同一事务创建（2.2/3.1），claim 的 admission 才是唯一 reservation 点。若保留 preflight，只允许只读检查或 `EnsurePlacement` 写 placement 行（不写 Run/queue/slot），且 MUST 在独立的 preflight 事务中先提交；crash 在 preflight 与 commit 之间时 MUST 只有 placement 行、无 Run/queue/attempt/slot。若 placement 与 Run 创建/ spawn 在同一事务内完成，锁顺序 MUST 是 epoch → tenant placement → session → run，MUST NOT 是 placement → epoch → session；否则该 preflight/合并路径必须删除。

claim 在一个事务内按以下顺序执行；锁顺序为 tenant placement advisory lock → session → run → attempt：

1. 读 `session_placement`，按固定顺序判定（先命中先返回）：(a) 行不存在 → block `placement_unavailable`；(b) `lease_until <= now` → block `placement_lease_expired`（过期优先于 worker/epoch 判断）；(c) `worker_id != claim.WorkerID` → block `placement_lease_held`；(d) `epoch != claim.PlacementEpoch` → block `placement_epoch_mismatch`；(e) 全部通过才可 claim。只能由 holder claim，或先经 adoption/takeover 取得匹配的 WorkerID/PlacementEpoch。
2. 读 group：不存在或 `retired` → block `group_status`；`draining` → block `group_status`（不再接新 Run，由 reconciler re-home）。
3. 租户配额：`tenant_limit > 0 && activeTenant >= tenant_limit`（计数排除候选自身）→ block `tenant_quota`，不得因换组绕过。
4. 组槽位：`max_concurrent_runs = 0`（无组上限）或“其它 active `pending|running|canceling` < max”才可启动；否则 block `group_concurrency`。计数排除候选自身。
5. 组内存：`memory_limit_bytes > 0` 时必须有已知且 >0 的 estimate（取 `runs.memory_bytes`，由创建路径写入；0/未知不得伪造），且 `usedMemory`（排除候选自身）+ estimate `<= limit`；超限则 block `group_memory`。**estimate 缺失不是可排队状态**：Run 创建时对 bounded group 必须解析 estimate，解析不到就 typed `memory_estimate_unavailable` 失败、不创建 Run；若 claim 遇到 legacy/未知 estimate，Run MUST 终态 `failed`，写 `run.admission_failed`（run-scoped、无 attempt、outcome=`admission_unschedulable`），MUST NOT 写 `run.finished`；同一事务必须应用 2.3 head 规则（若它是 head，晋升最低非 canceled session queue 或清空）、若存在 `session_run_queue` 行则置 canceled（直接创建的 pending head 无 queue 行，保持无行），且不插入 attempt/不占槽。
6. 通过后 CAS `pending→running` 并插入 attempt；任一失败则 CAS `pending→queued/placement`、写 `queue_block_reason`、`queue_seq/group_id`，保持 head，不插入 attempt/不占槽。
7. 返回 blocked 是 typed 结果，不做 busy loop；Run 留在 placement 队列等 promotion。

**Owner/retry**：`placement.Service`（`EnsurePlacement`/`PromoteQueued` 的同一服务）拥有 placement reconciler，负责给无 placement 的 session 分配、给 draining/retired 组 re-home、给 `group_id/queue_seq` 为空的 placement-queued Run 补全并重试 blocked Run；在 slot release/placement lease 变化/组配置或配额变化时触发，定期 sweep 兜底。reconciler MUST NOT 调用旧 per-session `AdmitRun`（它会写旧 Run/queue/slot）；只允许 `EnsurePlacement`/adoption/lease 操作与新的 `PromoteQueued`/claim admission。trigger/compaction/bare-commit 与 user.message 走同一 Run 创建/claim 路径，不得绕过；session 创建与 spawn 事务 MUST 用独立 placement preflight 或 epoch→tenant placement→session 顺序确保 placement（或由 reconciler 接管）。

测试：`max=0` 的 pending head 直接启动、不进 placement queue；tenant quota/组内存超限/组状态/无 placement/placement lease held 各自 block 且不启动；unknown memory estimate 在 Run 创建前 typed 失败（claim 遇到 legacy 则 terminal failed，不得永久 queued）；双 worker A 持 live placement lease 时 B claim 被 `placement_lease_held` 拒绝，A 过期并 adoption 后 B 可 claim；reconciler 分配后重试成功且不调用 `AdmitRun`；preflight/commit 之间 crash 无 Run/queue/attempt/slot；代码搜索不存在 `gate.Admit`/旧 `AdmitRun` 在新 runtime 路径。

## 5. API 与事件

### 5.1 Stop API

`POST /v1/sessions/{id}/stop` 与 `POST /v1/runs/{id}/stop`（run scope）取代旧 session cancel；`POST /v1/tenants/{id}/stop` 是唯一的 tenant scope 入口。旧 `/v1/sessions/{id}/cancel` 删除；`/v1/subagents/{id}/cancel` 保留为 child session 的 `session_subtree` 映射（不是 parent session）。三条新路由 MUST 进入 access matrix（权限、租户、Bot/会话归属校验）并有矩阵测试。

请求：`{requestId (required), scope?: "session_subtree"|"session"|"root_run"|"run"|"tenant", reason?}`。路由与 scope 的允许组合固定，不兼容返回 `400 scope_route_mismatch`：

| 路由 | 允许 scope | 默认 |
|---|---|---|
| `POST /v1/sessions/{id}/stop` | `session`、`session_subtree` | `session_subtree` |
| `POST /v1/runs/{id}/stop` | `run`、`root_run` | `run` |
| `POST /v1/tenants/{id}/stop` | `tenant` | `tenant` |
| `POST /v1/subagents/{id}/cancel` | 固定映射 `session_subtree`（child session） | 无 |

路由路径 id 即该 scope 的资源：session 路由只能以路径 session 为 `scope_session_id`；run 路由以路径 run 为 `scope_run_id`（`root_run` 还要求路径 Run 的 `root_run_id = run_id`，否则 400，child later turn 应改用 `session_subtree` 或 spawn root 的 id）；tenant 路由以路径 tenant 为租户。`scope_hash = SHA-256(canonical JSON{route, scope_kind, resource_id, tenant_id})`，route 是 `session|run|tenant|subagent`，因此同一 `requestId` 换路由、换 scope 或换资源都得到 409，不会错误复用。

`/v1/subagents/{id}/cancel` 与 stop 路由同一语义与幂等：body MUST 带 `requestId`，路径 id 是 child session，映射固定 `session_subtree`（`scope_session_id=child`，不是 parent）；缺少 requestId 返回 400，未知 subagent 返回 404，同一 requestId 重放返回同一 `stop_id/epoch/targets`，同一 requestId 指向另一个 child/scope 返回 409。该路由同样进入 access matrix，并有“child 停止不误杀 parent/兄弟、重复调用不重复 epoch”的测试。

响应：

- `200 {stopId, epoch, status:"canceled", allTerminal:true, targets:[{runId, attemptId?, statusBefore, statusAfter, status, terminal}]}`：全部目标已终态；
- `202 {stopId, epoch, status:"canceling", allTerminal:false, cancelWaitMs, targets:[...]}`：至少一个 running 目标已收到 canceling，但未在等待窗口内终态；
- `409`: 相同 `requestId` 不同 `scope_hash`；session/subtree 的 session 属于 external backend 时为 `409 external_session`（不产生 stop batch；external session 没有 native Run，run 路由会 404）；
- `404`: scope 的 session/run 不存在；`400`: 缺 requestId 或 `scope_route_mismatch`。

`statusBefore/statusAfter` 是 `run_cancels` 里的历史事实（stop 提交时）；`status/terminal` 是响应时刻从 `runs` 重读的当前真值。重放同一 requestId 时历史字段不变，当前字段刷新；两者不得混用。服务端只对**本进程**注册的 attempt 等待 `cancelWait`（默认 5s，最大 30s）；远程目标不等待，直接 202。重复相同 requestId 返回同一 `stop_id/epoch` 与 target 身份。MUST NOT 在仍有非终态目标时返回 200 或声称全部已停止。

**决策/审批**：approval/decision 记录打开时 MUST 持久化 `run_id`（及 `attempt_id`，若有）。HTTP 的 app UI 确认、plugin action、plugin bridge 与 idle-only command 不属于某个 Run 的模型执行，按设计只带 session、不带 run_id，stop 不接管，它们由自身 answer/timeout 终结。Stop API MUST 按本次返回的 targets 调用 `CancelDecisions(targets)`：只取消 `run_id` 命中 target 且（若记录带 attempt）attempt 命中或 Run 终态的出入口；MUST NOT 再调用 session-wide `Decisions.CancelSession` 把同 session 的更新 Run 的问题一起取消。`run.canceled` 是 durable fallback：`keel serve` 在 recovery supervisor 启动扫描后运行一个有界 reconcile（启动一次 + 周期，`KEEL_DECISION_RECONCILE_INTERVAL`，默认 30s），按租户列举 open decision，逐条查其 `run_id` 的当前 Run 行；仅当 Run 已是 `canceled` 时调用 `CancelDecision`，无 `run_id` 的 session 问题不碰。这样崩溃窗口（Run 已 canceled、targeted 取消失败）也收敛，且不会误杀同 session 新 Run 的 approval。`decisionsCancelled` 返回 target-scoped 计数；run-scoped stop 与同 session 新 Run 的 open approval 有测试断言新 approval 保留。

### 5.2 事件注册与 payload

新增 kernel kinds：

- `run.cancel_requested`：每个 running/canceling 目标在 stop 事务内一条；payload `{stopId, epoch, scopeKind, scopeId?, runId, attemptId?, taskId, statusBefore, statusAfter, reason}`；dedupe key `stop-run:<stop_id>:<run_id>`。
- `run.canceled`：每个目标到达终态 canceled 时一条；payload `{stopId?, epoch?, scopeKind?, scopeId?, runId, attemptId?, taskId, status:"canceled", statusBefore, statusAfter, outcome:"queued_canceled|attempt_canceled|attempt_expired|attempt_abandoned|attempt_terminal|attempt_missing|recovered|migration|spawn_attach_failed|spawn_timeout", reason?}`；dedupe key `run-canceled:<run_id>`。`statusBefore/statusAfter` 必须随事件持久化（queued→canceled、pending→canceled、running→canceling→canceled、attempt_expired→canceled 等），使客户端无需回读即可展示“从哪到哪”；Stop 直接终态化时取锁定前/提交时状态，Finish/recovery 写事件时 `statusBefore` 取事务内当前 status（通常 `canceling`）、`statusAfter='canceled'`；Release/abandon 取锁定当前 status（通常 `canceling`）、statusAfter=canceled；spawn attach/timeout 取 statusBefore=`queued`、statusAfter=`canceled`；Release/spawn 事件均无 stop id/scope，recovery/migration 省略 scope。
  - **outcome 决策表（按顺序首次命中；输入是终态化前的锁定快照，stop 后续把 attempt 置 abandoned 不改变 outcome）**：

    | 顺序 | 条件 | outcome |
    |---|---|---|
    | 1 | 触发者是 spawn 未启动超时（`queue_reason='spawn'`、`start_seq=0`、无首个输入） | `spawn_timeout` |
    | 2 | 触发者是 spawn Attach 失败 | `spawn_attach_failed` |
    | 3 | 触发者是 migration | `migration` |
    | 4 | 触发者是 recovery sweep canceling，且 attempt.status IN (`settled`,`failed`,`canceled`) | `attempt_terminal`（保留终态，fail closed；不写回 abandoned） |
    | 5 | 触发者是 recovery sweep canceling（其它 attempt 状态/无 attempt） | `recovered`（含 expired/abandoned；不覆盖 spawn timeout） |
    | 6 | 触发者是 Release/abandon 终止 canceling/tombstoned Run 且 attempt.status IN (`running`,`canceling`,`abandoned`) | `attempt_abandoned`（attempt 必须存在；running/canceling→abandoned，已 abandoned 保持；terminal attempt 不匹配本行） |
    | 7 | stop 直接终态且 Run.status IN (`queued`,`pending`) | `queued_canceled`（含 spawn placeholder 被 stop 直接取消） |
    | 8 | 无 attempt 行 | `attempt_missing` |
    | 9 | attempt.status = `abandoned`（无论 lease 是否未过期） | `attempt_abandoned` |
    | 10 | attempt.status IN (`settled`,`failed`,`canceled`) | `attempt_terminal`（Run 仍非终态的不变量违例，fail closed 为 canceled） |
    | 11 | attempt.status IN (`running`,`canceling`) 且 lease 已过期或 `lease_until IS NULL` | `attempt_expired` |
    | 12 | attempt.status IN (`running`,`canceling`) 且 lease 仍活 | 不终态，保持 canceling；后续 Finish → `attempt_canceled` |

  - **attempt 选择规则（仅 running/canceling target 或 recovery canceling）**：stop 先锁 `running|canceling` active attempt；若没有 active attempt，取该 Run `lease_epoch` 最大的一条历史 attempt（同 epoch 按 `attempt_id`）作为快照/`run_cancels.attempt_id`，但 MUST NOT 改写它；完全没有 attempt 行才 `attempt_missing`。`queued`/`pending` target MUST NOT 选择历史 attempt，`run_cancels.attempt_id` 为 NULL，outcome=`queued_canceled`。Recovery 的 canceling Run 沿用同一选择，存在 attempt 时可在 `run.canceled` 携带 attemptId。Finish 固定使用触发 Finish 的 attempt，不按历史选择。
  - **Finish override**：Finish 见 tombstone 时用 pre-Finish 快照；attempt `running|canceling` → `attempt_canceled`（Finish 是终态化者，lease 过期不改为 attempt_expired）；`abandoned`→`attempt_abandoned`；`settled/failed/canceled`→`attempt_terminal`（保留原终态）。同一 Run 仍只写一条 `run.canceled`（dedupe key），outcome 取首次终态化路径。
- `run.admission_failed`：claim admission 判定 Run 不可调度（legacy/未知 memory estimate）时一条；payload `{runId, taskId, status:"failed", outcome:"admission_unschedulable", reason}`，无 `attemptId`；dedupe key `run-admission-failed:<run_id>`。与 Run 置 `failed`、head 晋升/清空、若存在 queue 行则 canceled 在同一事务；MUST NOT 写 `run.finished`。ClassSystem bookkeeping，不进入 transcript。

`run.finished` payload 增加 `runId/attemptId/taskId`；key 改为 attempt-scoped（`KeyAttempt`）。`CommitRequest.RunID` 改为 `AttemptID`（`KeyRun` 删除）；`RunScope` 字段袋删除。

三类停止/准入事件都是 `ClassSystem` bookkeeping，不进入 transcript；写入目标 session 账本，SSE 按正常 seq 回放，无合成事件。直接终态化目标（queued/pending 或无活 attempt 的 running/canceling）在 stop 事务里写 `run.canceled`，不需要新 attempt；admission failure 只写 `run.admission_failed`。

### 5.3 事件/投影测试

- registry 精确列表与 store 常量一致，包含 `run.admission_failed`；
- admission failure：只写一条 run-scoped `run.admission_failed`、无 attemptId、无 `run.finished`；failed head 的 queued successor 同事务晋升；
- stop 批量 queued + running 的事件序列：queued 只有 `run.canceled`；有活 attempt 的 running 先 `run.cancel_requested`，Finish/恢复后 `run.canceled`；无活 attempt 的 running 直接 `run.canceled`；
- outcome 决策表测试：abandoned（lease 未过期）→`attempt_abandoned`、settled/failed/canceled→`attempt_terminal`、无 attempt→`attempt_missing`、expired→`attempt_expired`、recovery expired→`recovered`、recovery terminal historical→`attempt_terminal`（不被改写）；
- 重放同一 stop requestId 不追加第二组事件；
- 断线重连用 `Last-Event-ID` 能读到停止事件；
- 旧 `run.finished.status:"cancelled"` 读侧映射为 `canceled`。

## 6. Task / CU 身份

### 6.1 工具上下文

`RunIdentity`（无 `Automatic`）随 attempt context 传入工具、hooks、subagent/team、plugin trusted context。`principal.RunID` 是 Run，新增 `AttemptID`；`approve`/`notify` 的请求键继续使用 **RunID**（同一 Run 的 retry 收敛到同一问题/通知），`run.finished` 使用 **AttemptID**。审计所有 `scope.RunID` 使用点：approve、notify、plugin context、netbridge、plugincontext envelope 全部改为 typed 字段，禁止把 attempt id/tool-call id 当 run id；缺少 RunID 的 plugin context MUST fail closed，不得用 tool call id 冒充。

### 6.2 CU `command.task_id` 优先级（P1-8）

Desk contract v1 wire 字段不变；Keel 侧注入语义明确为：

1. durable Task 身份（`RunIdentity.TaskID`）MUST 胜出；完整 `task_id = <task_id>/<app-segment>`。
2. app segment 由模型参数提供（显式 app/segment 字段）；模型**不提供**完整 task identity。app segment 缺失时 fail closed `INVALID_ARGS/task_id_required`，不注入不完整 id。
3. 模型提供的 `command.task_id` 只允许是不含 `/` 的 app segment；任何完整或含 `/` 的值返回 typed `task_id_conflict`，不静默覆盖。
4. `DESK_CU_TASK_ID` 只在显式单任务部署（`KEEL_CU_SINGLE_TASK=1`）使用；普通部署 MUST NOT 回退 env 冒充。
5. 无 durable Task 且非单任务部署：fail closed `INVALID_ARGS/task_id_required`，不调用 Desk；禁止 session/run/request 冒充。
6. Keel 的工具结果（不是 CU command wire）MUST 暴露本次 `idempotency_key`，供模型在 `E_TIMEOUT`/断连后回显；Desk contract v1 字段不变。
7. 组合后的 `<task_id>/<app-segment>` MUST `<=128` 字符且 app segment 非空、不含 `/`；超长/空 segment fail closed `INVALID_ARGS/task_id_required`（不截断、不哈希）。

### 6.3 逻辑动作幂等台账

```sql
CREATE TABLE cu_action_ledger (
    tenant_id           uuid NOT NULL,
    task_id             uuid NOT NULL,
    logical_action_id   text NOT NULL,     -- 模型 tool-call id 或调用方稳定 id
    idempotency_key     text NOT NULL,     -- UUIDv5(task_id + logical action)
    run_id              uuid,
    attempt_id          uuid,
    owner               text NOT NULL DEFAULT '',   -- 派发进程身份
    owner_epoch         bigint NOT NULL DEFAULT 0,  -- 进程启动代
    owner_lease_until   timestamptz,
    state               text NOT NULL,     -- prepared|dispatched|succeeded|failed|unknown
    command_fingerprint text NOT NULL DEFAULT '',   -- SHA-256(canonical command)
    result_payload      text NOT NULL DEFAULT '',   -- succeeded 时持久化的 receipt/结果（canonical JSON）
    failure_payload     text NOT NULL DEFAULT '',   -- failed 时持久化的失败原因（canonical JSON）
    resend_count        int NOT NULL DEFAULT 0,     -- unknown/expired/failed 后同 key 重发次数，最多 1
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, task_id, logical_action_id),
    UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT cu_action_ledger_key_len_check CHECK (char_length(idempotency_key) <= 200),
    CONSTRAINT cu_action_ledger_resend_check CHECK (resend_count >= 0 AND resend_count <= 1),
    CONSTRAINT cu_action_ledger_result_check CHECK
        ((state = 'succeeded' AND result_payload <> '') OR (state <> 'succeeded' AND result_payload = '')),
    CONSTRAINT cu_action_ledger_failure_check CHECK
        ((state = 'failed' AND failure_payload <> '') OR (state <> 'failed' AND failure_payload = '')),
    CONSTRAINT cu_action_ledger_owner_lease_check CHECK
        (state NOT IN ('prepared','dispatched') OR owner_lease_until IS NOT NULL),
    CONSTRAINT cu_action_ledger_state_check CHECK
        (state IN ('prepared','dispatched','succeeded','failed','unknown'))
);
```

- 所有权：CU dispatch 层（`internal/deskcu`/harnessext）在调用 sidecar **之前**写 `prepared`，派发前写 `dispatched`，并写入 `owner/owner_epoch/owner_lease_until`；收到 receipt 后写 `succeeded/failed/unknown`。与账本同一 store，RLS tenant scoped。
- **owner lease 与状态 CAS**：执行中的 dispatch MUST 周期性续 `owner_lease_until`（心跳，短于租约）；所有状态转换用 `WHERE tenant_id=? AND task_id=? AND logical_action_id=? AND owner=? AND owner_epoch=?` 的 CAS，旧 owner 的迟到写入被拒。`prepared`/`dispatched` 行的 `owner_lease_until` MUST NOT 为 NULL（schema CHECK）；NULL 视为 invalid/expired，绝不算 live，可被恢复/接管。租约过期后：
  - `prepared`：owner 租约仍活时同 key 命中返回 `in_progress`，不得改 owner/state 或再次派发；租约过期后可被新 owner 接管（同 key/fingerprint，`owner_epoch` 增大），尚未派发，安全；
  - `dispatched`：owner 租约仍活时同 key 命中返回 `in_progress`，绝不二次派发；租约过期后先由恢复扫描按 CAS 置 `unknown`，MUST NOT 自动重发；
  - `succeeded`：命中直接返回持久化的 `result_payload`，绝不重发；
  - `failed`：命中返回持久化的 `failure_payload`；只有调用方显式重试且策略判定可重试、且 `resend_count=0` 时，才用同 key CAS 重新 `prepared` 并把 `resend_count` 置 1，否则返回 `action_unresolved` 或要求新的逻辑动作/key（不允许无界同 key 重试）；
  - `unknown`：命中返回 unknown 并要求调用方回显/确认；同 key 重试可 CAS `unknown→prepared`，仅当 `resend_count=0` 时把 `resend_count` 置 1 并增大 `owner_epoch`，之后只重发一次；`resend_count=1` 时返回 typed `action_unresolved`，不得再自动重发，需人工解决或新逻辑动作；恢复扫描自身永不自动重发。
  这些命中语义对 prepared/dispatched/succeeded/failed/unknown 五态全部显式定义，不允许“命中即重发”或“命中即成功”的二选一模糊；`result_payload`/`failure_payload` 是 `succeeded`/`failed` 命中时的唯一返回来源。
- 重试检测（优先级固定）：
  1. call 带 `idempotency_key`：先按 `(tenant_id, idempotency_key)` 查台账；命中则校验 `task_id` 一致并**复用该行及其 `logical_action_id`**（新 tool-call id 只是本次调用的别名，不再新建动作）；未命中则按新动作插入，key 用调用方给出值。带 key 但同一 `(task_id, logical_action_id)` 已有不同 key → `idempotency_key_conflict`；同一动作 fingerprint 不同 → `idempotency_key_conflict`。
  2. call 不带 key：按 `(task_id, logical_action_id)` 查；命中复用其 key；未命中 mint 新 key。
  3. `E_TIMEOUT`/断连：receipt 置 `unknown`；模型重试必须回显工具结果里的 key（additive 字段，contract v1 不变）。新 tool-call id + 旧回显 key 走第 1 条，复用旧动作，不产生第二个 key。
- 崩溃恢复：只把**本进程 owner/owner_epoch** 或 `owner_lease_until` 已过期的 `prepared/dispatched` 行置 `unknown`，MUST NOT 把其它活跃进程的行 blanket 置 unknown；永不自动重放；下次同动作读回同一 key。
- `command_fingerprint = SHA-256(canonical command)`；同一 `(task_id, logical_action_id)` 的 fingerprint 必须一致，否则 `idempotency_key_conflict`。
- key 不按命令内容哈希、随机数或时间戳生成；同一逻辑动作跨 attempt/Run 重试复用，新逻辑动作新 key。

## 7. 迁移、投影与保留

### 7.1 schema 迁移

Alpha 零兼容，不做双写/旧字段别名：

1. `ALTER TABLE runs RENAME TO runs_v1_legacy`；创建新 `runs/run_attempts/session_run_queue/tenant_stop_epochs/stop_batches/run_cancels/cu_action_ledger` 与索引；`approval_provenance`/decision 记录新增 `run_id`、`attempt_id`（legacy 行 nullable）与按 run 查询索引。
2. 每个 tenant 确保 `tenant_stop_epochs` 行；`task_cards` 初始卡补齐（tasklog `EnsureCard`，含账本事件）；迁移前校验 `origin='session' AND parent_task_id IS NULL` 每会话至多一张，冲突则 fail migration 并报告，不静默删除。**补齐顺序**：对每个 session 先查现有卡片；已有卡片（含 legacy child card、`parent_task_id` 非空的 child 初始卡）时 MUST 直接复用该 session 的 `origin='session'` 卡（多条按 `created_at, task_id` 取最早；没有 `origin='session'` 卡时才取最早任意卡）作为 `active_task_id`，MUST NOT 再 mint 第二张 initial；只有完全无卡的 session 才创建初始卡。legacy child session 的既有 child card 优先于新建，避免迁移后出现两张 initial/第二 Task。测试覆盖 legacy child session 已带 child card 的场景。
3. 对每条 legacy `runs` 行：
   - 取其 session 的 active/initial card 作为 `task_id`；
   - `done`→`done`，`failed`→`failed`；`pending/running/queued`→`canceled`（Alpha 升级不迁移半途执行，`last_error='migration: reopen required'`）；
   - 复制 `cursor_seq/read_watermark/pending_input/group_id/queue_seq/memory_bytes`；`created_epoch` 取迁移时 tenant epoch；`start_seq=0`；`attempt_count=legacy.attempts`；`queue_reason=NULL`、`queue_block_reason=NULL`（迁移行均为终态）；`root_run_id=自身`、`parent_run_id=NULL`；
   - 新增一条 synthetic attempt：`done→settled`、`failed→failed`、`migration canceled→canceled`，`owner='migration'`、`lease_epoch=1`，loadout 复制；`kind='migration'`。`attempt_count` 保留 legacy 计数，但只生成这一条 synthetic attempt 代表最终状态，MUST NOT 伪造 N 条 attempt 行；两者语义不同并有测试断言。
   - 仅 migrated canceled 行写 `run.canceled`（`statusBefore=legacy.status` 的 `pending|running|queued`、`statusAfter='canceled'`、`outcome='migration'`，无 stop id；migrated row 的 synthetic attempt 仅审计，事件的 `attemptId` 省略），使客户端看到终态；done/failed 行不写 `run.finished`（迁移行是审计快照，不是一次新执行），也不写取消事件；
   - 更新 `sessions.last_run_id`；`head_run_id=NULL`；`active_task_id=card`；`lineage_root_run_id=该迁移 Run 的 root（自成一棵树）`；`spawn_parent_session_id/spawn_parent_run_id/spawn_root_run_id=NULL`（旧 in-flight lineage 不可重建，重开任务从新树开始）。
4. **legacy open decisions**：迁移前打开的 approval/decision/provenance 行没有 `run_id`，MUST NOT 猜测绑定到 session 的某个 Run。迁移时 MUST 把所有这些 open 行关闭为 `expired`（或等价终态），写审计字段 `closed_reason='migration:no_run_identity'`，并在同一迁移事务记录计数；用户需要重新发起审批。历史已关闭行保留 nullable `run_id` 供审计；迁移后新写入 MUST 带非空 `run_id`。测试覆盖 legacy open decision 被关闭且不会在迁移后命中新 Run。
5. `session_placement` 保留；`run_duration_samples` 保留；placement 槽位按新 status 重算（迁移行都终态，不占槽）。
6. 验证后删除 `runs_v1_legacy`。SQLite 每个 tenant 库用版本化迁移、`BEGIN IMMEDIATE`，同步骤；测试旧 `runs` fixture、旧 pending/running 行、旧 session 列表、legacy child card、legacy open decision。
7. 所有新表加入 `rlsTenantTables`、`ready.go` 表/列探测、SQLite tenant guard trigger 清单；`tenant_stop_epochs` 的 RLS 按 tenant 隔离。

### 7.2 会话列表/摘要投影

- `GET /v1/sessions` 不再 `LEFT JOIN runs` 一行一 session；改为：
  `LEFT JOIN runs ar ON ar.run_id = s.head_run_id`，`LEFT JOIN runs lr ON lr.run_id = s.last_run_id`；`runStatus = COALESCE(ar.status, lr.status, '')`。
- 迁移后旧 interrupted session 显示 `canceled`（不是 running）；无 Run 的 session 为空；多个 Run 不会产生重复 session 行。
- `lastSeq` 仍来自 `sessions.next_seq-1`；`lastMessageAt` 不变。

### 7.3 保留/清理

- 非终态 Run/Attempt 永不清理；非终态 Run 的 `session_run_queue` 行永不清理。
- 终态 Run/Attempt/`run_cancels` 默认保留 90 天（配置，最小 30 天），按 tenant 分批清理。清理按 lineage 叶子优先：仍有未清理后代或非终态后代的 Run MUST NOT 被清理。**引用保护**：删除 Run R 前 MUST 检查不存在**其它**存活 Run（`run_id <> R`）的 `parent_run_id=R` 或 `root_run_id=R`；“存活”指任何尚未清理的其它 Run，包括仍在审计窗口内的终态 Run。MUST 排除候选自身，否则 top-level Run 的 `root_run_id=self` 会永久自锁；child later turn 的 `root_run_id` 指向 spawn root 时仍会保留该 root。仍有引用时保留 R；不采用“清理时改写/置空指针”，避免隐藏历史。
- **有界分页与生产排空**：单事务按 `(updated_at, run_id)` keyset 游标最多选/锁/清理 `BatchSize` 个终态 Run（含由旧 stop batch 展开的 target+scope 闭包），返回 `HasMore`/`NextCursor`；被守卫跳过或被延期的 seed 也推进游标，因此最老的一页全是受保护 Run 时不会把后续过期 Run 饿死。生产入口（`RunRunHistoryRetention` → `PruneRunHistoryAllTenants`）每 tenant 在同一轮 sweep 内沿游标连续翻页直到 `HasMore=false` 或达到 `PruneRunHistoryMaxPages` 上限（命中上限记录 `Capped` 并留待下一轮从最老过期 Run 继续），不得只处理单页后等待下个 interval。**簇大小上限**：一个旧 stop batch（或经由共享 Run 相连的旧 batch 闭包）的全部 target+scope Run 必须装进同一事务的 `BatchSize` 预算；装不下时整批延期（`DeferredBatches` 计数并由 scheduler 记录日志），不部分加锁/部分清理、不移除 batch 或 `run_cancels`，对应 seed 仅受数据库引用守卫保护；运维可用更大的 `BatchSize` 做专用有界批次以清理该超大簇（单事务仍受该值约束）。
- **删除守卫与 FK 顺序**（PG 与 SQLite 一致，`session_run_queue` 的 FK 无 ON DELETE）：删除任何子行之前，先对候选 Run 计算全部守卫：非终态/未清理后代、其它存活 Run 的 `parent_run_id/root_run_id` 引用、仍保留的 stop batch（`run_cancels` 或 `stop_batches.scope_run_id = R` 的直接 FK，两者任一命中即算）。任一守卫命中就 **整簇跳过**（Run、queue、attempts、run_cancels 全部不动），MUST NOT 先删 queue/attempts 再发现 Run 保留。只有全部守卫通过，才在同一事务删除该批全部 `run_cancels` 和 `stop_batches`（batch 的全部目标含 scope_run_id 都过保留期）、该 Run 的 `session_run_queue` 行（queued/promoted/canceled 全状态）、不再被任何 batch 引用的 `run_attempts`，最后删 `runs`。`session_run_queue` 行 MUST 在 Run 删除前显式删除或随 Run 级联删除；不得让 FK 阻止清理，也不得留下指向已删 Run 的队列行。保留期测试 MUST 覆盖：先删 runs 失败、三种 queue 行、batch 未过期时整簇保留、root 被引用时其 attempts/queue 不被先删、空 batch 的 scope_run_id 直接引用。
- 按 stop batch 处理：仅当该批全部目标 Run **且 scope_run_id 指向的 Run** 都过保留期时，才在同一事务删除该批 `run_cancels` 和 `stop_batches`；否则保留 batch（不设 ON DELETE SET NULL，避免 composite FK 把 tenant_id 置空）。
- **空批次/无 scope Run 的幂等窗口**：`stop_batches` 即使没有任何 `run_cancels`（scope 内无目标）或 `scope_run_id IS NULL`（session/tenant scope），也 MUST 至少保留 `max(stopReplayWindow, 24h)`；该窗口内同 requestId 重放仍返回原 stop_id/epoch。窗口结束后才可删除；不得因为“无目标 Run 可保留”而立即清掉批次。清理后重放按新 stop 处理（见下）。
- 再删除无未清理后代/无引用的 `runs`；并清空 `sessions.head_run_id/last_run_id` 指向被清理行的指针。`session_run_queue` 的清理与指针清空在同一事务完成。
- `stop_batches` 的 requestId 幂等保证只在批次存在期间成立；清理窗口外重放 MUST 视为新 stop：分配新的 stop_id/epoch，按当前 Run 状态重新解析 targets，不得返回旧 batch，也不得因旧 scope_hash 不存在而误报 409；响应文档写明该窗口。空批次也受 `max(stopReplayWindow,24h)` 保护。
- `task_cards`/task 账本按既有账本保留策略，不随 Run 清理删除；CU 台账保留到 `max(Task 存在期, 90 天)`。
- `approval_provenance`/decision 与 `cu_action_ledger` 的 `run_id`/`attempt_id` 是历史值引用，无 FK；Run/Attempt 清理后可能悬空，读取方 MUST NOT 把它当作仍存活的 Run，也不得据此重放/恢复。它们按各自保留策略清理（approval 随账本、CU 到 `max(Task 存续, 90 天)`），不随 Run 级联删除，retention MUST NOT 清空或改写这些历史指针。`cu_action_ledger.idempotency_key` 与 `task_cards` 一样 `<=200` 字符。

## 8. 破坏性变更与备选方案

Owner 允许破坏性更新，Alpha 零兼容：

- schema：替换 per-session `runs` 形状；新增 stop/attempt/queue/ledger 表；无旧列别名/双写。
- Go 接口：`kernel.Lease`、`CommitRequest`、`FinishRequest`、`RunControl`、`SubagentRunner`、`RunScope`、事件结构直接更新；所有调用方同 PR 更新。`internal/placement/committer.go` 的预输入 `GatedCommitter` admission/reservation 删除；placement admission 只在 claim（4.6）执行，native input 直接进入 `BeginSessionCreatingRun`。
- API/事件：stop/cancel 路由、响应、事件字段升级；旧客户端 Alpha 升级。
- 已存在的 task card id 不重写；新 id 不再派生。

拒绝的备选：

1. 继续业务层 heuristic（#516 方向）：跨进程无权威 gate、时间戳不可靠；拒绝。
2. 仅给 `runs` 加 run_id 列但保留 session 行复用：无法在事务中冻结停止目标；拒绝。
3. 单进程内存停止表：多 worker/重启失效；拒绝。
4. 新建第二个 `tasks` 表或 FK 到 `internal/durable.tasks`：身份双源/调度耦合；拒绝。
5. `created_epoch > E` 的严格大于语义：新 Run 等于 E 会被误判；拒绝，统一用 `< E` 目标 / `>= E` 新 Run。

## 9. 验收

- `openspec validate keel-durable-run-lifecycle --strict` 通过；proposal Modified Capabilities 与 delta 一一对应。
- 双连接确定性交错测试（PG 与 SQLite）：
  - 创建先持 epoch S → stop 等待 → 创建提交 → stop 选中介入的 Run；
  - stop 先持 epoch X → 创建等待 → stop 提交 → 创建读新 epoch，Run 不在目标；
  - pending→claim 与 running→finish 分别与 stop 交错，断言 claim/finish 看到 canceling 后收敛，不产生新 attempt/副作用；
  - BeginStop 持 epoch 等 session 与 `BeginSessionCreatingRun` 并发：后者必须先阻塞在 epoch，不形成 session↔epoch 死锁。
- head/queue：placement-queued head + 新输入入队不绕过；queued head 终态晋升下一个非 canceled；非 head pending 一致性测试；spawn placeholder stop-before-input 拒绝首个输入（即使 head 已清空）。
- kill -9/多 worker/租约过期：旧 attempt 被拒写，新 attempt 继承同一 Run/Task，canceling 无活 attempt 被收敛 canceled，slot 释放。
- 迁移：旧 pending/running session 列表显示 canceled，不重复、不悬空；RLS/readiness/guard 覆盖新表。
- 代码搜索：main 不新增 `Automatic/RunGeneration/LatchState/SkipCancel/DurableOnly`；不存在时间戳 pre/post 判断；不再有 `InitialTaskID/IdempotentTaskID` 派生；不存在第二个 `tasks` 表/FK。
- Task/CU：同一 Task 跨 Run/Attempt 的 CU key 稳定；新 Task 新 key；模型 task_id 冲突 fail closed；ledger 崩溃恢复不自动重放。
- 独立子代理复核 MERGE（P0=0/P1=0），迁移/事件/API 文档更新。

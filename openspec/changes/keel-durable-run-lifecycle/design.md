# Design: keel-durable-run-lifecycle

## 1. 问题重述（为什么这是身份/接口问题）

Keel 当前把“会话”当成“运行”：

- `runs` 表主键是 `(tenant_id, session_id)`；一行同时承载队列状态、`attempts`、`cursor_seq`、`lease_until`、`owner_epoch` 等。一个新用户任务把旧行从 `done`/`failed` 改回 `pending`，旧 Run 的身份就消失了。
- `RunControl` 的本地执行表是 `map[kernel.Scope]*localRun`（key 只有 tenant/session）；worker 的 `RunID` 是随机 UUID，只存在进程内；lease 只有 session scope。
- 取消接口只接受 session scope，因此业务层面对“这个 session 现在有没有旧 run、旧 run 是不是已被新任务替换、自动 retry 是不是同一个任务、另一个 worker 是否还在跑”只能猜测。PR #516 的 `AttemptID/RunGeneration/Automatic/LatchState/SkipCancel/DurableOnly` 与快照重读都是这种猜测的产物。
- 停止不是“把 session 状态置为 cancelled”这么简单：停止有一个**时间点/批次**语义——批次之前已经创建的逻辑任务应停止，批次之后创建的新任务不能被误杀；而 retry/takeover 是同一逻辑任务，不能装成新任务逃掉。这个语义只能由持久化身份 + 事务快照提供。

根因一句话：**Keel 缺少不可变的逻辑执行身份（Task/Run/Attempt），以及在这个身份上原子定义的停止批次；所有取舍都是这个缺失的上层症状。**

## 2. 目标模型

### 2.1 Task

Task 是用户/业务语义上的逻辑任务身份，跨 Run、Attempt、retry、worker 接管稳定存在。

```sql
CREATE TABLE tasks (
    tenant_id   uuid NOT NULL,
    task_id     uuid NOT NULL,           -- 稳定逻辑任务身份；不由 session/run/request 派生
    session_id  uuid,                    -- 可空：trigger/系统任务
    title       text NOT NULL DEFAULT '',
    status      text NOT NULL,           -- open|closed
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, task_id)
);
```

- 现有 `tasklog` 卡片如需关联，可用 `task_id` 关联/投影；本 change 只冻结稳定 Task 身份与 Tool 注入来源。
- CU `command.task_id` 由 `<task_id>/<app-segment>` 组成；**禁止**用 session_id/run_id/request_id 冒充 task_id。

### 2.2 Run

Run 是一次逻辑执行请求；每次“新任务/新 turn/新 trigger fire”创建新的 Run，**永不复用**。

```sql
CREATE TABLE runs (
    tenant_id       uuid NOT NULL,
    run_id          uuid NOT NULL,
    session_id      uuid NOT NULL,
    task_id         uuid NOT NULL,
    kind            text NOT NULL,       -- user_turn|trigger|team|subagent|compaction...
    status          text NOT NULL,       -- queued|pending|running|canceling|canceled|done|failed
    parent_run_id   uuid,                -- 直接创建者（subagent/team member 等）
    root_run_id     uuid NOT NULL,       -- 创建时冻结的根 run；lineage 查询无需递归猜测
    created_epoch   bigint NOT NULL,     -- 创建时租户 durable stop_epoch 快照
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id),
    UNIQUE (tenant_id, session_id, run_id),
    -- 可选：同一 session 的排队指针表而非唯一活动约束；由 queue 表管理
    FOREIGN KEY (tenant_id, task_id) REFERENCES tasks(tenant_id, task_id)
);
CREATE INDEX runs_active_by_session ON runs (tenant_id, session_id, status);
CREATE INDEX runs_lineage ON runs (tenant_id, root_run_id, parent_run_id);
```

会话调度不再依赖“覆盖同一行”：

- `session_run_queue(tenant_id, session_id, seq, run_id, status, ...)` 或 `sessions.active_run_id` 表达排队/当前执行；
- `runs.status` 是 Run 自身不可变生命周期；从 `done` 到再次运行必须是 **新的 run_id**，旧 Run 记录保留（审计/取消目标可精确回查）。
- 初始实现可保留事件游标在 Run 或 session 的 read-watermark 中，但不得让新的 Run 覆盖旧 Run 的状态字段。

### 2.3 RunAttempt

一次实际执行尝试（worker claim/lease）是 Attempt，不把 attempt 身份塞进 Run 的可变字段：

```sql
CREATE TABLE run_attempts (
    tenant_id       uuid NOT NULL,
    attempt_id      uuid NOT NULL,
    run_id          uuid NOT NULL,
    owner           text NOT NULL,
    lease_epoch     bigint NOT NULL,     -- 单调 fencing token
    status          text NOT NULL,       -- running|settled|abandoned|canceled|failed
    lease_until     timestamptz,
    started_at      timestamptz NOT NULL DEFAULT now(),
    ended_at        timestamptz,
    PRIMARY KEY (tenant_id, attempt_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs(tenant_id, run_id)
);
```

- retry / lease 到期接管创建新的 `attempt_id` + 新 `lease_epoch`，但 `run_id`、`task_id`、`created_epoch` 不变。
- 旧 attempt 的 fencing 拒绝一切写入/副作用（现有 kernel owner_epoch/fencing 思路扩展为 per-attempt lease_epoch）。
- `kernel.Lease` 直接携带不可变四元组：`RunID, AttemptID, TaskID, Epoch`（`Scope` 只作 session 指针，不再作为取消身份）。

```go
type RunIdentity struct {
    TenantID uuid.UUID
    SessionID uuid.UUID
    TaskID   uuid.UUID
    RunID    uuid.UUID
    RootRunID uuid.UUID
    ParentRunID uuid.UUID // optional
    Epoch    int64        // durable stop/latch epoch at creation
    Automatic bool        // retry/takeover origin (same Task/Run)
}
type AttemptIdentity struct {
    RunIdentity
    AttemptID uuid.UUID
    LeaseEpoch int64
}
type Lease struct {
    Run   RunIdentity
    Attempt AttemptIdentity
    Until time.Time
    PendingInput bool
    ReadWatermark int64
}
```

`RunIdentity`/`AttemptIdentity` 取代 `harnessext.RunScope` 临时字段袋（`AttemptID string`、`RunGeneration`、`Automatic`、`LatchState`、`SkipCancel`、`DurableOnly` 全部删除）。

### 2.4 事务化停止：StopBatch / StopEpoch

per-tenant 单调 epoch 持久化：

```sql
CREATE TABLE tenant_stop_epochs (
    tenant_id uuid PRIMARY KEY,
    epoch     bigint NOT NULL DEFAULT 0
);
CREATE TABLE stop_batches (
    tenant_id   uuid NOT NULL,
    stop_id     uuid NOT NULL,
    epoch       bigint NOT NULL,
    scope_kind  text NOT NULL,           -- tenant|session|run|root_run
    scope_id    text NOT NULL DEFAULT '',
    reason      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id),
    UNIQUE (tenant_id, epoch)
);
CREATE TABLE run_cancels (
    tenant_id   uuid NOT NULL,
    stop_id     uuid NOT NULL,
    run_id      uuid NOT NULL,
    attempt_id  uuid,                    -- nullable：取消所有当前/未来（retry）attempts
    epoch       bigint NOT NULL,
    reason      text NOT NULL DEFAULT '',
    requested_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id, run_id)
);
```

`BeginStop` 单事务算法（PostgreSQL `SERIALIZABLE`/行锁；SQLite `BEGIN IMMEDIATE`）：

1. `UPDATE tenant_stop_epochs SET epoch = epoch + 1 WHERE tenant_id=$1 RETURNING epoch`（不存在则 insert 0→1）。得到本批次 `E = epoch`。
2. 解析目标 Run 集合（事务内快照，建成后不可变）：
   - `scope_kind=run`：仅该 run_id；
   - `scope_kind=root_run`：`runs WHERE root_run_id=$root AND status IN ('queued','pending','running','canceling')`；
   - `scope_kind=session`：该 session 当前所有非终态 Run（旧任务）以及它们的 lineage？由调用方明确 scope_kind；Desk stop 用 `root_run`/`session` 语义；
   - `scope_kind=tenant`：全租户非终态 Run。
   关键：选择与 epoch 更新**同一事务**；事务提交前创建的新 Run 若晚于 epoch 更新会阻塞/序列化或得到 `created_epoch >= E`，不会被本批次选中（详见 §3 证明）。
3. 对所有目标 Run：
   - `status IN ('queued','pending')` → 直接置 `canceled`（终态，不可被 worker claim），写 `run_cancels`；
   - `status='running'` → 置 `cancel='canceling'`（或保持 running + durable cancel row；模型建议 `status='canceling'` + `run_cancels`），写 `run_cancels`；旧 attempt 保持但 lease renew 将看到 cancel；
   - 已终态的不写 cancellation（或写空）；不碰非目标 Run。
4. 返回 `StopResult{StopID, Epoch, Targets []RunTarget{RunID, AttemptID, Status}}`。

#### 关键不变量（不需要任何上层启发式）

- **创建 epoch 语义**：新建 Run 时在同一事务内读取当前 `tenant_stop_epochs.epoch` 并写入 `runs.created_epoch`。因此：
  - 停止批次 E 之前创建的 Run：`created_epoch < E`；即使它在 E 之后被 promote、heartbeat、reclaim、retry，`created_epoch` 不变；
  - 停止批次 E 之后创建的 Run：`created_epoch >= E`，不属于 E 的 target；
  - retry/takeover 是同一 Run（`run_id` 不变），故仍匹配旧 stop/cancel（`run_cancels` 按 `run_id` 生效，无需重新猜“新 attempt 是不是新任务”）。
- **没有时间戳比较**：`updated_at`/`created_at` 只做诊断，不参与任何 pre/post-latch 判断。
- **不需要 `SkipCancel`/`DurableOnly`/`LatchState`**：取消目标是事务返回的 `run_id` 集合 + durable `run_cancels` 行；业务层只按精确身份取消/审计。

### 2.5 取消收敛（本地 + 跨进程）

单进程内：
- `RunControl` 改为 `map[run_id]*localAttempt`（含 attempt_id）；`CancelRun(runID, attemptID, stopID, epoch)` 只取消精确匹配的本地 attempt；若本地没有该 attempt，不假装 settled，也不触碰同 session 的新 run。
- worker 启动时注册 `AttemptIdentity`；context 带 `RunIdentity`/`AttemptIdentity`；`OnRunStart/OnRunFinish` 传完整身份。

跨进程：
- worker 的 lease renew/checkpoint（以及每个副作用工具调用前）必须做 durable fence 检查：
  - `RenewLease` 返回 `Canceled`/`StopEpoch` 或 lease 行上已带 cancel tombstone时，worker 取消 attempt 的 context 并停止调用工具；
  - 工具执行边界（如 `computer_use` sidecar 调用前）校验当前 AttemptIdentity 仍 active 且未被 `run_cancels` 覆盖/停止；若已取消，返回结构化 `run_canceled`，不启动副作用；
  - 已经注入/正在执行的工具通过本地 context cancel + 外部幂等/取消契约收敛（不谎报已停止；按真实结果记录 `canceling`→终态）。
- 进程被杀/lease 到期：Attempt 被 reject 后新 attempt 属于同一 Run，若该 Run 已有 durable `run_cancels`，新 attempt 的 claim 必须直接看到 canceled，不得执行（这是旧实现最容易漏的 retry 逃逸）。
- 为避免“工具执行中 lease 过期而新 attempt 又启动”的双执行，attempt 领取/续租持有 fencing token；新 attempt 不得在旧 attempt 未终态且无接管裁决时启动，或工具副作用使用 attempt_id 幂等键；具体实现沿用 kernel fencing 并在任务中补测试（kill -9 双 worker）。

### 2.6 事件 / HTTP API（破坏性）

- `POST /v1/sessions/{id}/cancel` / 新 stop 路由若保留 session 入口，内部转化为 `BeginStop(scope)` 并返回 `{stop_id, epoch, targets:[{run_id, attempt_id, status}]}`；
- 事件/SSE schema 增加 `stop_id`、`epoch`、`run_id`、`attempt_id`、`root_run_id`；旧事件字段不保留别名（Alpha 零兼容）；
- Desk 事件消费者（后续 change）只需 `BeginStop(root/session?)` 并在本进程按返回 targets cancel；不再需要 supervisor sweep、重读确认、自动/latch 字段；durable `run_cancels` 负责跨进程取消收敛。

### 2.7 Tool/Task 身份（同时解决 CU 4.3 与幂等台账）

- Tool 调用执行上下文注入 `RunIdentity`（TaskID、RunID、AttemptID、Epoch）。
- `computer_use` 的身份注入使用 `TaskID` + 显式 app/segment：
  - `command.task_id` 默认由 Task 身份生成（如 `<task_id>/<app>`，app 段来自模型参数/工具调用解析，缺失时 fail-closed 由 adapter 报 `task_id_required` 或工具层要求指定 segment）；禁止回退 session_id/run_id/request_id。
  - 逻辑动作幂等键：`UUIDv5(namespace, task_id + "/" + logical_action_id)`，其中 logical_action_id 为模型 tool-call id 或工具层为同一逻辑动作分配并复用的稳定 id；retry/断连重试复用同 key；新逻辑动作新 id。工具层可维护 per-run/task 的 action ledger，把 `(task_id, logical_action_id) -> idempotency_key` 持久化/内存闭环（跨调用重试时复用）。
- 本 change 固定 Task/Run/Attempt 身份接口与注入来源；CU 插件/工具实际适配可作为 tasks 中的后续实现任务。

## 3. 正确性论证（自明性检查）

**命题 1（旧任务不漏）**：若 Run R 在停止事件处理前已创建，且属于目标 scope/lineage，则其 `run_id` 在 `BeginStop` 事务中仍为同一不可变行（未被新任务覆盖；新任务用新行）。事务选中该行并写 `run_cancels`/终态；本地 attempt 被精确 cancel；跨进程 attempt 在 lease renew/工具边界读到 tombstone 后停止；retry/takeover 仍是同一 `run_id`，claim/执行入口必须检查 tombstone 并拒绝。因此 R 不能再产生新的安装副作用。

**命题 2（新任务不误杀）**：停止事务提交后创建的新 Run R' 获得 `created_epoch >= E`，不是事务 target，没有 `run_cancels` 行。即使它与旧 Run 同 session、同 root/parent、或使用被复用的排队指针，`run_id` 独立且事务快照未包含它；本地取消只按 target `run_id`/attempt；工具边界检查不会把 R' 当成 R。因此 R' 不被取消/阻塞（除非用户在同一 session 后续又发起新的 stop）。

**命题 3（无二义性/无时钟依赖）**：pre/post 划分只由数据库事务的 monotonic epoch 与不可变 `run_id` 决定；`updated_at`、进程时钟、DB/app 时钟偏移、行 promote/heartbeat/retry 都不参与。`Unknown`/启发式分类状态不再存在。

**命题 4（跨进程与重启）**：`run_cancels`、`status`、`created_epoch` 均持久化在共享 store；另一个 worker/重启后的 worker claim 前/续租时读取同一记录，无法绕过内存 gate。崩溃发生在任意点，事务保证 run 要么已终态、要么有 durable cancel row，恢复扫描只收敛 cancels 而不是猜 target。

## 4. 兼容性与破坏性变更

Owner 明确允许破坏性更新，且项目规则 Alpha 阶段零兼容：

- **schema 破坏**：移除/替换 per-session `runs` 形状为 Run/Attempt/Task/StopBatch 模型；PostgreSQL + SQLite tenant schema 同步迁移（版本 bump）；不保留旧列别名/双写。
- **Go 接口破坏**：`kernel.Lease`、`RunControl`、`SubagentRunner`、`RunScope`、`store.Run`、事件结构直接更新；所有调用方同 PR 更新；不保留 deprecated wrapper。
- **API/事件破坏**：cancel/stop 响应/事件带新身份字段；旧客户端直接升级（Alpha）。
- **升级数据**：升级事务把旧非终态 `runs` 行标记 canceled/failed 并记录原因；旧已完成事件日志保留；用户重启任务创建新 Run/Task。旧 in-flight 任务不尝试迁移为中途 Run（不允许猜测）。
- **移除**：`harnessext` PR #516 的 sweep/heuristic 代码与字段不进入新模型；相关测试删除/重写为身份+事务不变量测试。

## 5. 备选方案与拒绝原因

1. **继续业务层 heuristic（PR #516 方向）**：每遇到新 race 增加字段（RunGeneration/Automatic/LatchState/SkipCancel…）；跨进程无权威 gate、时间戳不可靠，无法自洽。拒绝。
2. **仅给 `runs` 加 run_id 列/版本号但保留 session 行复用**：仍无法在事务中冻结停止目标与 lineage；retry 复用行仍会混淆，需要上层重新推导 epoch。拒绝。
3. **依赖单进程内存停止表**：多 worker/重启失效，不满足无状态宪法。拒绝。

## 6. 实施拆分建议（后续 tasks 见 tasks.md）

1. 身份与 schema 基础：Task/Run/Attempt/StopBatch/StopEpoch + 迁移/回填策略 + mem/SQLite/PG 一致性测试。
2. Kernel lease/claim/finish/reclaim 改为 RunIdentity/AttemptIdentity + durable cancel fence；kill -9/双 worker 测试。
3. RunControl/Worker/Runner/Subagent/Team/hooks 接口替换，删除 RunScope heuristic fields；精确取消测试。
4. HTTP/API/events 破坏性升级 + session stop 转 BeginStop + 返回 target list；前端/CLI 同步编译。
5. 工具边界取消检查 + TaskID 注入 + CU task_id/幂等台账适配（后续/同批次落地）。
6. 迁移/发布说明/独立复核（P0/P1=0）；清理 #516 旧逻辑。

## 7. 验收（独立于业务层）

- 代码搜索不存在 PR #516 式 heuristic 分类（`RunGeneration`/`Automatic`/`LatchState`/`SkipCancel` 等）或时间戳 pre/post 判断；
- 停止事务滚动测试：任意顺序创建任务/停止/新任务/retry/takeover/promote/heartbeat，旧 run 永不再执行副作用、新 run 永不被误取消；
- 多 worker + PostgreSQL/SQLite + kill -9 + 重启恢复；同 session 新任务、同 root lineage 子任务、自动 retry 与远端 worker 均有负向断言；
- TaskID 稳定：同 Task 跨重试/尝试复用，新 Task 新 id；`computer_use` 缺失身份 fail-closed，不出现 session/run/request 冒充；
- 独立子代理复核 MERGE（P0=0/P1=0），迁移/事件文档更新。

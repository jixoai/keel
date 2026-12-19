# Tasks: keel-durable-run-lifecycle

> 状态：提案（proposal PR），尚未实现。允许破坏性更新；Alpha 零兼容。追踪 `jixoai/keel#538`，替代 `jixoai/keel#516`。

## 1. 身份模型与持久化基础

- [ ] 1.1 定义并落地 `Task` / `Run` / `RunAttempt` / `StopBatch` / `RunCancel` / `tenant_stop_epochs` 的权威 schema（PostgreSQL + SQLite tenant + mem 一致性表示），明确 `task_id` 不由 session/run/request 派生；`run_id`/`attempt_id` 不可变、Run 永不复用。
- [ ] 1.2 冻结 `RunIdentity` / `AttemptIdentity` 类型与不变量（tenant/session/task/run/root/parent/epoch；attempt 的 lease_epoch/fencing），写出创建/claim/finish/retry/reclaim 的状态机转换表。
- [ ] 1.3 新任务创建路径（user turn、trigger fire、team start、subagent spawn、compaction 等）全部创建新 Run/Task 关系并记录当前 `created_epoch`；拒绝任何覆盖复用旧 Run 行的写入。
- [ ] 1.4 迁移/升级策略：Alpha 零兼容；升级将旧非终态 per-session runs 标记 canceled/failed 并记录原因，不迁移半途 Run；PostgreSQL/SQLite 幂等升级/default/回填测试；mem backend parity 或明确不支持边界。
- [ ] 1.5 schema/迁移/服务启动 readiness 检查同时覆盖 PG 与 SQLite；旧列/旧表没有静默回退路径。

## 2. 事务化停止协议

- [ ] 2.1 实现 `BeginStop(scope)` 单事务：递增 per-tenant `stop_epoch`、按 `run`/`root_run`/`session`/`tenant` 不可变 lineage 快照选目标 Run、queued/pending 直接终态化、running 写 `status=canceling` + `run_cancels` tombstone，返回 `stop_id/epoch/targets(run_id,attempt_id,status)`。
- [ ] 2.2 事务创建 epoch 语义：新 Run 的 `created_epoch` 读取当前 tenant stop epoch；证明/测试事务提交后创建的新 Run 永远不属于旧批次，旧 Run 的 promote/heartbeat/reclaim/retry 不改变 `created_epoch` 或 `run_id`。
- [ ] 2.3 lineage 目标：`root_run_id`/`parent_run_id` 在创建时冻结；停止 root Captain/Team 事务内覆盖其全部非终态 descendant，不依赖业务层 lineage 查询/猜测；subagent/team/fork 语义有测试。
- [ ] 2.4 幂等与并发：同一 stop 重试/并发 stop/多租户隔离/重叠 scope；`stop_id`/epoch 幂等语义；不同 worker 并发的 BeginStop 不重不漏。
- [ ] 2.5 删除 PR #516 的启发式 sweep 字段与逻辑（AttemptID string、RunGeneration 业务分类、Automatic、LatchState、SkipCancel、DurableOnly、时间戳 pre/post 判断等），业务层只消费事务返回的 target 身份。

## 3. 租约、worker 与取消收敛

- [ ] 3.1 `kernel.Lease`/LeaseManager claim/renew/finish/reclaim 升级为 `RunIdentity+AttemptIdentity+lease_epoch`；旧 session-scope-only lease 删除。
- [ ] 3.2 worker 在 claim 后、每次 lease renew/checkpoint、以及 agent loop 步骤边界检查 durable cancel/stop fence；发现取消立即取消 attempt context，不产生新的模型/工具副作用。
- [ ] 3.3 跨进程/重启收敛：旧 attempt（其他 worker 或崩溃前）遇到 `run_cancels`/终态后不得继续注入；新 attempt/retry/reclaim 属于同一 Run 且必须先检查 tombstone，不能借 retry 逃逸；kill -9/多 worker/双 claim 测试。
- [ ] 3.4 `RunControl` 改为按精确 `run_id`/`attempt_id` 注册与取消（无 session-keyed map）；本地 cancel 只影响匹配 attempt，不触碰同 session 新 Run；缺失/替换 attempt 的返回语义不谎报 settled，由 durable 状态确认。
- [ ] 3.5 副作用工具边界（含 `computer_use` sidecar 调用前/长动作取消）：确认当前 AttemptIdentity active 且无 cancel tombstone；取消后拒绝新副作用调用并按真实 delivery 状态上报；不破坏既有 Desk 取消/幂等契约。
- [ ] 3.6 取消后事件/审计记录 `stop_id/epoch/run_id/attempt_id/reason/真实 outcome`；不再用业务层猜测标记 settled/cancelled。

## 4. 显式身份贯通与工具/任务身份

- [ ] 4.1 用 typed `RunIdentity`/`AttemptIdentity` 替换 `harnessext.RunScope` 与 worker/runner/hooks/subagent/team 的零散 run ID 传递；上下文传播测试（agent tool、spawn/fork/team、hooks、notification、storage attribution）。
- [ ] 4.2 HTTP/SSE cancel/stop 升级：session 入口转 `BeginStop`，响应/事件带 `stop_id/epoch/targets/run_id/attempt_id/root_run_id`；OpenAPI/Web/TUI/CLI 同步破坏性升级，无旧字段兼容别名。
- [ ] 4.3 `computer_use` 身份注入改为从持久 Task 身份派生 `<task_id>/<app-segment>`；禁止 session_id/run_id/request_id 冒充；缺失身份 adapter fail-closed `task_id_required`（保留共享 contract v1）。
- [ ] 4.4 逻辑动作幂等台账基础：工具层为同一逻辑动作生成并跨超时/断连重试复用稳定 `idempotency_key`（task_id + logical action id），不按内容哈希/随机/时间戳；接口/内存/持久化与重试用例。
- [ ] 4.5 任务/事件/面板投影对齐新 Run/Task 身份，不复制旧 session-run 语义或双写。

## 5. 验收、文档与清理

- [ ] 5.1 自动化测试矩阵：同 session 新任务、root/team/subagent 后代、自动 retry、lease takeover、promotion/heartbeat、queued/pending/running、跨进程 worker、kill -9 重启、PG/SQLite/租户隔离、并发 stop；全部断言“旧 Run 无新副作用、新 Run 不被误杀、tamper/重复事件幂等”。
- [ ] 5.2 验证代码中不存在旧 heuristic/双模型路径；删除旧 per-session run 行语义与 #516 业务层 sweep 代码。
- [ ] 5.3 更新 `docs/HARNESS.md`/架构/数据库/事件/API 文档与 release 说明（破坏性变更、升级行为、Alpha 零兼容声明）；`site/docs` 中英文同步。
- [ ] 5.4 独立子代理复核（P0=0/P1=0），重点审查事务隔离/并发、跨进程取消收敛、旧新任务边界、迁移、TaskID 不得冒充、无兼容层；争议先补证据再合并。
- [ ] 5.5 后续变更（可另立）：将 Desk `user_takeover/stop` 事件对接直接映射到 `BeginStop`，删除旧事件 supervisor 复杂度；本地 ASR/TTS 等任务不受本底座阻塞。

# collaboration-superagent delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 队列单写者与租约健康

`Orchestrator.Run` MUST 在轮询/派工之前取得租约。SQLite 是唯一引擎（issue #749 删除了 PostgreSQL）：写租约 MUST 以 SQLite 租约行（`superagent_*` 命名空间的租约锁，进程内单写者 + 数据库行 fencing）实现；第二进程 MUST fail closed（`ErrWriterLeaseHeld`），且产品启动 MUST 在中断旧 worker 会话之前完成租约获取，避免第二副本破坏第一副本的 Worker。Store 不支持租约时 Run MUST fail closed。租约 MUST 暴露 `Healthy` 并在 Recover 之前及每轮 poll 之前复核；租约丢失（行过期/被第二进程接管）时 Run MUST 立即停止写并退出。MemoryStore 的进程内租约仅用于测试/演示。

#### Scenario: 第二副本启动
- **WHEN** 同一 tenant 的第二个 keel serve 尝试启动 super-agent
- **THEN** 它在中断任何 worker 之前被租约拒绝，不轮询、不投递
- **AND** 第一副本退出后新进程可以取得租约

#### Scenario: 租约后端被杀死
- **WHEN** 持有租约的进程的租约行过期或被第二进程接管
- **THEN** 下一次 `Healthy` 失败，Run 停止写并退出
- **AND** 第二个进程可以在接管后继续

### Requirement: 租约失联后所有写入口 fail closed

`WriterLease` 失联（Healthy 失败/已释放）后，产品 API 与 Source 处理的所有写入口（answer/report/ask/resume/stop/retry/dismiss、Source 事件、poll/housekeeping/recover）MUST 在任何状态变更前拒绝（`ErrWriterLeaseLost`，HTTP 503）；读取（Board/Inbox）MUST 保持可用。`Run` 失联退出与写入口检查 MUST 同时存在，避免 API 进程在租约死亡后继续写而第二副本已接管。

#### Scenario: 租约连接死亡后的 API 写
- **WHEN** 第一进程的租约行已失效而第二进程取得租约
- **THEN** 第一进程的 answer/report/ask/stop/retry 均返回 503，不写、不投递
- **AND** 读接口仍返回既有投影

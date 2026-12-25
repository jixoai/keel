# harness-core delta (keel-durable-run-lifecycle)

## MODIFIED Requirements

### Requirement: 会话归属是 lease，不是静态绑定

`session → group` MUST 记录为带 `worker_id`、`epoch` 与 `lease_until` 的 placement 事实；任何 Harness 进程 MUST 能接管任何会话，迁移 MUST 走「旧组排水 → 新组从账本重建」。placement lease 与 run attempt lease MUST 分离：placement epoch 只决定承载者，MUST NOT 授予 Run 写入权；Run 写入权只来自 `run_attempts(attempt_id, lease_epoch)`。两者都 MUST NOT 用进程内状态替代。

#### Scenario: 排水迁移后 seq 连续
- **WHEN** 组 G1 排水，会话被 G2 接管
- **THEN** 客户端按 `Last-Event-ID` 续传，事件 seq 连续，不丢事件、不重复最终回答

#### Scenario: 双组争抢同一会话
- **WHEN** G1 与 G2 同时尝试持有同一会话的 lease
- **THEN** 只有 epoch 更高者写入成功，落败方按 409 放弃，不产生第二次并发 run

#### Scenario: placement 不授予写入权
- **GIVEN** worker W 持有会话的 placement lease，但 Run R 的 Attempt 已被 takeover
- **WHEN** W 尝试提交 R 的事件
- **THEN** kernel 以 Attempt lease/fence 拒绝
- **AND** placement epoch 不能覆盖该拒绝

### Requirement: 组并发槽位与用户配额

每个 Group MUST 用 `max_concurrent_runs` 限制同时运行的 Run；`max_concurrent_runs = 0` MUST 表示无组级上限（部署 worker 并发和租户配额仍生效）；槽位满时 MUST 明确排队或拒绝（429 + `retry_after`），不得静默丢弃。用户配额 MUST 在 DB 侧跨组聚合，分组不得成为超卖通道。槽位计数以 Run 行为准：`pending`、以及有活跃 Attempt 的 `running/canceling` Run 占槽；`queued` 不占槽；`canceled/done/failed` 不占槽。canceling 在该 Attempt 结束或恢复终态化时 MUST 释放槽位并触发 FIFO promotion。

#### Scenario: 组满时的可解释失败
- **WHEN** 组内已有 `max_concurrent_runs` 个 Run 在跑，第 N+1 个请求到达
- **THEN** 请求返回 429 并带 `retry_after`，或进入队列并返回排位；客户端 UI 可展示原因

#### Scenario: 跨组配额不超卖
- **GIVEN** 用户 A 的并发配额为 15，A 的会话分布在组 P 与 Q
- **WHEN** A 在两个组中合计已启动 15 个 run
- **THEN** 第 16 个 run 被拒绝或排队，不因分组而越过配额

#### Scenario: queued 不占槽，canceled 释放
- **GIVEN** 组 G 的槽位已满，Run R1 正在 running，R2 在 session queue，R3 在 placement queue
- **WHEN** R1 被 stop 并终态化为 canceled
- **THEN** R2 晋升，随后 R3 按 FIFO 进入 admission
- **AND** R2/R3 在 queued 期间不占槽

#### Scenario: canceling 不双重占槽
- **GIVEN** Run R 已 canceling 且其 Attempt 仍在执行
- **WHEN** 另一个 Run 请求同一组槽位
- **THEN** R 仍占一个槽直到 Attempt 结束/恢复
- **AND** 恢复终态化后只释放一次

## ADDED Requirements

### Requirement: Claim admission enforces the full placement contract

Claim admission MUST enforce the full placement contract under the tenant placement advisory lock: the worker must hold the live placement lease (worker/epoch), and group status, tenant quota, memory estimate, and concurrency pass. `max_concurrent_runs=0` means no group limit. Retryable failures leave the Run queued/placement with `queue_block_reason`, no Attempt/slot; missing estimate fails closed. The reconciler owns retry; input reserves nothing before commit.

#### Scenario: zero group limit admits immediately
- **GIVEN** a pending head Run in an active group with `max_concurrent_runs=0`
- **WHEN** claim performs admission
- **THEN** it starts without entering the placement queue
- **AND** tenant quota and other group checks still apply

#### Scenario: quota, over-budget or status blocks without starting
- **GIVEN** the tenant quota is exhausted, the group memory estimate would exceed its budget, or the group is draining
- **WHEN** claim performs admission
- **THEN** the Run moves to `queued/placement` with the matching `queue_block_reason`
- **AND** no Attempt or slot is created until the reconciler retries

#### Scenario: another worker's live placement blocks claim
- **GIVEN** worker A holds a live `session_placement` lease and worker B tries to claim the session's pending Run
- **WHEN** B performs admission with a different worker/epoch
- **THEN** B receives `placement_lease_held` and starts nothing
- **AND** after A expires and the reconciler adopts, B can claim

#### Scenario: expired placement wins over epoch mismatch
- **GIVEN** the claim worker matches placement worker but its epoch differs, and the lease is expired
- **WHEN** admission runs
- **THEN** the block reason is `placement_lease_expired`, not `placement_epoch_mismatch`
- **AND** the same/different worker × live/expired × matching/mismatching epoch matrix follows the fixed order

#### Scenario: unknown memory estimate fails closed
- **GIVEN** a bounded group and a Run whose memory estimate is unknown
- **WHEN** Run creation evaluates admission
- **THEN** it returns typed `memory_estimate_unavailable` and creates no Run
- **AND WHEN** claim later sees an existing legacy Run with no estimate
- **THEN** that Run is terminal failed with `run.admission_failed`, head rule applied
- **AND** no Attempt or slot is created

#### Scenario: missing placement is reconciled
- **GIVEN** a session has a non-terminal Run but no active placement row
- **WHEN** claim runs
- **THEN** the Run stays queued with `placement_unavailable`
- **AND** the placement reconciler assigns the session and a later claim starts it

# Proposal: keel-sqlite-agent-run

> 立项：2026-12-09。基线：`origin/main` @ `e2a0cbe4`。Issue：jixoai/keel#70。
> 定位：补齐 SQLite 桌面内核的 agent-run Store 面，让「下载一个二进制、双击就能对话」成立。

## Why

`keel start` 使用嵌入式 SQLite + `auth=local-only`，身份、会话、历史、任务卡与插件都能工作，
但任何 agent run 在第一轮模型调用之前就失败：runner 在 `internal/agent/fork_prefix.go` 读取
`SessionFork`，在 `internal/agent/runner.go` 读取会话 checkpoint policy，而这两个 Store 方法没有
SQLite 实现，落到 `failClosedDB` 的 `QueryRow` 守卫（`ErrUnsupported`，HTTP 501）。

事件账本因此只留下 `user.message` 和 `turns:0` 的失败 `run.finished`；supervisor 反复升级。
PG 能跑但无法随桌面包分发，所以本地零依赖对话只能由 SQLite 承担（详见 issue #70 的机制说明）。

## What Changes

- **tenant schema v19**（append-only）：`sessions` 增加 fork origin 六列与 partial index；
  新增 `session_checkpoint_policies` 表（opaque JSON + monotonic revision）。v18 文件升级保留全部行；
  时间列 INTEGER 微秒、UUID/JSON 为 TEXT，沿用现有租户文件约定。
- **SQLite Store 方法 8 个**：
  - `SessionFork` / `RecordSessionFork` / `ClearSessionFork`
  - `EnsureSessionActive` / `DeleteSessionIfEmpty`（fork 回滚与清理路径）
  - `GetSessionCheckpointPolicy` / `SetSessionCheckpointPolicy` / `DeleteSessionCheckpointPolicy`
- **语义与 PG 对齐**：
  - fork / 非 fork（`found=false`）/ 不存在（`ErrNoSession`）三态；
  - `RecordSessionFork` 同 parent 幂等，拒绝重指向；
  - checkpoint policy 两跳读取：先 override，未命中再 probe session，避免把「无 override」与
    「会话不存在」混淆；
  - `DeleteSessionIfEmpty` 把 submission 与 checkpoint policy 也视为 durable 引用，避免删除
    session 后留下孤儿行；
  - SQLite 写入前 compact JSON，读取形态与 PG jsonb 的无空白形态一致。
- **自动化回归**：新增 SQLite agent 集成测试（真实 `kernel.NewSQLite` + Worker + FakeStream，
  同时接 `ForkPrefixes` 与 `CheckpointPolicies`，断言 `assistant.message` 与
  `run.finished status=done`）；把 6 个新写方法加入写槽覆盖清单；新增可复跑的
  `scripts/sqlite-agent-run-e2e.sh`（隔离 KEEL_HOME、动态端口、fake provider、trap 清理）。
- **文档**：`docs/SQLITE.md` 支持矩阵补 session fork + checkpoint policy（v19）。

## Capabilities

### Modified Capabilities

- `storage-sqlite`: tenant schema v19、fork/checkpoint-policy 的 SQLite 持久化语义、
  `DeleteSessionIfEmpty` 的 durable-reference 边界。
- `agent-execution`: SQLite 桌面内核上的 run 成功语义（`assistant.message` +
  `run.finished status=done`），以及无 provider 凭据时 fake provider 的回归路径。

## Impact

- `internal/store/sqliteadapter/schema.go`、`schema_v19_test.go`
- `internal/store/session_fork.go`、`session_checkpoint_policy.go`、`sqlite_subset.go`、
  `sqlite_backend.go`、`sqlite_session_fork.go`、`sqlite_session_checkpoint_policy.go`
- `internal/store/sqlite_session_fork_test.go`、`sqlite_session_checkpoint_policy_test.go`、
  `sqlite_write_coverage_test.go`
- `internal/agent/sqlite_agent_run_test.go`
- `scripts/sqlite-agent-run-e2e.sh`
- `docs/SQLITE.md`
- 不改 PG schema、不改产品语义、不引入 PG 依赖；SQLite 只新增方法，与 #93 的
  `sqlite_backend.go`/`sqlite_subset.go` 改动是不同区块。

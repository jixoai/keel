# Tasks: keel-sqlite-agent-run

> 验收命令见每项。实现完成、PR #101 复核项关闭后归档；未完成项必须写明原因。

## 1. Tenant schema v19

- [x] 1.1 `internal/store/sqliteadapter/schema.go` 追加 v19：`sessions` 的
  `fork_parent_session_id` / `fork_origin_seq` / `fork_tree_hash` / `fork_config_hash` /
  `fork_tool_manifest_hash` / `fork_anchor_seq`，以及 partial index `sessions_fork_parent`。
- [x] 1.2 v19 新增 `session_checkpoint_policies(tenant_id, session_id, policy, revision,
  updated_at)`，主键 `(tenant_id, session_id)`；`requiredTables` 加入该表。
- [x] 1.3 append-only 迁移：v1-v18 原样保留；v18 文件升级保留原 session/next_seq；
  时间列 INTEGER 微秒、UUID/JSON TEXT。
  证据：`go test ./internal/store/sqliteadapter/ -run TestTenantSchemaUpgradesFromV18ToV19`。

## 2. Session fork 持久化

- [x] 2.1 `SessionFork` SQLite 实现：fork（`found=true`）/ 非 fork（`found=false, err=nil`）/
  不存在（`ErrNoSession`）。
- [x] 2.2 `RecordSessionFork`：同 parent 幂等，拒绝重指向，缺失 session 返回 `ErrNoSession`。
- [x] 2.3 `ClearSessionFork` / `EnsureSessionActive` / `DeleteSessionIfEmpty` SQLite 实现，
  覆盖 fork 回滚与清理路径。
- [x] 2.4 写路径走 `withTenantWrite`（tenant FIFO 写槽），读路径走 `tenantRead`，SQL 带
  `tenant_id` 谓词。
- [x] 2.5 `DeleteSessionIfEmpty` 把 `submissions` 与 `session_checkpoint_policies` 纳入
  durable-reference 判定，PG 与 SQLite 同步。
  证据：`go test ./internal/store -run 'TestSQLiteSessionFork|TestSessionForkCleanupHelpers'`。

## 3. Checkpoint policy 持久化

- [x] 3.1 `GetSessionCheckpointPolicy` 两跳读取：先查 override，未命中再 probe session；
  session 不存在返回 `ErrNoSession`，无 override 返回 `found=false, err=nil`。
- [x] 3.2 `SetSessionCheckpointPolicy` guarded upsert，session 不存在时拒绝创建 orphan row，
  每次接受写入 revision+1。
- [x] 3.3 `DeleteSessionCheckpointPolicy` 删除 override；缺失 session 返回 `ErrNoSession`，
  无 override 为 no-op。
- [x] 3.4 写入前 `json.Compact` 规范化，读取形态与 PG jsonb 的无空白形态一致。
  证据：`go test ./internal/store -run 'TestSQLiteSessionCheckpointPolicy'`。

## 4. Agent run 自动化回归

- [x] 4.1 新增 `internal/agent/sqlite_agent_run_test.go`：真实 `store.Open(SQLite)` +
  `kernel.NewSQLite` + `agent.Worker` + `FakeStream`，同时接 `ForkPrefixes` 与
  `CheckpointPolicies`，断言 provider 收到 parent prefix、`assistant.message` 与
  `run.finished status=done`。
- [x] 4.2 把 `RecordSessionFork`、`ClearSessionFork`、`EnsureSessionActive`、
  `DeleteSessionIfEmpty`、`SetSessionCheckpointPolicy`、`DeleteSessionCheckpointPolicy`
  加入 `sqlite_write_coverage_test.go` 的写槽覆盖清单。
  证据：`go test ./internal/agent -run TestSQLiteAgentRunUsesForkPrefixAndCheckpointPolicy`；
  `go test ./internal/store -run TestSQLiteOrdinaryStoreWritesWaitForTenantSlot`。

## 5. 可复跑 E2E

- [x] 5.1 新增 `scripts/sqlite-agent-run-e2e.sh`：构建/使用临时 keel 二进制，隔离
  `KEEL_HOME`，动态选择 loopback 端口，无模型凭据（fake provider），`POST /v1/sessions`
  （`botId:"owner"`）→ `/input` → 轮询事件，断言 `assistant.message` 与
  `run.finished status=done`，验证 checkpoint policy API，检查日志无 fail-closed 读取，
  `trap` 清理进程与临时目录。
- [x] 5.2 脚本可独立运行并输出证据；默认不写入仓库外持久状态。
  证据：`scripts/sqlite-agent-run-e2e.sh`。

## 6. 复核项关闭（PR #101）

- [x] 6.1 P1：新增本 OpenSpec change（proposal + tasks + specs delta），PR body 引用。
- [x] 6.2 P2-1：`DeleteSessionIfEmpty` 纳入 submission/policy，并补 SQLite 与 PG 测试。
- [x] 6.3 P2-2：SQLite agent 集成测试 + 6 个写方法写槽覆盖。
- [x] 6.4 P2-3：E2E 脚本入库。
- [x] 6.5 P2-4：SQLite policy JSON 规范化 + 读回形态测试。

## 7. 验证

- [x] 7.1 `go test ./internal/store -run 'TestSQLiteSessionFork|TestSQLiteSessionCheckpointPolicy|TestSQLiteOrdinaryStoreWritesWaitForTenantSlot'`
- [x] 7.2 `go test ./internal/agent -run TestSQLiteAgentRunUsesForkPrefixAndCheckpointPolicy`
- [x] 7.3 `go test ./internal/store/sqliteadapter/ -run TestTenantSchemaUpgradesFromV18ToV19`
- [x] 7.4 `go vet ./...`
- [x] 7.5 `gofmt -l .` 空输出
- [x] 7.6 `scripts/sqlite-agent-run-e2e.sh` 通过
- [ ] 7.7 全量 `go test -race ./internal/store/... ./internal/agent/... ./internal/servicehost/...`
  在本机未能完成（宿主 load average >100、根盘仅剩 ~16GiB；非断言失败），以 CI 为准。

# Tasks: keel-mcp-oauth-deadlock-retry

> 验收命令见每项。实现完成后归档；未完成项必须写明原因。

## 1. 复现与定位

- [x] 1.1 在 `origin/main`（`6544183a`）上以 PG 18 运行
  `KEEL_TEST_DSN=... go test -tags pgtest ./internal/store -run 'TestMCPOAuthPending' -count=50 -v`，
  确认 1/50 失败：`mcp_oauth_test.go:613 ... deadlock detected (SQLSTATE 40P01)`；
  PG 日志 `DETAIL` 显示三条并发 `DELETE FROM mcp_oauth_pending` 互相阻塞。
- [x] 1.2 定位 `internal/store/mcp_oauth.go` 的 `PruneMCPOAuthPending`、
  `StartMCPOAuthPending` 未消费适配器的 `storage.ErrTransient`。

## 2. 有界 transient 重试

- [x] 2.1 `PruneMCPOAuthPending`（PG 路径）以 `retryMCPOAuthPending` 包裹幂等 `DELETE`；
  成功尝试的 `RowsAffected` 原样返回，失败返回 `0, err`。
- [x] 2.2 `StartMCPOAuthPending`（PG 路径）拆出 `startMCPOAuthPendingOnce`，整事务重放
  （每次新 `Begin`，保留 advisory xact lock、supersede、insert、commit 顺序）。
- [x] 2.3 `retryMCPOAuthPending`：4 次尝试、`10+attempt*20ms` 退避（最后一次失败后不再等待）、
  `ctx.Done()` 返回 `ctx.Err()`；可重试 = `isRetryableTx`（40P01/40001/55P03）+ `57014`；非 transient 立即返回。
- [x] 2.4 SQLite 路径不变；`pgadapter` 分类不变。
- [x] 2.5 函数注释写明重试预算、范式来源与可重放理由。

## 3. 测试与验收

- [x] 3.1 单测：`TestMCPOAuthPendingRetryClassification`、
  `TestMCPOAuthPendingRetryStopsOnPermanentFailure`、
  `TestMCPOAuthPendingRetryBudgetIsBounded`、
  `TestMCPOAuthPendingRetryHonorsCancellation`、
  `TestMCPOAuthPendingPruneReplaysTransientFailure`、
  `TestMCPOAuthPendingStartReplaysWholeTransaction`、
  `TestMCPOAuthPendingStartReplaysBeginFailure`（E2 复核补充）、
  `TestMCPOAuthPendingStartDoesNotRetryPermanentFailure`。
- [x] 3.2 修复后 PG 18 `-run 'TestMCPOAuthPending' -count=50 -v`：0 失败（50/50 PASS）。
- [x] 3.3 PG 18 全量 `go test -tags pgtest ./internal/store`：PASS。
- [x] 3.4 `go test ./internal/store/... ./internal/mcp/oauth/...`：PASS；
  `go vet ./internal/store/...`、`gofmt`、`git diff --check` 通过。
- [x] 3.5 PR 引用 #580，正文贴修复前后 `-count=50` 与全量 pgtest 输出摘要；独立复核另行安排。
- [x] 3.6 `openspec validate keel-mcp-oauth-deadlock-retry --strict` 通过（Requirement 拆分后两条均 ≤500 字符，exit 0）。

## Review gates

- [x] A/B/C 独立复核：由主代理安排独立子代理复核后合并；本 change 不自行宣称可合并。
  Evidence: delivered via PR #582 squash `c7f8a145` (MCP OAuth pending PG deadlock retry);
  independent review round 1 verdict MERGE (P0/P1=0, P2×4: `--strict` requirement >500 chars,
  stale PR-body line refs, trailing backoff sleep, unused `beginFailures`), fixes in `6b3da21b`
  (squash-covered by `c7f8a145`; not reachable from main by itself); delta re-review verdict MERGE.
- [x] P0/P1 在本 change 范围内清零；测试容器 `keel-580-pg` 已回收。

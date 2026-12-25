# Tasks: keel-sqlite-placeholder-normalize

> 验收命令见每项。合并前全绿；未完成项必须写明原因。
> 约束：不换驱动、不改 `go.mod`、不动 0.12.0 运行时行为。

## 1. 归一化

- [x] 1.1 全量清点 SQLite 执行面的 `$N`：**82 文件 / 758 literal / 2570 marker**
  （79 个 SQLite 专属文件 79/754/2561：生产 36/496/2037、测试 43/258/524；
  另加 `internal/store/subagent_links.go` 的 2 处 SQLite 分支片段 1/2/2、
  门禁补扫的 `internal/storagemount/reset_test.go` 1/1/1 与
  `internal/store/tenant_watch_test.go` 1/1/6）。混合方言分支文件另有
  PostgreSQL-only `$N`（见 1.5），不计入本行。
  另加 9 文件 75 处 `$%d`/`$%[1]d` 格式串拼接与 2 处 `"$" + index` 拼接
  （`sqlite_audit_reads.go`、`sqlite_identity.go`）。逐文件计数见 PR 附件。
- [x] 1.2 `internal/store/sqlite_*.go`（含 fixture）`$N`→同号 `?N`；重复索引
  （如 `?9, ?9`）保持重复，不增删参数。
- [x] 1.3 `internal/placement/sqlite.go`、`internal/kernel/sqlite*.go`、
  `internal/harnessapi/*sqlite*.go`、`internal/store/sqliteadapter/**`、
  `internal/pluginstorage/sqlite*.go`、`internal/storagemount/reset_sqlite.go`
  同规则归一化。
- [x] 1.4 只改 SQL literal：注释、`'$.json.path'`、`$0`、`$name` 不动；
  `git diff` 逐行校验仅 `$`→`?`。
- [x] 1.5 PostgreSQL-only SQL 保持 `$N`（accounts/tasks/pg.go 等）。

## 2. 双方言边界

- [x] 2.1 `internal/store/storage/sqlite_placeholders.go` 新增
  `SQLitePlaceholders(query)`（同号、多位索引、保留 `$0`/`$name`/`?N`/JSON path）
  与 `RebindSQLite(db)`（DB/Tx/Conn 包装）。
- [x] 2.2 `internal/handoff` 在 `NewRegistry` 的 SQLite 方言下包装 DB。
- [x] 2.3 `internal/superagentstore`、`internal/boardconfigstore` 的
  `sqliteRewrite` 先做占位符归一化；`internal/storageregistry.rebind` 委托共享实现。
- [x] 2.4 `internal/store/subagent_links.go` 递入 SQLite backend 的片段改 `?2`，
  PostgreSQL 分支保留 `$2`。

## 3. 静态门禁

- [x] 3.1 `internal/architecture/sql_placeholder_test.go`：
  `TestSQLiteSQLUsesQuestionPlaceholders`（发现集合内 literal 无 `$N`）。
  发现规则三条：文件名含 `sqlite`、`sqliteadapter/` 整目录、自行执行 SQLite
  （import modernc 或开 `sql.Open("sqlite")`/`OpenDB`/`sqlite.Driver`）；
  另以 `sqliteExtraExecutedFiles` 显式补扫经租户边界执行 SQL 的
  `internal/placement/wiring/wiring.go` 与 `internal/store/tenant_watch_test.go`。
- [x] 3.2 `TestNoDollarFragmentsReachSQLiteBackend`（STORE 里 `$N` 片段不得递给
  `s.sqlite.*`）。
- [x] 3.3 `TestDualDialectPackagesKeepTheRewrite`（双方言文件仍有 `$N` 时必须保留
  `storage.RebindSQLite`/`SQLitePlaceholders`）。
- [x] 3.4 `TestSQLiteDiscoveryIsComplete`（命中任一发现规则却未扫描、也非显式
  `mixedDialectBranchFiles` 的文件必须失败；含 `internal/storagemount`）。
- [x] 3.5 `TestMixedDialectBranchFilesAreStillMixed`（文件级豁免必须仍含 SQLite
  分支；文件消失或不再分支即失败）。
- [x] 3.6 `TestGateCoversEverySQLiteDiscoveryRoot`（对每个发现根植入 `$1` 断言
  必失败，含 storagemount 生产/测试文件与各 SQLite 命名测试包）。
- [x] 3.7 `TestPlaceholderGateFailsOnDeliberateFixture`（植入 `$N` 必失败；
  `?N` 与带 `sqlplaceholder:allow` 标记的对照必通过）。
- [x] 3.8 `SQLitePlaceholders` 改成 token-aware：跳过 `'...'`/`"..."`/`` `...` ``
  引号体、`[...]`、`--`/`/* */` 注释，`$` 只在 token 边界算占位符；
  `TestSQLitePlaceholdersRewrite` 覆盖 `SELECT '$1' AS literal` 不被改写，
  `TestSQLitePlaceholdersPreservesQuotedValues` 端到端断言字面量原样入库。
- [x] 3.9 接线：guard 包 Go test，由 CI 现有 `go test -race -p 1 ./...` 执行，
  不新增 workflow step；本地 `go test ./internal/architecture`。

## 4. 等价性证明

- [x] 4.1 `internal/store/sqlite_placeholder_parity_test.go`：17 组语句覆盖乱序、
  非连续、重复索引、多位索引、INSERT/SELECT/UPDATE/DELETE、UPSERT、JSON、
  LIMIT/OFFSET、CTE、JOIN、NULLIF/COALESCE、多余参数；断言 `$N` 与 `?N` 结果一致
  且等于 SQLite 核心语义的编码期望值。
- [x] 4.2 错误 parity：缺参在两种拼写下都报错（不得静默绑错）。
- [x] 4.3 `SQLitePlaceholders` 边界单测：`$10`、`$1::uuid`、`$.text`、`$0`、
  `$name`、`?1`。
- [x] 4.4 跨驱动对照（仅证据，不入库）：同一语句集在 liustack v0.6.1 与
  ncruces/go-sqlite3 v0.32.0 下跑 `?N`，结果与 modernc 一致；`$N` 在 liustack 下
  绑错（对照失败）。见 PR 证据。

## 5. 验证

- [x] 5.1 `go vet ./...`
- [x] 5.2 `go test -race -timeout 30m ./internal/store/... ./internal/agent/... ./internal/servicehost/...`
- [x] 5.3 `go test ./internal/architecture -run 'Placeholder|SQLiteSQL|DollarFragments' -v`
  （含植入 `$N` 的失败证据）
- [x] 5.4 `openspec validate keel-sqlite-placeholder-normalize --strict`
- [x] 5.5 `gofmt -l` 干净；`go build ./...` 通过。
- [x] 5.6 commit（消息带 🤖）、push、开 PR；不 merge。

## 6. 后续（不在本次）

- [ ] 6.1 驱动基准：同适配器 workload（WAL、64 并发写、显式 `BEGIN IMMEDIATE`、
  append/加载/checkpoint/并发租户），modernc vs liustack v0.6.1 vs ncruces；
  p95 提升 ≥25% 才考虑切换。
- [ ] 6.2 若切换：重新评估 authorizer、DSN 方言、错误码、驱动名共存、
  每连接内存与 Windows commit。

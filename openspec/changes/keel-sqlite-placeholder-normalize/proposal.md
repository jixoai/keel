# Proposal: keel-sqlite-placeholder-normalize

> 立项：2026-12-09。基线：`main` @ `386eae2a`。父 issue：#119、#88（驱动结论首见 #85）。
> 定位：SQLite 执行面的占位符归一化 + 静态门禁 + 语义等价证明。
> **不换驱动、不改 `go.mod`、不动 0.12.0 运行时行为。**

## Why

SQLite 核心把 `$N` 当**命名参数**（参数索引按“首次出现”分配），只有 `?N` 才是按
编号绑定。`modernc.org/sqlite` 把 `$1..$9` 当位置索引，这是它的私有扩展。Keel 的
SQLite SQL 有大量乱序占位符（`SET a = $3 ... WHERE tenant_id = $1 AND id = $2`），
因此实际依赖了这个扩展。

`liustack/sqlite` v0.5.0 的 `$N` 行为是 SQLite 核心语义，不是缺陷（上游
`liustack/sqlite#5` 已按此更正并关闭）。同一语句在 liustack 下会**静默绑错参数**：
spike 实测 `INSERT INTO t VALUES ($2, $1)` 传入 `"A","B"` 读回 `a="A"`，而核心语义
要求 `a="B"`；keel 风格的乱序 `UPDATE` 在 liustack 下影响 0 行且不报错。这是 #88
否决换驱动的头号原因。

把 SQLite 执行面的 `$N` 全部改成**同号** `?N`：

- modernc 下两者语义完全一致（`SELECT $2,$1` ≡ `SELECT ?2,?1`，同索引、同参数
  顺序，见 `bench/paramprobe` 归档证据与本次 parity 测试），所以**行为零变化**；
- SQLite 核心、liustack、ncruces 都按索引绑定 `?N`，换驱动的前置闸门解除；
- 从此禁止新增 `$N`，扩展依赖不会回涨。

## What Changes

### 1. 归一化（只改 bind marker 拼写）

- SQLite 执行面的 `$N` 全部改为同号 `?N`：**82 个文件、758 个 SQL literal、
  2570 个 marker**。其中 79 个 SQLite 专属文件 79/754/2561（生产 36 文件 /
  496 literal / 2037 marker；测试 43 文件 / 258 literal / 524 marker），另加
  `internal/store/subagent_links.go` 的 2 处 SQLite 分支片段（1 文件 / 2 literal /
  2 marker）、门禁补扫的 `internal/storagemount/reset_test.go`（1/1/1）与
  `internal/store/tenant_watch_test.go`（1/1/6）。混合方言分支文件里的
  PostgreSQL-only `$N` 不在本行内（见下一条）。
  此外还有 **9 个文件的 75 处格式串拼接**（`$%d` / `$%[1]d`）与 **2 处
  `"$" + index` 拼接**（`sqlite_audit_reads.go`、`sqlite_identity.go`）。
- 覆盖范围：`internal/store/sqlite_*.go`、`internal/store/sqliteadapter/**`、
  `internal/placement/sqlite.go`（+ `wiring` 的 SQLite 分支）、
  `internal/kernel/sqlite*.go`、`internal/harnessapi/*sqlite*.go`、
  `internal/pluginstorage/sqlite*.go`、`internal/storagemount/reset_sqlite.go`
  以及这些面的 SQLite fixture。
- 不改：PostgreSQL-only SQL（`internal/store/{accounts,tasks,...}.go`、
  `internal/placement/pg.go`、`internal/kernel/pg.go` 等）继续用 `$N`。
- 只改 SQL 文本里的 bind marker：literal `$N`、格式串 `$%d`/`$%[1]d`、
  `"$" + index` 拼接；注释、`'$.json.path'`、`$0`、`$name` 不动。

### 2. 双方言边界（一份 SQL 跑两个方言）

- 新增 `storage.SQLitePlaceholders(sql)`：同号 `$N`→`?N`，支持多位索引，
  不碰 `$0`/`$name`/已有的 `?N`/引号内 JSON path。
- 新增 `storage.RebindSQLite(db)`：DB/Tx/Conn 三层包装，在 SQLite 边界统一改写，
  双方言包继续写 `$N` 仍然可移植。
- 接入：`internal/handoff`（构造时包装）、`internal/superagentstore`、
  `internal/boardconfigstore`（并入既有 `sqliteRewrite`）、
  `internal/storageregistry`（`rebind` 委托共享实现）。
- `internal/store/subagent_links.go` 里直接递给 SQLite backend 的 `$N` 片段改为
  SQLite 分支用 `?2`、PostgreSQL 分支保留 `$2`。

### 3. 静态门禁

- 发现规则（覆盖全部执行路径，不按目录白名单）：
  1. NAME：`internal/` 下文件名含 `sqlite` 的 Go 文件；
  2. ADAPTER SUPPORT：`internal/store/sqliteadapter/` 整目录（`schema.go`、
     `tenant_guard.go`、`authorizer.go` 不带 sqlite 前缀）；
  3. EXECUTION：任何 import `modernc.org/sqlite` 或自行开 SQLite 句柄的 Go 文件
     （`sql.Open("sqlite", ...)`、`sql.OpenDB`、`sqlite.Driver`）。
     `internal/storagemount/reset_test.go` 就是这一类（不在白名单里、名字也不含
     sqlite，却用自己的只读句柄断言备份库）。
  另设显式补扫清单 `sqliteExtraExecutedFiles`：文件名不含 sqlite、也不自开句柄，
  但经 store 租户边界执行 SQLite SQL 的文件（`internal/placement/wiring/wiring.go`
  的 `TenantQuery`、`internal/store/tenant_watch_test.go` 的 `TenantScoped` +
  `tx.Exec`），由 `TestGateCoversEverySQLiteDiscoveryRoot` 钉住。
- `internal/architecture/sql_placeholder_test.go`：
  1. 上述发现集合内出现 `$N` literal / `$%d` / 尾部 `$`+索引拼接即失败；
  2. `internal/store` 里把含 `$N` 的字符串传给 `s.sqlite.<method>` 即失败；
  3. 双方言文件仍含 `$N` 但包内已无 `storage.RebindSQLite`/`SQLitePlaceholders`
     即失败；
  4. `TestSQLiteDiscoveryIsComplete`：任何命中三条规则的文件，若既不在扫描集
     也不在显式 `mixedDialectBranchFiles` 里，直接失败（防漏扫，而非靠人记目录）；
  5. `TestMixedDialectBranchFilesAreStillMixed`：豁免条目必须仍含 SQLite 分支，
     文件消失或不再分支即失败；
  6. `TestGateCoversEverySQLiteDiscoveryRoot`：对每个发现根（含
     `internal/storagemount` 生产文件与测试、各 SQLite 命名测试包、租户边界
     补扫文件）植入 `$1` 并断言必失败；
  7. 自带负向 fixture：植入 `$N` 必须被抓到，`?N` 与带豁免标记的对照必须通过。
- 豁免分两层，都显式：literal 级 `sqlplaceholder:allow <reason>`（同一行或上一行），
  以及文件级 `mixedDialectBranchFiles`（仅限在同一文件里同时有 PostgreSQL 与
  SQLite 分支、且 `$N` 语句只在 PostgreSQL 路径执行的文件；新增条目不能豁免
  SQLite 分支自己的 `$N`）。
- 接线：Go test 落在 guard 包，CI 现有 `go test -race -p 1 ./...` 自动执行，
  不新增 workflow step；本地 `go test ./internal/architecture`。

### 4. 等价性证明

- `internal/store/sqlite_placeholder_parity_test.go`：17 组语句（乱序、非连续、
  重复索引、多位索引、INSERT/SELECT/UPDATE/DELETE、UPSERT、JSON、LIMIT/OFFSET、
  CTE、JOIN、NULLIF/COALESCE、多余参数）+ 2 组错误 parity，同一参数跑 `$N` 与
  `?N`，断言结果/写入/错误一致，并断言等于 SQLite 核心语义的编码期望值。
- `storage.SQLitePlaceholders` 的边界用例单测（JSON path、`$0`、`$name`、
  `$1::uuid`、多位索引）。

## 不在本次范围

- 不切驱动、不改 `go.mod`、不引入 liustack/ncruces 依赖。
- 不执行 p95 基准（只留计划：同适配器 workload、WAL、64 并发写、append/加载/
  checkpoint/并发租户，p95 提升 ≥25% 才考虑切换）。
- 不重写 PostgreSQL-only SQL，也不删除 `?` 命名参数用法（本仓库未使用）。

## Impact

- 运行时：零变化（modernc 下 `$N` 与 `?N` 等价，parity 测试与全量 `-race` 佐证）。
- 驱动迁移：头号闸门（`$N` 绑定顺序）解除；#88 的重开条件之一满足。
- 维护：新增 `$N` 会被 CI 拒绝，豁免必须逐条写明理由。

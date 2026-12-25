# Proposal: keel-sqlite-parity-hardening

> 立项：2026-12-03。基线：`main` @ `c367aed0`。
> 定位：**不替换 SQLite 驱动**，补齐引擎层治理，并把 PostgreSQL/SQLite 能力差异
> 从“散落在文档里的说明”收口成可断言、可复核的决策表。

## Why

现代 `modernc.org/sqlite` 已经满足 Keel 的嵌入、纯 Go、租户文件与显式
`BEGIN IMMEDIATE` 需求；真正缺的是三件事：

1. **WAL 会无限增长**：当前只有 idle eviction / close 时做一次 PASSIVE
   checkpoint。长驻、持续写入的 tenant 文件没有写侧治理，`-wal` 可能远大于主库。
2. **sync/I-O 失败没有停机语义**：SQLite 报 `SQLITE_IOERR` 后，调用方可能继续写；
   lite 场景没有“这个文件已经不可信”的显式状态。
3. **能力差异没有收口**：`docs/SQLITE.md` 的 PG-only 面是一张说明表，缺少
   “implemented / accepted-501 / accepted-capability / not-applicable”的逐项裁决、
   理由、复核日期和 conformance 断言，容易在后续迭代里静默降级。

同时，社区已有 `liustack/sqlite` 这类替代驱动。本次评估结论是**继续使用
modernc**；但“下次想换驱动时先过哪些闸门”必须写成 spec，而不是口头共识。

## What Changes

### 1. WAL 治理（可独立回滚）

- 新增 `storage.wal_limit`（默认 64 MiB；`0` 关闭尺寸触发；大小后缀支持
  `KiB/MiB/GiB`）。从 `store.Config` 透传到 control 文件和每个 tenant 文件。
- 每次写槽释放后异步检查 `PRAGMA wal_checkpoint(PASSIVE)` 返回的 WAL 帧数；
  `frames * page_size` 超过上限时执行 `PRAGMA wal_checkpoint(RESTART)`，最多等待
  reader 100ms。
- checkpoint 失败按“WAL 再增长 1/4 上限”退避，绝不阻塞写槽；同一文件同一时刻
  只有一个 checkpoint goroutine。
- reader 持旧快照时 RESTART 无法 reset，WAL 会随该 reader 的生命期增长；这是显式
  边界：治理提供退避与 `busy`/`timeout` 指标，不承诺与 reader 无关的绝对上界。
- close 改为 `PRAGMA wal_checkpoint(TRUNCATE)`（停机语义），失败仍进入
  `Store.CloseError()` 并由 `keel serve` 关停日志记录。

### 2. sync/I-O 失败 fail-closed（按文件）

- 检测 `SQLITE_IOERR`（primary code 10）。默认把该 `*DB` 置为 failed：
  后续 Query/QueryRow/Exec/Begin/Ping 全部返回 typed transient error
  （`ErrSyncFailed` 同时满足 `errors.Is(..., storage.ErrTransient)`）。
- tenant 文件在最后一个引用释放时被关闭并丢弃，下一次访问重新 open/migrate；
  control 文件没有自动重建路径，失败后所有调用 fail-closed，进程重启恢复。
- `storage.sqlite_fail_closed_on_sync_error = false` 可关闭 latch，但错误仍原样返回
  且计入指标；不存在“记录后继续写”的静默路径。
- 若 modernc 无法稳定暴露某类 sync 错误，文档必须写明限制；本次以
  `SQLITE_IOERR` 为可检测边界，并保留可注入的状态机单测。

### 3. 能力收口

- 把 `docs/SQLITE.md` 的 PG-only 面逐项变成决策表：
  `implemented | accepted-501（理由 + 复核日期） | accepted-capability（能力位
  false + 启动日志，不假装有 501 路由） | not-applicable（理由）`。
- trigger catch-up cursor 与 command execution 同样入表；SQLite 上
  `/v1/capabilities` 明确报告 `triggers.catchup=false` / `commands.execute=false`，
  command 执行路由返回 501（code=not_wired），不允许“引擎存在但能力不可见”的静默降级。
- 新增 `internal/store` 的 SQLite 决策表与 conformance 测试：每个
  accepted-501 面断言 `ErrUnsupported`/501，每个 accepted-capability 面断言能力位
  false 且键存在，每个 implemented 面跑通，每个 not-applicable 面断言能力位为 false
  或显式拒绝。
- 禁止“表格写了 supported、代码却静默降级”。

### 4. 驱动替换闸门

- 把“替换 SQLite 引擎前必须评估 authorizer / DSN / 错误码 / 驱动名共存 /
  每连接内存（含 Windows commit）/ Go 版本耦合”写成 spec requirement。
- 记录本次 `liustack/sqlite v0.4.1` 评估结论与证据摘要（不粘贴长报告）。

### 5. 观测（固定基数）

- `sqlite_wal_bytes{db_kind}` gauge
- `sqlite_checkpoint_total{db_kind,result}` counter
- `sqlite_sync_failures_total` counter
- `db_kind` 只允许 `control|tenant|board|plugin`；禁止 tenant id / path 标签。
- 复用现有 `internal/metrics` 注册表，不新建遥测框架。

## Impact

- **lite 体积**：不新增依赖；新增代码在 `-tags sqlite` 路径与 `internal/metrics`
  （默认 PG 二进制也会链接 metrics，但 metrics 已是现有依赖，体积增量可忽略）。
- **重启 SLO**：close 从 PASSIVE 改 TRUNCATE 可能多等待 reader；仍受 5s 超时约束，
  idle restart 的 listener handoff 不依赖 SQLite close。
- **写吞吐**：写槽释放后只做非阻塞异步检查；checkpoint 使用独立连接，不占
  tenant 的 1–2 个主连接。
- **回滚**：WAL 治理、fail-closed、能力表、指标可按文件独立回滚；schema 不变。

## Non-goals

- 不替换 modernc.org/sqlite，不引入 liustack。
- 不实现跨进程 lease、LISTEN/NOTIFY、RLS、PG-only 业务面。
- 不改 identity/account key/组件库分支正在改的 schema/accounts/bots/web 文件。
- 不新增 SQLite 表；本次只做引擎治理与能力裁决。

# Proposal: keel-liustack-cutover

> 立项：2026-12-09。基线：`main` @ `66b4eb21` + PR #125
> （`task/keel-liustack-cutover` @ `75fea8a4`，`$N`→`?N` 归一化）。
> 父 issue：#119、#88（首见 #85）。驱动评估与移植原型：
> `spike-liustack-driver-cutover`（分支 `spike/liustack-driver`，head `ac351bd6`）。
> 定位：**生产切割**。Owner 明确指示「彻底把 modernc 这个废标依赖废除，不做平滑
> 过渡/双驱动」。本 change 不保留双驱动、build tag 或兼容垫片。

## Why

1. **供给链**：`modernc.org/sqlite` 是一个标准库转译产物，体积大、维护风险高；
   `github.com/liustack/sqlite v0.6.1` 是纯 Go、无 cgo 的原生实现，v0.6 起提供
   **公开 per-connector authorizer**（`WithAuthorizer`）、SQLite limit
   （`WithLimit`）与 defensive 模式（`WithDefensive`）。spike 已证明适配层、
   插件存储、存储挂载三个面全部可移植，租户守卫攻击矩阵全过，错误分类一致，
   双进程 WAL/busy/checkpoint 行为一致。
2. **前置闸门已解除**：
   - #119 已落地（PR #125），SQLite 执行面不再有 `$N`；因此 spike 的
     `spike_rewrite_dollar` 模拟标签**必须删除**，本 change 不含它。
   - `github.com/jixoai/keel-board v0.2.1` 已发布并已离开 modernc
     （其 `sqliteadapter` 直接依赖 `github.com/liustack/sqlite v0.6.1`），
     spike 记录的唯一硬阻塞（`sql: Register called twice for driver sqlite`）消失。
3. **语义事实**：SQLite 核心把 `$N` 当命名参数（按首次出现分配索引），`?N` 才是
   按编号的位置参数。modernc 的「`$N` 即索引 N」是私有扩展。#119 之后 Keel 的
   SQLite SQL 全部写 `?N`，在 liustack 下的结果与旧 modernc 结果逐语句相同；
   本 change 用 parity 测试把这个等价性钉在 liustack 上。

## What Changes

### 1. 驱动切换（单驱动，无并存）

- `internal/store/sqliteadapter/sqliteadapter.go`：import 改为
  `github.com/liustack/sqlite`；DSN 去掉 modernc 私有
  `_time_integer_format`/`_inttotime`，新增 `_wal_limit=0`（尺寸触发的 WAL
  restart 只由适配层 governor 拥有）；错误分类优先 `ExtendedCode()`（`Code()`
  是 primary code，`ExtendedCode()` 才带 UNIQUE/PRIMARYKEY/FOREIGNKEY），
  `sqlite.IOERR`/`BUSY`/`LOCKED`/`CONSTRAINT*` 常量替换 `sqlite3.SQLITE_*`；
  删除进程级 `RegisterConnectionHook`（`denyAttach`），改由 connector 策略覆盖。
- `internal/store/sqliteadapter/authorizer.go`：`poolMode`（`poolAttachDeny` /
  `poolTenantGuard`），每个池一个 `sqlite.NewConnector` + `sql.OpenDB`；
  租户运行池 `WithAuthorizer(tenantGuardAuthorizer)` +
  `WithLimit(LimitAttached,0)` + `WithDefensive()`；迁移/控制/checkpoint/watch
  池挂 attach-deny authorizer。允许 `sqlite.NeededByDriver` 放行驱动自身语句。
- `internal/store/sqliteadapter/watch.go`：`openPool` 改传 `poolMode`。
- `internal/pluginstorage/sqlite_open.go`：driver import + `ExtendedCode()` +
  `sqlite.BUSY/LOCKED/CONSTRAINT*` 常量；保留 `sql.Open("sqlite", …)` 与
  `_time_format=sqlite`（liustack 支持的唯一时间格式）。
- `internal/storagemount/reset_sqlite.go`：快照 `VACUUM INTO` 改用
  `sqlite.NewConnector`（无 authorizer），删除私有 `sqlite.Driver` 包装。
- 纯注释/import 面：`internal/store/identity_errors.go`、
  `sqlite_identity_errors.go`、`sqlite_identity.go`、`sqlite_open.go`、
  `sqlite_supervision.go`、`store.go`、`internal/store/storage/sqlite_placeholders.go`；
  测试支撑：`internal/kernel/sqlite_test.go`、
  `internal/storageregistry/testsupport_test.go`、
  `internal/architecture/plugin_split_boundary_test.go`（边界断言改为 liustack，
  并显式禁止 modernc 重新进入）。

### 2. 依赖与供给链证据

- `go.mod`：新增 `github.com/liustack/sqlite v0.6.1`，`keel-board` 升
  `v0.2.1`，删除 `modernc.org/sqlite` 直接 require；`go mod tidy` 后
  `rg 'modernc' go.mod go.sum` 为空、`go list -m all | grep -i modernc` 为空。
  不做其它依赖升级。
- `NOTICE` / `third_party/`：删除 `modernc-sqlite-LICENSE`，新增
  `liustack-sqlite-LICENSE`（MIT）；`sqlite-PUBLIC-DOMAIN` 保留。
- `docs/SQLITE.md`：引擎段落与归属改为 liustack；引擎替换闸门保留为下次换驱动的
  判据。

### 3. 门禁与测试面

- `internal/store/sqlite_placeholder_parity_test.go` 重写：被测驱动改
  `github.com/liustack/sqlite v0.6.1`；`$N` 控制按「命名参数、首次出现绑定」断言
  （`SELECT $2,$1` → `("one","two")`），`?N` 按「显式位置索引」断言
  （`SELECT ?2,?1` → `("two","one")`），且 `?N` 结果等于切割前 modernc 的结果；
  另加驱动级 `$N`/`?N` 绑定规则测试与参数个数精确性测试。17 个 shape + 2 个
  错误用例保留。
- `internal/architecture/sql_placeholder_test.go`：执行面发现探针由
  `"modernc.org/sqlite"` 改为 `"github.com/liustack/sqlite"`，其余探针
  （`sql.Open("sqlite"`、`sql.OpenDB(`、`sqlite.Driver`）不变；门禁不放宽。
- 不移植 spike 的 `placeholder_spike.go`/`placeholder_straight.go`/`spike_rewrite_dollar`，
  不移植 `openspec/changes/spike-*` 与 `bench/**`。

## Capabilities

### New Capabilities

（无。此次是既有 `storage-sqlite` 能力的生产化收口。）

### Modified Capabilities

- `storage-sqlite`：新增「生产二进制只有一个 SQLite 引擎」不变量（含 go.mod
  证词），把引擎替换闸门从「评估」改为「已决并落地」，保留参数语义、错误分类与
  per-connector authorizer 要求，并把 parity 测试的被测驱动钉为 liustack。

## Impact

- Code：`internal/store/sqliteadapter/{sqliteadapter,authorizer,watch}.go`、
  `internal/pluginstorage/sqlite_open.go`、`internal/storagemount/reset_sqlite.go`、
  6 个注释/import 面文件、3 个测试支撑文件、`internal/store/sqlite_placeholder_parity_test.go`、
  `internal/architecture/sql_placeholder_test.go`、`go.mod`/`go.sum`、`NOTICE`、
  `third_party/`、`docs/SQLITE.md`。
- Runtime：单驱动；无 flag、无 build tag、无双驱动回退。租户守卫 authorizer 从
  「进程级 hook」变为「每个连接器自带策略」，所有 Keel 打开的 SQLite 池仍然
  覆盖（board 适配层用自己的 connector）。
- Release：`CGO_ENABLED=0` 全平台可构建；发布矩阵（darwin/linux/windows，
  amd64/arm64）在 liustack 的构建约束内。
- Risk：`_wal_limit=0` 依赖适配层 governor 是唯一的尺寸触发策略；错误码访问器
  必须优先 `ExtendedCode()`；authorizer 不再是进程级，新增裸
  `sql.Open("sqlite", …)` 不会自动被守卫（本 change 后 Keel 内没有这种路径）。

## Non-goals

- 不做平滑过渡：不留 `modernc.org/sqlite` 直接/间接 require，不留双驱动开关。
- 不重做 #119（`$N`→`?N` 已在其 PR 内完成）。
- 不移植 spike 的 bench 产物与 `spike_rewrite_dollar` 模拟标签。
- 不顺手升级其它依赖。

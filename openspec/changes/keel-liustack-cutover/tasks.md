# Tasks: keel-liustack-cutover

> 验收命令见每项；只有实际跑过的才勾选。基线：`main` + PR #125
> （`task/keel-liustack-cutover` @ `75fea8a4`）。驱动移植证据：
> `spike-liustack-driver-cutover`（`origin/spike/liustack-driver` @ `ac351bd6`）。

## 1. 依赖与供给链

- [x] 1.1 `go.mod`：新增 `github.com/liustack/sqlite v0.6.1`，`keel-board` 升
  `v0.2.1`，删除 `modernc.org/sqlite` 直接 require；`go mod tidy`。
- [x] 1.2 证词：`rg 'modernc' go.mod go.sum` 为空；
  `go list -m all | grep -i modernc` 为空。
- [x] 1.3 `NOTICE`：keel-board 版本更新为 v0.2.1；modernc 段改为
  `github.com/liustack/sqlite v0.6.1`（MIT）。
- [x] 1.4 `third_party/`：删除 `modernc-sqlite-LICENSE`，新增
  `liustack-sqlite-LICENSE`（上游 LICENSE 原文）。
- [x] 1.5 `docs/SQLITE.md`：引擎段落与归属改为 liustack；引擎替换闸门保留。

## 2. sqliteadapter 移植

- [x] 2.1 `sqliteadapter.go`：import `github.com/liustack/sqlite`；删除
  进程级 `RegisterConnectionHook`/`denyAttach`；`sqliteCode` 优先
  `ExtendedCode()`；`IsSyncFailure`/`Classify`/`ConstraintInvalid`/
  `classifySchema` 改用 `sqlite.IOERR/BUSY/LOCKED/CONSTRAINT*`。
- [x] 2.2 DSN：去掉 `_time_integer_format`/`_inttotime`，新增 `_wal_limit=0`；
  保留 WAL/NORMAL/foreign_keys/recursive_triggers/busy_timeout/cache_size、
  `_txlock=immediate`。
- [x] 2.3 `authorizer.go`：`poolMode`（attach-deny / tenant-guard）；
  `sqlite.NewConnector` + `sql.OpenDB`；租户池
  `WithAuthorizer`/`WithLimit(LimitAttached,0)`/`WithDefensive`；
  `sqlite.NeededByDriver` 放行驱动自身语句。
- [x] 2.4 `watch.go`：`openPool` 传 `poolMode`。
- [x] 2.5 `initialize`/`runPrivilegedMigration`/checkpoint pool 改传 mode，
  处理 `openPool` 新增的 error。

## 3. 其它生产 opener

- [x] 3.1 `pluginstorage/sqlite_open.go`：driver import、`ExtendedCode()`、
  `sqlite.BUSY/LOCKED/CONSTRAINT*`；`_time_format=sqlite` 保留。namespace 池
  由 `sql.Open("sqlite", …)` 改为 `sqlite.NewConnector` +
  `WithAuthorizer(denyAttach)` + `WithLimit(LimitAttached,0)`（评审 P1：
  进程级 hook 撤掉后该池原本没有策略）。
- [x] 3.1a 新增 `pluginstorage/sqlite_attach_test.go`：四个 guarded 子用例
  （字面 ATTACH / 绑定路径 ATTACH / `VACUUM INTO` / `DETACH`）逐一断言
  `*sqlite.Error` 的 primary code = `AUTH` (23)，不满足“只断言报错”。
  对照面（裸 connector）实际完成 ATTACH→读行→DETACH→`VACUUM INTO`，并证明
  裸 DETACH 未连接的库返回 `ERROR` (1)：guarded 池返回 23 说明策略在名字检查
  之前生效。已做负控：去掉 authorizer 后四个子用例全部在“allowed ...”处失败。
  `VACUUM INTO` 的消息是 `authorization denied`（ATTACH/DETACH 是
  `not authorized`），断言以 code 为准、消息接受这两种措辞。
- [x] 3.1c 对照面分语句说明（评审 P2）：字面/绑定 ATTACH 与 `VACUUM INTO`
  在裸 connector 上**成功**；`DETACH` 未连接库在裸 connector 上是
  `ERROR` (1, `no such database`)——不存在“成功”对照，对比的是 code。
  另加 limit-only 对照：`LimitAttached=0` 且无 authorizer 的 connector 上
  ATTACH 返回 `ERROR` (1, `too many attached databases`)，从而把「23 只能来自
  authorizer」的证明放进套件本身。
- [x] 3.1b 生产 opener 清单与 keel-board 残余缺口写入
  proposal §1.1 与 `docs/SQLITE.md`：board v0.2.1 无 connector/authorizer
  注入点，但其非测试 Go 源码无 `ATTACH`/`DETACH`/`VACUUM INTO`，故缺口限定为
  「board SQL 无引擎级 attach 策略」，不声称全部 guarded。
- [x] 3.2 `storagemount/reset_sqlite.go`：快照改用 `sqlite.NewConnector`
  （故意无 authorizer：`VACUUM INTO` 需要 ATTACH），删除私有 `sqlite.Driver`
  与 `snapshotConnector`。
- [x] 3.3 注释/import 面：`store/identity_errors.go`、
  `store/sqlite_identity_errors.go`、`store/sqlite_identity.go`、
  `store/sqlite_open.go`、`store/sqlite_supervision.go`、`store/store.go`、
  `store/storage/sqlite_placeholders.go`。
- [x] 3.4 测试支撑：`kernel/sqlite_test.go`、
  `storageregistry/testsupport_test.go`（blank import 改 liustack）、
  `architecture/plugin_split_boundary_test.go`（边界断言改 liustack，并断言
  modernc 不得再出现）。

## 4. 门禁与 parity 测试

- [x] 4.1 `sqlite_placeholder_parity_test.go`：被测驱动改
  `github.com/liustack/sqlite v0.6.1`；`$N` 控制按命名参数（首次出现绑定）断言，
  `?N` 按显式位置索引断言，`?N` 结果等于切割前 modernc 结果；17 个 shape 保留。
- [x] 4.2 错误用例保留：缺参在两种拼写下都必须报错（`?N` 精确 arity，
  `$N` 按名字数）；新增 `TestSQLitePlaceholderBindingRule` 与
  `TestSQLitePlaceholderArityIsExact`。
- [x] 4.3 `sql_placeholder_test.go`：执行面探针改
  `"github.com/liustack/sqlite"`；门禁未放宽；新增发现的文件已处理（0 findings）。
- [x] 4.4 不移植 spike 的 `placeholder_spike.go`/`placeholder_straight.go`/
  `spike_rewrite_dollar`、`openspec/changes/spike-*`、`bench/**`。

## 5. 验证

- [x] 5.1 `go build ./...`。
- [x] 5.2 `CGO_ENABLED=0 go build ./cmd/keel`（release 形态）。
- [x] 5.3 `go vet ./...`；`gofmt -l` 改动文件为空。
- [x] 5.4 `go test ./internal/store/sqliteadapter ./internal/pluginstorage
  ./internal/storagemount ./internal/architecture ./internal/storageregistry
  -count=1`。
- [x] 5.5 `go test -race -p 1 -timeout 30m ./...`（权威门禁）：109 包 ok，
  0 FAIL（三次运行：基线树、提交树、rebase 到 #125 `d0643cb0` 后）。
- [x] 5.6 `go test -tags pgtest ./internal/store -count=1`：未设 `KEEL_TEST_DSN`，
  PostgreSQL 用例按设计 skip（125 SKIP / 169 PASS，记录在报告）。
- [x] 5.7 构建 `CGO_ENABLED=0 go build -o /tmp/keel-cutover ./cmd/keel`，
  隔离 `KEEL_HOME` + 13699 端口起一次（首次运行在 13681，另一次为缺
  `web/dist` 的对照）：`/v1/health` 200、`/v1/ready` ready、`<title>Keel</title>`、
  SQLite 文件生成、SIGTERM 干净退出、端口释放、WAL checkpoint（`-wal` 归零）、
  进程已回收。

## 6. OpenSpec 与交付

- [x] 6.1 `openspec/changes/keel-liustack-cutover/`：proposal + tasks +
  `storage-sqlite` delta（含 modernc 移除不变量、go.mod 证词、parity 重写）。
- [x] 6.2 `openspec validate keel-liustack-cutover --strict`。
- [ ] 6.3 提交（`🤖jixoai/keel@quarry49⌨️` 后缀），推送
  `task/keel-liustack-cutover`，开 PR 到 `main`；不合 PR。

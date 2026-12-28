# Tasks: keel-liustack-kernel-only

> 验收命令见每项；只有实际跑过的才勾选。

## 1. 内核只绑定 liustack/sqlite

- [x] 1.1 `storageengine.ValidateMounts` 拒绝 `core_mount` 指向 postgres，返回 typed
  `ErrPostgresCoreMount`；`deploymentconfig` 配置加载报 `storage.core_mount` 错误；
  单测（配置文件 + `storagemount.Open`/`StoreConfig` 双重拒绝，未创建文件/schema）。
- [x] 1.2 `cmd/keel/serve.go` 始终 `newSQLiteKernel(st, opts...)`；非 SQLite core
  store 返回 typed error；删除 `kernel.NewPG`/`PGOption` 生产分支。
- [x] 1.3 `internal/kernel/pg.go`：`NewPG` 改名 `NewPGTestOnly` 并标注 legacy
  test-only；`internal/placement/wiring` 拒绝非 SQLite store（删除 PG 分支）。
- [x] 1.4 `cmd/runtime` 改为 SQLite 运行时（`kernel.NewSQLite`、SQLite placement、
  SQLite handoff）；拒绝 postgres DSN（typed）；默认 `KEEL_DSN` 为本地 SQLite 路径。
- [x] 1.5 `Dockerfile`/`docker-compose.yml` 删除 PG-only 服务/声明，使用 SQLite
  `/data/runtime.db` 命名卷；release-build 验证 `CGO_ENABLED=0 go build ./cmd/runtime`。
- [x] 1.6 `cmd/keel/daemon.go` 移除直接 `pgxpool` 依赖。
- [x] 1.7 架构门禁 `internal/architecture`：production 源码无
  `kernel.NewPG`/`PGOption`/`placement.NewPGStore` 于 boot 路径；kernel/placement/
  cmd 直接 import 无 `pgx`；`core_mount=postgres` 被拒。

## 2. 外挂 PostgreSQL 只做非内核 mount provider

- [x] 2.1 `storagemount.Open`/`Manager` 不再为 core 创建 PG schema（删除
  `ensureCoreSchema` 调用与 core bootstrap）；`probePostgres`/`postgresLocation`
  保留给非 core mount 状态/探针。
- [x] 2.2 `internal/pluginstorage/postgres.go`、board PG adapter、superagent PG
  保持只服务 board/superagent/插件命名空间；测试确认未绑定 PG mount 不打开。
- [x] 2.3 `cmd/keel` 中依赖 PG core 的 CLI/测试更新为拒绝断言（`reset-core` PG core
  退 4 或 typed 错误，serve 启动拒绝）。

## 3. liustack cdc/queue 订阅面

- [x] 3.1 读 `liustack/sqlite@v0.8.0/docs/{cdc,queue,realtime}.zh-CN.md`（已读），
  design 记录 Follow vs Consume 选择与 identity 保留 probe 的理由。
- [x] 3.2 `sqliteadapter.OpenCDC`：专用无 authorizer、`LimitAttached=0`、同 DSN
  pragmas 的 `*sql.DB`，仅 `cdc`/`queue` 使用。
- [x] 3.3 `internal/store/cdc_watch.go`：每租户 watcher（ref-counted、重试、ready
  基线 wake、`cdc.Watch("events")` + `queue.Last` + `queue.Follow`、按键路由、
  ErrChangesLost/ErrGap 粗 wake、ErrStopped/错误重试、`Store.Close` 停止）。
- [x] 3.4 删除 `event_bus.go` 与 `PublishSessionEvent` 调用（kernel/store/freeze/
  pending），`SubscribeSessionEvents` 改由 cdc watcher 驱动；identity 探针从
  session 解耦。
- [x] 3.5 更新测试：同进程提交延迟、跨 Store wake、回滚不 wake、跨真实子进程
  wake、watcher 生命周期/关闭/冷启动、重启恢复（已有 triggers/queue 文件）、
  SSE 跨进程端到端仍 <2s。
- [x] 3.6 更新 `httpapi/hub.go`、SSE 注释与 `SQLITE.md` 中 data_version/in-process
  bus 的描述为 cdc/queue。

## 4. SQLite kernel 补齐 + runtime 存储面

- [x] 4.1 修正 `internal/kernel/sqlite.go` 头部过期注释；确认 compaction tasks +
  claim placement admission/promotion 均实现并有测试（现有 `sqlite_compaction_task_test.go`、
  `sqlite_leases_test.go`、`placement/sqlite_test.go`）。
- [x] 4.2 新增 `internal/kernel/sqlite_external.go`：`ExternalStore` 5 方法；
  编译断言 + 测试（SQLite 上 external session 生命周期 / 不可 claim / 冲突）。
- [x] 4.3 tenant schema v34 `usage_ledger` + `Store.AppendUsage`/`SumUsage`
  SQLite 分支 + 测试（同 PG 语义：settled 升级、exactly-one upgrade、拒绝重复
  settled、非法状态/负数）。

## 5. 文档与 citation

- [x] 5.1 `docs/SQLITE.md`、`docs/STORAGE-MOUNTS.md`、`docs/ARCHITECTURE.md`、
  `README.md` 更新为内核 SQLite-only / PG 只外挂 mount / cdc/queue 订阅 / runtime
  SQLite 容器。
- [x] 5.2 `node site/scripts/check-citations.mjs` 修复被改动行影响的 citations
  （逐条确认锚点后更新；不得盲改 lock）。
- [x] 5.3 spec deltas（storage-sqlite / storage-mounts / ci / lite-profile /
  ops-runtime / distribution / realtime-entity-events / realtime-session-events /
  session-freeze / storage-dialects / deployment-config / identity-access）已写入 change 并通过
  `openspec validate keel-liustack-kernel-only --strict`；按本任务「不 archive」约束
  尚未合并进 `openspec/specs/`，留待归档同步。

## 6. 验证

- [x] 6.1 `go test -race -p 1` 受影响包（internal/store、internal/kernel、
  internal/placement、internal/placement/wiring、internal/storagemount、
  internal/httpapi、cmd/keel、cmd/runtime、internal/architecture 等）。
- [x] 6.2 `gofmt -l`、`go vet ./...`、`GOOS=windows go vet ./...`（或受影响包）。
- [x] 6.3 `CGO_ENABLED=0 go build ./cmd/keel` 与 `./cmd/runtime`；`docker build -t keel:local .` 成功
  （arm64/nonroot），容器以 `KEEL_DSN=sqlite:/data/runtime.db` 启动并 `/v1/ready` 200。
- [x] 6.4 `grep -rn "pgx" --include="*.go" cmd internal | grep -v _test` 只剩
  外部 postgres mount provider/迁移探测。
- [x] 6.5 commit（trailer `🤖jixoai/keel@fern680⌨️`）、push `t0/liustack-kernel`、
  开 PR Refs #679：commit `b7a13ca93`，PR https://github.com/jixoai/keel/pull/685 。

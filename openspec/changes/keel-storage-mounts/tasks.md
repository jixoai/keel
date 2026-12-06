# Tasks: keel-storage-mounts

> 破坏性变更。一个 OpenSpec change，多个 PR；每个 PR 必须 `go build ./...` + 目标包测试绿。
> 顺序：1 → 2 → 3 → 4(parity) → 5(删 PG) → 6(绑定) → 7(CLI/API) → 8(UI) → 9(文档)。
> 4 必须在 5 之前，避免 main 长期处于“默认 SQLite 但用户面 501”。

## 1. 引擎与挂载基础包（已完成于 1a）

- [x] 1.1 `internal/storageengine`：Kind/Descriptor/Capabilities/MountSpec/Engine/Registry/
  Builtins；未知引擎拒绝；单测。
- [x] 1.2 `internal/storagemount` layout：SQLite control/tenants/board/superagent、PG schema
  派生、namespaces 覆盖、同 mount 冲突检测；单测。
- [x] 1.3 `internal/storageregistry`：DDL、Migrate、全局 bindings_revision CAS、meta/audit；
  SQLite 临时文件测试。
- [x] 1.4 跨 mount `(engine, canonical location, schema)` 唯一性校验（放在 storagemount 或
  config 校验），含 SQLite 文件、PG schema、daemon 多项目；单测。
- [x] 1.5 probe 只读语义：SQLite stat/目录可写检查，PG DSN parse + ping；测试证明 probe
  不会创建/迁移未绑定 namespace。
- [x] 1.6 core identity：库外 anchor 文件（`storage-identity.json`）与库内随机
  `deployment_id` 的矩阵测试（空库+有 anchor 拒绝、零字节文件拒绝、identity 不一致拒绝、
  双无首启、**无 anchor + 有数据 = 接管并回写 anchor**、双有匹配）；见
  `internal/storagemount/manager_test.go` 的 `TestManagerAnchorMatrix`。

## 2. 配置与内部适配（保持 CI 绿）

- [x] 2.1 `deploymentconfig.StorageConfig` 增加 `CoreMount`、`Mounts []MountSpec`、
  `MountDSNs map[string]string`；严格解码 `[[storage.mounts]]`/`namespaces`。
- [x] 2.2 旧 `[storage] backend/profile/dsn_env/sqlite_*` 与
  `[modules.board]/[modules.superagent]` 存储键给出带新示例的 typed error；旧字段不翻译。
- [x] 2.3 内部适配：把 core mount 映射到现有 `serveOptions.Backend/DSN/SQLiteTenantDir/
  DisableRLS/busy/WAL/fail-closed`，让 board/superagent 旧消费者继续编译；这是临时内部桥，
  在 6.x 删除。
- [x] 2.4 路径解析：mount `path`/`tenants`/SQLite `namespaces` 按声明层解析；PG schema
  校验 `[a-z_][a-z0-9_]*`；错误 key 带 mount 名/entry 序号。
- [x] 2.5 secrets：每个 postgres mount 的 `dsn_env` 解析到 `MountDSNs[name]`；缺失变量
  typed error；错误日志不含值。验证：`go test ./internal/deploymentconfig/...`。
- [x] 2.6 旧键拒绝测试：`[storage] backend`、`[modules.board] sqlite_path`、
  `keel start --dsn` 已覆盖；`keel db` 已删除（`cmd/keel/db.go` 及其测试移除），
  `internal/deploymentconfig/load_test.go` 按 key 断言 typed error 与替代命令。

## 3. Manager、core serve 与本地启动

- [x] 3.1 注册表表结构：`storageregistry` 自有幂等 DDL（PG/SQLite）+ 启动 Migrate；
  PG advisory lock 独立键；SQLite 临时文件测试。
- [x] 3.2 `storagemount.Manager`：打开 core mount（`store.Open`），执行 registry
  Migrate/anchor/默认绑定；健康/Close 已完成；board/superagent namespace 在 6.x 由
  serve 图按 binding 打开（`Manager.BindingFor`），Manager 本身不替模块打开。
- [x] 3.3 `runServe` 用 Manager.Core() 替换单次 `store.Open`；core backend 仍驱动
  kernel/placement；错误带 mount/namespace。指标不按 mount 打标签（SQLite 的
  `db_kind` 是 control/tenant/board/plugin 的闭集；`store.Config.MountName` 只是元数据），
  这一点按实际实现收敛。
- [x] 3.4 `applyProjectConfig` 设置 `Storage` 并映射 core 到旧字段；`admin`/`doctor` 走
  bridge；`admin` 无 `--project` 的 `KEEL_DSN`/自动 dev PG 回退已删除，`cmd/keel/admin.go`
  改为读 `$KEEL_HOME/config.toml`。
- [x] 3.5 `keel start` 使用 `$KEEL_HOME/data/keel.db` 本地 SQLite mount，删除
  `--dsn`/`--no-auto-db`，`keel install` 仍可用；`cmd/keel/start_local_config.go` 生成/
  加载 `$KEEL_HOME/config.toml`。
- [x] 3.6 `storage_bindings` 全局 revision + `expected_revision` 的 CAS（`PUT
  /v1/storage/bindings`，冲突返回 409；没有 ETag 头）；core 写入拒绝；
  audit；rebind 不复制数据；disabled 模块 stale binding 只警告
  （`internal/storagemount/binding_test.go`、`internal/harnessapi/storage.go`）。
- [x] 3.7 `keel storage reset-core`：备份 control/tenants/board/superagent 后重建 anchor +
  deployment_id；无 `--yes` 只打印计划并以退出码 2 结束（没有交互 prompt）；
  测试覆盖无确认拒绝、`--yes` 成功与 PG core 拒绝。
- [x] 3.8 验证：`go build ./...`、`go test ./cmd/keel/... ./internal/deploymentconfig/...
  ./internal/storagemount/... ./internal/storageregistry/...`；临时 SQLite core 起
  `/v1/ready`。

## 4. SQLite 标准化与性能（必须在删 PG 前）

- [x] 4.1 枚举并移除构建标签：`rg -l '//go:build .*sqlite'`、`keel_board_sqlite`、
  `keel_lite`、`sqlite_disabled.go`、`kernel_backend_nosqlite.go`；改 `ci.yml` tag matrix；
  `go build ./...` 与 `go test ./...` 默认覆盖 SQLite。已落地：仓内
  `rg '//go:build.*(sqlite|keel_board_sqlite|keel_lite)'` 无命中，CI 的 tagged SQLite
  步骤删除，`go test -race -p 1 -timeout 30m ./...` 直接覆盖。
- [x] 4.2 transcript search/export（SQLite 实测 modernc 版本 3.54.1 自带 JSON1 + FTS5；仍选
  索引化 `instr`/keyset 分页而非 FTS5，因为 PostgreSQL 侧就是 `strpos` 语义，FTS5 会引入
  第二套匹配规则与索引写放大）；tenant v17 `events_transcript_created` 部分索引 + 每页
  LIMIT；能力表 implemented；`internal/harnessapi/session_query_sqlite.go` 与
  `session_query_sqlite_test.go`；serve 图两个后端都接线（`session.search/export=true`）。
- [x] 4.3 command invocation 状态机 + `commands.execute` 接线；tenant v17
  `command_invocations`；claim=单个 `BEGIN IMMEDIATE` 内 insert-or-reclaim CAS，lease 是
  行内 deadline（进程内，不声称跨进程）；`sqlite_command_invocations_test.go`；serve 图
  `CommandStore=st`，`commands.execute=true`。
- [x] 4.4 trigger catch-up cursor（tenant v10 `trigger_state`，单调 upsert）、
  subagent-link/external-session projection（tenant v17 sessions 列）、supervisor
  event-JSON counters（`json_extract` 于事件账本）、checkpoint pruning（tenant 文件
  DELETE，仅投影）、`AddRefTx`（SAVEPOINT + tenant 事务）；逐项测试；kernel
  compaction-task 账本（tenant v18）一并实现，因为 `compact` 内建命令依赖它。
- [x] 4.5 更新 `SQLiteSurfaceDecisions`：默认桌面流程无 `accepted-501`（仅
  `ListenNotifications()` 保留，因无产品路由）；保留 not-applicable
  （OperatorScoped/LISTEN/NOTIFY/cross-process lease）并给理由；conformance 测试逐行断言
  真实行为，`TestSQLiteSurfaceDecisionTableIsWellFormed` 还断言不存在其它 accepted-501。
- [x] 4.6 基准：事件 append（单条/批量、1/8 租户）、1k 事件会话加载、checkpoint、任务列表、
  blob chunk、WAL 压力；基线写 `docs/SQLITE-BENCHMARKS.md`；记录 macOS 环境（Windows 未测）。
- [x] 4.7 调优：先做 WAL governor（4.6 观测到的最大写侧杠杆）：写释放只为 `-wal` 文件 size
  做一次 `stat`，低于上限直接返回；超限才进入 PASSIVE 测量/RESTART，并对“检查后仍超限”
  的路径按文件 250ms 节流。对比基线（交错 A/B，8 租户并发 116.8→73.2 µs/op），语义
  （上限/RESTART 100ms/quarter-limit 退避/fail-closed/close TRUNCATE）不变；证据
  `docs/SQLITE-BENCHMARKS.md` 的 Tuning 小节。每租户 1 writer + N reader、预编译缓存、
  cache/mmap/temp_store 等其余项未在本切片内做，留待后续；内存预算不变（无新缓冲）。
- [x] 4.8 驱动闸门（决策：本 change 继续用 `modernc.org/sqlite`）：现代 driver 满足适配器依赖
  的 authorizer、WAL/fail-closed、DSN 与 error-code 契约（`docs/SQLITE.md` 的 Engine
  replacement gate 记录同一组判据）；本切片没有 `ncruces/go-sqlite3` 的完整 conformance 与
  p95 ≥25% 证据，因此不切换。`ncruces` 的独立分支基准 + 完整 conformance 留到单独 change；
  决策记录是归档的
  `openspec/changes/archive/2026-12-05-keel-sqlite-driver-spike/REPORT.md`（liustack 因按
  出现顺序绑定 `$N` 被拒），基线数字见 `docs/SQLITE-BENCHMARKS.md`。

## 5. 移除内嵌 PG 与发布变体

- [x] 5.1 删除 `cmd/keel/pgassets/**`、`pg_embedded.go`/stub、`runtime_variant_full.go`、
  `pgRuntimeVersion`、`ensurePGRuntime`/`pgSignature`/`downloadPGRuntime*`、
  `cmd/keel/db.go` 及测试、`scripts/package-self-contained.sh`。
- [x] 5.2 删除 `keel_thin`/`keel_pg_embedded`/`keel_lite` 标签与 `runtime_variant_*` 分支；
  `assetStem()` 恒为 `keel`；`hasInstallableAssets()` 只要求内嵌 web；`ensureRuntime` 只处理
  web/native client/icon。
- [x] 5.3 release.yml 单 `keel` 构建；删除 PG Maven 下载、full/lite、PG 体积门与版本 sed；
  单一体积门按实测；Windows PE icon 只处理 `keel.exe`。
- [x] 5.4 `keel update` 只查 `keel` 资产；新 installer 检测 `keel-full`/`keel-lite`/旧
  `$KEEL_HOME/dev-pg`/`$KEEL_HOME/runtime/*/pg` 并提示重装/接管；不声称旧 updater 能显示新错误。
- [x] 5.5 Docker/`cmd/runtime` 文档边界：PostgreSQL-only 容器运行时，不纳入 mount 模型；
  compose 仍可用 external PG；`docs/STORAGE-MOUNTS.md` 写清。
- [x] 5.6 全平台构建：darwin/linux/windows amd64/arm64；`rg` 无旧变体/pgassets 引用。

## 6. 数据域绑定

- [x] 6.1 `internal/boardintegration/storage.go`、`cmd/keel/board_project.go` 改为
  layout/manager 驱动：`boardConfigFromBinding`/`boardBindingFor` 从
  `storagemount.Manager.BindingFor(board)` 取 mount、layout、DSN、profile、busy_timeout；
  board 的 backend/dsn/sqlite_path 已从 config 删除（`[modules.board]` 旧键按 key 拒绝，
  见 2.6）。
- [x] 6.2 `cmd/keel/superagent_project.go`、`internal/pluginstorage` 改为 layout 驱动：
  `superagentBindingFor` 从 manager 取 `superagent` 命名空间（SQLite `Paths` / PG `Schemas`）；
  插件数据命名空间跟随 board/superagent mount，不做独立 plugins 绑定。
- [x] 6.3 双引擎集成：core SQLite + board PostgreSQL、core PostgreSQL + board SQLite；
  重启后数据落对应 namespace；未绑定/disabled mount 不打开。已落地：
  `cmd/keel/serve_cross_engine_test.go`（`6bc099ad`，合入 feat/storage-mounts 为
  `570ea78c`）两个真实部署各走 `deploymentconfig.LoadProject` + `applyProjectConfig` +
  `boardBindingFor`/`boardConfigFromBinding`：SQLite core + PG board 从 bound mount 推导
  schema/DSN、board 表落在 PG schema、core mount 不建 board 文件；PG core + SQLite board
  建并迁移 core schema、board 落在派生文件、PG schema 无 board 表；两者都验证 binding 与
  已写入的行在重启后仍在；未绑定的 PG mount 不被打开（无 schema、health unchecked）。
  测试需要 `KEEL_TEST_DSN`，缺省时 skip。同引擎双 mount 另见
  `cmd/keel/serve_dual_mount_test.go`。
- [x] 6.4 失败语义：bound mount 不可达 → 启动失败；未绑定不可达 → 只影响 status；
  namespace 冲突/缺 ledger → fail closed；旧 board/superagent 路径 + 可复制 `namespaces`
  覆盖。实现：`manager.RequireEnabledBindings`（enabled scope 解析失败即启动失败，
  disabled 的 stale binding 只 warn）、模块打开命名空间失败即启动失败、`Probe` 把不可达
  标成 `unavailable`（未绑定的 mount 只是 status/degraded 事实，UI 不把它当 readiness
  失败）、`ErrIncompatibleSchema`/namespace ledger 检查、`[storage.mounts.namespaces]`
  覆盖。旧 board/superagent **配置键**在加载层按 key 拒绝并指向 `keel storage bind`（不存在
  “检测旧文件路径并提示”的启动 warning，文档已按实际行为改写：不指向的旧文件留原地，
  新 mount 打开自己派生的 namespace）。
- [x] 6.5 数据备份/恢复演练：control+tenants+board+superagent 备份，新二进制启动前验证
  restore；写 `docs/STORAGE-MOUNTS.md` 映射表。实现：`reset-core` 的
  `VACUUM INTO`/`manifest.json` 备份与 `reset_test.go` 的重开校验；映射表见
  `docs/STORAGE-MOUNTS.md` 的「旧数据怎么接」与「备份与恢复」。

## 7. CLI 与 API

- [x] 7.1 `keel storage engines|mounts|status|test|bind|bindings`；`--project/--config`；JSON；
  退出码；临时 SQLite 集成测试；`reset-core` 见 7.6。
- [x] 7.2 `/v1/storage/engines|mounts|mounts/{name}|probe|bindings`；super-admin；审计。
  `GET /v1/storage/events`（SSE）已落地：首帧 snapshot，probe/binding 变化推送，
  `storage.events` 能力位，未接线 503。
- [x] 7.3 脱敏测试：响应不含 DSN/密码；只含 `dsn_env` 名、SQLite 路径、PG schema 投影；
  错误文本不泄露 secret。
- [x] 7.4 binding revision 冲突、core 写入拒绝、restart_required；SSE 事件测试已随 8.4 后端落地
  （`GET /v1/storage/events` + manager 广播）。
- [x] 7.5 `/v1/capabilities` storage 能力位（未接线时 false）；`/v1/ready` 聚合归 10.3。
- [x] 7.6 `keel storage reset-core`：备份 control/tenants/board/superagent、重建 anchor 与
  身份矩阵。实现：`storagemount.ResetCore` + CLI；每个 SQLite 库用只读连接 `VACUUM INTO`
  一致性快照（`manifest.json` 记录方式），先备份后写；新 `deployment_id` 与
  `core_mount`/`core_identity` 对齐当前配置（同一事务 + `reset_identity` 审计）；bindings 与
  revision 保留；PG core 拒绝（外部 `pg_dump` + 新 DSN）；无 `--yes` 只打印计划退出 2。

## 8. Settings › Storage UI

- [x] 8.1 `SettingsSection` 新增 `storage`（config 组，Database 图标）；en/zh-CN locale；
  导航/深链。已落地：`web/src/screens/settings.tsx` 的 section 表 + `database` 图标，
  `web/locales/{en,zh-CN}.json` 的 `settings.section.storage`；路由只有 `/settings`，
  具体 section 记在设备存储（`chooseSection`），不是 URL 深链。
- [x] 8.2 页面：core 状态卡、engines、mounts/健康/使用方、bindings 矩阵（core 锁定）、
  TOML 新增片段复制、重启横幅、rebind 空目标警告。已落地：
  `web/src/screens/settings-storage.tsx` + `web/src/data/storage-admin.ts`（只读投影、
  追加式 TOML 片段、`restart_required` 横幅、无数据搬迁警告）。
- [x] 8.3 五态：loading/empty/error/permission/success；shadcn + lucide + solid-glass；
  不手写仿制。已落地：五个分支都有独立 testID（`settings-storage-loading`/
  `-mounts-empty`/`-error`/permission 只读态/成功态），组件来自 kit（Alert/Card/Empty/
  Badge/Button），图标走 lucide 名。
- [x] 8.4 SSE 接线（后端）：`GET /v1/storage/events` 已落地（首帧 snapshot、probe/binding
  事件、15s 心跳、`storage.events` 能力位、未接线 503）；`cmd/keel/storage_seam.go` 把
  manager 广播接到 API seam，`internal/harnessapi/storage_events_test.go` 固定传输契约。
- [x] 8.6 前端 SSE 接入：`f3a212ea`（合入 feat/storage-ui 为 `15275a40`）落地
  `KeelHttp.storageStream()`（fetch stream、只解析命名帧、跳过 `: ping`、截断帧丢弃、
  401/403 与 503 `storage_events_unavailable` 立即停止、1s/2s/4s/8s 有界重连阶梯）、
  snapshot 填充投影与事件失效重读、离开 section/后台即关闭订阅；`storage-refresh.ts`
  在 `storage.events` 开启且 section 可见时优先 SSE，轮询仅作回退；`settings-storage.tsx`
  的 实时/轮询 badge 如实标注通道。证据：`web/src/data/storage-events.test.ts` 9 条数据层
  用例、`settings-storage-live.test.tsx` 3 条 TUI 用例 + live harness，以及对
  `origin/feat/storage-mounts` 后端的真机验证（binding 变更约 1.2s 内到达页面）。
- [ ] 8.5 Playwright E2E：SQLite 首启 → 看到 local → 改绑 board 到第二 SQLite mount →
  重启 → 验证 board 文件 → 改回；每步截图 + HTML 报告；UNCOVERED=0。

## 9. 文档、规格与发布候选

- [x] 9.1 新增 `docs/STORAGE-MOUNTS.md`：模型、配置、CLI/API、命名空间、旧数据映射、
  备份/恢复、故障排查、`cmd/runtime` 边界。
- [x] 9.2 重写 `docs/SQLITE.md`（默认引擎、布局、能力矩阵、性能、备份）；
  `docs/HARNESS.md`、`docs/ARCHITECTURE.md`、`docs/RELEASE.md`、`README.md`。
- [x] 9.3 站点 `site/docs/**` 下载页/运维页改单 `keel`；删除 full/lite/PG 文案。
  历史发布说明里保留旧变体名（v0.9.2 及更早页面），不是当前行为描述。
- [ ] 9.4 OpenSpec：`distribution`、`ops-runtime`、`lite-profile`、`tenancy-quotas` 等
  delta 已补；归档前 `rg` 扫描 `openspec/specs` 无 `keel db`/`keel-full`/`keel-lite`/
  PG runtime/`[storage] backend`；`openspec validate keel-storage-mounts --strict`。
  现状：delta 已补，本次 `openspec validate keel-storage-mounts --strict` 为 valid；
  归档前的全量 `rg` 与归档动作仍未执行，故保持未勾。
- [ ] 9.5 版本号/体积门/发布说明；`keel storage reset-core` 文档；不擅自发布，Owner
  批准后走 CI。

## 10. 总验证

- [x] 10.1 `go build ./...`、`go vet ./...`、`go test ./...`。本 worktree 实测
  `go build ./...` 与 `go vet ./...` 均为绿；完整 `go test ./...` 由 CI 的
  `go test -race -p 1 -timeout 30m ./...` 承担（本切片未在本地重跑全套）。
- [x] 10.2 `go test -race ./internal/storagemount/... ./internal/storageregistry/...`；
  `GOOS=windows GOARCH=amd64 go build ./cmd/keel`；linux/arm64 同。实测（本 worktree,
  2026-12-06）：race 两包均 ok（6.2s / 2.2s）；windows/amd64 与 linux/arm64 的
  `go build ./cmd/keel` 均成功。darwin/arm64 由本机 `go build ./...` 覆盖；发布矩阵的
  其余组合仍以 CI 为准（10.4）。
- [ ] 10.3 双 mount 集成 + 重启/断线/失败/disabled 模块路径；`/v1/ready` 聚合。
  已具备：`cmd/keel/serve_dual_mount_test.go`（同引擎双 mount、重启同一文件、disabled
  不建文件、未声明 mount 启动失败、namespace 自有 ledger）、
  `cmd/keel/serve_cross_engine_test.go`（6.3 的跨引擎两组合 + 未绑定 PG 不打开）与
  `cmd/keel/serve_mount_test.go`（Manager 路径 `/v1/ready` 200）。仍未收口的是端到端
  断线/失败演练与 `/v1/ready` 在多 mount 部署下的聚合口径，因此保持未勾。
- [ ] 10.4 E2E 截图报告 + 性能报告 + 体积报告；macOS 真机验收；Windows CI，真机按 #8。
- [ ] 10.5 全仓 `rg`：无旧配置示例/旧变体/旧 `keel db`；旧键错误信息正确；数据映射表
  可复制执行。

# Tasks: keel-storage-mounts

> 破坏性变更。每个切片单独 PR、CI 绿门后合并；未完成项必须写明原因。
> 所有命令在 `keel-worktrees/storage-mounts` 下执行。

## 1. 引擎与挂载骨架

- [ ] 1.1 新增 `internal/storageengine`：`Kind`、`Descriptor`、`Capabilities`、`MountSpec`、
  `Engine`、`Registry`、`Builtins()`；单测覆盖 sqlite/postgres 描述符与未知引擎拒绝。
  验证：`go test ./internal/storageengine/...`
- [ ] 1.2 新增 `internal/storagemount` 的 layout 计算：SQLite control/tenants/board/
  superagent/plugins 路径、PG schema 派生、`namespaces` 覆盖与冲突检测；单测覆盖默认与覆盖。
- [ ] 1.3 新增 mount 配置校验：名字正则、唯一性、engine 互斥、core_mount 引用、profile/
  SQLite 单进程约束；单测覆盖重复名、混用键、缺失 core。
- [ ] 1.4 `internal/deploymentconfig` 新增 `StorageConfig{CoreMount, Mounts[]}` 与严格解码；
  删除旧 `StorageConfig` 字段；旧键报错含新示例。验证：`go test ./internal/deploymentconfig/...`
- [ ] 1.5 `store.Config` 增加 `MountName`；`store.Open` 仍接受显式 `Backend`；SQLite 引擎
  构造 `store.Config` 并打开 core 命名空间。验证：单 SQLite mount 的 store 打开/迁移测试。

## 2. 注册表与绑定

- [ ] 2.1 core schema（PG `schema.sql` + SQLite control schema）新增
  `storage_bindings`、`storage_meta`、`storage_audit`；迁移版本递增；旧 schema 拒绝测试。
- [ ] 2.2 新增 `internal/storageregistry`：基于 core `ControlDB()` 的 CRUD、revision CAS、
  `core_identity` 计算/校验、审计写入；方言分支覆盖 PG/SQLite。验证：单测 + SQLite 集成。
- [ ] 2.3 首启播种：无 binding 时四 scope → core_mount；已有 registry 时读取；core_mount/
  identity 不一致时报 typed error。验证：临时 SQLite 目录两次打开、改 core path 拒绝。
- [ ] 2.4 绑定校验：引用不存在的 mount、被移除的 mount 仍绑定、core 写入拒绝、并发 revision
  冲突。验证：表驱动单测。

## 3. Manager 与 serve 集成

- [ ] 3.1 `storagemount.Manager`：按 binding 打开 core/board/superagent/plugins 命名空间，
  缓存句柄、健康状态、Close；未绑定 mount 不打开。验证：manager 单测 + 双 mount 集成。
- [ ] 3.2 `cmd/keel/serve.go` 用 Manager 替换单次 `store.Open`；core 仍驱动 kernel/placement
  分支；board/superagent 通过 layout 打开；启动失败信息含 mount/namespace。
- [ ] 3.3 `cmd/keel/admin.go`、`doctor.go`、`daemon.go` 适配 manager/新配置；daemon 存储身份
  冲突检查改为 `(engine, location, namespace)`；`keel admin` 不再回退 `KEEL_DSN`/自动 dev PG。
- [ ] 3.4 `keel start` 首次生成 `$KEEL_HOME/config.toml`（`local` SQLite mount +
  `core_mount="local"`），删除 `--dsn`/`--no-auto-db`；`keel install` 仍能安装桌面 App。
- [ ] 3.5 旧配置/旧 CLI 的拒绝测试：`[storage] backend`、`[modules.board] sqlite_path`、
  `keel db`、`keel start --dsn` 均失败且错误可读。

## 4. 移除内嵌 PG 与发布变体

- [ ] 4.1 删除 `cmd/keel/pgassets/**`、`pg_embedded.go`/stub、`runtime_variant_full.go`、
  `pgRuntimeVersion`、`ensurePGRuntime`/`pgSignature`/`downloadPGRuntime*`、
  `cmd/keel/db.go` 及测试、`scripts/package-self-contained.sh`。
- [ ] 4.2 删除 `keel_thin`/`keel_pg_embedded`/`keel_lite` 标签与 `runtime_variant_*` 分支；
  `assetStem()` 恒为 `keel`；`hasInstallableAssets()` 只要求内嵌 web；`ensureRuntime` 只处理
  web/native client/icon。
- [ ] 4.3 `.github/workflows/release.yml` 改为单 `keel` 构建；删除 PG Maven 下载、full/lite
  构建、PG 体积门与 PG 版本 sed；单一体积门按实测设置；Windows PE icon 只处理 `keel.exe`。
- [ ] 4.4 `keel update`/`selfupdate` 只查 `keel` 资产；旧 full/lite 安装给出明确“需重装”错误，
  不做兼容映射。
- [ ] 4.5 全平台构建验证：`GOOS=darwin/linux/windows GOARCH=amd64/arm64 go build ./cmd/keel`；
  `rg` 检查代码中不再有 `keel-full`/`keel-lite`/`keel_pg_embedded`/`pgassets` 引用。

## 5. 数据域绑定

- [ ] 5.1 `internal/boardintegration/storage.go`、`cmd/keel/board_project.go` 改为 layout 驱动；
  board 的 backend/dsn/sqlite_path 从 config 删除。
- [ ] 5.2 `cmd/keel/superagent_project.go`、`internal/pluginstorage` 改为 layout 驱动；
  plugins 命名空间落在 bound mount。
- [ ] 5.3 双引擎集成：core SQLite + board PostgreSQL、core PostgreSQL + board SQLite；
  绑定重启后数据落对应 namespace；未绑定 mount 不打开。
- [ ] 5.4 失败语义：bound mount 不可达 → 启动失败；未绑定 mount 不可达 → degraded；
  namespace 冲突/缺 ledger → fail closed。

## 6. CLI 与 API

- [ ] 6.1 `keel storage engines|mounts|status|test|bind|bindings` 命令与 `--project/--config`
  解析；JSON 输出；退出码；单测 + 临时 SQLite 集成。
- [ ] 6.2 `/v1/storage/engines`、`/v1/storage/mounts`、`/v1/storage/mounts/{name}`、
  `/v1/storage/mounts/{name}/probe`、`/v1/storage/bindings` GET/PUT、
  `/v1/storage/events` SSE；super-admin 与 `storage.manage` 能力门；审计。
- [ ] 6.3 脱敏测试：响应不含 DSN/密码；只含 `dsn_env` 名、SQLite 路径、PG host/database
  投影；错误文本也不泄露 secret。
- [ ] 6.4 binding revision 冲突、core 写入拒绝、restart_required、SSE 事件测试。
- [ ] 6.5 `/v1/capabilities` 增加 storage 能力位；`/v1/ready` 聚合 core + bound namespaces。

## 7. SQLite 标准化与性能

- [ ] 7.1 移除 `sqlite`/`keel_board_sqlite`/`keel_lite` 构建标签；SQLite 始终编译；
  `go test ./...` 默认构建覆盖 SQLite。
- [ ] 7.2 实现 transcript search/export（FTS5 或索引化 LIKE），补测试与能力表状态。
- [ ] 7.3 实现 command invocation 状态机与 `commands.execute` 接线；补测试。
- [ ] 7.4 实现 trigger catch-up cursor、subagent-link/external-session projection、
  supervisor event-JSON counters、checkpoint pruning、`AddRefTx`（SAVEPOINT）。
- [ ] 7.5 更新 `SQLiteSurfaceDecisions`：默认桌面流程无 `accepted-501`；保留 not-applicable
  并给理由；conformance 测试通过。
- [ ] 7.6 基准：事件 append（单条/批量、1/8 租户）、1k 事件会话加载、checkpoint、任务列表、
  blob chunk、WAL 压力；记录基线到 `docs/SQLITE.md`。
- [ ] 7.7 调优：每租户 1 writer + N reader、writer 预编译缓存、cache/mmap/temp_store/
  autocheckpoint、批量提交；基准对比达标。
- [ ] 7.8 驱动闸门：`ncruces/go-sqlite3` 在独立分支做同适配器基准；只有完整 conformance +
  p95 ≥25% 才切换；`liustack` 明确拒绝并记录理由。

## 8. Settings › Storage UI

- [ ] 8.1 `SettingsSection` 新增 `storage`（config 组，Database 图标）；en/zh-CN locale；
  导航与深链可用。
- [ ] 8.2 页面：core 状态卡、engines 列表、mounts 列表/健康/使用方、bindings 矩阵、
  TOML 新增片段复制、重启横幅。
- [ ] 8.3 五态：loading/empty/error/permission/success；shadcn + lucide + solid-glass；
  不手写仿制组件。
- [ ] 8.4 SSE 接线：mount 健康/binding 变化实时更新；断线重连；无手动刷新。
- [ ] 8.5 Playwright E2E：本地 SQLite 首启 → 看到 local → 改绑 board 到第二 SQLite mount →
  重启 → 验证 board 文件 → 改回；每步截图 + HTML 报告；UNCOVERED=0。

## 9. 文档、规格与发布候选

- [ ] 9.1 新增 `docs/STORAGE-MOUNTS.md`（模型、配置、CLI/API、命名空间、故障排查）。
- [ ] 9.2 重写 `docs/SQLITE.md`（默认引擎、布局、能力矩阵、性能、备份）；
  `docs/HARNESS.md`、`docs/ARCHITECTURE.md`、`docs/RELEASE.md`、`README.md`。
- [ ] 9.3 站点 `site/docs/**` 下载页/运维页改为单 `keel`，删除 full/lite/PG 文案。
- [ ] 9.4 OpenSpec：新增 `storage-mounts`；更新 `deployment-config`、`storage-dialects`、
  `release-distribution`、`runtime-packaging`、`tenancy-quotas`；`lite-profile` 标注
  superseded/合并计划。
- [ ] 9.5 版本号/体积门/发布说明；`openspec validate keel-storage-mounts --strict`；
  不擅自发布，Owner 批准后走 CI。

## 10. 总验证

- [ ] 10.1 `go test ./...`、`go test -race ./internal/storagemount/... ./internal/storageregistry/...`
- [ ] 10.2 `go vet ./...`；`GOOS=windows GOARCH=amd64 go build ./cmd/keel`；
  `GOOS=linux GOARCH=arm64 go build ./cmd/keel`。
- [ ] 10.3 双 mount 集成（SQLite core + 外部 PG board）与重启/断线/失败路径。
- [ ] 10.4 E2E 截图报告 + 性能报告 + 体积报告；macOS 真机验收；Windows CI，真机验收按 #8。
- [ ] 10.5 全仓 `rg`：无旧配置示例/旧变体引用/旧 `keel db`；`keel serve` 旧键错误信息正确。

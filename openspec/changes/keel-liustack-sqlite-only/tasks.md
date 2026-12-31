# Tasks: keel-liustack-sqlite-only

> Issue #749。只有实际跑过的才勾选；每项给出验收命令。基线 `main` @ `866e182e3`（v0.40.0 合并后 rebase）。

## 1. PostgreSQL 删除（源码/配置/依赖）

- [x] 1.1 `internal/storageengine/postgres.go`、`internal/storagemount/postgres_core.go` 删除；
  `Builtins()` 只登记 SQLite；`ValidateMounts` 对 `engine="postgres"` 返回 `ErrUnknownEngine`
  （supported engines: sqlite）；`storageengine/engine_test.go` 覆盖。
- [x] 1.2 `deploymentconfig`：删除 `ErrPostgresCoreMount`；`removedPostgresMountKey` 按 key 拒绝
  `dsn_env`/`schema`/`profile`/`max_conns`/`disable_rls`；`load_test.go` 断言 typed 错误与
  `sqlite` 提示。验收：`go test ./internal/deploymentconfig -count=1`。
- [x] 1.3 `internal/store`：删除 `pgadapter/`、`pgx_escape.go`、`pool_seam.go`、`rls.go`、
  `schema.sql` 与 `//go:embed schema.sql`；`resolveBackend` 拒绝 `postgres://`（typed
  `ErrBackendUnsupported`）。验收：`go test ./internal/store -run 'TestResolveBackend|TestOpen' -count=1`。
- [x] 1.4 `internal/kernel`：删除 `pg.go`/`external_pg.go`/`pg_bounded.go`/`pg_drafts.go`/
  `pg_range.go`；新增 `sqlite_lease_errors.go`；`NewSQLite` 唯一构造器。验收：`go test ./internal/kernel -count=1`。
- [x] 1.5 `internal/placement`：删除 `pg.go`/`pg_run_adapter.go`；新增 `sqlite_errors.go`。
  验收：`go test ./internal/placement/... -count=1`。
- [x] 1.6 `internal/tasklog`、`internal/mcp/oauth`、`internal/approval`、`internal/notify` 改为
  SQLite-only（`projection_sqlite.go`、`oauth/store.go`、`approval/store.go`、`notify.SQLiteStore`）。
  验收：`go test ./internal/tasklog ./internal/mcp/oauth ./internal/approval ./internal/notify -count=1`。
- [x] 1.7 `internal/handoff/registry_db.go` 重写 SQLite-only；删除 `internal/handoff/schema/`、
  `internal/kernel/schema/*.sql`；`storageregistry` 只保留 `DialectSQLite`。
  验收：`go test ./internal/handoff ./internal/storageregistry -count=1`。
- [x] 1.8 `internal/pluginstorage/postgres.go`、`internal/pluginstore/storeadapter/store_test.go`(PG)、
  `internal/boardintegration` 的 PG store/RLS、`internal/browserport`/`internal/fileplugin` PG 分支
  删除；SQLite namespace 路径保留。验收：`go test ./internal/pluginstorage/... ./internal/pluginstore/... ./internal/boardintegration ./internal/fileplugin -count=1`。
- [x] 1.9 `internal/harnessapi/session_query_pg.go`/`sessions_pg.go` 删除/改名；
  `session_query_sqlite_seam.go`、`sessions_lister.go`（`SQLiteSessionLister`）补齐。
  验收：`go test ./internal/harnessapi -count=1`。
- [x] 1.10 `cmd/keel`/`cmd/runtime`/`cmd/r1diff`/`cmd/keel/doctor_storage.go` 清除 PG/DSN 分支；
  `openRuntimeStore` 拒绝 `postgres://`。验收：`go build ./cmd/...`、`go test ./cmd/keel -count=1`。
- [x] 1.11 `go.mod`/`go.sum` 删除 `jackc/pgx/v5` 等；`keel-board` 升 `v0.3.0`。
  验收：`go list -m all | grep -E 'pgx|puddle'` 为空；`git grep -l pgx -- cmd internal | grep -v _test` 为空
  （证据 `evidence/no-pg-grep.txt`）。

## 2. 测试迁移（无 DSN 门）

- [x] 2.1 删除全部 `*_pg_test.go`/PG-only 测试与 `-tags pgtest`；`ready_probe_pgtest_test.go` 删除。
- [x] 2.2 `internal/httpapi`、`internal/servicehost`、`internal/usage`、`internal/spillblob` 新增/改用
  每测试临时 SQLite store helper（`sqlite_test_store_test.go`）；`cmd/keel` 原 DSN 测试改用
  `openCollabTestStore`。验收：`go test ./internal/httpapi ./internal/servicehost ./internal/usage ./internal/spillblob ./cmd/keel -count=1`。
- [x] 2.3 清理 `KEEL_TEST_DSN` 在 `internal/`、`cmd/` 内的所有读取与注释（保留拒绝/负控用例
  中的字符串）。验收：`git grep -n 'os.Getenv("KEEL_TEST_DSN")' -- internal cmd` 为空。

## 3. 架构门禁与规格

- [x] 3.1 `internal/architecture/kernel_sqlite_only_test.go` 重写：全量 import 扫描（禁止
  pgx/puddle，含测试文件）、生产源码禁止 PG 符号、删除文件禁止复现、`Builtins()` 只 sqlite、
  `engine="postgres"` 拒绝、`serve.go`/`runtime/main.go` 必须构造 `NewSQLite`。验收：
  `go test ./internal/architecture -count=1`。
- [x] 3.2 OpenSpec delta（`specs/**/spec.md`）覆盖 storage-dialects/storage-mounts/storage-sqlite/
  deployment-config/ci/ops-runtime/identity-access/distribution/release-distribution/lite-profile/
  runtime-packaging/approval/collaboration-superagent/bot-media-models/blob-lifecycle/harness-core/
  plugin-storage/account-api-keys/agent-board-sync/agent-board/plugin-split；`openspec validate
  keel-liustack-sqlite-only --strict` 0 error（警告仅「requirement text >500 字」与既有 spec 同风格）。

## 4. liustack/sqlite 高级特性

- [x] 4.1 identity SSE 改用 `cdc.Watch` + `queue.Follow`（`tenant_watch.go` 重写、`identity_bus.go`
  注释对齐、`watchTenantCDC` 抽象 `cdcTableSpec`）；删除 `sqliteadapter/watch.go`（`WatchDataVersion`）。
- [x] 4.2 跨进程唤醒测试：`internal/store` `TestSQLiteCrossStoreIdentityWakeup` /
  `TestSQLiteCrossStoreSessionEventWakeup`；`cmd/keel` `TestEntityRealtimeCrossProcessSSE`；回滚
  不唤醒（`identity_bus_test.go`）。验收：`go test ./internal/store -run 'CrossStore' -count=1`、
  `go test ./cmd/keel -run 'TestEntityRealtimeCrossProcessSSE' -count=1`。
- [x] 4.3 评估表（`design.md` §2）：jobqueue vs `queue`（后续）、`replica` R2（后续）、`event_bus`
  （保留进程内 fanout）、query cache/group commit（保持驱动默认）、stats/sql-stats（可选后续）。
- [x] 4.4 孤儿 cdc watch 清理保留（`cdc_orphan.go`）；identity watcher 与 session watcher 各自
  触发集合与计数，互不 `Unwatch` 对方。

## 5. 文档 / UI / CI / 脚本 / 引用

- [x] 5.1 `README.md`、`NOTICE`、`Dockerfile`、`docker-compose.yml`、`docs/*.md`（SQLITE、
  STORAGE-MOUNTS、ARCHITECTURE、RUNBOOK、BACKPRESSURE、BLOB-LIFECYCLE、HARNESS、HOST、KERNEL、
  LOADOUT、MCP-APPS、PI-CONFORMANCE、PI-PARITY、PLUGINS、RELEASE、UPSTREAM、GBASH-CONTRACT、
  REAL-MODEL-E2E）改 SQLite-only；历史 release notes 保留。
- [x] 5.2 `site/docs/**` EN+ZH 全部清除 PG mount/RLS/pgx/schema.sql 等说法，重指向现存 SQLite
  源行；`node site/scripts/check-citations.mjs --update` 后 `CITATIONS OK (1660)`。
- [x] 5.3 UI：`web/src/data/storage-admin.ts`、`web/src/weights/settings/storage-panel.tsx` 及 TUI/harness/数据测试只显示
  `liustack/SQLite (embedded)`；`scripts/keel-storage-e2e/e2e.mjs` 断言无 PostgreSQL；i18n baseline
  最小变更（删 2 条 storage-admin、替换 1 条 storage-panel 文案）。验收：`cd web && nsh check`、
  `nsh test --target tui` 定向用例（见 `evidence/gates.txt`）。
- [x] 5.4 `.github/workflows/{ci,chaos,conformance,release}.yml` 删除 PostgreSQL service/缓存/
  `pg_isready`/`KEEL_TEST_DSN`/`pgtest`/`KEEL_PG_CTR`；YAML 解析通过。
- [x] 5.5 `scripts/lib/temp-pg.sh` 删除；`keel-project-config.{sh,mjs}`、`keel-serve-compat.sh`、
  `keel-config-smoke.sh`、`acceptance-all.sh`、`conformance.sh`、`board-phase2-gates.sh`、
  `keel-board-phase1-gate.sh`、`keel-notify-e2e/`、`layerfs-evidence.sh`、`acceptance-g5.sh`、
  e2e run.sh 的 PG/DSN 清理；`bash -n` 全通过、`keel-config-smoke.sh` 实跑通过（见证据）。

## 6. 最终门禁与证据

- [x] 6.1 `gofmt -l .` 零输出；`go vet ./...`；`go build ./...`；`CGO_ENABLED=0 go build ./cmd/keel`。
- [x] 6.2 定向 `go test -count=1`：storageengine、storagemount、deploymentconfig、store、
  harnessapi、architecture、cmd/keel、kernel、placement、handoff、tasklog、notify、approval、
  storageregistry；小包 `-race`。
- [x] 6.3 Node/TUI：`cd web && nsh check`、定向 `nsh test --target tui`、`ui-composition-lint`、
  `ui-doctrine-lint`、kit lints、`ui-alignment`、`table-columns`、`i18n-lint`、
  `gen-weight-registry --check`、`gen-weight-renderers --check`、`pages-coverage --check`、
  `site/scripts/check-citations.mjs`、`git diff --check`。
- [x] 6.4 证据落盘 `evidence/`：`no-pg-grep.txt`、`gates.txt`、`ui-storage.txt`、`openspec-validate.txt`。
- [x] 6.5 提交（trailer）并推送分支；PR #757（`Refs #749`，注明取代 #679、关联 #744 与
  keel-board v0.3.0 PR #4）；不 merge。
- [x] 6.6 PR #757 `kit` 失败（wasm-bindgen runtime 0.2.132 vs CLI pin 0.2.131，外部漂移）：pin
  升到 0.2.132 已拆成独立 PR #758（`ci.yml` web-extras+kit、`release.yml`、缓存键
  `wasm-bindgen-0.2.132-v1`、`nsh-web-tests-*-ps3-*`→`-ps4-*`、文本 pin docs/WEBUI.md/
  web/README.md/scripts/package-web.sh/board-phase2-gates.sh/motion-batch1-evidence.mjs），
  合入 main 为 `093da1036`；本分支不再含 pin 改动，只留根因记录 `evidence/wasm-bindgen-pin.txt`。
- [x] 6.7 PR #755（v0.40.0）与 #758 合入后 rebase 到 `origin/main` `866e182e3`：基线引用
  `839fc5feb`→`866e182e3`；pin 证据/tasks 6.6 改述为经 #758/`093da1036` 合入；在 rebase 后的树
  重跑门禁并追加到 `evidence/gates.txt`（含 full sweep 127 ok / 0 fail、pin 与 main 零 diff、
  `cmd/keel/main.go` 仅两处 PG 字段删除且 `var version = "0.40.0"` 未动、`docs/releases` 零 diff）；
  `--force-with-lease` 推送，PR #757 未 merge。

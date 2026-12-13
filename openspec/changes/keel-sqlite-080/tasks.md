# Tasks: keel-sqlite-080

> 验收命令见每项；只有实际跑过的才勾选。基线：`main` @ `4362a68c`。父 issue：#244。

## 1. OpenSpec

- [ ] 1.1 `openspec/changes/keel-sqlite-080/`：proposal + tasks +
  `storage-sqlite` delta（驱动版本钉、无格式/迁移变化、WAL governor 不变量）。
- [ ] 1.2 `pnpm exec openspec validate keel-sqlite-080 --strict`。

## 2. 依赖

- [ ] 2.1 `go.mod`：`github.com/liustack/sqlite v0.8.0`；`go mod tidy`。
- [ ] 2.2 `go list -m all | grep -i liustack` 显示 v0.8.0；`go.sum` 只新增
  v0.8.0 两行，无无关 churn。
- [ ] 2.3 `github.com/jixoai/keel-board v0.2.1` 仍解析，MVS 选 v0.8.0；
  `go build ./...` 通过。

## 3. 活引用对齐

- [ ] 3.1 `NOTICE`：v0.6.1 → v0.8.0。
- [ ] 3.2 `docs/SQLITE.md`：Engine 段版本与行为说明。
- [ ] 3.3 `internal/store/sqlite_placeholder_parity_test.go`：版本注释。
- [ ] 3.4 归档 change、release notes、历史记录未改。

## 4. 验证

- [ ] 4.1 `go build ./...`；`CGO_ENABLED=0 go build -o /tmp/keel-080 ./cmd/keel`。
- [ ] 4.2 `go test ./internal/store/... ./internal/store/sqliteadapter/... ./internal/pluginstorage ./internal/storagemount ./internal/architecture ./internal/storageregistry -count=1`。
- [ ] 4.3 `go test ./internal/store/sqliteadapter -run 'TestWAL|TestSyncFailure' -count=1`。
- [ ] 4.4 `go test ./internal/store -run 'TestSQLiteWALimitConfigReachesEveryFile|TestSQLiteCrossStore|TestSQLiteIdentityAndSession|TestSQLiteTenantWatch' -count=1`。
- [ ] 4.5 `go test ./cmd/keel -run TestEntityRealtimeCrossProcessSSE -count=1`。
- [ ] 4.6 `go test ./internal/httpapi ./internal/harnessapi -count=1`。
- [ ] 4.7 `go test -race -p 1 ./internal/store ./internal/store/sqliteadapter -count=1`。

## 5. 老库复验

- [ ] 5.1 `/tmp` 下用 v0.6.1 建 v24 库并写行、关闭。
- [ ] 5.2 同一文件用 v0.8.0 重开：`CheckReady`、读旧行、写新行、
  `PRAGMA integrity_check`；保留完整命令与输出 transcript。
- [ ] 5.3 未触碰任何真实用户 DB。

## 6. 交付

- [ ] 6.1 提交（`🤖jixoai/keel@quarry49⌨️` 后缀），推送
  `task/keel-sqlite-080`，开 PR 到 `main`；不合 PR、不打 tag、不发布。
- [ ] 6.2 PR body 写明 API 一致性证据、v24 probe transcript 摘要、测试清单
  与计数，并显式声明 `cdc` 采纳延后（链接 #244）。
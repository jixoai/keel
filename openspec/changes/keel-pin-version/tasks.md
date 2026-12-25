# Tasks: keel-pin-version

> 修 `keel-work-ia` 复核遗留的 A6（pin 版本 ABA）。change 只动 store + schema，不动 HTTP/CLI/web。

## 1. Schema

- [ ] 1.1 PG `internal/store/schema.sql`：`pin_sort_state(tenant_id, owner_account_id, version, updated_at)`，
      `PRIMARY KEY (tenant_id, owner_account_id)`；`CREATE TABLE IF NOT EXISTS`。
- [ ] 1.2 SQLite `internal/store/sqliteadapter/schema.go`：同字段（TEXT UUID / INTEGER），v23 → v24 迁移。
- [ ] 1.3 `internal/store/rls.go`：`pin_sort_state` 加入 `rlsTenantTables`。

## 2. Store

- [ ] 2.1 `issuePinVersion(ctx, db, tenant, owner) (int64, error)`：在 owner advisory lock 内读取
      `pin_sort_state.version`；无行时以 `MAX(session_pins.sort_version)`（可能为 NULL → 0）为种子；
      返回 `seed + 1` 并写回 `pin_sort_state`。
- [ ] 2.2 `PinSession` / `UnpinSession` / `ReorderSessionPins` 改用 `issuePinVersion` 取版本，
      不再用 `pinVersion`（`MAX(sort_version)`）作为权威。
- [ ] 2.3 保留把版本写到每行 `session_pins.sort_version`（审计可读），但权威是 `pin_sort_state`。
- [ ] 2.4 `ReorderSessionPins` 的 `expectedVersion` 比较改为对比 `pin_sort_state.version`。

## 3. Tests

- [ ] 3.1 SQLite：pin 两条 → unpin 全部 → 重新 pin 两条，断言第二个 pin 的 `sortVersion` 大于清空前最大值；
      用旧版本 reorder 断言 `409`。
- [ ] 3.2 SQLite：老库升级（表无 `pin_sort_state` 行、`session_pins` 有行）时首个 mutation 的版本高于磁盘最大值。
- [ ] 3.3 PG parity（`KEEL_TEST_DSN`）：同一场景，断言 PG 与 SQLite 行为一致。
- [ ] 3.4 负向对照：把 `issuePinVersion` 换回 `MAX(sort_version)` 推导，3.1 必须 FAIL。

## 4. Gates

- [ ] 4.1 `go build ./...`、`go vet ./...`、`go test ./internal/store/`
- [ ] 4.2 `node site/scripts/check-citations.mjs`（新代码会移动被引用行；先重指向再 `--update`）
- [ ] 4.3 `pnpm exec openspec validate keel-pin-version --strict` exit 0
- [ ] 4.4 独立复核（A 轴）后再合并；禁 merge commit。

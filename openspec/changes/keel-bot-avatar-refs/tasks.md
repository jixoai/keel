# Tasks: keel-bot-avatar-refs

> Issue: jixoai/keel#139 · 基线 `origin/main` @ `75216b2b`

## 1. 现状核对（origin/main）

- [x] 1.1 确认事件驱动 `blob_refs`/`ref_count` 不覆盖 `bots.avatar` / `projects.logo`；
      #336 的 `syncIdentityBlob` 只有 `expires_at` retain/release + 文档扫描，没有显式
      资源引用参与 sweeper 候选判定。
- [x] 1.2 确认 #415 `DeleteBot` 调用 `syncIdentityBlob` 释放头像；#136/#415 头像写面
      与拒绝语义保持兼容。

## 2. 实现

- [x] 2.1 Schema：PG `schema.sql` 新增 `resource_blobs`（主键、`blob_id` FK、索引、
      backfill）；SQLite `tenantSchemaV30` 建表/索引/backfill；`rlsTenantTables`、
      `requiredTables` 登记。
- [x] 2.2 `identity_blob_lifecycle.go`：`syncIdentityResourceBlob` 同事务 upsert/删除
      `resource_blobs`；release 同时检查 `resource_blobs` 与文档扫描；PG 锁排序；首次
      attach/create 或替换的新 blob 消失（影响 0 行）一律回滚 `ErrNoBlob`；保留 legacy
      `syncIdentityBlob` 测试辅助。
- [x] 2.3 全部身份写路径改用 `syncIdentityResourceBlob`：Bot create/update/delete
      （PG/SQLite + grant replacement/owner rebind）与 Project create/update/delete。
- [x] 2.4 `ReleaseExpired`（PG + SQLite 候选与 SQLite 重验）及缩略图回收排除
      `resource_blobs` 引用；PG 缩略图删除前 `FOR UPDATE SKIP LOCKED` 防新增引用被级联删除。

## 3. 测试

- [x] 3.1 `internal/store/resource_blob_lifecycle_sqlite_test.go`：激进 sweep 保活、
      替换/清除/删除释放、共享 blob（project + 两 Bot）直到最后引用、首次 attach/create
      遇到已回收 blob 回滚。
- [x] 3.2 `internal/store/resource_blob_lifecycle_pg_test.go`：PG 生命周期等价 +
      schema.sql backfill + 首次 attach/create（含 CreateBotWithOwner / inline）vs sweep +
      并发替换 vs sweep（两个方向）与 Bot 删除 vs 头像写（两个顺序）。
- [x] 3.3 `internal/store/sqliteadapter/schema_v30_test.go`：v29→v30 升级与回填。
- [x] 3.4 `internal/harnessapi/bot_avatar_resource_blob_sqlite_test.go`：HTTP PATCH
      头像在激进 sweep 下保活、替换后旧 blob 可回收；`bot_avatar_attach_sweep_pg_test.go`
      覆盖 HTTP Bot 首次 attach vs sweep → 409 `blob_not_found`；
      `project_attach_sweep_pg_test.go` 覆盖 Project logo 同一路径 → 409。
- [x] 3.5 `internal/store/blob_thumbnail_resource_pg_test.go`：锁定缩略图中的 attach
      与 sweep 并发，父行回收而缩略图/引用保留。
- [x] 3.6 Mutation 证据：禁用新引用 write/clear 后定向 sweep/clear 测试失败（见 PR 正文）；
      boardintegration `TestBoardBotActorCarriesStoredImageAvatar` 随 fixture blob materialize 保持绿。

## 4. 文档与规格

- [x] 4.1 `openspec/changes/keel-bot-avatar-refs/specs/blob-lifecycle/spec.md` 拆分为
      单行为 requirement；`specs/identity-access/spec.md` 固定 HTTP 写面引用与 409 语义。
- [x] 4.2 `docs/BLOB-LIFECYCLE.md`、`docs/SQLITE.md` 记录选型与迁移；site storage/files
      候选谓词与表清单同步；site/docs 引用行号与 `site/citations.lock.json` 刷新。

## 5. 门禁

- [x] 5.1 SQLite + PG (`KEEL_TEST_DSN`) targeted/full touched packages；回归集包含
      `internal/boardintegration`（fixture 物化真实 blob）。
- [x] 5.2 `go test -race` targeted。
- [x] 5.3 `gofmt`、`go vet`、`go build ./...`。
- [x] 5.4 `openspec validate keel-bot-avatar-refs --strict` on 2.2.0–2.4.1。
- [x] 5.5 `node site/scripts/check-citations.mjs`（CITATIONS OK 1506）。

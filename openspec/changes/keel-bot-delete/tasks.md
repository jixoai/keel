# Tasks: keel-bot-delete

> Issue: jixoai/keel#66（第 3 项）· 基线 `origin/main` @ `9ee112df`

## 1. 现状核对（origin/main）

- [x] 1.1 第 1 项已存在：`botteam.Bot.DefaultReasoning`（`internal/botteam/botteam.go:373`）、
      `PATCH /v1/bots` 写面（`internal/harnessapi/bots.go:513-518,575-576,219-241`）、
      resolver 合并（`internal/servicehost/binding.go:413,511,552,600-607`、
      `internal/agent/binding.go:146-197`）；BFF `scope:'global'` 对应真实写面。
- [x] 1.2 第 2 项已存在：`bots.avatar`（`internal/store/schema.sql:1439-1445`）、
      `botView` 投影（`internal/harnessapi/bots.go:40-41,70-76`）、PATCH/create 接收
      （`internal/harnessapi/bots.go:516-518,578-619`）；`profileView`/`roleView`
      （`internal/harnessapi/roles_profiles.go:27-51`）无独立头像，产品 Profile 映射到
       Keel Bot，头像已覆盖。
- [x] 1.3 第 3 项缺口确认：无 `DELETE /v1/bots/{id}`；`archive` 单向；
      `DeleteProfile` 被 `bots.profile_id` 外键阻塞（`internal/store/accounts.go:573-575`）。

## 2. 实现

- [x] 2.1 `internal/store/bots.go`：`ErrBotOwnsSandboxes` / `ErrBotInTeamRoster` 哨兵；
      `DeleteBot` 事务校验归属 Sandbox、TeamBot roster；删除 relations、Bot 行并释放
      头像 blob；不删 Session/Profile/Role。
- [x] 2.2 `internal/store/sqlite_identity.go` + `identity_sqlite_dispatch.go`：SQLite 等价
      实现与接口接线。
- [x] 2.3 `internal/harnessapi/bots.go` + `identity.go`：`deleteBot` handler、
      `DELETE /v1/bots/{id}` 路由与 `KeyBotManage` 目录声明、409 typed code、审计与失效事件；
      `internal/accessgate/matrix.go` 同步声明 `bot.manage` + `bot` resource 规则。
- [x] 2.4 并发/TOCTOU：`DeleteBot` 锁 Bot 行后读守卫；`sandboxOwnerExists` PG `FOR SHARE`；
      TeamBot roster 写者在事务内锁同名 Bot 并拒绝缺失成员；SQLite 写事务内同样校验。

## 3. 测试

- [x] 3.1 `internal/store/bot_delete_helpers_test.go`：SQLite + PG store 行为（409 原子拒绝、
      级联 relations/keys/project members/sandbox grants、Session 保留、Profile/Role 删解锁、
      avatar 引用释放由 HTTP 用例验证）。
- [x] 3.2 `internal/harnessapi/bots_delete_sqlite_test.go`：HTTP 200 成功级联、409 拒绝、
      avatar blob 过期与回收、Profile/Role HTTP 删除。
- [x] 3.3 `internal/harnessapi/bot_identity_write_sqlite_test.go`：第 1/2 项
      `defaultReasoning`、`avatar` 写读/清除/非法拒绝的 SQLite HTTP 回归。
- [x] 3.4 `internal/harnessapi/bots_delete_gate_sqlite_test.go`：真实 Gate/ServeMux +
      accesswire.Bridge（非 fakeAccess）证明缺失/无关系 Bot 统一 403 `missing_relation`，
      owner 删除 200。
- [x] 3.5 `internal/store/bot_delete_pg_concurrency_test.go`：PG 删除 vs Sandbox owner
      create / roster add 双并发；旧代码 mutation 分别失败，新代码保持无悬空引用。

## 4. 文档与规格

- [x] 4.1 `openspec/changes/keel-bot-delete/specs/identity-access/spec.md`：ADDED 要求。
- [x] 4.2 `docs/HARNESS.md`、`site/docs/core/agentapi.md`、`site/docs/zh/core/agentapi.md`：
      Bot 路由表与硬删除语义。

## 5. 门禁

- [x] 5.1 `go test` touched packages（SQLite + KEEL_TEST_DSN 可用时 PG）。
- [x] 5.2 `go test -race` focused。
- [x] 5.3 `gofmt -l`、`go vet`、`go build ./...`。
- [x] 5.4 `openspec validate keel-bot-delete --strict`。
- [x] 5.5 `node scripts/race-shards.mjs --check`（未新增 Go 包，不手改清单）。
- [x] 5.6 site citations gate（若锚点移动则重锚）。

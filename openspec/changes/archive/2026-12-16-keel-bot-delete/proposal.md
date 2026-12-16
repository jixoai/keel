# Proposal: keel-bot-delete

> 立项：2026-12-16 · Issue: [jixoai/keel#66](https://github.com/jixoai/keel/issues/66)（第 3 项）
> 基线：`origin/main` @ `9ee112df` · 分支 `task/keel-66-identity-gaps`
> 说明：本 change 只补齐 #66 的第 3 项并补强第 1/2 项 SQLite HTTP 回归；第 1/2 项实现已由
> 归档 change `keel-bot-reasoning-avatar`（PR #136）交付并在 `origin/main` 校验。

## Why

Issue #66 的第 1、2 项（Bot 级 `defaultReasoning` 写面、Bot `avatar` 事实）在
`origin/main` 已经是产品事实；第 3 项 Bot 删除仍是缺口：`POST /v1/bots/{id}/archive`
是单向的，且 `bots.profile_id` 外键让 Profile/Role 在 Bot 行存在时无法删除
（`store.DeleteProfile` 的注释即如此）。omni-v2 的 `DELETE /api/profiles/:id` 因此只能
回 `{archived:true, deleted:false, retained:{...}}`。

本 change 增加显式 `DELETE /v1/bots/{id}`，把删除做成安全、可审计的产品事实：

- 仅当 Bot 未被 Sandbox 作为 owner 持有、未被 TeamBot roster 引用时才允许；
- 同事务清理关系、级联 API key / project member / bot sandbox grant、释放图片头像 blob；
- 永不删除历史 Session；Profile/Role 保留，Bot 消失后可由原路由删除；
- 拒绝场景回 409 typed code 且零写入。

## What Changes

- 存储：`store.DeleteBot`（PG + SQLite 双引擎）单事务执行安全条件检查、删除 `bots` 行、
  清理 `resource_relations`、调用 `syncIdentityBlob` 释放头像 blob 引用；SQLite dispatch 同步。
- HTTP：`DELETE /v1/bots/{id}` 要求 `bot.manage` + owner relation；成功回 200
  `{botId, deleted:true}` 并发 bots 失效事件；超级管理员写 `bot.delete` 审计；
  拒绝回 409 `bot_owns_sandboxes` / `bot_in_team_roster`；未授权/未知/跨租户 403
  `missing_relation`（已授权后并发删除才 404）。
- 文档：`docs/HARNESS.md`、`site/docs/core/agentapi.md`、`site/docs/zh/core/agentapi.md`。
- 回归：SQLite HTTP/store + PG store 覆盖；另补第 1/2 项 `defaultReasoning` 与 `avatar`
  的 SQLite HTTP 用例（既有 PG 用例需 `KEEL_TEST_DSN`，SQLite 用例每机必跑）。

## Capabilities

### Modified Capabilities

- `identity-access`：新增 `DELETE /v1/bots/{id}` 安全硬删除合同、删除级联/保留语义与 409 拒绝。

## Impact

- `internal/store/bots.go`、`internal/store/sqlite_identity.go`、
  `internal/store/identity_sqlite_dispatch.go`
- `internal/harnessapi/bots.go`、`internal/harnessapi/identity.go`
- 测试：`internal/store/bot_delete_helpers_test.go`、
  `internal/harnessapi/bots_delete_sqlite_test.go`、
  `internal/harnessapi/bot_identity_write_sqlite_test.go`
- 文档：`docs/HARNESS.md`、`site/docs/core/agentapi.md`、`site/docs/zh/core/agentapi.md`

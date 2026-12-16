# identity-access Specification

## ADDED Requirements

### Requirement: DELETE /v1/bots/{id} 的授权与响应

`DELETE /v1/bots/{id}` MUST 要求 `bot.manage` 权限与 Bot 的 `owner` 关系。调用者无权
MUST 回 403；未知或跨租户 Bot id MUST 回 404 且不泄露存在性。成功 MUST 回 200
`{"botId":"<id>","deleted":true}`。身份面未接线 MUST 回 503。

#### Scenario: 成功响应
- **WHEN** 具 `bot.manage` 且为 owner 的调用者删除已存在 Bot
- **THEN** 返回 200 `{"botId":"<id>","deleted":true}`

#### Scenario: 权限与租户隔离
- **WHEN** 调用者无 `bot.manage`/owner 关系，或 Bot id 不存在/属于另一租户
- **THEN** 分别返回 403 或 404，Bot 未被删除

### Requirement: Bot 硬删除的事务级联与历史保留

删除 MUST 在单事务内删除 `resource_relations` 行，级联 `bot_api_keys`、`project_members`、
`bot_sandboxes`，并释放无人引用的 image avatar blob。MUST NOT 删除历史 Session（保留
`sessions.bot_id`）；MUST NOT 删除 Profile/Role，且 Bot 行消失后既有 Profile/Role 删除
路由 MUST 成功。删除 MUST 发 bots 失效事件，超级管理员 MUST 写 `bot.delete` 审计。

#### Scenario: 级联删除并解锁 Profile/Role
- **GIVEN** Bot 带有 owner/viewer relation、API key、project membership、bot sandbox
  grant 与历史 Session
- **WHEN** `DELETE /v1/bots/{id}` 成功
- **THEN** 相关 relation/key/membership/grant 消失，历史 Session 仍可读
- **AND** 既有 `DELETE /v1/profiles/{id}` 与 `DELETE /v1/roles/{id}` 返回成功

#### Scenario: 头像 blob 释放
- **WHEN** 被删 Bot 的 image avatar blob 已无其他 project logo 或 Bot avatar 引用
- **THEN** 该 blob 被标记过期并可被既有回收器回收

### Requirement: Bot 硬删除的安全拒绝

Bot 仍拥有 Sandbox（`sandboxes.owner_bot_id`）时 MUST 拒绝 409 `bot_owns_sandboxes`。
任一 TeamBot roster 点名该 Bot 时 MUST 拒绝 409 `bot_in_team_roster`。拒绝 MUST 零写入，
保持 Bot、Profile 与 Role 原样。

#### Scenario: Sandbox owner 拒绝
- **WHEN** `sandboxes.owner_bot_id` 等于该 Bot
- **THEN** 返回 409 `bot_owns_sandboxes`，Bot 仍在

#### Scenario: TeamBot roster 拒绝
- **WHEN** 任一 TeamBot roster 条目点名该 Bot
- **THEN** 返回 409 `bot_in_team_roster`，Bot 仍在

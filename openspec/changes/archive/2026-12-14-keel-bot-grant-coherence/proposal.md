# Proposal: keel-bot-grant-coherence

## Why

OwnerBot 实测建团（4 个成员 Bot 做 HTML 开发）失败，逐条对码确认三个底层缺陷：

1. **空 permissions = 全拒，不是继承**。Bot 的有效权限 = Account grants ∩ Harness
   permissions；`harness.context.permissions` 为空时有效集为空，`harnessAllows` 直接 deny。
   `owner create_bot` 的默认值恰好落进陷阱：`permissions` 省略不产生任何 grant，`tools`
   省略却给全部 builtin，于是 `create_bot {name}` 造出一个“有工具却调不动”的 Bot。
   工具描述只写“permissions default to none”，没有一个字说明这等于不可用。
2. **没有修复面**。`owner` 只有 `create_bot/create_team/list_bots/list_teams`；`botId`
   不可复用，误配后只能新建 Bot + 重开团队。HTTP 侧有 `PATCH /v1/bots/{id}`，模型没有等价
   动作。权限词表（`access.All()`）也没有 `list_*` 入口，模型只能猜键名；`list_bots` 不返回
   `tools`/`permissions`，连自己建出来的 Bot 被授了什么也看不到。
3. **子代理产物不可取回**。每个 session 有独立 layerfs scope；`agent spawn` 只返回
   path+hash 引用，`read` 的 scope 恒为父会话，`GET /v1/sessions/{id}/files` 只列 manifest，
   没有内容读取路由。“captain 写了 pelican-bike.html，父层找不到”是设计必然，缺的是
   “按子会话 id + path 受控取回”这一个原语。

这三条都是通用规则的反例：声明能力必须被授权覆盖；任何闭集词表必须有 `list_*`；创建与
修复必须成对；跨层产物必须有受控搬运原语。

Fixes: jixoai/keel#132.

## What Changes

### T1 权限目录与自查

`owner` 新增 `list_permissions {held?}`（gated `permission.read`）：返回
`access.All()` 每个键的 displayName/risk/allowedScopes 与调用者是否持有（heldScope），
`held:true` 只返回调用者子集。`list_bots` 返回每个 Bot 的 `tools` 与有效收窄后的
`permissions`（Account grants ∩ Harness）。

### T2 可修复管理面

`owner` 新增 `update_bot`、`archive_bot`、`update_team`、`archive_team`：

- `update_bot {botId, tools?, permissions?, instruction?, name?, modelKind?, providerId?, modelId?}`
  gated `bot.manage`；变更 permissions 额外要求 `account.permission.grant`，复用
  `resolveBotGrants`（grant ⊆ own、scope all→tenant、审计与 create 同形）。
- `archive_bot {botId}` gated `bot.manage`，单向退役。
- `update_team {teamBotId, roster?, mission?, name?, expectedRevision?}` gated
  `team_bot.manage`，重建已存 revision+hash 后再 `Seal()`，revision 严格前进；CAS 冲突 409。
- `archive_team {teamBotId}` 单向退役。

**共享 profile 安全**：`update_bot` 的授权替换编辑的是 Profile Account 的 direct grants。
两个 Bot 可以共享一个 Profile/Account（`POST /v1/bots` 接受已有 `profileId`），盲替换会撤销
另一个 Bot 的授权。授权变更因此要求该 Profile/Account 独占（kind=bot、唯一 Profile、无其他
Bot 使用同一 Profile），否则 `invalid_arguments` 点名共享的 profile 与 Bot，且不写任何 grant。
独占判定在写入事务内、无 LIMIT 计数，并按 account→profile 顺序锁住 Account 与 Profile 行，任何有界列表都不算证明；完整 Harness
先验证，grant 替换与 Harness 写入同事务提交；调用者 authority 在事务前即时重读。

### T3 默认值自洽

`create_bot` 省略 `permissions` 且 `tools` 非空时，从请求的 tools 推导所需键
（bash→shell.exec + file.write(checkpoint)，read→file.read，write/edit→file.write，
aggregate tool 展开全部 action 键），与调用者 effective 集合求交后授予；缺键则
`permission_denied` 点名键名。不在 builtin 目录里的工具（media/plugin extras）没有可推导
键：必须 `invalid_arguments` 点名工具并要求显式 permissions，MUST NOT 当作“不需要键”。
`permissions: []` 显式为空且有 tools → `invalid_arguments`
说明“全部不可用”并列出需要的键。工具描述与 schema 同步写明“空权限=deny-all”。

### T4 产物取回

- 模型侧：`read` 接受可选 `sessionId`；toolauth 要求 **`file.read`（ambient）+
  `session.read`（目标会话）** 两条 requirement，粗粒度 tenant 级 file.read 不能穿越会话。
- HTTP 侧：新增 `GET /v1/sessions/{id}/files/{path...}`（同一 `session.read` 资源门），
  返回内容与 **manifest 自身的 hash**（不是重算值）；offset/limit 有界，跨越 manifest 的
  路径不存在即 404。
- 路径边界：`../` 穿越、绝对路径、空路径段、`limit>2000` 一律 typed 400；跨租户会话 404，
  不泄露存在性。
- accessgate 支持尾部 `{name...}` 通配（≥1 段），并保持字面路由优先。

### T5 入册体检

`create_team`/`update_team` 对每个成员返回 `{botId, effectiveTools, unusableTools}`，后者 =
声明的工具中其有效权限覆盖不到的（Account grants ∩ Harness）。全员不可用则
`invalid_arguments` 拒绝，禁止把“什么也干不了”的成员静默入册。

### T6 一致性下沉

工具↔权限自洽校验放进 `internal/botteam`（`ValidateHarnessCoherence` +
`CheckToolPermissionCoherence`），由 `POST/PATCH /v1/bots`、owner 工具的共同路径调用；
`Validate()` 保持仅形状校验，读取已存 Bot 不因历史配置被拒。domain 侧的 tool→key 目录与
`internal/toolsurface` 运行时目录逐行对表（双向漂移测试），副本不能漂移。

## Capabilities

### New Capabilities

None。

### Modified Capabilities

- `identity-access`：Bot Harness 的“声明能力 ⊆ 授权能力”保存边界；owner 工具的闭集
  action、权限门、共享 profile 规则与团队体检。
- `tool-surface`：`read` 的可选 `sessionId` 跨会话读取契约（额外 `session.read`、manifest
  hash、有界分页、路径规范化）。
- `session-query`：`GET /v1/sessions/{id}/files/{path...}` 的会话文件内容取回契约。

## Impact

- `internal/botteam/coherence.go`（新）：tool→permission 目录、`RequiredKey`、
  `ToolRequiredKeys`、`ToolPermissionKeys`、`CheckToolPermissionCoherence`、`CoherenceError`；
  `validate.go` 新增 `CodeIncoherentHarness` 与 `Bot.ValidateHarnessCoherence()`。
- `internal/harnessapi/bots.go`：POST/PATCH `/v1/bots` 增加 coherence 校验；
  `completion.go` 新增文件内容路由与路径/分页边界。
- `internal/accessgate/match.go`：尾部 `{name...}` 通配；`matrix.go` 新路由规则。
- `internal/toolauth/authorizer.go`：`read {sessionId}` 双 requirement。
- `internal/fileplugin`：`read` 接受 `sessionId`；路径长度上界；显式超限 `limit` 为 typed
  invalid。
- `internal/toolsurface`：owner action/schema/description、permission catalog、read schema。
- `cmd/keel/owner_tool.go`：新 action、grant 推导、团队体检、共享 profile 守卫。
- 测试：owner 工具（PG）、harnessapi SQLite E2E、toolauth、fileplugin、accessgate、
  botteam 漂移守卫。
- 不做：`/v1/sessions/{id}/file-preview` 行为不变；不新增数据表；不改 agent 运行时。

# identity-access delta: keel-bot-grant-coherence

## ADDED Requirements

### Requirement: Bot 工具声明与权限收窄在保存边界自洽

任何创建或修复 Bot Harness 的入口（`POST /v1/bots`、`PATCH /v1/bots/{id}`、owner 工具的
`create_bot`/`update_bot`）MUST 在写入前校验“声明的工具 ⊆ 权限收窄能覆盖的键”。判定 MUST
由 `internal/botteam` 的共享实现完成，MUST NOT 在各入口重复实现或产生不同语义。该校验覆盖
builtin 工具目录；目录外工具（plugin/media/owner）没有 builtin 键，其运行时键由 toolauth
在调用时判定。owner 工具在 `permissions` 省略且声明目录外工具时 MUST 拒绝并要求显式
permissions；HTTP POST/PATCH 不做这种推导，显式权限由调用者提供（MUST NOT 被描述为在所有
保存面都拒绝目录外工具）。

已存 Bot 的普通读取 MUST 仍走形状校验（`Validate`），历史配置 MUST NOT 因新规则变得不可读；
新规则只作用于保存/修复边界。

#### Scenario: 历史配置仍可读取

- **WHEN** 已存 Bot 的 Harness 由旧规则写入，普通读取发生
- **THEN** 读取仍走形状校验（`Validate`）并成功
- **AND** 不因新的保存期一致性规则而不可读

### Requirement: Builtin 工具展开全部 action 键

每个 builtin 工具 MUST 展开它的全部 action 键；任一 action 键缺失时该工具 MUST 被判为
不可用；不允许“声明了却只能用一个 action”的 Harness 通过保存。domain 侧的 tool→key 目录
MUST 与 `internal/toolsurface` 的运行时目录逐行一致，并由测试双向守卫；副本漂移 MUST 使
测试失败。

#### Scenario: builtin 工具的动作键映射

- **WHEN** 一个保存请求声明 `read`、`write`/`edit`、`bash`、`mcp`、`skills`、`tasks`、
  `agent`、`approve`、`notify` 或 `creation`
- **THEN** 它们分别展开为 `file.read`；`file.write`；`shell.exec` + `file.write`（checkpoint）；
  `mcp.use`；`skill.read`/`skill.manage`；`task.read`/`task.write`；`bot.invoke`；
  `approval.read`/`approval.write`；`notification.read`/`notification.write`；
  `plugin.invoke` + `plugin.lifecycle.install`/`plugin.lifecycle.uninstall`
- **AND** 缺失任一键时该工具不可用，保存被拒绝

#### Scenario: 声明了工具但缺键
- **WHEN** 一个保存请求声明 `tools:["read","write"]`、`permissions:["file.read"]`
- **THEN** 写入被拒绝，错误字段为 `harness.context.permissions`、code 为
  `incoherent_harness`
- **AND** 响应点名缺失的 `file.write`，存储行不变

#### Scenario: aggregate 工具必须全 action 覆盖
- **WHEN** `tools:["tasks"]` 且 permissions 只有 `task.read`
- **THEN** 保存被拒绝并点名 `task.write`
- **AND** 只授 `task.read` 的 `tasks` 不被视为可用

#### Scenario: 完整覆盖通过
- **WHEN** `tools:["read","write"]`、`permissions:["file.read","file.write"]`
- **THEN** 保存成功；同一文档经 `ValidateHarnessCoherence` 不报错

## MODIFIED Requirements

### Requirement: Owner Bot has a model-callable roster path

The deployment MUST register a product-extra aggregate tool named `owner` whose
closed actions are `create_bot`, `update_bot`, `archive_bot`, `create_team`,
`update_team`, `archive_team`, `list_bots`, `list_teams` and `list_permissions`.
The tool MUST resolve the caller from the session ownership tuple (never from
model-supplied tenant/account fields) and MUST gate every action through the
permission registry: `create_bot` needs the account/Role/Profile/Bot creation
keys plus `account.permission.grant`; `update_bot`/`archive_bot` need
`bot.manage` (and `account.permission.grant` when permissions change);
`create_team`/`update_team`/`archive_team` need `team_bot.manage`;
`list_bots` needs `bot.read`; `list_teams` needs `team_bot.read`;
`list_permissions` needs `permission.read`.

`create_bot` MUST create an independent `kind=bot` Account, Role, Profile and
Bot, plus the creator's owner relation. All validation and permission checks
MUST happen before the first write. The new Bot's model defaults to the caller
Bot's complete default model; its tool list defaults to the builtin surface the
deployment actually serves. Because an empty Harness permission narrowing is
deny-all (not inheritance), `create_bot` MUST derive the keys its declared
tools need when `permissions` is omitted and `tools` is non-empty, MUST refuse
a derived key the caller does not hold, and MUST refuse explicit empty
permissions while tools are declared. A tool outside the builtin catalog
(media/plugin extras) has no derivable key: `create_bot` MUST refuse that
derivation request and require the permissions to be listed explicitly.
Every explicitly requested permission key
MUST already be held by the caller at its effective scope, and the new grant
MUST use that scope capped at tenant; the tool MUST refuse an unknown key or a
key the caller does not hold. A Bot MUST never receive cross-tenant (`all`)
authority, even when a deployment super admin calls the tool.

`update_bot` MUST repair a Bot in place without minting a new `botId`: omitted
fields keep stored values, a supplied tool list is validated against the served
surface, and a supplied permission list goes through the same derivation,
grant-subset-of-own and scope-clamp rules as create, with the same audit rows.
Replacing grants edits the Profile Account's direct grants, so `update_bot`
MUST refuse a permission change when that Profile/Account is not exclusive to
the Bot (a shared profile, another Profile on the same Account, or a non-bot
account), naming the shared profile and refusing without writing any grant.
The exclusivity check MUST be authoritative and run inside the same transaction
as the grant write: it MUST NOT treat a bounded list page as proof, MUST count
Bots/Profiles without a LIMIT, and MUST lock the Profile row so a concurrent
create cannot interleave. The complete new Harness MUST validate (including
tool/permission coherence) before any grant change, and the grant replacement
and Harness write MUST commit together: a refused or failed repair leaves the
old grants and the old Harness in place. The caller's authority MUST be
re-read immediately before that transaction; a revocation between resolution
and write MUST refuse, not persist.
`archive_bot` MUST retire a Bot one-way.

`list_bots` MUST return each visible Bot's `tools` and its effective permission
set (Account grants ∩ Harness). When that effective set cannot be read it MUST
mark the permissions unavailable instead of echoing the Harness list.
`list_permissions` MUST return the closed
permission catalog with each key's display name, risk and allowed scopes joined
with the caller's own held subset (optionally only held keys).

`create_team` MUST accept only existing, non-archived Bots whose `bot.invoke`
the caller holds, MUST require at least one captain, and MUST seal the TeamBot
content before the write. `create_team` and `update_team` MUST return per-member
diagnostics `{botId, effectiveTools, unusableTools}` and MUST refuse a roster
whose members are all unusable. A member with no declared tools MUST be treated
as unusable (it cannot do team work), and an unreadable effective-authority
source MUST fail the preflight closed rather than substituting the Harness list.
`update_team` MUST preserve the revision/content
hash compare-and-swap: the stored document is rebuilt and re-sealed so revision
advances strictly, and a stale `expectedRevision` is a conflict.
`archive_team` MUST retire a TeamBot one-way.

#### Scenario: Owner Bot creates a worker Bot
- **WHEN** the Owner Bot calls `owner` with `action=create_bot`, a name and a
  subset of its own permissions
- **THEN** a new independent bot account, Role, Profile and Bot are created
- **AND** the caller becomes an owner of the new Bot
- **AND** the new Bot's Harness permissions equal the requested subset and its
  grants use the caller's effective scopes

#### Scenario: permission escalation is refused
- **WHEN** `create_bot` requests a key the caller does not hold, or an unknown
  key
- **THEN** no account, Role, Profile, Bot or grant is written
- **AND** the model receives a typed `permission_denied` or
  `invalid_arguments` result

#### Scenario: omitted permissions are derived from tools
- **WHEN** `create_bot {name, tools:["read","write","bash"]}` omits
  `permissions` and the caller holds the derived keys
- **THEN** the new Bot holds `file.read`, `file.write` and `shell.exec`
- **AND** the same request from a caller missing one of them is
  `permission_denied` naming that key

#### Scenario: explicit empty permissions never creates a deny-all Bot
- **WHEN** `create_bot` sends `tools:["write"]` with `permissions: []`
- **THEN** the request is `invalid_arguments` saying the Bot would be unable to
  use any declared tool
- **AND** the message names `file.write`; no Bot row is written

#### Scenario: a misconfigured Bot is repaired in place
- **WHEN** `update_bot` adds `file.write` to a Bot that declared `write`
- **THEN** the Bot's `write` call changes from denied to allowed
- **AND** the grant/revoke audit rows use the same shape as `create_bot`
- **AND** a grant outside the caller's own set is still refused

#### Scenario: shared profile grants are never replaced
- **WHEN** `update_bot` changes permissions on a Bot whose Profile/Account is
  also used by another Bot
- **THEN** the call is `invalid_arguments`, naming the shared profile and the
  other Bot
- **AND** neither Bot's grants change

#### Scenario: Owner Bot creates a TeamBot
- **WHEN** the Owner Bot calls `owner` with `action=create_team`, a mission and
  a roster of Bots it may invoke
- **THEN** a sealed TeamBot with that roster is created and the caller owns it
- **AND** an archived or non-invocable roster member is refused
- **AND** the answer carries each member's `effectiveTools`/`unusableTools`
- **AND** a roster whose members are all unusable is refused

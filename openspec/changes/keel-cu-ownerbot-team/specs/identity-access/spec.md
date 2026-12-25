# identity-access

## MODIFIED Requirements

### Requirement: First boot provisions an Owner Bot

部署无 Bot 时 MUST 为 first admin 幂等 provision 独立 Owner Bot（自属 `kind=bot` 账号、既有 Role/Profile、handle `owner`、tenant-admin 组与租户级权限、部署完整默认模型；MUST NOT 获超管 flag、跨租户 authority 或 `all` scope）；Owner Bot seed 的工具 MUST 排除 CU 执行工具。无完整默认模型时 MUST 延迟创建；MUST NOT 覆盖 operator-created；seed 可 reconcile 工具/权限/指令/占位模型（archived 保持 archived）。reconciled 真实文本模型（`modelKind=text`、family `llm`）后承担 CU 配置初始化；占位模型不得执行 CU 初始化。

#### Scenario: first boot with a default model
- **WHEN** a tenant has a first admin and a complete default model but no `owner` Bot
- **THEN** the next serve/boot creates the Owner Bot account, Role, Profile,
  group membership and Bot, and the Bot is visible through `GET /v1/bots`
- **AND** its account is a Bot account, not the super-admin account
- **AND** its effective permissions are the tenant-admin grants ∩ its Harness

#### Scenario: no default model
- **WHEN** the tenant has no complete default model at boot
- **THEN** the Owner Bot is not created and the boot stays available for admin
  configuration
- **AND** a later boot after a default model is configured retries the same
  idempotent provisioning

#### Scenario: operator-created owner Bot
- **WHEN** a Bot with handle `owner` exists with a Profile other than the
  deterministic seed Profile
- **THEN** provisioning leaves that Bot and its account/profile unchanged

#### Scenario: seeded owner Bot upgrade
- **WHEN** the deterministic seeded Owner Bot exists from an earlier assembly
- **THEN** the next boot reconciles its Harness tools, tenant permissions,
  instruction and (when incomplete) default model
- **AND** the Bot's name, Profile, Account and any complete custom model are
  preserved

#### Scenario: Owner Bot CU configuration role excludes CU execution tools
- **WHEN** the deterministic seeded Owner Bot is reconciled on a deployment with `keel.computer-use` installed
- **THEN** its model-visible Harness does not include CU execution tools
- **AND** it can still perform configuration through the `owner` tool and admin APIs

### Requirement: Owner Bot has a model-callable roster path

部署 MUST 注册产品额外聚合工具 `owner`，闭合 actions 为既有 9 个（create_bot/update_bot/archive_bot/create_team/update_team/archive_team/list_bots/list_teams/list_permissions）加 `configure_cu`；调用者 MUST 从 session ownership tuple 解析并逐 action 经 permission registry gate，且既有 9 动作的校验/权限派生/审计/事务语义不变。`configure_cu`（权限 `cu.configure`）MUST 幂等执行 Keel+Desk 配置初始化：权限校验先于写入、每步幂等键与期望版本、跨服务失败先恢复 Desk Profile 再回滚 Keel、审计 before/after/actor、不泄漏凭据。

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

#### Scenario: configure_cu permission denied
- **WHEN** a caller without `cu.configure` or the required nested admin keys invokes `owner {action:"configure_cu"}`
- **THEN** the call returns a permission error and writes no Keel or Desk configuration
- **AND** the error does not echo credentials

#### Scenario: configure_cu cross-service failure rolls back
- **GIVEN** Keel model/Team config is written and the Desk Profile update fails or conflicts on version
- **WHEN** `configure_cu` aborts
- **THEN** it restores each changed Desk Profile entry to its previous revision content as a new revision/version (without overwriting concurrent edits) and rolls back the Keel config
- **AND** returns a readable failure with the audit trail

#### Scenario: configure_cu repeated run is idempotent
- **WHEN** the same configuration is initialized again through `configure_cu`
- **THEN** no duplicate Team/model/Profile entries are created
- **AND** it returns unchanged or the same version

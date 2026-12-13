# tool-surface delta: keel-tool-feedback

## ADDED Requirements

### Requirement: 工具反馈契约（hint / next_action / state）

工具结果 MUST 同时是「事实」与「下一步」的载体。每个内置工具（含产品额外工具）的结果 MAY
携带三个 additive 字段；既有 JSON envelope 字段 MUST NOT 重命名或删除。每个类型化错误
MUST 带非空 `hint`，说明发生了什么、为什么、下一步能做什么；成功结果 MAY 带一句确认。
当存在另一个模型可调用 action 能修复本次调用时 MUST 提供 `next_action`，其 `example` MUST
是可直接复制的完整参数对象且包含 `action` 字段。成功变更 MUST 提供 `state`：`changed`
是本次实际变化的字段/创建标记，`values` MUST 包含模型的可自证有效状态；团队另含
`revision`。`effectivePermissions` MUST 是实时 Account grants ∩ Harness 的结果，MUST NOT
回显可能已被撤销的 Harness 列表；读取失败时 MUST 用 `permissionsAvailable:false` 明示，
而不是伪造。

#### Scenario: 成功结果可自证

- **WHEN** `update_bot` 成功改变 tools/permissions
- **THEN** 结果含 `state.changed`（含 `tools`/`permissions`）与 `state.values` 的
  `tools`、`permissions`、`effectivePermissions`、`permissionsAvailable`
- **AND** 既有 `bot` 文档字段名与值语义不变（`error.code`/`error.tool`/`error.message`
  等 envelope 字段也不重命名或删除）

#### Scenario: 未接线与缺作用域不诱导重试

- **WHEN** owner backend 未接线，或调用缺少 run/tenant/session scope
- **THEN** 返回 `not_wired` / `run_scope_missing` 且 `hint` 非空，明确说明这是接线故障、
  换参数重试无效

### Requirement: 可恢复错误点名可用的修复动作

`conflict`、`permission_denied`、`invalid_arguments` 可恢复错误 MUST 点名修复动作：
`create_bot` 的 `botId` 冲突时 MUST 点名 `update_bot` 与 `archive_bot`，`next_action`
MUST 指向 `update_bot`。缺 `account.permission.grant` 时 MUST 点名该键、scope 与获得
方式，并 MUST 给出省略 permissions 的替代路径，`next_action` MUST 指向可调用的自查
action。未知权限键 MUST 从权限目录给最近邻并 MUST 指向 `list_permissions`，MUST
NOT 发明目录外的键。声明工具缺少权限键时 MUST 输出 `tool -> required key` 并 MUST
建议补键或删工具。团队全员 unusable 时 MUST 逐成员列出 unusable tools 与缺失键，
诊断 MAY 加 `missingPermissions`（additive）。

#### Scenario: OwnerBot 重复创建后改走 update_bot
- **WHEN** `create_bot {botId:"researcher",...}` 对已存在的 `researcher` 再次调用
- **THEN** 返回 `conflict`，`hint` 含 `botId "researcher" already exists`、`update_bot`、
  `archive_bot` 与完整动作表
- **AND** `next_action.tool=owner`、`next_action.action=update_bot`，示例含
  `botId:"researcher"`
- **AND** 不产生第二个 Bot 行

#### Scenario: update_bot 缺授权键时点名精确键
- **WHEN** 调用者不持有 `account.permission.grant` 却调用
  `update_bot {botId, permissions:[...]}`
- **THEN** 返回 `permission_denied`，`permission` 字段为 `account.permission.grant`
- **AND** `hint` 含该键、tenant scope、省略 permissions 的替代路径与 `list_permissions`
- **AND** `next_action.action=list_permissions`，示例 `held:true`
- **AND** 不写入任何 grant，存储 Harness 不变

#### Scenario: 未知权限键给出最近邻
- **WHEN** 请求 `permissions:["file.reed"]`
- **THEN** 返回 `invalid_arguments`，`hint` 含 `Nearest valid keys` 与 `file.read`
- **AND** `next_action.action=list_permissions`

#### Scenario: 声明工具缺键
- **WHEN** `tools:["read","write"]` 但 permissions 只有 `file.read`
- **THEN** 返回 `invalid_arguments`，`hint` 含 `write -> file.write`
- **AND** 建议补 `file.write` 或删除 `write`

#### Scenario: 团队全员不可用
- **WHEN** 每个 roster 成员都有 unusable 工具
- **THEN** `create_team`/`update_team` 拒绝，`hint` 逐成员列出 unusable tools 与缺失键
- **AND** 结构化成员诊断含 `missingPermissions`

### Requirement: owner 工具的能力边界进 schema 与描述

`owner` 工具的能力边界 MUST 进 schema 与描述：schema 的 `action` 属性 MUST 使用 `enum`
精确枚举闭集动作；描述 MUST 显式声明「These are the ONLY supported operations」，MUST
给出「Not supported -> use X」映射，并 MUST 给出 `hint` / `next_action` / `state` 的示例。

#### Scenario: 能力边界在首次调用前可见
- **WHEN** 模型读取 `owner` 的 schema 与描述
- **THEN** schema 的 `action.enum` 精确等于 `ownerActions`
- **AND** 描述含闭集清单、`Not supported -> use` 映射与 `hint`/`next_action`/`state` 示例

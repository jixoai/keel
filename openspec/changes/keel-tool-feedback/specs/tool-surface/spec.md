# tool-surface delta: keel-tool-feedback

## ADDED Requirements

### Requirement: 工具反馈契约（hint / next_action / state）

工具结果 MUST 同时是「事实」与「下一步」的载体。每个内置工具（含产品额外工具）的结果 MAY
携带三个 additive 字段；既有 JSON envelope 字段（`error.code`、`error.tool`、
`error.message`、各 action 自己的成功文档）MUST NOT 重命名或删除。

- `hint`（string）：一句可执行的解释。**每个类型化错误 MUST 带非空 `hint`**，说明发生了
  什么、为什么、下一步能做什么；成功结果 MAY 带一句确认。
- `next_action`（object）：`{tool, action, example}`。当存在另一个模型可调用 action 能修复
  本次调用时 MUST 提供；`example` MUST 是可直接复制的完整参数对象且包含 `action` 字段。
- `state`（object）：`{changed, values}`。**成功变更 MUST 提供**；`changed` 是本次实际变化
  的字段/创建标记（如 `bot.created`、`permissions`、`revision`），`values` MUST 包含模型的
  可自证有效状态（`tools`、`permissions`、`effectivePermissions`；团队另含 `revision`）。
  `effectivePermissions` MUST 是实时 Account grants ∩ Harness 的结果，MUST NOT 回显可能
  已被撤销的 Harness 列表；读取失败时 MUST 用 `permissionsAvailable:false` 明示，而不是伪造。

`conflict`、`permission_denied`、`invalid_arguments` 等可恢复错误 MUST 点名可用的修复动作：

- `create_bot` 的 `botId` 已存在时，`conflict` 的 `hint` MUST 说明该 id 已存在、MUST 点名
  `update_bot {botId, ...}` 与 `archive_bot {botId}`，并 MUST 列出 `owner` 的完整闭集动作；
  `next_action` MUST 指向 `update_bot`。
- 改变权限而缺少 `account.permission.grant` 时，`hint` MUST 点名该键、说明需要的 scope
  与获得方式，并 MUST 给出「省略 permissions 只改其他字段」的替代路径；`next_action` MUST
  指向一个当前可调用的自查 action（`list_permissions {held:true}`）。
- 未知权限键 MUST 从权限目录（`access.All()`）给出最近邻候选，并 MUST 指向 `list_permissions`；
  MUST NOT 发明目录外的键。
- 声明工具缺少权限键时，`hint` MUST 输出 `tool -> required key` 对，并 MUST 建议补键或删除工具。
- 团队全员 unusable 时，`hint` MUST 逐成员列出 unusable tools 与缺失权限键；成员诊断
  MAY 增加 `missingPermissions`（additive）。

`owner` 工具的能力边界 MUST 进 schema 与描述：

- schema 的 `action` 属性 MUST 使用 `enum` 精确枚举闭集动作；
- 描述 MUST 显式声明「These are the ONLY supported operations」，MUST 给出
  「Not supported -> use X」映射（删除→archive、修改已有 Bot→`update_bot`、授权→
  `update_bot`/`create_bot`、发现权限键→`list_permissions`、查找 handle→`list_*`），
  并 MUST 给出 `hint` / `next_action` / `state` 的示例。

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

#### Scenario: 成功结果可自证
- **WHEN** `update_bot` 成功改变 tools/permissions
- **THEN** 结果含 `state.changed`（含 `tools`/`permissions`）与 `state.values` 的
  `tools`、`permissions`、`effectivePermissions`、`permissionsAvailable`
- **AND** 既有 `bot` 文档字段名与值语义不变

#### Scenario: 能力边界在首次调用前可见
- **WHEN** 模型读取 `owner` 的 schema 与描述
- **THEN** schema 的 `action.enum` 精确等于 `ownerActions`
- **AND** 描述含闭集清单、`Not supported -> use` 映射与 `hint`/`next_action`/`state` 示例

#### Scenario: 未接线与缺作用域不诱导重试
- **WHEN** owner backend 未接线，或调用缺少 run/tenant/session scope
- **THEN** 返回 `not_wired` / `run_scope_missing` 且 `hint` 非空，明确说明这是接线故障、
  换参数重试无效

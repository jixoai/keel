# tool-surface

## ADDED Requirements

### Requirement: owner 工具新增 configure_cu 闭合动作

`owner` 工具的 schema `action.enum`、描述与权限目录 MUST 增加 `configure_cu`，且 MUST 继续是闭集（未知 action 类型化拒绝，不产生副作用）。本扩展 MUST NOT 新增内建工具名（内建工具计数仍为 11），CU 执行仍只能经已审批的 `keel.computer-use` 工具面；`configure_cu` 只是配置初始化动作，不能执行屏幕/键鼠操作。

#### Scenario: schema 暴露新动作

- **WHEN** 模型读取 `owner` 工具 schema 与描述
- **THEN** action enum 精确包含既有动作与 `configure_cu`
- **AND** 内建工具计数仍为 11，未新增 `owner_setup` 等第二个工具名

#### Scenario: 未授权动作被拒

- **WHEN** 调用 `owner {action:"configure_cu"}` 但缺少声明权限
- **THEN** 返回 permission_denied 类型化错误且不产生任何配置写入
- **AND** 错误 hint 指出所需权限 key

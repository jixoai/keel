# tool-surface delta

## MODIFIED Requirements

### Requirement: 内建工具面恒定（11 个）

模型可见的**内建**工具集合 MUST 恒定为：`bash`、`read`、`write`、`edit`、`mcp`、`skills`、
`tasks`、`agent`、`approve`、`notify`、`creation`。**动态能力**（MCP server、技能、任务、订阅源）
MUST 通过 action 进入，MUST NOT 为其新增工具名。工具总数 MUST 与接入的 MCP server 数、技能数、
任务数无关。`creation` MUST 始终存在于内建面；`keel.creation` 停用时其 actions MUST 返回
`plugin_disabled`，工具名不消失。`creation` 工具由 Harness 内建持有，`keel.creation` 只提供 action
后端；停用不触发「插件工具注册副作用」的撤销范围。插件 MAY 在安装时通过 `provides.tools` 显式扩展工具面（安装审批、改变清单哈希、
面板可见）；MUST NOT 在运行中静默增删。

产品层 MAY 注册不属于内建面、也不属于 `provides.tools` 的产品额外工具（媒体/决策族、
super-agent worker 的 `report`/`ask`、owner administration 的 `owner`）。这些额外工具：
- MUST 有运行时工具权限目录中的 `(tool, action)` 声明；
- MUST 只有出现在 Bot 的 Harness 白名单时才进入该 Bot 的模型面；
- 条件未满足时 MUST NOT 被注册（例如未配置媒体 provider 时不注册媒体工具）；已注册但后端
  缺失时 MUST 返回类型化拒绝，不得静默放行。
内建工具计数 MUST NOT 把这些额外工具算进去；G0 断言的“精确集合”是 11 个内建工具 ∪ 已审批
`provides.tools` ∪ 当前已注册的产品额外工具。

#### Scenario: 挂 100 个 MCP server 工具面不变
- **WHEN** Harness 装配了 100 个 MCP server
- **THEN** 模型可见工具清单仍为 11 个内建工具，清单哈希不变

#### Scenario: 插件扩展是显式变更
- **WHEN** 安装一个声明了 `provides.tools` 的插件并通过审批
- **THEN** 工具清单新增该工具、清单哈希变化并可见；卸载后恢复；运行中不静默出现或消失

#### Scenario: 产品额外工具不改变内建计数
- **WHEN** 产品层注册媒体、super-agent 或 owner 额外工具
- **THEN** 内建工具清单仍精确为 11 个
- **AND** 只有 Harness 列出该额外工具的 Bot 才能调用它
- **AND** 每个动作都有权限声明并在 toolauth 入口拒绝未授权调用

#### Scenario: 终局工具集断言
- **WHEN** 运行工具面断言（G0）
- **THEN** 模型可见集合精确等于 11 个内建工具 ∪ 已审批的 `provides.tools` ∪ 当前已注册的产品额外工具，多一个少一个都失败

# owner-bot

## ADDED Requirements

### Requirement: 既有 Owner Bot 作为 CU 配置初始化基线

既有 boot 幂等 seed 的 Owner Bot（本 change 不新建第二套 OwnerBot）SHALL 同时承担 CU 工作区的配置初始化基线：它 MUST 是文本模型 Bot（`modelKind: text`），可配置为 no-thinking 档（`defaultReasoning=off`）。现有本地桌面 seed、required-auth 延迟创建、operator-created 不覆盖与模型 reconcile 语义 MUST 保持。

本地零配置占位模型（`fake/fake`）只证明可见，MUST NOT 用于执行 CU 自动配置初始化；必须有真实完整文本模型并经既有 boot reconcile 后才可启用配置初始化。

#### Scenario: 真实文本模型就绪后初始化

- **GIVEN** 部署已有完整真实文本默认模型，既有 Owner Bot 已完成 seed/reconcile
- **WHEN** 用户触发 CU 自动配置初始化
- **THEN** Owner Bot 用文本模型执行 `owner.configure_cu` 并返回可读摘要
- **AND** Owner Bot 的模型面不包含 CU 执行工具

#### Scenario: 占位模型/无模型不入 CU 初始化

- **GIVEN** 本地零配置仅有 `fake/fake` 占位模型或 required-auth 尚无默认模型
- **WHEN** 尝试触发 CU 初始化
- **THEN** 返回可读的“需要真实文本模型”状态，不伪造初始化成功
- **AND** 既有 seed/延迟创建语义保持不变

### Requirement: Owner Bot 配置角色排除 CU 执行工具

CU 初始化角色下，Owner Bot 默认 Harness MUST 从现有工具快照中排除 CU 执行工具（`keel_computer-use_*` / `computer_use` 等）。配置 MUST 通过 `owner.configure_cu` 与管理员/Desk API 完成，Owner Bot MUST NOT 直接执行屏幕/键鼠动作。

#### Scenario: 既有 Owner Bot 回归

- **WHEN** 运行现有 Owner Bot seed、operator-created 不覆盖、模型 reconcile 测试
- **THEN** 行为不回归；未附加 `configure_cu` 时既有动作不变
- **AND** 默认模型面不出现 CU 执行工具

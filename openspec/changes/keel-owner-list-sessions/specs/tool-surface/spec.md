# tool-surface

## MODIFIED Requirements

### Requirement: owner 工具的能力边界进 schema 与描述

`owner` 工具的能力边界 MUST 进 schema 与描述：schema 的 `action` 属性 MUST 使用 `enum`
精确枚举闭集动作；描述 MUST 显式声明「These are the ONLY supported operations」，MUST
给出「Not supported -> use X」映射，并 MUST 给出 `hint` / `next_action` / `state` 的示例。
闭集 MUST 包含 `list_sessions`（只读、按可见关系过滤、不新增内建工具；内建工具计数仍为
11）。

#### Scenario: 能力边界在首次调用前可见
- **WHEN** 模型读取 `owner` 的 schema 与描述
- **THEN** schema 的 `action.enum` 精确等于 `ownerActions`，含 `configure_cu` 与 `list_sessions`
- **AND** 描述含闭集清单、`Not supported -> use` 映射与 `hint`/`next_action`/`state` 示例
- **AND** 内建工具面仍精确为 11 个工具，未新增第十二个内建工具

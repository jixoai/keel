# Spec delta: tool-surface (keel-sandbox)

## ADDED Requirements

### Requirement: Sandbox 是产品扩展工具，不改变 11 个内建工具

`sandbox` MUST be a product extra tool registered by the product layer (like
`owner`/media tools), not one of the constant eleven builtin tools. Its action set
MUST be the closed set `list | create | update | delete | run`; an action outside it
MUST return a typed `unknown_action` with the available actions. The tool MUST NOT
change the builtin tool manifest; a deployment that does not wire the backend MUST
keep the tool present and answer a typed `not_wired` refusal.

#### Scenario: 未列出的 action
- **WHEN** 调用 `sandbox {action:"mount_host"}`
- **THEN** 返回 `unknown_action` 与可用 action 列表，不产生副作用

#### Scenario: 内建工具面不变
- **WHEN** 运行工具面断言
- **THEN** 模型可见的内建工具集合仍为 11 个（`sandbox` 属于产品扩展面，不计入内建集合）

#### Scenario: 后端未接
- **WHEN** 部署未接线 sandbox 后端
- **THEN** 工具仍在面上，actions 返回 `not_wired`，不消失

### Requirement: Sandbox 工具的每个 action 都有权限声明

`sandbox.list` MUST require `sandbox.read`; `sandbox.create` / `sandbox.update` /
`sandbox.delete` MUST require `sandbox.manage`; `sandbox.run` MUST require
`sandbox.run`. The permission map MUST make an undeclared action or an unregistered
key fail at assembly, exactly like the other product extras. `sandbox.manage` MUST
NOT be part of the `bot-operator` preset; the `tenant-admin` preset MUST hold all
three keys.

#### Scenario: 未知 key 在装配期失败
- **WHEN** 权限目录声明了一个不存在的键
- **THEN** `ValidatePermissionCatalog` 在 host 装配期失败，运行看不到该工具

#### Scenario: 运维预设不含管理键
- **WHEN** 检查 `bot-operator` 预设
- **THEN** 它不持有 `sandbox.manage`（映射宿主目录是显式授予，不是运维默认）

#### Scenario: tenant-admin 持有三键
- **WHEN** 检查 `tenant-admin` 预设
- **THEN** 它持有 `sandbox.read` / `sandbox.manage` / `sandbox.run`（tenant scope）

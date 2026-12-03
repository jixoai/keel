# plugin-system delta (keel-durable-triggers-embedding)

## MODIFIED Requirements

### Requirement: 生命周期

插件状态机 MUST 拆成两台：

1. **包/进程级**（安装与代码代际）：`installed → verified → available → removed`；升级为同 id 的
   版本替换；HMR 为 `reloading → rolled_back`（失败回滚）。`generation` 是**进程级**代码代际，
   MUST NOT 按租户分叉。
2. **租户级**（启用与可见性）：`disabled → enabled → disabled`；依赖缺失 MUST 进入 `PENDING`
   （可见、带原因，不半装载），装配失败为 `FAILED`。`plugin_state(tenant_id, plugin_id, status,
   config_version, reason)` 记录该层；`status` ∈ {disabled, enabled, PENDING, FAILED}。

启用/停用 MUST 走 agentext 的依赖拓扑装载与**反序卸载**；工具/hook/UI 的注册副作用 MUST 在停用时
全部撤销（无残留工具、无残留订阅、无残留 UI 贡献）。触发器 MUST NOT 是注册副作用：definition
唯一来源是数据库（`trigger-definitions`）；enable/disable MUST NOT 创建、改写、启停或删除任何
definition；manifest `provides.triggers` 仅静态清单，v1 MUST NOT 投影为 definition，
`plugin:<id>` owner MUST NOT 写入。内置触发器 MUST 在启动时以 `owner=builtin` 播种为 DB
definition；其旧的在进程内注册路径 MUST 退役。

#### Scenario: 停用即撤销
- **GIVEN** 一个提供工具 `x` 且清单列 `provides.triggers:[t]` 的插件已启用
- **WHEN** 停用它
- **THEN** 模型侧不再有 `x`；插件区显示 disabled；不存在因启用生成的 `t` definition，既有
  user/pack definition 不变

#### Scenario: 依赖缺失不装载
- **GIVEN** 插件 B 声明 `requires: [A]`
- **WHEN** A 未启用即启用 B
- **THEN** B 进入 `PENDING` 并给出缺失依赖原因（不半装载）；A 启用后可转 `enabled`

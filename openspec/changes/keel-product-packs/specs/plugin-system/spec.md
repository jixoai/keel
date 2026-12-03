# plugin-system delta (keel-product-packs)

## MODIFIED Requirements

### Requirement: 生命周期

插件状态机 MUST 拆成两台：

1. **包/进程级**（安装与代码代际）：`installed → verified → available → removed`；升级为同 id 的
   版本替换；HMR 为 `reloading → rolled_back`（失败回滚）。`generation` 是**进程级**代码代际，
   MUST NOT 按租户分叉。
2. **租户级**（启用与可见性）：`disabled → enabled → disabled`；依赖缺失 MUST 进入 `PENDING`
   （可见、带原因，不半装载），装配失败为 `FAILED`。`plugin_state(tenant_id, plugin_id, status,
   config_version, reason)` 记录该层；`status` ∈ {disabled, enabled, PENDING, FAILED}。

启用/停用 MUST 走 agentext 的依赖拓扑装载与**反序卸载**；工具/hook/trigger/UI 的注册副作用
MUST 在停用时全部撤销（无残留工具、无残留订阅、无残留触发）。

`uninstall` MUST 继续拒绝已启用插件（先 disable）。当插件由已应用的 product pack 持有时，单独
`uninstall` MUST 以类型化 `pack_owned` 错误拒绝；`disable` 仍允许，并 MUST 在 pack 状态中体现为
degradation。卸载整个 pack 走 pack 的审批与顺序，不要求逐插件审批。

#### Scenario: 停用即撤销
- **GIVEN** 一个提供工具 `x` 与 webhook 触发的插件已启用
- **WHEN** 停用它
- **THEN** 模型侧不再有 `x`；触发器不再触发；插件区显示 disabled；无错误残留

#### Scenario: 依赖缺失不装载
- **GIVEN** 插件 B 声明 `requires: [A]`
- **WHEN** A 未启用即启用 B
- **THEN** B 进入 `PENDING` 并给出缺失依赖原因（不半装载）；A 启用后可转 `enabled`

#### Scenario: pack-owned plugin 不能单独卸载
- **GIVEN** 插件 P 由已应用的 pack 持有且当前已禁用
- **WHEN** 操作者调用 `POST /v1/plugins/P/uninstall`
- **THEN** 返回类型化 `pack_owned` 错误，插件与 pack 都不变

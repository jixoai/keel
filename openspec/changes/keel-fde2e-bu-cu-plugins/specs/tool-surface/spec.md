# tool-surface

## ADDED Requirements

### Requirement: 官方插件工具的显式权限映射

官方插件发布的模型工具 MUST 在 `internal/toolsurface` 的权限登记表里有
逐 `(tool, action)` 的显式映射，MUST NOT 仅依赖「未登记工具回落到
`plugin.invoke`」的兜底路径。映射的键 MUST 与插件控制的外部资源相称：
`keel_browser-use_browser` 的每个 action MUST 映射到 `browser.use`，
`keel_computer-use_computer` 的每个 action MUST 映射到 `computer.use`；
`internal/toolauth` MUST 对这两个工具同时要求该专用键与 `plugin.invoke`
（后者证明插件走了安装审批边界），任一缺失 MUST 在 sidecar 被调用前拒绝。

登记表的闭集校验 MUST 继续覆盖这些工具：未知 action、未登记键或未声明的
`(tool, action)` MUST 在装配期失败，MUST NOT 成为首次调用才暴露的错误。

#### Scenario: 专用键缺失

- **WHEN** 调用者持有 `plugin.invoke` 但没有 `browser.use` 或 `computer.use`
- **THEN** 工具调用在授权层被拒绝，sidecar 不收到任何调用，拒绝写审计

#### Scenario: 装配期发现漏登记

- **WHEN** 官方插件新增一个 action 但 `internal/toolsurface` 没有对应声明
- **THEN** 装配期的权限登记表校验失败，进程不进入可运行状态

#### Scenario: 未登记 action 回落正确键

- **WHEN** 模型给 `keel_browser-use_browser` 一个未列出的 action
- **THEN** 授权层仍要求 `browser.use`（专用键的失败关闭默认），工具自身返回
  `unknown_action`，不会因为未知 action 绕过权限

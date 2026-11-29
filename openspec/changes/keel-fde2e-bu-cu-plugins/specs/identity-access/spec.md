# identity-access

## ADDED Requirements

### Requirement: 真实设备控制使用独立权限键

浏览器控制与电脑控制的权限键 MUST 独立于 `plugin.invoke`：
`browser.use` 与 `computer.use` MUST 是高风险的 tenant 级键（无资源关系），
MUST 出现在权限键注册表与内置预设中。`bot-operator` MUST 同时持有这两个键
（它是运行完整内建工具面的预设，且已持有 `plugin.invoke`）；
`tenant-admin` 与 `super-admin` 经由 all-keys 预设获得。自定义权限组 MUST
显式授予对应键，否则对应工具 MUST 在授权层被拒绝。

两个键 MUST NOT 改变插件安装/启用的生命周期审批语义：`plugin.invoke` 仍是
「这个插件被批准安装」的证明，专用键只是额外的设备控制授权。

#### Scenario: 自定义组缺少设备键

- **WHEN** 一个自定义权限组只授予 `plugin.invoke` 而调用浏览器工具
- **THEN** 调用被拒绝，拒绝记录写 `permission.denied`，工具不执行

#### Scenario: 预设拥有完整工具面

- **WHEN** 审查 `bot-operator` 预设
- **THEN** 它持有 `browser.use`、`computer.use` 与 `plugin.invoke`，运行时不因
  新键出现「工具在但永远 403」的静默降级

#### Scenario: 键注册表自检

- **WHEN** 进程启动并执行权限键自检
- **THEN** 两个新键被接受为合法的 `domain.action` 形式、高风险、tenant/all
  作用域，任何拼写或作用域错误使启动失败

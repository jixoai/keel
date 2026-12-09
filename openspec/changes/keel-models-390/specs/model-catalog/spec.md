# Delta: model-catalog — 设置页模型事实行与权限面

> Change keel-models-390 (issue #103 batch 3, P0-2). The settings surface's
> model facts get one vocabulary, a two-segment layout that never clips at 390,
> a 12px prose floor, 44px touch targets, and a permission face that names
> `model.read`.

## ADDED Requirements

### Requirement: 设置页模型事实行使用统一词汇且不得被裁切

Settings › 模型接入 MUST 用同一组词汇呈现每个模型的四段事实：`上下文 {X}`、
`输出上限 {Y}`、`输入价 {CUR} {N}`、`输出价 {CUR} {N}`，以及计价单位
`每 1M tokens`。默认模型卡、Provider 模型行与模型参数对话框摘要 MUST 共用同一个
纯函数产出（`modelFactsOf` / `modelFactsLines`），MUST NOT 各自拼接字符串。

事实行 MUST NOT 使用 `numberOfLines`、`whiteSpace:"pre"` 或 `flexWrap:"nowrap"`；
390 宽下 MUST 采用两段式（能力行、价格行、单位行）纵向排布，1280/1024/1440
允许单行或换行，但四段字段必须完整可见。事实文本的 computed font-size MUST
≥ 12px；`typeScale.key/xs/2xs` 只允许承载数字、机器标识与时间戳。
`contextWindow` 与 `maxOutputTokens` 都未声明时 MUST 写
`上下文未声明 · 输出上限未声明`；价格未声明 MUST 写 `价格未声明`；
免费 MUST 写 `免费` 并省略计价单位。

#### Scenario: 390 首屏四段事实完整

- **WHEN** 视口 390×844、打开 Settings › 模型接入、`scrollTop=0`
- **THEN** 默认模型卡与第一个 Provider 的首个模型都渲染 `上下文`、`输出上限`、
  `输入价`、`输出价`、`每 1M tokens`
- **AND** 每个事实文本叶子的 `getBoundingClientRect().right` ≤ 卡片内容右缘 356
- **AND** `settings-content` 的 `scrollWidth` ≤ `clientWidth + 1`，页面没有横向滚动

#### Scenario: 宽屏允许换行但不裁切

- **WHEN** 视口 1024、1280 或 1440 打开同一页面
- **THEN** 事实行可以换行，但没有任何事实叶子被裁切（`clipped=false`，
  `right` 不超出其卡片内容区）

#### Scenario: 免费与未声明不伪造事实

- **WHEN** 模型声明 `pricing.free:true`
- **THEN** 价格行渲染 `免费`，且不渲染 `USD 0` 或计价单位
- **WHEN** 模型既无价格也无 `free`，但声明 `pricing.notes`
- **THEN** 价格行渲染 `价格未声明（{notes}）`，不渲染 `—`、`null` 或 `0`
- **WHEN** 只有一侧价格为 0（例如 `input:0, output:2`）
- **THEN** 该侧渲染 `输入价免费` / `输出价免费`，不渲染 `USD 0`
- **AND** 另一侧保留其数字，计价单位保留

### Requirement: 模型行与 Provider 操作在 390 满足 44px 触控且正文不落 danger

390/触摸宿主下，模型行的 `参数` 与 Provider 页脚的 `配置` MUST 具备 ≥44×44 的
命中区（视觉可小于 44，命中区不可）。`参数` 在窄屏 MUST 是图标按钮并以
`编辑模型 {名称} 的参数` 作为无障碍名；宽屏 MAY 使用带文字的 ghost 按钮。
事实行正文 MUST 使用 `color.mutedForeground` 或 `color.foreground`；
`color.danger` MUST NOT 承载正文，只允许用于图标、边框与状态点。

#### Scenario: 390 触控目标

- **WHEN** 视口 390 下测量模型行 `参数` 与 Provider `配置`
- **THEN** 两者的命中区宽高均 ≥ 44px
- **AND** `参数` 的无障碍名包含模型显示名

### Requirement: 无 model.read 权限时显示权限面

当权限集**已读取**（`permissionsLoaded()` 为 true，即 whoami 已返回）且不持有
`model.read` 时，Settings › 模型接入 MUST 渲染权限空态，MUST 点名 `model.read`
并说明「联系租户管理员」的恢复路径，MUST NOT 把服务端的裸 403 原文当作页面错误。
权限集尚未读取时（登录流程先发布账号、再等待 whoami；空权限 map 不等于空授权）
MUST 保持正常内容或加载态，MUST NOT 误判为无权限，MUST NOT 闪出权限面。

#### Scenario: 403 / 缺权限

- **WHEN** `permissionsLoaded()` 为 true 且 `can("model.read")` 为 false，打开模型接入
- **THEN** 页面显示 `没有查看模型配置的权限`
- **AND** 说明文本包含 `model.read` 与 `租户管理员`
- **AND** 不显示通用错误的服务端原文

#### Scenario: whoami 未返回的登录窗口

- **WHEN** `finishSignIn` 已发布账号（identity 非空）但 whoami 尚未返回，权限集未读取
- **THEN** 模型接入照常渲染默认模型卡与 Provider 卡
- **AND** 权限面在整个窗口内一次也不出现

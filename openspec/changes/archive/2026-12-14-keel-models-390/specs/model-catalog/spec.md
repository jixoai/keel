# Delta: model-catalog — 设置页模型事实行与权限面

> Change keel-models-390 (issue #103 batch 3, P0-2). The settings surface's
> model facts get one vocabulary, a two-segment layout that never clips at 390,
> a 12px prose floor, 44px touch targets, and a permission face that names
> `model.read`.

## ADDED Requirements

### Requirement: 设置页模型事实行使用统一词汇且不得被裁切

Settings › 模型接入 MUST 用同一组词汇呈现每个模型的四段事实：`上下文 {X}`、
`输出上限 {Y}`、`输入价 {CUR} {N}`、`输出价 {CUR} {N}` 与 `每 1M tokens`。
默认模型卡、Provider 模型行与模型参数对话框摘要 MUST 共用同一个纯函数产出
（`modelFactsOf` / `modelFactsLines`），MUST NOT 各自拼接字符串。

事实行 MUST NOT 使用 `numberOfLines`、`whiteSpace:"pre"` 或 `flexWrap:"nowrap"`；
390 宽下 MUST 按能力行、价格行、单位行纵向排布，1280/1024/1440 允许单行或换行，
四段字段必须完整可见。事实文本的 computed font-size MUST ≥ 12px；
`typeScale.key/xs/2xs` 只允许承载数字、机器标识与时间戳。未声明与免费 MUST 使用
统一的缺省词，MUST NOT 伪造数字或计价单位。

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

#### Scenario: 未声明与免费的事实词

- **WHEN** 模型既未声明 `contextWindow` 也未声明 `maxOutputTokens`
- **THEN** 事实行写 `上下文未声明 · 输出上限未声明`
- **WHEN** 模型未声明价格且没有 `free`
- **THEN** 价格行写 `价格未声明`
- **WHEN** 模型声明 `pricing.free:true`
- **THEN** 价格行写 `免费`，不写计价单位

### Requirement: 每个模型行回答可执行性，Provider 徽标只回答配置事实

Provider 卡的 `已配置/未配置/不可用` 徽标 MUST 只表达配置事实；每个模型行 MUST
另有执行状态徽标，取值为 `可执行` / `未验证` / `不可执行`（§10.4 的推荐措辞，
避免 `可用` 的过度承诺）。语义 MUST 为：`enabled === false` 或
`executable === false` → `不可执行`；`executable === true` → `可执行`；
服务端解析视图未返回该模型或未给出执行事实 → `未验证`。徽标 MUST 与名称、
`参数` 同排，390 下名称过长时截断名称而不是挤走徽标/按钮。

#### Scenario: 凭据不可解析的模型

- **WHEN** Provider 的凭据没有解析、其模型 `executable` 为 false
- **THEN** Provider 徽标仍回答配置事实
- **AND** 该模型行显示 `不可执行`，而不是把 Provider 的 `已配置` 当成可执行

#### Scenario: 正常工作模型

- **WHEN** 模型 `executable` 为 true
- **THEN** 模型行显示 `可执行`
- **AND** 未解析的模型显示 `未验证`

### Requirement: Provider 页脚在 390 保持操作簇右对齐且不孤行

390 下 Provider 页脚 MUST 让凭据事实独占一行，`复制` 与 `配置` 组成一个
不换行、右对齐的操作簇；`配置` MUST NOT 掉到第二行左对齐。低于 560px 时
`复制` MUST 是 44×44 图标按钮（§2.5），`配置` 保持带文字按钮且高度 ≥44。
宽屏 MAY 保持凭据左、操作右的单行布局。

#### Scenario: 长 env 名

- **WHEN** 390 下 Provider 的凭据是较长的 `env:ANTHROPIC_API_KEY`
- **THEN** `复制` 与 `配置` 仍同一行、右对齐，命中区均 ≥44
- **AND** 凭据行不与操作簇争抢宽度

### Requirement: 模型参数对话框首屏可见摘要、能力与价格

模型参数对话框 MUST 在打开时（390）让 `摘要` 标签与四段事实、上下文/最大输出、
价格块出现在首屏；模态、思考档、能力标志与模型家族 MUST 收进默认折叠的
`高级` disclosure（§2.6）。摘要的计价单位 MUST NOT 在 `每` 与 `1M tokens`
之间折行。折叠/展开 MUST NOT 丢失已填内容或触发保存。

#### Scenario: 390 打开对话框

- **WHEN** 390 下打开 `模型参数` 对话框、不滚动
- **THEN** 能看到 `摘要`、`上下文窗口`、`最大输出`、`价格` 输入
- **AND** `可接受的输入`/`思考档` 不可见，展开 `高级` 后才出现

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

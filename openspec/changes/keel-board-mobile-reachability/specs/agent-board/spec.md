# Spec delta: agent-board（keel-board-mobile-reachability）

## ADDED Requirements

### Requirement: Board 窄屏可达性、页签换行与非颜色选中态

Board 客户端在 web 的 `≤767` 视口中 MUST 保证恢复动作与状态选择可达：同步页出站失败
（以及死信）的说明与「重试」MUST NOT 越过视口右边缘、MUST NOT 被祖先的
`overflow-x: hidden` 或滚动容器裁切；队列的九个状态页签 MUST 全部可见、可点，
MUST NOT 依赖横向滚动才能发现「全部」。长文本（如「滞后」指标值）MUST 在卡片内换行，
MUST NOT 造成横向溢出。

状态页签的选中态 MUST 有非仅颜色的指示：换行列表 MUST 在选中页签自己的底边提供
至少 2px 的可见指示线（或等价的非仅颜色标记），其与背景的对比度 MUST 不低于 3:1；
MUST NOT 只靠字重或亮度区分选中。

在 `≥768` 视口中，队列 MUST 保持单行页签与既有的共享指示条，同步失败行 MUST 保持
说明与动作内联的一行布局；窄屏修复 MUST NOT 改变桌面端这些元素的位置。

#### Scenario: 390 出站失败恢复动作在视口与裁切面内

- **WHEN** 390×844 的 web 视口打开 Board › 同步，且存在一条出站失败
- **THEN** 该失败行的说明与「重试」按钮都完整落在视口与滚动容器内，
  按钮 `right ≤ min(视口宽, 滚动容器 right)` 且 `clipped=false`，真实按下后失败行消失

#### Scenario: 390 九态页签全部可见可点

- **WHEN** 390×844 的 web 视口打开 Board › 队列
- **THEN** 九个状态页签在没有横向滚动的情况下全部 `clipped=false`、`right ≤ 页签条 right`，
  至少排成两行，任一页签都没有被压成高而窄的盒子；「全部」可直接按下

#### Scenario: 换行列表的选中页签有 2px 下划线

- **WHEN** 390 的队列页签处于换行模式且某个状态被选中
- **THEN** 选中页签自己的底边出现至少 2px 高、宽度大于 0 的指示线，
  其颜色与页面背景的对比度不低于 3:1；未选中的页签没有该指示线

#### Scenario: 320 长句在卡片内换行

- **WHEN** 320 宽的 web 视口打开同步页，入口的「滞后」指标值是长句
- **THEN** 指标值在卡片内换行（可多行），`right ≤ 卡片 right`，且 `clipped=false`

#### Scenario: ≥768 桌面布局不变

- **WHEN** 1280×900 的 web 视口打开队列与同步页
- **THEN** 队列九个页签在同一行，不渲染窄屏的下划线/托盘，共享指示条位置与修复前一致；
  同步失败行的说明与「重试」仍在同一行，说明 `right ≤ 重试 x`

## MODIFIED Requirements

### Requirement: 客户端五态与 web/TUI 同源

系统 MUST 提供 nsh 的 Board 队列、任务卡与线程界面，web 与 TUI MUST 使用同一份 TSX 与
同一客户端状态源。界面 MUST 覆盖加载、空、错误、权限不足、成功五态，并 MUST 显示任务
状态、owner/by/for、needs、阻塞 kind/reason、结果/原因、租约倒计时与 live tail 连接状态。
动作 MUST 按服务端规则只展示当前调用者允许的操作，但服务端 MUST 在每次写入时重新校验。
Claim token MUST 只保存在客户端内存；刷新或换标签页后 MUST 显示“claim 不在本标签页”的
提示，MUST NOT 从 localStorage 恢复 token。队列 MUST 默认按 oldest first 排序，并支持
状态 tabs、channel/label/owner/for 过滤与分页。

在 web 的 `≤767` 视口中，上述界面 MUST 保证状态 tabs 与恢复动作可达：九个状态页签
MUST 全部可见可点（换行而不是只留横向滚动），出站失败/死信的说明与「重试」MUST NOT
被视口或 `overflow-x: hidden` 裁切；选中页签 MUST 有非仅颜色的至少 2px 指示。在
`≥768` 视口中，MUST 保持单行页签、共享指示条与内联失败行，不得因窄屏修复改变位置。
TUI 与 web MUST 继续共用同一 UI 语义；终端宿主不裁切的差异 MUST 由 web target 的
回归用例单独守护，MUST NOT 以 TUI 的绿灯代替裁切证据。

#### Scenario: 租约倒计时到点

- **WHEN** 客户端显示一个 `claimed` 任务，租约剩余 3 秒后到期
- **THEN** 倒计时归零后行内显示 `lease ran out`，状态按 `ready` 呈现并出现 claim 动作，无需刷新

#### Scenario: 刷新后不冒充持有者

- **WHEN** 用户在持有 claim 的页面刷新
- **THEN** 页面不再显示可 complete/renew 的持有态，而显示“yours, but not from this tab”或可重新 claim

#### Scenario: 五态可达

- **WHEN** 队列分别处于加载、无任务、请求失败、无权限、正常数据
- **THEN** 五种状态都有明确文案与可达的下一步动作（重试/登录/清筛选/新建）

#### Scenario: web 与 TUI 同源

- **WHEN** 同一 BoardQueue 在 nsh web 与 TUI target 渲染
- **THEN** 状态 tabs、筛选、任务行与权限动作一致，平台差异只允许图标/悬停等不可移植项

#### Scenario: 窄屏可达性由 web target 证明

- **WHEN** 390 的 Board 队列或同步页在真实浏览器视口渲染
- **THEN** 恢复动作与九个页签都在视口/裁切面内，选中页签有 2px 指示；
  撤销任一修复时 `nsh test --target web` MUST 失败，而 TUI 用例只作为布局 smoke

# Spec delta: ui-kit（keel-conversation-clipping）

## ADDED Requirements

### Requirement: 会话视口是唯一的正文裁剪盒

会话详情的内容列 MUST 在表头下沿提供 `conversation-viewport` 裁剪盒：
`flex: 1; min-width: 0; min-height: 0; position: relative; overflow: hidden`。
消息行、加载骨架与空态 MUST 是该盒的后代；纵向滚动 MUST 只由盒内的 `List`
承担（该 `List` 仍是唯一纵向滚动写者）。盒的顶边 MUST 不高于表头底边，
任何滚动位置下正文 MUST NOT 绘制到表头矩形内。

盒顶 MAY 提供最多 12px 的渐隐提示（长会话且已离开顶部时），该层 MUST 是
`pointer-events: none`，MUST NOT 抢走正文的命中测试。列表内容 MUST 为顶部渐隐
与焦点环留出 `padding-top: 24px`；`padding-bottom` 取 8px，使滚到底时最上方可见行
不跨过裁剪线（16px 会把最上方行抬起 8px，在 `发布审批` 这类会话上仍会跨线）。

#### Scenario: 1280 与 390 的任意滚动位置
- **GIVEN** 一个内容高于视口的长会话，窗口宽 1280 或 390
- **WHEN** 滚动到 `scrollTop = 236` 或最大滚动位置
- **THEN** `conversation-viewport` 的顶边不低于 `workspace-header` 的底边减 1px
- **AND** 所有未被裁剪的消息文本矩形与表头矩形零交集

#### Scenario: 裁剪盒是唯一滚动视口
- **WHEN** 检查 `conversation-viewport` 与其 `List`
- **THEN** 盒的计算 `overflow` 为 `hidden`，盒内 `List` 是唯一纵向滚动
- **AND** 滚出盒顶的消息文本被标记为被裁剪（`clipped`）

### Requirement: transcript 焦点环绘制在裁剪盒内

transcript 内可聚焦控件（消息操作、思考/工具组折叠触发器、附件下载/重试、
命令卡展开/复制）MUST 通过 `focusStyle` 使用 `outline-offset: -2px`，使 2px 焦点环
绘制在控件边框内、不被盒的 `overflow: hidden` 裁掉。`CollapsibleTrigger` MUST 接受
`focusStyle` 并与 `focusRing()` 合并，MUST NOT 硬编码成不可覆写的单一 focus style。

#### Scenario: 焦点环不被裁剪盒裁掉
- **WHEN** 键盘焦点落在 transcript 内与视口顶边齐平的消息操作上
- **THEN** 2px 焦点环以 `outline-offset: -2px` 绘制在控件边框内，顶部笔画可见
- **AND** `CollapsibleTrigger` 的 `focusStyle` 与 `focusRing()` 合并而不是被覆盖

### Requirement: 工作区表头以实底承字

`workspace-header` MUST 在 `color.background` 实底之上绘制 `color.panel` 色偏、
玻璃高光与 `header-border` 下沿；玻璃色偏层 MUST NOT 承担文字可读性。
表头 MUST 位于会话视口之外（流内兄弟），MUST NOT 以绝对定位覆盖正文。
表头内的高光/色偏层 MUST 是 `pointer-events: none`，其内容层 MUST 绘制在色偏层之上。

#### Scenario: 正文越界一像素
- **GIVEN** 消息内容因反锯齿或回弹越出视口 1px
- **WHEN** 表头与正文同屏
- **THEN** 越界内容在表头实底之后不可见，标题与模型 chip 不叠字

### Requirement: ComposerDock 在视口之外

`ComposerDock` MUST 保持为会话面板的流内兄弟（视口之外），MUST NOT 成为裁剪盒的
子层。横幅或输入框变高时 MUST 只压缩视口高度，MUST NOT 让正文进入表头；
列表的 `maintainVisibleContentPosition` MUST 继续按容器变化补偿阅读位置。

#### Scenario: 失败横幅出现
- **GIVEN** 读者停在历史位置（detached）
- **WHEN** composer 上方的失败横幅出现
- **THEN** 视口变矮，读者当前首行的 `top` 变化 ≤1px
- **AND** 表头矩形内没有正文

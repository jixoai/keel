# Spec delta: ui-kit（keel-conversation-top-veil）

## ADDED Requirements

### Requirement: 会话视口顶边是被薄纱覆盖的边界

会话视口（`conversation-viewport`）的顶边 MUST 是一条渐变薄纱，MUST NOT 出现被硬切
的半个字形。切到顶边的**文字行**在薄纱下的可见残留 MUST 与背景不可分辨（顶边 34px
强段内逐行残影 luma ≤ 背景 + 8，背景 22 时即 ≤ 30）。
薄纱 MUST 覆盖 transcript 支持的**最大文字行盒（line box）**高度，且该上界 MUST 在
spec 中显式声明，不留给实现隐式猜测：transcript 最大文字行盒为 Markdown h1
（`TextView` 内建阅读排版，27px 字号 × 1.25 = 33.75 → 34px）；正文 21、代码块 20、
表格 20 均更小。薄纱高度由该上界推导（`ceil(maxLineBox / 2)` 个 2px 阶梯），
近边 alpha MUST ≥ 0.97 并平滑递减到 0；它是装饰层，MUST 为 `pointer-events: none`，
MUST NOT 拦截正文的命中测试。

**支持的内容边界（显式）**：上述 34px 上界只约束**文字行**。Markdown/HTML 内联媒体
（`<img>`，含显式 `height`/样式）是块级内容，MAY 高于 34px；薄纱不对媒体做「半个
字形」声明。媒体 MUST 由 `conversation-viewport` 的 `overflow: hidden` 在顶边裁切，
MUST NOT 绘制进表头；证据 MUST 含一个跨顶边的高媒体状态（媒体高 > 34px、确实跨过
`y=96`、视口 `overflow-y: hidden|clip`（实测 NSH web 投影为 `clip`）、顶边上方命中测试
不落在媒体上）。

若未来渲染器引入更高**文字**行盒，MUST 同步抬高此上界（web 套件的「薄纱高 ≥ 最大
行盒」断言会失败提醒）；引入更高媒体不改变该文字上界，但 MUST 保持上述裁切断言。
薄纱 MUST 只在长会话且已离开顶部时出现；短会话 MUST NOT 显示。

键盘焦点进入 transcript 时薄纱 MAY 挂起，以便 `outline-offset: -2px` 的焦点环以全对比
绘制；挂起 MUST 由视口的 focus-in/focus-out 事件驱动，MUST NOT 由滚动位置猜测。

#### Scenario: 半行正好落在边界
- **GIVEN** 一条 footer 行（`完成 · 800ms · …`）被滚到视口顶边
- **WHEN** 在 1280 或 390 上观察 clip 顶边起整个 34px 强段
- **THEN** 每行残影 luma ≤ 30（背景 22 + 8），与背景不可分辨
- **AND** 正文仍可从薄纱下滚动，命中测试不受影响

#### Scenario: 标题行被切在顶边
- **GIVEN** 一条 34px 行盒的 h1 行被滚到与顶边相交
- **WHEN** 薄纱按 transcript 最大文字行盒抬高后观察顶边
- **THEN** 顶边强覆盖段 ≥ 该行盒高度，残影同样 ≤ 背景 + 8

#### Scenario: 高媒体跨过顶边
- **GIVEN** 一条 120px 高的内联 `<img>` 被滚到跨过 `y=96`
- **WHEN** 在 1280 或 390 上观察顶边
- **THEN** 媒体被视口裁切（`overflow-y: hidden|clip`），顶边上方命中测试不落在媒体上；
  薄纱不对媒体作「半字形」声明

#### Scenario: 焦点环与薄纱
- **GIVEN** 键盘焦点落在与顶边齐平的 transcript 控件
- **WHEN** 焦点进入视口
- **THEN** 薄纱挂起，焦点环顶部笔画以全对比可见；焦点离开后薄纱恢复

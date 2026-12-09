# Spec delta: ui-kit（keel-conversation-top-veil）

## ADDED Requirements

### Requirement: 会话视口顶边是被薄纱覆盖的边界

会话视口（`conversation-viewport`）的顶边 MUST 是一条渐变薄纱，MUST NOT 出现被硬切
的半个字形。切到顶边的字形在薄纱下的可见残留 MUST 与背景不可分辨（顶边 12px 内
残影 luma ≤ 背景 + 8，背景 22 时即 ≤ 30）。
薄纱 MUST 覆盖 transcript 支持的**最大行盒（line box）**高度，且该上界 MUST 在 spec
中显式声明，不留给实现隐式猜测：transcript 最大行盒为 Markdown h1（`TextView` 内建
阅读排版，27px 字号 × 1.25 = 33.75 → 34px）；正文 21、代码块 20、表格 20 均更小。
薄纱高度由该上界推导（`ceil(maxLineBox / 2)` 个 2px 阶梯），近边 alpha MUST ≥ 0.97
并平滑递减到 0；它是装饰层，MUST 为 `pointer-events: none`，MUST NOT 拦截正文的命中测试。
若未来渲染器引入更高行盒，MUST 同步抬高此上界（web 套件的「薄纱高 ≥ 最大行盒」
断言会失败提醒）。
薄纱 MUST 只在长会话且已离开顶部时出现；短会话 MUST NOT 显示。

键盘焦点进入 transcript 时薄纱 MAY 挂起，以便 `outline-offset: -2px` 的焦点环以全对比
绘制；挂起 MUST 由视口的 focus-in/focus-out 事件驱动，MUST NOT 由滚动位置猜测。

#### Scenario: 半行正好落在边界
- **GIVEN** 一条 footer 行（`完成 · 800ms · …`）被滚到视口顶边
- **WHEN** 在 1280 或 390 上观察 clip 顶边起 12 行
- **THEN** 每行残影 luma ≤ 30（背景 22 + 8），与背景不可分辨
- **AND** 正文仍可从薄纱下滚动，命中测试不受影响

#### Scenario: 标题行被切在顶边
- **GIVEN** 一条 34px 行盒的 h1 行被滚到与顶边相交
- **WHEN** 薄纱按 transcript 最大行盒抬高后观察顶边
- **THEN** 顶边强覆盖段 ≥ 该行盒高度，残影同样 ≤ 背景 + 8

#### Scenario: 焦点环与薄纱
- **GIVEN** 键盘焦点落在与顶边齐平的 transcript 控件
- **WHEN** 焦点进入视口
- **THEN** 薄纱挂起，焦点环顶部笔画以全对比可见；焦点离开后薄纱恢复

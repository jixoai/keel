# ui-kit Specification

## Purpose
Keel 的 UI kit：以 shadcn/ui（zcode 的 radix-mira + neutral + lucide 语汇）为唯一来源逐件复刻实际使用的组件，每件提供 props 表、默认/禁用/错误状态、键盘可达性与主题令牌取值；外壳/内容列参数与 zcode 对齐，Gallery 覆盖三档视口，消费者受门禁约束。

## Requirements

### Requirement: 组件复刻清单与状态完整

`web/src/ui/kit` MUST 以 shadcn/ui（zcode 的 `radix-mira` + neutral + lucide 语汇）为唯一来源，
逐件复刻项目实际使用的组件；每件 MUST 提供：props 表、默认/禁用/错误（或空）三种状态、
键盘可达性（桌面与 TUI 均可操作）、主题令牌取值（不出现硬编码 hex）。

#### Scenario: 组件在 TUI 与 Web 同源
- **WHEN** 同一个屏幕在 `nsh run --target tui` 与 web 产物中渲染
- **THEN** 页面骨架、层级与交互一致（平台差异只允许图标位图/悬停态这类不可移植项）

#### Scenario: 组件不可用状态可达
- **WHEN** 组件被置为 disabled 或 error
- **THEN** 视觉与可访问性都表达该状态（不靠颜色单一通道），TUI 中表现为不可聚焦

### Requirement: 工作区内容列参数与 zcode 对齐

工作区内容列（WorkNavigation + 主列 + 可选 SessionStatusPane）MUST 采用 zcode 实测的内容参数：

| 项 | 值 |
|---|---|
| 会话列表列默认/最小宽 | 296px / 264px（`paneWidth.secondaryNav`） |
| 会话列表列最大宽 | min(400px, 容器宽 50%) |
| 列表列键盘步长 | 16px（聚焦手柄时左右键） |
| 列表列折叠 | 内容页不折叠；NativeShell 一级侧栏自行折叠（S2-C 残余：<360 自动折叠与 4px 条已删除） |
| 拖拽手柄 | 4px band，hover/active 时出现 0.5px 指示线，`ew-resize` |
| 列宽持久化 | `keel:pane:secondary-nav-width-px` / `keel:pane:extension-rail-width-px` |
| 主区最小宽 | 320px |
| 右侧面板 | 展开 45%、收起 0、min 240px、max 65% |
| 单列断点 | 767px（≤767 内容页为单列） |
| 自动折叠 | 会话列 <480px 收右面板；300ms 去抖；列表列不自动收 |
| 内容表头带 | `workshop.headerHeight`（52px，Work 列/草稿/插件带） |

#### Scenario: 列表列可拖动且持久化
- **GIVEN** 宽屏（≥768）
- **WHEN** 拖动会话列表列的手柄
- **THEN** 宽度实时变化并被 clamp 在 [264, min(400, 容器 50%)]；刷新后宽度保持

#### Scenario: 自动折叠只收右面板
- **GIVEN** 右面板展开、会话列 460px
- **WHEN** 窗口继续变窄
- **THEN** 右面板收起（300ms 去抖，无抖动）；会话列表列保持为列，不折叠成条

#### Scenario: 列表列不提供收起条
- **WHEN** 检查工作区内容列
- **THEN** 没有 4–6px 收起条或自绘折叠按钮；折叠属于 NativeShell 一级侧栏

### Requirement: 内容列与设置参数与 zcode 对齐

`ConversationColumn` / 设置内容面 / `ComposerDock` MUST 采用 zcode 实测的内容参数：

| 项 | 值 |
|---|---|
| 对话列宽 | 草稿/空态 max-w-2xl；≥864 max-w-4xl；≥1280 max-w-6xl 且左移 168px |
| 设置内容面 | 全局主侧栏 + NativeShell secondaryNav 分组列；h-12 面包屑 + 内容页签；内容列 max-w-4xl；无独立分组栏/分区栏/内容卡 |
| 分割条 | 内容列 4px band + 0.5px 指示线；不依赖圆角面板（旧 workspace 面板圆角/收起条随壳删除） |
| 输入区 | sticky dock；输入壳 rounded-2xl / border / p-3 / focus ring |

#### Scenario: 对话列三档
- **WHEN** 视口 800 / 1200 / 1440
- **THEN** 对话列依次为 max-w-4xl / max-w-4xl / max-w-6xl 左移档位，且不与右侧状态栏重叠

#### Scenario: 设置二级导航与页签
- **WHEN** 视口 ≥768（NativeShell 非手机布局）
- **THEN** 设置分组在 shell 的 secondaryNav 中，内容区显示分区页签、面包屑与不超过
  max-w-4xl 的内容列；390/手机隐藏 secondaryNav，由内容首页承载分组与返回
- **AND** 不挂载独立分组栏、分区栏或玻璃内容卡

### Requirement: 视觉令牌对齐

`web/theme.json` MUST 提供 zcode `theme-zai-dark` 的等价令牌：字号刻度（base 14 / sm 12 / xs 10 /
2xs 9）、圆角（6/12/16）、背景三档（bg / header·panel·tab / card·popover·input·menu）、
边框（10% 白）、brand、accent、success/warning/danger 与 surface/hover/selected 叠色。
页面 MUST NOT 出现硬编码 hex（除 theme 文件本身与图标位图）。

#### Scenario: 无硬编码颜色
- **WHEN** 审查 `web/src/screens/**` 与 `web/src/ui/kit/**`
- **THEN** 颜色全部来自主题令牌（脚本可检）

### Requirement: Gallery 与三档视口

MUST 提供 `/kit` gallery：每件组件以 390/768/1280 三档视口渲染，含默认/禁用/错误状态；
gallery MUST NOT 出现在产品导航中（仅开发/评审入口）。

#### Scenario: 组件全覆盖
- **WHEN** 打开 `/kit` 并用 390/768/1280 各截一张
- **THEN** 组件清单里的每一件都出现且无溢出/裁切

### Requirement: 门禁与消费者约束

MUST 提供 `scripts/kit-gate.sh`（`nsh check` + kit TUI 测试 + gallery 三档截图断言）与
`scripts/kit-imports.mjs`（screens 只能从 kit 公共出口导入；出现手搓壳布局即失败）。
`nsh test --target tui` 既有 7 条 MUST 保持绿。

#### Scenario: 违规手搓布局被拦
- **WHEN** 某个 screen 直接摆出侧栏/面板壳（不经 kit）
- **THEN** `kit-imports` 以非零退出并指出文件与行

#### Scenario: 组件回归被拦
- **WHEN** 某个kit 组件在 TUI 下渲染异常或 gallery 缺件
- **THEN** `kit-gate.sh` 非零退出

### Requirement: 本批新增/改动的交互面只走 useMotion() 与 motion 令牌

**范围**：本批新增或改动的交互面（`Button`、会话行、books `PressRow`、
`Card` 的可选反馈 API、`Dialog`/`AlertDialog` 的原生入口）。要求 MUST NOT 被读成
全仓规则：仓库仍有既有的 transition 字面量（`switch.tsx`、`kit/layout/composer-dock.tsx`、
`kit/layout/resizable.tsx`、`kit/layout/sidebar.tsx`、
`src/ui/primitives.tsx`、`src/screens/messages.tsx`、
`src/open-intelligent/ui/selection.tsx`），它们是 batch-2 债务（`design.md` §D8 与
`keel-motion-batch2`），MUST NOT 被本要求判为合规。

上述批次的交互面反馈 MUST 通过 `useMotion()` 取得样式片段，MUST NOT 另写
`transitionProperty`/`transitionDuration` 字符串或第二套时长表。时长与曲线
MUST 只读 `motion` 令牌（`fast=120ms`、`ease.standard`），MUST NOT 写死新的数值。
反馈 MUST 只改变 `transform` 与 `opacity`，MUST NOT 改变布局盒、尺寸、图标或文本。

`reduceMotion()` 为真时，`transition()` 的时长 MUST 为 0、`active()` MUST 去掉
transform（只留 opacity）、`lift()` MUST 返回 `null`、`overlayAnimation()` MUST
返回 `"none"`；交互本身（按压、开合、关闭、焦点）MUST 保持可用。

#### Scenario: 正常动态片段

- **WHEN** 系统未要求减弱动态，组件读取 `useMotion()`
- **THEN** `transition()` 返回 120ms + `cubic-bezier(0.2, 0, 0, 1)`，
  `active(0.98)` 返回 `scale(0.98)` + opacity，`lift()` 返回 `translateY(-1px)`，
  `overlayAnimation()` 返回 `"fade"`

#### Scenario: 减弱动态片段

- **WHEN** 系统要求减弱动态
- **THEN** `transition().transitionDuration` 为 0、`active()` 无 transform、
  `lift()` 为 `null`、`overlayAnimation()` 为 `"none"`
- **AND** 按压仍产生 opacity 反馈，Dialog/Sheet 仍能打开与关闭

#### Scenario: 反馈不移动布局

- **WHEN** 在会话行、Button 或任务卡上按压/悬停
- **THEN** `offsetWidth`/`offsetHeight` 与静止态相同（`getBoundingClientRect()`
  可以被 `scale()` 改变，不得作为布局判据）

### Requirement: 玻璃面只过渡 opacity

带 `backdrop-filter` 的玻璃面（`Card` 及其消费者）MUST 只声明 opacity 过渡；
MUST NOT 对 transform 做逐帧插值，因为那会让浏览器每帧重栅格化模糊背景。
玻璃卡上的颜色/边框强调可以立即生效，MUST NOT 以「长任务测量通过」替代该约束。

`Card` 的 `hoverStyle`/`activeStyle`/`onPress` API 在本批引入时**没有产品调用点**：
它是 API 契约，活体证据是 gallery 的 `Card · press` 单元（`testID:
gallery-card-press`），MUST NOT 把该 API 写成已上产品的行为。

#### Scenario: 玻璃卡悬停（gallery 交互单元）

- **WHEN** 指针悬停/按住在 gallery 的 `gallery-card-press`（真实交互 `Card`）上
- **THEN** 该元素的 `transition-property` 只含 `opacity`（不含 `transform`），
  按压面只改 `opacity`，`transform` 保持 `none`，布局盒不变

#### Scenario: 任务卡是容器

- **WHEN** 指针悬停在没有 `onPress` 的 `BoardTaskCard` 上
- **THEN** 卡片没有 hover 抬升、没有 transition、`transform` 保持 `none`

### Requirement: 覆盖层进入入口与减弱动态一致

`Dialog`/`AlertDialog` MUST 向原生层传
`animation={useMotion().overlayAnimation()}`：正常动态 `fade`，减弱动态 `none`。
进入过程 MUST NOT 位移卡片，焦点 MUST 进入层内，Esc MUST 关闭。

`Sheet` 的开合 MUST 使用原生 `SheetMotion`（从 `side` 滑入 + 遮罩淡入），其减弱
动态 MUST 由原生 `reduceMotion()` 收敛为「首帧即终态」。`nsh/base` 的
`SheetProps` 没有 `animation` 字段时，kit MUST NOT 伪造该属性或声称 Sheet 与
Dialog 走同一 `overlayAnimation()` 入口；覆盖率与证据 MUST 如实写成
「Dialog/AlertDialog 统一入口；Sheet 原生 motion」。

#### Scenario: 正常动态对话框

- **WHEN** 打开设置里的 Provider 配置对话框
- **THEN** 原生层收到的 `animation` 为 `"fade"`，首帧透明度小于 1，稳定后为 1，
  卡片 rect 在进入过程中不变

#### Scenario: 减弱动态对话框

- **WHEN** 在 `prefers-reduced-motion: reduce` 下打开同一对话框
- **THEN** 原生层收到的 `animation` 为 `"none"`，首帧即全不透明，仍可读、Esc 仍关闭

#### Scenario: 减弱动态 Sheet

- **WHEN** 在 `prefers-reduced-motion: reduce` 下打开任务筛选 Sheet
- **THEN** 面板首帧即位于稳定位置（无滑入位移），仍可关闭

### Requirement: 按压不得丢焦点环

交互面的 `activeStyle` MUST NOT 覆盖 `focusStyle` 的 outline 属性
（`outline-style`/`outline-width`/`outline-color`）；按下已聚焦的 Button 或列表行时，
焦点环 MUST 仍然可见，且按压的 transform/opacity MUST 同时生效。

#### Scenario: 焦点态按住会话行

- **WHEN** 键盘焦点落在会话行，指针在行上按下并保持
- **THEN** `transform` 出现 `matrix(0.996…)`，同时 `outline-style` 仍为 `solid`、
  `outline-width` 仍为 `2px`

### Requirement: 只有可按面才有悬停反馈

没有 `onPress` 的表面 MUST NOT 声明 hover 抬升或其它暗示可点击的指针反馈。
`Card` 的 `hoverStyle`/`activeStyle`/`onPress` API MAY 保留给可按卡片，但纯容器
MUST 不声明 transition。

#### Scenario: 非可按任务卡

- **WHEN** 指针悬停在 `BoardTaskCard`（无 `onPress`）上
- **THEN** `transform` 为 `none`、`transition-property` 不含 transform

### Requirement: 动效证据必须可复算且口径如实

动效证据 MUST 由脚本生成；before/after 的源码提交 MUST 显式传入并在仓库中可达
（且为 HEAD 的祖先），MUST NOT 引用 force-push 后不可达的 SHA。
`UNCOVERED` MUST 由磁盘上声明的 before/after 帧与断言结果计算，MUST NOT 使用手写
空数组或恒真断言。像素对照的 crop MUST 使用同一 viewport 矩形（由静止态
`offsetWidth`/`offsetHeight` 推导），MUST NOT 使用被 transform 改变的
`getBoundingClientRect()` 尺寸。减弱动态 MUST 以状态（无 transform、原生
`animation` 值、首帧几何）判定，MUST NOT 以被运行时 `.nsh-reduce` 掩盖的 computed
duration 判定。两构建视觉相同的帧 MUST 标注为「未变」，MUST NOT 叙述成新增的
视觉变化。

#### Scenario: 对话框的 before 口径

- **GIVEN** before 构建的 `dialog.tsx` 已写死 `animation="fade"`
- **WHEN** 比较 before/after 的正常动态稳定帧
- **THEN** 两帧 sha256 相同，报告说明「before 已淡入，本批只统一入口与
  reduced-motion 的 `fade → none`」

#### Scenario: 覆盖率为零

- **WHEN** 证据脚本声明每个改动视觉面所需的 before/after 帧
- **THEN** 任一帧缺失或对应断言失败时 `UNCOVERED` 大于 0 并以非零码退出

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
- **THEN** `conversation-viewport` 的顶边不低于 NativeShell 工具条（`native-toolbar`）的底边减 1px
- **AND** 所有未被裁剪的消息文本矩形与工具条矩形零交集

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

### Requirement: 工作区标题由 NativeShell 工具条承字

工作区标题、副标题（桌面运行状态 / 单列模型事实）与返回入口 MUST 由 pinned sg
`NativeShell` 的 `title`/`subtitle`/`toolbarLeading` 槽承载；MUST NOT 再绘制 Keel
`workspace-header` 自定义表头或色偏层。工具条是 sg 自己的实底/材质，正文 MUST 位于
工具条矩形之外（流内内容列），任何滚动位置都不得绘制进工具条。

#### Scenario: 正文越界一像素
- **GIVEN** 消息内容因反锯齿或回弹越出视口 1px
- **WHEN** 工具条与正文同屏
- **THEN** 越界内容在 sg 工具条之后不可见，标题与模型 chip 不叠字

#### Scenario: 旧自定义表头不存在
- **WHEN** 检查 1280/390 的工作区
- **THEN** 没有 `workspace-header` 节点或其色偏/玻璃高光层；标题位于 `native-shell-title`

### Requirement: ComposerDock 在视口之外

`ComposerDock` MUST 保持为会话面板的流内兄弟（视口之外），MUST NOT 成为裁剪盒的
子层。横幅或输入框变高时 MUST 只压缩视口高度，MUST NOT 让正文进入表头；
列表的 `maintainVisibleContentPosition` MUST 继续按容器变化补偿阅读位置。

#### Scenario: 失败横幅出现
- **GIVEN** 读者停在历史位置（detached）
- **WHEN** composer 上方的失败横幅出现
- **THEN** 视口变矮，读者当前首行的 `top` 变化 ≤1px
- **AND** 表头矩形内没有正文

### Requirement: 会话视口顶边是被薄纱覆盖的边界

会话视口（`conversation-viewport`）的顶边 MUST 是一条渐变薄纱，MUST NOT 出现被硬切
的半个字形。切到顶边的**文字行**在薄纱下的可见残留 MUST 与背景不可分辨（顶边 34px
强段内逐行残影 luma ≤ 背景 + 8，背景 22 时即 ≤ 30）。薄纱 MUST 覆盖 transcript 支持的
**最大文字行盒（line box）**高度，且该上界 MUST 在 spec 中显式声明；transcript 最大
文字行盒为 Markdown h1（`TextView` 内建阅读排版，27px 字号 × 1.25 = 33.75 → 34px）。
薄纱高度由该上界推导（`ceil(maxLineBox / 2)` 个 2px 阶梯），近边 alpha MUST ≥ 0.97
并平滑递减到 0；它是装饰层，MUST 为 `pointer-events: none`，MUST NOT 拦截正文的命中测试。
薄纱 MUST 只在长会话且已离开顶部时出现；短会话 MUST NOT 显示。

#### Scenario: 半行正好落在边界
- **GIVEN** 一条 footer 行（`完成 · 800ms · …`）被滚到视口顶边
- **WHEN** 在 1280 或 390 上观察 clip 顶边起整个 34px 强段
- **THEN** 每行残影 luma ≤ 30（背景 22 + 8），与背景不可分辨
- **AND** 正文仍可从薄纱下滚动，命中测试不受影响

#### Scenario: 标题行被切在顶边
- **GIVEN** 一条 34px 行盒的 h1 行被滚到与顶边相交
- **WHEN** 薄纱按 transcript 最大文字行盒抬高后观察顶边
- **THEN** 顶边强覆盖段 ≥ 该行盒高度，残影同样 ≤ 背景 + 8

### Requirement: 薄纱只约束文字行，媒体由视口裁切

上述 34px 上界只约束**文字行**。Markdown/HTML 内联媒体（`<img>`，含显式
`height`/样式）是块级内容，MAY 高于 34px；薄纱不对媒体做「半个字形」声明。媒体 MUST
由 `conversation-viewport` 的 `overflow: hidden` 在顶边裁切，MUST NOT 绘制进表头；
证据 MUST 含一个跨顶边的高媒体状态（媒体高 > 34px、确实跨过 `y=96`、视口
`overflow-y: hidden|clip`、顶边上方命中测试不落在媒体上）。

若未来渲染器引入更高**文字**行盒，MUST 同步抬高此上界（web 套件的「薄纱高 ≥ 最大
行盒」断言会失败提醒）；引入更高媒体不改变该文字上界，但 MUST 保持上述裁切断言。

#### Scenario: 高媒体跨过顶边
- **GIVEN** 一条 120px 高的内联 `<img>` 被滚到跨过 `y=96`
- **WHEN** 在 1280 或 390 上观察顶边
- **THEN** 媒体被视口裁切（`overflow-y: hidden|clip`），顶边上方命中测试不落在媒体上；
  薄纱不对媒体作「半字形」声明

### Requirement: 键盘焦点时薄纱可挂起

键盘焦点进入 transcript 时薄纱 MAY 挂起，以便 `outline-offset: -2px` 的焦点环以全对比
绘制；挂起 MUST 由视口的 focus-in/focus-out 事件驱动，MUST NOT 由滚动位置猜测。

#### Scenario: 焦点环与薄纱
- **GIVEN** 键盘焦点落在与顶边齐平的 transcript 控件
- **WHEN** 焦点进入视口
- **THEN** 薄纱挂起，焦点环顶部笔画以全对比可见；焦点离开后薄纱恢复

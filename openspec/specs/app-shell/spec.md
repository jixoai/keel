# app-shell Specification

## Purpose
Keel 网页客户端的应用外壳与信息架构：zcode 同构的三区布局（会话栏、主区、右侧状态栏）、窄屏单列/抽屉与全局命令面板，覆盖会话列表、对话面、输入区、设置面与插件面；同一信息架构在 web 与 TUI 保持同等结构与回归。

## Requirements

### Requirement: 应用外壳与信息架构

应用 MUST 采用 zcode 同构外壳：左侧一级导航（桌面为 208px 的可收起带文字列表，
用 `paneWidth.leftNav`；Phase 1 #228 的无拖动条款保持不变）+ 二级导航/会话列表栏
（264px 起、可拖动、可折叠）+ 主区（≥320px）+ 右侧状态栏（≥1280 显示，45% 展开、
可收起）；窄屏 ≤767px 为单列/抽屉，一级导航移动到底部；标题栏 h-12；全局 Command
Palette（Cmd/Ctrl+K）承载会话切换/模型切换/设置/插件入口。路由与能力门禁不因本
外壳调整改变。

#### Scenario: 宽屏三区
- **WHEN** 1280 视口打开 Harness
- **THEN** 一级导航列表、会话列表栏、对话列与右侧状态栏同屏；收起会话列表栏后主区占满
  且对话列按 zcode 宽度档位重排

#### Scenario: 窄屏单列
- **WHEN** 视口 ≤767
- **THEN** 只显示一个主视图（列表/对话/设置），返回路径显式；无横向滚动
- **AND** 一级导航在底部以最多 4 项 + 「更多」呈现

### Requirement: 会话列表

会话行 MUST 显示标题（未命名＝「新会话 · 相对时间」）、预览、时间与状态（等待确认/失败/运行中），
MUST NOT 出现裸 session id、MUST NOT 出现任何演示/演示数据入口；支持搜索、新建、删除。
删除 MUST 为软删除（归档）：删除后会话从列表消失，服务端 MUST 保留其事件账本与运行记录
（计量/审计真值不可抹）；删除对不存在或跨租户的会话 MUST 404；重复删除 MUST 幂等成功。

#### Scenario: 无演示入口
- **WHEN** 在任意页面全文检索「演示 / demo / fixture / 切到演示」
- **THEN** 产品 UI 无命中（fixture 仅 `?fixture=1` 开发态可用，且不渲染任何入口）

#### Scenario: 删除会话（软删除）
- **WHEN** 客户端对某会话发起 DELETE
- **THEN** 返回成功；`GET /v1/sessions` 不再包含该会话；该会话的事件仍可按 id 读取（账本保留）

#### Scenario: 跨租户删除
- **WHEN** 用不属于当前租户的会话 id 发起 DELETE
- **THEN** 404；该会话在它自己的租户列表不受影响

#### Scenario: 重复删除幂等
- **WHEN** 对同一会话连续 DELETE 两次
- **THEN** 两次都成功（第二次不报错、不改动任何账本行）

### Requirement: 对话面

对话 MUST 包含：用户气泡、助手内容（单一流式来源）、工具家族卡（摘要行 + 折叠详情、结果先行）、
审批/问询卡、错误横幅（输入框上方、可关闭可重试）、引导行（流末尾）、身份行（provider/model）、
回合操作（复制/重试/时间）。流式与已提交文本 MUST 同一条渲染路径。

#### Scenario: 错误可恢复
- **GIVEN** 回合失败
- **WHEN** 打开该会话
- **THEN** 输入框上方出现原因（逐字来自账本）与重试；重试后横幅消失、旧回合保留

### Requirement: 输入区

输入区 MUST 为 sticky dock：多行输入、附件、队列/引导切换、停止/发送、模式切换；
发送失败 MUST 把草稿与附件还给用户；空态建议 MUST 只预填不发送。

#### Scenario: 草稿不丢
- **WHEN** 发送失败
- **THEN** 输入的文本与附件原样回到输入区，错误由横幅说明

### Requirement: 设置面

设置 MUST 为分栏结构（icon rail 68→268 + 内容卡 + 面包屑 + 内容列 max-w-4xl），分区
至少：通用、外观、模型与 Provider、密钥、插件、快捷键、关于。
模型/Provider MUST 以结构化表单呈现；原始 JSON 只在「高级」折叠内。
密钥 MUST 只输入不回读。

#### Scenario: 配置不越界
- **WHEN** 浏览工作区（非设置面）
- **THEN** 除「本会话模型」chip 外不出现任何配置项

### Requirement: 插件面与 TUI 行为

插件面 MUST 列出已装/可装/创造模式入口与插件状态；在 Web 目标点击插件 MUST 打开其 WebView 页面；
在 TUI 目标点击插件 MUST NOT 试图内联渲染插件 UI，而是打开浏览器（`openUrl`），
无法打开时 MUST 给出可点击的 URL 文本。

#### Scenario: TUI 插件入口
- **WHEN** 在 TUI 中打开某个插件
- **THEN** 不渲染插件 Web UI；调用 openUrl（或打印 URL）；返回后 TUI 状态不变

### Requirement: 同等结构与回归

同一份代码 MUST 同时服务 web 与 TUI；既有 TUI 验收（7 条）MUST 保持绿，
且新增：外壳布局、设置分栏、插件入口三条断言。

#### Scenario: 结构一致
- **WHEN** 分别在 web 与 TUI 打开同一会话
- **THEN** 头部/消息/输入区层级一致（平台差异仅图标与悬停）

### Requirement: Native glass surfaces stay readable

On a native target the app MUST NOT ask the platform for a backdrop blur: the
native renderer samples the window material, not the app background, which
washes every glass surface toward light grey and destroys contrast. Glass
surfaces MUST keep their translucent fill, rim and shadow, composited over the
app background; the web target keeps its backdrop blur.

#### Scenario: native login gate
- **WHEN** the login gate renders on macOS or Windows
- **THEN** its card and header carry no `backdropFilter`
- **AND** the card text has at least 4.5:1 contrast against the card fill

#### Scenario: web login gate unchanged
- **WHEN** the login gate renders in a browser
- **THEN** the glass card still carries the configured backdrop blur
- **AND** its computed colors match the pre-change values

#### Scenario: one gate for every kit surface
- **WHEN** a kit component or an app screen needs a blurred glass finish
- **THEN** it calls the kit's `glassBlur()` helper
- **AND** no kit component or app screen passes its own raw blur string

The vendored `web/src/open-intelligent/` copy is upstream-owned; it keeps the
upstream blur until `open-intelligent-nsh` adopts the same platform gate.

### Requirement: The command palette is a one-line search surface

The global command palette (Mod+K) MUST render every row on one line: a long
session title MUST ellipsize, never wrap inside its row, and MUST NOT draw over
the rows above or below. The drawn row and the native item MUST share one named
height. The search bar MUST be one surface: a transparent, borderless input
with one bottom rule inside the card. The card MUST meet the viewport with the
Dialog's own insets and MUST NOT clip a row or the search field at 1440, 1024,
768 or 390.

#### Scenario: a 60-rune session title

- **WHEN** a session whose derived title is at the server's 60-rune limit
  appears in the palette at 390 or 1440
- **THEN** the row is one line with an ellipsis
- **AND** the row's text box stays inside its row box, and the row starts at or
  after its predecessor's end

#### Scenario: a phone's touch floor

- **WHEN** the palette renders at 390
- **THEN** the search field and every row are at least 44px tall
- **AND** every row still spans the list's width as one press target

#### Scenario: shared row height

- **WHEN** the palette renders on a pointer layout or at 390
- **THEN** the drawn row and the native item share the named height, 32px on a
  pointer layout and the 44px touch floor below 768

#### Scenario: one search surface

- **WHEN** the palette's search bar renders
- **THEN** it is a transparent, borderless input with one bottom rule inside
  the card, not a form-field shell inside a second bordered bar

### Requirement: The palette covers its states and keeps the keys

The palette MUST have a designed face for idle, typing/results, loading,
empty and error. The search field MUST hold the keyboard focus on open; Up/Down
MUST move the visible highlight; Escape MUST clear a query first and close on
the next press. The palette MUST NOT change the session list's search semantics:
the local filter and the bounded message search's 250ms debounce stay as they
are.

#### Scenario: designed states

- **WHEN** the palette is idle, reading the command catalog, or the 命令
  group's read fails
- **THEN** idle shows all groups, loading shows the catalog read in the search
  suffix, and error shows the failed-read row
- **AND** typing shows the native label and keyword filter

#### Scenario: the empty state

- **WHEN** the query matches no row
- **THEN** the kit's empty state is shown with a next-step sentence
- **AND** the search field still holds the focus

#### Scenario: Escape in two stages

- **WHEN** the palette is open with a query and Escape is pressed
- **THEN** the query clears and the full list returns
- **WHEN** Escape is pressed again
- **THEN** the palette closes

#### Scenario: arrow keys move the highlight

- **WHEN** the palette is open and ArrowDown is pressed
- **THEN** the next row carries the highlight wash and the search field keeps
  the focus
- **WHEN** ArrowUp is pressed
- **THEN** the highlight returns to the previous row

### Requirement: 外壳材质按宿主解析

一级导航、二级导航与系统栏 MUST NOT 绘制不透明的假玻璃；其表面 MUST 由一个显式的
材质计划决定，计划 MUST 只使用运行时已暴露的窗口/视图材质 API。

#### Scenario: macOS 26 以上
- **WHEN** macOS 26+ 的原生宿主渲染外壳
- **THEN** 一级导航与系统栏使用 Liquid Glass（`glassEffect` + `glassTintColor`）并带主题 tint

#### Scenario: macOS 26 以下
- **WHEN** macOS 26 以下的原生宿主渲染外壳
- **THEN** 一级导航使用 `NSVisualEffectView` 的 `sidebar` 材质、系统栏使用 `headerView`
  材质，窗口透明以显示桌面材质

#### Scenario: Windows 11
- **WHEN** Windows 11 的原生宿主渲染外壳
- **THEN** 窗口以 Mica 为背景（`transparent` + `backdrop: "window"`），外壳表面不再绘制不透明底色

#### Scenario: 原生不声明 backdropFilter
- **WHEN** 任何原生宿主渲染外壳
- **THEN** 表面不声明 `backdropFilter`（原生以窗口材质代替背景模糊）

#### Scenario: 原生可调整面板（nsh 0.9.0 的已知缺口）
- **WHEN** 二级导航是原生 `ResizablePanel` 且宿主为 macOS
- **THEN** 面板仍绘制自身的不透明表面，因此只承载材质 tint，不采样窗口材质
- **AND** 该缺口 MUST 在实现文档与证据报告中如实标注，不得声称面板为 vibrancy

### Requirement: 无系统材质时回退为可访问的渐变

系统材质不可达的主机（Web、Linux 及任何未提供材质者）MUST 回退成渐变背景，
MUST NOT 用不透明颜色或模糊冒充玻璃，MUST 在文档与证据中如实标注该缺口。

#### Scenario: Web 亮色回退
- **WHEN** 浏览器以亮色外观打开工作区
- **THEN** 一级导航、二级导航与系统栏显示亮色渐变（很亮但不是全白），与右侧主体可区分
- **AND** 正文与次要文本对渐变两端的对比度均 ≥ 4.5:1

#### Scenario: Web 暗色回退
- **WHEN** 浏览器以暗色外观打开工作区
- **THEN** 同一组表面显示暗色渐变，正文与次要文本对比度均 ≥ 4.5:1

#### Scenario: Linux
- **WHEN** Linux 主机渲染外壳
- **THEN** 外壳使用与 Web 相同的渐变回退，不声称 acrylic / vibrancy

#### Scenario: 终端宿主
- **WHEN** 终端宿主渲染外壳
- **THEN** 外壳使用主题的平色（终端不绘制渐变，也不声称系统材质）

### Requirement: 一级导航的展开与收起

桌面一级导航 MUST 遵循 macOS 侧栏参考：展开时为带分节标题的文字列表（图标 + 文字行、
单一选中 pill），可滚动且可无限追加条目；收起时一级导航 MUST 完全隐藏，二级导航与
主区保留，系统栏的切换按钮 MUST 恢复它。

#### Scenario: 展开形态
- **WHEN** ≥1024px 视口打开任一章节
- **THEN** 一级导航显示分节标题与图标+文字行，当前章节有唯一选中 pill

#### Scenario: 收起与恢复
- **WHEN** 读者在 ≥1024px 视口按下系统栏的一级导航切换
- **THEN** 一级导航从布局中消失，二级导航与对话仍在原位
- **AND** 再按一次切换，一级导航以相同宽度与选中项恢复

#### Scenario: 收起状态持久化
- **WHEN** 读者收起一级导航后重新打开应用
- **THEN** 一级导航保持收起，切换按钮可恢复

#### Scenario: 窄桌面
- **WHEN** 桌面视口宽度在 768–1023px
- **THEN** 一级导航仍展开，并使用 `paneWidth.leftNav.min`（168px）下限宽度
- **AND** 二级导航与主区（≥320px）不被挤压；所有一级条目仍可到达

### Requirement: 移动端一级导航的 4 + 更多

移动端（≤767px）一级导航 MUST 位于底部且最多展示 4 个条目；可见条目多于 4 个时
MUST 在第 4 个之后展示「更多」。「更多」MUST 展开为 BottomSheet，其中 MUST 是完整
的一级导航长列表（与桌面端同一数据源，可滚动、可无限延伸）。

#### Scenario: 四个条目加更多
- **WHEN** 可见一级条目为 5 个（工作区 / 任务 / 员工 / 团队 / 设置）
- **THEN** 底栏只显示前 4 个 + 「更多」

#### Scenario: 更多展开为完整长列表
- **WHEN** 读者按下「更多」
- **THEN** BottomSheet 打开并列出全部一级条目（含溢出项），列表可滚动
- **AND** 每个条目保持原有能力门禁与导航结果，选中项显示选中态
- **AND** 选择一项后完成导航并关闭 sheet

#### Scenario: 条目不超过四个
- **WHEN** 可见一级条目 ≤ 4 个
- **THEN** 底栏不显示「更多」

### Requirement: 工作列与 390 顶栏

工作列 MUST 提供单一主创建入口（新建）；新建项目为次级 ghost 入口。390 列表/欢迎/输入
MUST 共用 20px gutter，项目 chip 触控高度 MUST ≥44px；390 会话态系统栏面包屑 MUST 只显示
章节名。右侧状态栏打开、主列收窄时，头部状态/模型 chip MUST 让位，保证收起按钮可达。
设置首页 MUST 保持基线不变（Owner 2026-12-17 对 #381 裁决）；1280 权限态双工作列是基线
既有问题，本 slice MUST NOT 声称修复。

#### Scenario: 工作列创建入口
- **WHEN** 读者在工作列点击「新建」或「新建项目」
- **THEN** 各走既有创建/项目 sheet 路径，能力门与行为不变
- **AND** 主按钮样式仅出现在「新建」
- **AND** 390 列表/欢迎/输入共用 20px gutter，项目 chip 触控高度 ≥44px

#### Scenario: 390 会话顶栏
- **WHEN** 390 打开一个会话
- **THEN** 顶栏只显示章节名；会话标题与模型信息由工作区头部承担
- **AND** 返回列表、共享、右侧栏入口仍可达

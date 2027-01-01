# app-shell Specification

## Purpose
Keel 网页客户端的应用外壳与信息架构：zcode 同构的三区布局（会话栏、主区、右侧状态栏）、窄屏单列/抽屉与全局命令面板，覆盖会话列表、对话面、输入区、设置面与插件面；同一信息架构在 web 与 TUI 保持同等结构与回归。

## Requirements

### Requirement: 应用外壳与信息架构

应用 MUST 采用 pinned `nsh-solid-glass` `NativeShell`（classic，无样式覆盖）作为全局壳：
分组侧栏作为一级导航（唯一 `nav-model` 表 + 能力门：工作 / 任务 / 团队 + 最后的设置
组/项），工具条承载标题/副标题/插件与全局动作/最小关键动作，手机 ≤767px 为单列/抽屉，
底栏为前三个日常 tab + 「更多」。包裹在 NativeShell 内的全部产品路由 MUST 使用
`contentMode="fill"`（页面自有有界高度与内部滚动；不使用 sg `scroll` 外壳）。工作区
内容页（`web/src/screens/workspace-columns.tsx`）在 fill 内挂载 WorkNavigation 列、主列
与可选 SessionStatusPane 列，各自拥有滚动；`SettingsFrame` 内容保持在设置面内。工作区
的标题、运行状态/模型事实与返回入口由 NativeShell 的 `title`/`subtitle`/`toolbarLeading`
承载（桌面位置上下文在 `headerMeta` 且 `!isMobile()` 门控）。未登录 `AuthGate` MUST 在
壳外；`/kit` MUST 绕过 NativeShell。全局 Command Palette（Cmd/Ctrl+K）仍是根层 overlay。
路由与能力门禁不因外壳调整改变。

#### Scenario: 宽屏三区
- **WHEN** 1280 视口打开 Harness
- **THEN** NativeShell 一级侧栏、WorkNavigation 会话列表列、对话列与可选右侧状态栏同屏；
  列表列宽度可拖拽/键盘/双击复位并持久化，右侧栏由工具条动作展开
- **AND** `native-shell-fill` 存在而 `native-shell-scroll` 不存在，内容列各自滚动有界

#### Scenario: 窄屏单列
- **WHEN** 视口 ≤767
- **THEN** 只显示一个主视图（列表/对话/设置），返回路径显式；工作区内容页不挂载分割列；无横向滚动
- **AND** 一级导航在底部以三个日常 tab + 「更多」呈现，设置位于「更多」sheet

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

设置导航 MUST 是**二级菜单树**：一级为 `settings-nav.ts` 的 6 个分组，二级为分组内
sections 直接嵌套显示；唯一 IA 表保持不变。设置路由 MUST NOT 使用 `NativeShell` 的
`secondaryNav` 列，MUST NOT 出现页面内二级 tabs（`settings-section-tabs`）。≥1280 为
卡片内左侧树列 `settings-nav`（宽 `SETTINGS_NAV_WIDTH_PX`）+ 阅读列
`settings-content`；<1280 首页为单列树 `settings-home-nav`，分区页由面包屑按钮
`settings-nav-button` 打开 `settings-nav-sheet`。展开态按设备持久化到
`keel:settings:nav-expanded-groups`。分区至少：通用、外观、模型与 Provider、密钥、
插件、快捷键、关于；模型/Provider MUST 以结构化表单呈现（原始 JSON 只在「高级」折叠
内）；密钥 MUST 只输入不回读。

#### Scenario: 配置不越界
- **WHEN** 浏览工作区（非设置面）
- **THEN** 除「本会话模型」chip 外不出现任何配置项

#### Scenario: 宽屏树列与内容
- **WHEN** 1440/1280 打开设置并进入外观分组的分区
- **THEN** `settings-nav` 位于 `native-canvas` 内且在 `settings-content` 左侧，
  `settings-nav-tree` 显示 6 个分组树项，当前分区树项被选中并有当前标记
- **AND** 不存在 `settings-section-tabs`，也不存在设置路由的
  `native-secondary-nav` 列

#### Scenario: 展开、收起与持久化
- **WHEN** 在树上按下折叠的分组行（或聚焦后按 Enter/Space/Right）
- **THEN** 该分组树项 `aria-expanded` 为 true，其分区行出现，展开集合写入
  `keel:settings:nav-expanded-groups`
- **AND** 以该存储值重新打开应用时，该分组仍展开

#### Scenario: 深链展开归属分组
- **WHEN** 以 `/settings/secrets` 进入设置
- **THEN** `account` 分组自动展开，`密钥` 树项被选中，内容显示密钥分区
- **AND** 用户随后收起该分组时不再被强制展开

#### Scenario: 窄屏与手机同一棵树
- **WHEN** 768/1024 或 390 打开 `/settings`
- **THEN** 页面不渲染 `settings-nav` 列，内容为单列树（`settings-home-nav`）
- **AND** 进入分区后按 `settings-nav-button` 打开 `settings-nav-sheet`，其中是同一棵树；
  按下分区后抽屉关闭并进入该分区

#### Scenario: 权限不足的分区行
- **WHEN** 缺少 `model.read` 时打开设置
- **THEN** 模型分组的分区行带锁标记（`settings-nav-locked-models`）且仍可按下
- **AND** 进入该分区显示页面级权限面，且不发出该分区的读取请求

### Requirement: 插件面与 TUI 行为

插件面 MUST 列出已装/可装/创造模式入口与插件状态；在 Web 目标点击插件 MUST 打开其 WebView 页面；
在 TUI 目标点击插件 MUST NOT 试图内联渲染插件 UI，而是打开浏览器（`openUrl`），
无法打开时 MUST 给出可点击的 URL 文本。

#### Scenario: TUI 插件入口
- **WHEN** 在 TUI 中打开某个插件
- **THEN** 不渲染插件 Web UI；调用 openUrl（或打印 URL）；返回后 TUI 状态不变

### Requirement: 同等结构与回归

同一份代码 MUST 同时服务 web 与 TUI；既有 TUI 验收（7 条）MUST 保持绿，
且新增：外壳布局、设置二级导航与页签、插件入口三条断言。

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

### Requirement: NativeShell 外壳材质按宿主解析

一级导航、二级导航、工具条与手机底栏的材质 MUST 由 pinned sg `NativeShell` 的视图契约
提供，Keel MUST NOT 维护第二套材质计划或在产品壳上应用 `resolveShellMaterial`/
`shellWindowSurface`。`nsh.json` MUST 保持**不透明**窗口并声明
`titleBar: { style: "hidden", height: 44, controls: "system" }`，MUST NOT 声明
`transparent: true`：pinned nsh 0.10.1 在 Windows 上把 `transparent: true` 实现为无边框
（`WS_POPUP`、无 `WS_CAPTION`，`hidden_title_bar()` 为 false），系统标题按钮和
`titleBar()` 区域都会消失。不透明隐藏标题栏走 `!frameless && hidden_title_bar()` 分支：
Windows 由 nsh 宿主 chrome 在应用上方绘制 caption buttons 并在 `titleBar().right` 报告；
macOS 保留交通灯与 `FullSizeContentView`。因此 macOS `behindWindow` vibrancy 与 Windows 11
系统模糊在此窗口配置下不启用，sg 的视图材质回退到其 token 填充；Keel MUST 在
`web/App.tsx` 的 `NativeShell` 上显式传 `nativeGlass={false}`（INTEGRATION §5：不透明
窗口不画系统材质，未 opt-in 回退时侧栏只有窗口底色；`false` 选择 sg 的 token 填充 +
模糊回退），终端使用主题平色。原生宿主 MUST NOT 由 Keel 在玻璃组件上声明
`backdropFilter`。原生 macOS/Windows 材质与系统控件尚未以原生宿主截图验证，作为
UNCOVERED/DOCUMENTED 残余记录。

#### Scenario: macOS 标题栏
- **WHEN** macOS 原生宿主渲染 NativeShell
- **THEN** 窗口不透明、隐藏标题栏保留交通灯；`titleBar()` 报告高度与左侧交通灯区域
- **AND** sg 仍向标题栏/侧栏声明其 view 材质，但在不透明窗口上不声称 `behindWindow` vibrancy 生效；`NativeShell` 显式 `nativeGlass={false}`，旧 `installWindowMaterial()` 调用不存在

#### Scenario: Windows 11/10 标题栏
- **WHEN** Windows 原生宿主渲染 NativeShell
- **THEN** 不透明隐藏标题栏下 nsh chrome 绘制 caption buttons 并报告 `titleBar().right`；旧窗口 Mica `backdrop: "window"` 调用被移除
- **AND** Windows 11 系统模糊需要 `transparent: true`，本 slice 因失去 caption buttons 而不启用；Windows 10 无等价系统模糊，均记入证据残余而非声称已捕获

#### Scenario: 回退宿主
- **WHEN** Web、Linux、Android、macOS/Windows 不透明窗口或终端渲染 NativeShell
- **THEN** 无系统材质/不透明窗口宿主使用 sg 的 token 侧栏填充/模糊回退（`nativeGlass={false}`），终端使用主题平色
- **AND** 正文与次要文本对比度 ≥ 4.5:1，且不声称 vibrancy/acrylic

### Requirement: 一级导航的展开与收起

桌面一级导航 MUST 使用 NativeShell 的分组侧栏：展开时为带分组标题的文字列表（图标 +
文字行、单一 sg 选中玻璃面），可滚动；collapsed 时侧栏不挂载。启动收起偏好 MUST 在
NativeShell 首次挂载前从 `Storage` 读取 `keel:shell:primary-nav-collapsed`，通过
`defaultCollapsed` 恢复，MUST NOT 用自定义切换/侧栏伪造持久化（sg-v1.7.0 尚无
`onCollapsedChange`；该写回缺口与侧栏 <360 自动折叠丢失作为残余记录）。窄桌面
（<760 或 compact）使用 NativeShell 自己的 drawer 模式。

#### Scenario: 展开形态
- **WHEN** ≥1024px 视口打开任一章节
- **THEN** NativeShell 侧栏显示分组标题与图标+文字行，当前条目使用 sg 选中态

#### Scenario: 存储收起恢复
- **WHEN** 存储的 `keel:shell:primary-nav-collapsed` 为 `"1"` 时启动
- **THEN** 在 NativeShell 首次挂载前完成读取，挂载后 `native-sidebar` 不出现（默认收起）
- **AND** 应用不伪造写回切换或自绘收起按钮

#### Scenario: 窄桌面
- **WHEN** 桌面视口宽度在 600–759px 或 compact
- **THEN** NativeShell 以 drawer 模式提供完整一级导航，所有一级条目仍可到达

### Requirement: 移动端一级导航的 tab + 更多

移动端（≤767px，`forceMobile={singleColumn() ? true : undefined}`）一级导航 MUST 位于
NativeShell 底栏。`mobileNavMax` MUST 由可见条目数推导：`mobilePrimaryMax(count) =
min(3, max(1, count - 1))`，即最多 3 个 tab 且始终为「更多」保留一个槽位。
NativeShell 只在 `items.length > mobileNavMax` 时渲染「更多」；若条目为最少的 2 个
（工作 / 设置）仍用固定 3，则底栏没有「更多」，而手机工具条又隐藏 `headerMeta`，通知/审批、
声音、命令、插件 top-band 与连接提示将失去手机入口。因此 2 个条目显示 1 tab + 更多，
3 个条目显示 2 tab + 更多，≥4 个条目显示 3 tab + 更多。
「更多」MUST 展开为 NativeShell 的 bottom sheet，列出完整一级导航长列表（与桌面端同一
数据源，可滚动）并只额外包含 `headerMeta`，不包含 `headerActions`/`toolbarActions`。
`forceMobile` 在 >767 时 MUST 为 `undefined`（不得显式 `false`，否则压制 sg 自身非桌面
移动检测）。

#### Scenario: 四个条目加更多
- **WHEN** 可见一级条目为 4 个（工作 / 任务 / 团队 / 设置）
- **THEN** 底栏显示前 3 个 + 「更多」；设置位于「更多」sheet

#### Scenario: 受限权限仅有二或三个条目
- **WHEN** 权限只允许 2 个（工作 / 设置）或 3 个（工作 / 团队 / 设置）一级条目
- **THEN** 底栏分别为 1 或 2 个 tab，且「更多」仍在
- **AND** 「更多」sheet 内 `headerMeta`（通知、声音、命令、插件 top-band、连接提示）与完整导航可达
- **AND** 设置从 sheet 进入，测试辅助不得假设固定的第三个 tab

#### Scenario: 更多展开为完整长列表
- **WHEN** 读者按下「更多」
- **THEN** `native-more-panel` 打开并列出全部一级条目（含溢出项），列表可滚动
- **AND** 每个条目保持原有能力门禁与导航结果，选中项显示选中态，选择后完成导航并关闭 sheet

### Requirement: 工作列与 390 顶栏

工作列 MUST 提供单一主创建入口（新建）；新建项目为次级 ghost 入口。390 列表/欢迎/输入
MUST 共用 20px gutter，项目 chip 触控高度 MUST ≥44px。NativeShell 在手机工具条隐藏
`headerMeta`/`toolbarActions`/`toolbarSearch`；桌面上下文 MUST 以 `!isMobile()` 条件门控，
不得进入手机「更多」sheet；最小关键 `headerActions` 与内置 31pt 外观圆钮 MUST 在 390 内
无溢出。右侧状态栏打开、主列收窄时，头部状态/模型 chip MUST 让位，保证收起按钮可达。
工作区草稿路由在 ≤767 保留 NativeShell 底栏（无 hide-bottom-bar-only prop 的已接受差异），
内容与操作 MUST 不被底栏遮挡。设置首页 MUST 保持基线不变（Owner 2026-12-17 对 #381 裁决）；
1280 权限态双工作列是基线既有问题，本 slice MUST NOT 声称修复。

#### Scenario: 工作列创建入口
- **WHEN** 读者在工作列点击「新建」或「新建项目」
- **THEN** 各走既有创建/项目 sheet 路径，能力门与行为不变
- **AND** 主按钮样式仅出现在「新建」
- **AND** 390 列表/欢迎/输入共用 20px gutter，项目 chip 触控高度 ≥44px

#### Scenario: 草稿与员工详情不保留上一会话的壳标题
- **WHEN** 已打开会话后进入工作草稿或员工详情
- **THEN** NativeShell 标题分别为「新对话 · <员工>」或员工名
- **AND** 不显示上一会话的副标题或桌面 `工作台 › <会话>` 位置上下文
- **AND** `headerActions` 不挂载（该面自己的头部/返回入口仍在）

#### Scenario: 390 顶栏与 More
- **WHEN** 390 打开一个会话
- **THEN** 工具条只保留标题/返回等最小关键元素与内置外观圆钮；模型事实在副标题可读，
  非关键动作在「更多」
- **AND** 桌面面包屑上下文不出现在「更多」中，插件 top-band 贡献仍可在桌面头部与手机「更多」到达
- **AND** 返回列表、共享可达；右侧栏入口只在 >1024 桌面出现

#### Scenario: 草稿底栏不遮挡
- **WHEN** ≤767 打开工作草稿
- **THEN** NativeShell 底栏保留（已接受 `hideBottomBar` 差异）
- **AND** 草稿内容/操作保持在底栏上方且可到达

### Requirement: 产品壳与 gallery 壳以 sg floatingCanvas 原样渲染

产品 `NativeShell`（`web/App.tsx` `ProductShell`）与 `/kit` `KitGallery`、
`ComponentsPreview` 的 `AppShell` MUST 传入 `floatingCanvas`，其余 props、槽位、
`contentMode="fill"`、`nativeGlass={false}`、`mobileNav`、`secondaryNav`、标签与
外观开关保持不变；MUST NOT 向 sg 组件传样式覆盖，MUST NOT 使用 `UnifiedShell` 或
`floatingPanels`。`?mode=shell` 保持 preview-only，`/kit` 仍绕过 `NativeShell`，
`AuthGate` 仍在壳外。

#### Scenario: 产品壳浮层卡片

- **WHEN** 已登录产品路由在 1440/1280/1024/768 渲染
- **THEN** `native-chrome`、`native-canvas`、`native-content` 存在而
  `native-shell-scroll` 不存在
- **AND** 卡片桌面内嵌 12 pt、768 及更窄内嵌 8 pt，18 pt 圆角

#### Scenario: gallery 与 preview 壳

- **WHEN** `/kit`、`?mode=kit`、默认 preview 或 `?mode=canvas` 渲染
- **THEN** 每屏恰一个 `sg-shell`，`sg-shell-canvas` 与 `sg-shell-chrome` 存在，
  `sg-shell-scroll` 不存在，`?mode=shell` 仍为 preview-only

### Requirement: 右侧状态栏保留在 fill 内容列内，不改为 floatingPanels

`SessionStatusPane` MUST 继续作为 `WorkspaceColumns` 的右侧列渲染在浮层卡片的
`contentMode="fill"` 页面内，MUST NOT 映射到 `floatingPanels.right`。其宽度恢复、
拖拽/键盘/双击复位与持久化（`keel:pane:extension-rail-width-px`）、480 px 会话
自动收起策略 MUST 保留。展开开关 MUST 由卡片实测内容宽度决定，右栏显示宽度
MUST 以 480 px 会话下限 clamp；390 MUST 无右栏开关与右栏。

#### Scenario: 卡片内右栏恢复与策略

- **WHEN** 1280 视口以已存 300 px 宽度打开右栏（卡片内容 1064 px ≥ 1018）
- **THEN** `workspace-side-pane` 宽度为 286 ±2 px（1064 − 296 − 480 − 2）、
  会话列 480 ±2 px，`keel:pane:extension-rail-width-px` 保持 300（不改写）
- **WHEN** 1440 视口恢复同一存储宽度（卡片内容 1224 px ≥ 1078）
- **THEN** `workspace-side-pane` 恢复 300 ±2 px

#### Scenario: 卡片内容宽度门与自动收起

- **WHEN** 卡片实测内容宽度（`WorkspaceColumns` 的 `shellWidthPx`，非
  `windowSize().width`）低于 实际列表列宽 + 480 + 240 + 2
  （默认 296 px 列表 = 1018 px；列表下限 264 px = 986 px），例如 1100 的
  884 px、1025 的 809 px、1024 的 808 px，或会话宽度不足 480 px
- **THEN** 不渲染 `workspace-header-side-pane`，内容策略关闭右栏，且不改写
  存储的展开/宽度偏好；390 亦无右栏开关与右栏

#### Scenario: 手机无右栏

- **WHEN** 390 视口打开工作区
- **THEN** 不渲染 `workspace-header-side-pane` 与 `workspace-side-pane`

### Requirement: 浮层卡片下页面根面不遮蔽卡片，窗口材质保持不透明回退

路由根面 MUST 让浮层卡片的 `floatingSurface()` 面与 ambient light 在页面内可见：
直接位于 `FilledContent` 下的路由根面 MUST NOT 保留不透明 `color.background` 覆盖
卡片。内层卡片、输入条与 embed 宿主包装保留自身表面；内容列的
`color.sidebar`/`color.panel` 填色仅在卡片圆角裁剪干净且对比度保持 AA 时保留，
否则退回卡片表面（判定记录在切片证据）。窗口 MUST 保持
`web/nsh.json` 不透明隐藏标题栏与 `nativeGlass={false}`：MUST NOT 传
`windowBackdrop="window"`，MUST NOT 声称 Windows 11 Mica 或 macOS vibrancy 生效。

#### Scenario: 明暗卡片可见

- **WHEN** 1440 明暗切换
- **THEN** `native-canvas` 背景色随主题变化且页面根面不覆盖卡片面

#### Scenario: 回退材质

- **WHEN** macOS/Windows/Web/TUI 渲染浮层壳
- **THEN** `native-chrome` 使用不透明回退染色，`nativeGlass` 仍为 `false`，
  不声明系统材质

### Requirement: 浮层接入按切片交付且不假设 #603 已修

接入 MUST 按切片交付（产品壳翻转与根面审计、设置二级导航验证、右栏策略、
gallery/preview、证据与 A/B/C 复核），每切片有脚本生成 before/after 证据、
`s3-evidence-template --check` PASS、UNCOVERED=0 与真实 diff 绑定。本 change
MUST NOT 修复 #603：#603 的上游修复（TitleBar 高度快照）已在 base 的 pinned
sg-v2.3.0（当前 pin sg-v2.14.0 同样包含）中；native 验收 MUST 重测 headerMeta/headerActions 按压，无 AppKit
host 的切片记录为 deferred（不宣称通过），不得把 #603 当作未修阻塞。

#### Scenario: 切片证据门

- **WHEN** 某切片 PR 提交
- **THEN** 矩阵 1440/1280/1024/768/390 × light/dark 覆盖 workspace/settings/
  `/kit`/preview，断言非空转，`UNCOVERED=0`，`sourceDirtyAtCapture=[]`，
  `check-citations` 与 `kit-disposition` 无变化

### Requirement: Sentinel-driven on-demand window loading

The conversation list MUST mount a head and a tail sentinel row while more
history exists that way. A sentinel inside the list viewport MUST trigger the
next 100-turn page in its direction; while it stays in view after a page
arrives the next page MUST load; leaving the viewport MUST stop loading;
re-entering MUST trigger again. Initial paint MUST request about 100 turns.
Visibility MUST use NSH `onViewableItemsChange`, with an `onScroll` +
measured-bounds fallback when unavailable.

#### Scenario: initial paint requests 100 turns
- **WHEN** a 10,000-turn session opens
- **THEN** exactly one range request for `turns=100` is issued before the
  first paint and both sentinels are mounted

#### Scenario: head sentinel in viewport
- **WHEN** the head sentinel enters the viewport and `hasOlder` is true
- **THEN** the next older 100-turn page loads and prepends

#### Scenario: leaving stops, re-entering triggers
- **WHEN** the sentinel leaves the viewport
- **THEN** loading stops; when scrolling brings it back the next page loads
  again

#### Scenario: short session
- **WHEN** the session has fewer than 100 turns
- **THEN** no sentinel loads are triggered and the list shows all turns

### Requirement: Scroll position stays stable on prepend

Prepending older turns MUST keep the reader's visible rows in place (anchor
preservation), using NSH's list anchoring plus a measured scroll-position
restore when required.

#### Scenario: prepend while scrolled up
- **WHEN** the reader is scrolled up and an older page prepends
- **THEN** the previously visible row stays at the same offset in the viewport

### Requirement: Bounded host indexes

The web adapter's attachment and MCP tool-result indexes MUST release entries
for turns evicted from the window, so retained memory scales with the window
and not with total session length.

#### Scenario: long session memory
- **WHEN** a long session is paged through with a 100-turn window
- **THEN** index entry counts stay bounded by the window size

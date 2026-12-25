# client-shell Specification

## Purpose
Keel 桌面与 TUI 客户端的外壳契约：固定 NSH 0.5.0 基线并处理其破坏性变更，约束桌面应用模型与系统集成（深链路由、系统栏、更新与分发）、TUI 一等 target、长会话性能、编辑器与 Markdown、Composer 富文本输入以及字段高度与控制对齐。

## Requirements

### Requirement: NSH 0.5.0 基线与破坏性变更

客户端 MUST pin NSH **0.5.0**（或兼容的更高 minor），并 MUST 处理其破坏性变更：

- **Window API 已替换**：桌面窗口 MUST 使用 `WindowRef` / `<Window>` 组件 / window kinds；
  MUST NOT 依赖旧 window API（未提供别名）。
- **媒体加载受 capabilities 约束**：声明 `capabilities` 的应用展示本地文件 MUST 有 `fs.read`
  grant；`new URL("./x.png", import.meta.url)` MUST 有 `${pluginDir}` grant；相对媒体路径在原生
  应用 MUST 视为不加载。
- **`focus-visible:` 只跟随键盘焦点**：点击/触摸不再触发；需要任意焦点样式 MUST 用 `focus:`。
- **macOS `LSUIElement` 被拒**：MUST 改用 `macos.activationPolicy`。

#### Scenario: 升级后窗口仍可开
- **WHEN** 客户端在 0.5.0 上打开任务板/交付物的独立窗口
- **THEN** 使用 `WindowRef`/`<Window>`，无旧 API 调用；窗口键位绑定仍属于正确的窗口

#### Scenario: 媒体授权缺失即拒绝
- **WHEN** 一个插件 UI 展示本地图片但没有 `fs.read`/`${pluginDir}` grant
- **THEN** 图片不加载并给出可见原因，不静默空白

### Requirement: 桌面应用模型

桌面客户端 MUST 支持：**单实例**、**系统托盘**、**全局快捷键**、**URL Scheme 深链**（打开指定
会话/任务/审批）、**文件关联**、启动隐藏与 macOS 菜单栏模式（`activationPolicy`）。多窗口 MUST
用 0.5.0 的窗口模型；任务板、交付物、插件 `surface` MAY 作为独立窗口，MUST NOT 假定只能单窗口。

#### Scenario: 单实例二次启动
- **WHEN** 用户再次启动客户端
- **THEN** 不创建第二个进程；已有窗口被聚焦，深链参数被投递给它

#### Scenario: 托盘与全局快捷键
- **WHEN** 主窗口隐藏时按下全局快捷键
- **THEN** 客户端按配置显示/聚焦主窗口；托盘事件报告图标位置，可把伴随窗口放在菜单栏项旁

#### Scenario: 深链打开审批
- **WHEN** 用户点击 `keel://session/<id>/decision/<id>`
- **THEN** 客户端打开对应会话并定位到该审批卡

### Requirement: 系统集成

通知 MUST 走系统通知（支持 silent），并 MUST 维护应用 **badge**（未读/待审批数）；通知点击
MUST 能深链到会话/审批。WebView MUST 支持 `evaluate` 返回值、应用自有 URL scheme、请求头、
incognito，以及摄像头/麦克风（平台不支持时 MUST 显式降级）。MUST 按 `capabilities` 授予，
MUST NOT 绕过 grant。

#### Scenario: 审批系统通知
- **WHEN** 一个审批在客户端离线时超时未答
- **THEN** 发系统通知与 badge；点击直达该审批；ack 后 badge 回落

#### Scenario: WebView 能力
- **WHEN** 插件面板调用 `evaluate` 或请求摄像头
- **THEN** 返回值可 await；未声明的能力被拒并给类型化错误

### Requirement: TUI 是一等 target

TUI MUST 由 NSH 的 ratatui 后端承载（`--target tui`），MUST 渲染 `chunk` 贡献；`package` 与
`iframe` 在 TUI MUST 显式不可用并说明原因。TUI MUST 支持键盘导航、选择、焦点与无障碍；
`Terminal` 组件 MAY 用于在应用内嵌终端输出（与把整个应用跑在 TUI 后端是两件事）。

#### Scenario: TUI 渲染任务板
- **WHEN** 在 `--target tui` 下打开任务板槽位
- **THEN** `chunk` 贡献以终端视图渲染，键盘可导航；`iframe` 入口显示「终端不可用」

#### Scenario: 内嵌 Terminal
- **WHEN** 在图形界面查看后台作业输出
- **THEN** 可用 `Terminal` 组件渲染程序输出，不必自带终端模拟器

### Requirement: 更新与分发

桌面客户端 MUST 支持自更新（check / download / install / restart）与**签名 OTA 包**
（`nsh/updater`）：MUST 校验签名、app id、版本与 `minRuntime`；OTA 包 MUST 支持试验期与失败回滚
（崩溃/致命错误回到 shipped bundle）。只改 TSX MUST 走 OTA；运行时变化 MUST 走完整应用更新。

#### Scenario: 自更新
- **WHEN** `checkForUpdate` 发现更新
- **THEN** 下载校验 SHA-256 后安装并重启；失败保留可回退路径

#### Scenario: OTA 回滚
- **WHEN** 一个 OTA 包在试验期崩溃
- **THEN** 下次启动回到 shipped bundle；信任库不接受该 build

### Requirement: 长会话与性能

客户端 MUST 使用 NSH 0.5.0 的长列表/滚动能力：长会话保持滚动位置、离屏内容增量创建、大表格
避免重复文本布局、大视图树消失后释放内存。1000 条消息的会话 MUST 保持可交互，并满足 G4 内存门。

#### Scenario: 1000 条消息滚动保真
- **WHEN** 在长会话中向上滚动并收到新消息
- **THEN** 视口不跳、贴底才跟随；离屏消息按需创建，内存不随历史线性增长

### Requirement: 编辑器与 Markdown

Composer MAY 使用 `RichEditor`（HTML 导入/导出）；消息渲染 MUST 使用流式 Markdown；代码/Diff/
终端 MUST 使用独立字号设置。MUST NOT 用普通 textarea 承载富文本或 Markdown 编辑。

#### Scenario: 粘贴富文本
- **WHEN** 用户把一段 HTML 粘进 composer
- **THEN** RichEditor 正确导入并可导出 HTML；纯文本路径仍可用

#### Scenario: 流式 Markdown
- **WHEN** 助手流式输出包含代码块/表格
- **THEN** 渲染不闪烁、不重排整段；代码块用独立等宽字号

### Requirement: NativeShell 全局壳与日常导航

产品路由（native、Web、TUI，`/kit` 除外）MUST 原样消费 pinned `nsh-solid-glass` 的
`NativeShell`（classic，无样式覆盖）：两条原生 `TitleBar` 带（侧栏带负责 macOS 交通灯、
工具条带在 Windows 标题按钮前结束）、分组侧栏、工具条与手机底栏/「更多」sheet。Keel
MUST NOT 保留自定义 `SystemBar`/`TitleBar`/一级导航 rail/手机 `BottomBar`，也 MUST NOT
给 sg 外壳组件添加 surface、ink、hover 或几何覆盖。`theme.solid-glass.json` MUST 保持
stock sg 主题。

`App.tsx` MUST 把 `KeelMark` 品牌、`items`/`activeId`/`onNavigate`（唯一 `nav-model`
表与能力门）、`title`/`subtitle`、完整本地化 `labels`、`headerMeta`（插件 top-band、
连接提示、手机可达的非关键全局操作：声音/通知/命令/插件页设置门）与 `headerActions`
（最小关键工作区操作）映射到 NativeShell 槽位。所有包裹路由 MUST 使用
`contentMode="fill"`；手机底栏 MUST 传 `mobileNavMax={mobilePrimaryMax(count)}`（见
`app-shell` 的「移动端一级导航的 tab + 更多」）与
`forceMobile={singleColumn() ? true : undefined}`（MUST NOT 显式传 `false`）。外观 MUST
走内置 `appearanceToggle` + `onAppearanceChange` 并持久化 `keel:appearance`。桌面面包屑/
上下文 MUST 仅在 `!isMobile()` 时进入 `headerMeta`，不得泄漏进手机「更多」sheet。未登录
`AuthGate` MUST 在 NativeShell 之外作为全表面根面渲染；`/kit` MUST 绕过 NativeShell
直接渲染 `KitGallery`（S2-D 前为临时裸页），不得出现双壳。插件 top-band 贡献 MUST 继续
渲染且空态不得留下空白假面板。

日常主导航 MUST 只包含工作 / 任务 / 团队与最后的设置分组/项；身份 / 记录 MUST 仍是设置页
的「管理入口」，保留原路由、权限门与可访问名称。手机 390 MUST 显示前三个日常 tab +
「更多」，设置位于「更多」sheet；390/768/1024/1440 MUST 无横向溢出。收起偏好 MUST 只在
NativeShell 首次挂载前异步读取 `keel:shell:primary-nav-collapsed` 并作为
`defaultCollapsed` 传入；sg 无 `onCollapsedChange` 时 MUST NOT 伪造写回或自绘切换按钮。

#### Scenario: 桌面 NativeShell 壳
- **WHEN** 读者在桌面视口打开工作区
- **THEN** 单一 NativeShell 提供分组侧栏与工具条，品牌为 KeelMark，headerMeta 承载
  插件槽与非关键全局动作，外观为单位内置切换
- **AND** `railFooter` 只作内容槽；设置是最后一个分组/条目

#### Scenario: 手机导航
- **WHEN** 视口宽 390
- **THEN** 底栏只显示前三个日常 tab 与「更多」；设置与其余条目位于「更多」sheet
- **AND** 身份/记录仍可从设置进入，且无横向溢出

#### Scenario: AuthGate 与 /kit 壳边界
- **WHEN** 会话未认证，或已认证并打开 `/kit`
- **THEN** 未认证时只渲染 `AuthGate` 全表面根面，NativeShell 不挂载
- **AND** `/kit` 由 App 直接渲染 `KitGallery`，不被 NativeShell 包裹

#### Scenario: 390 头部动作与 More
- **WHEN** 390 渲染 NativeShell 工具条与「更多」
- **THEN** `headerActions` 保持最小关键集合并与内置 31pt 外观圆钮一起适配宽度
- **AND** 非关键手机动作位于 `headerMeta`（手机「更多」可见），桌面上下文不在「更多」中出现

### Requirement: 字段高度与控制对齐

Web 客户端的工具条/筛选行/表单 MUST 使用同一套 kit 控制高度：桌面 34、手机 44。
文本输入、选择器、范围分段、检索框与同一行的按钮 MUST 同高、基线对齐，MUST NOT
让原生输入面（例如 19px）落在更高的外壳里。kit 的样式合并 MUST 保留组件默认值，
显式 `undefined` 不得擦除高度。Field 的 label/control/hint MUST 有固定间距，不得重叠。

表格 header MUST 为 34 + 细分隔线，正文行 MUST 为 44；数字列 MUST 右对齐。移动端
交互目标 MUST ≥44×44，390/768/1024/1440 MUST 无横向溢出。对话框 footer MUST 在同一
对话框内统一高度，并允许长表单滚动到底部。

#### Scenario: 记录筛选行
- **WHEN** 打开记录页的筛选行
- **THEN** 范围、Select、检索框与外层控件同为 34（手机 44），原生输入面与外壳同高

#### Scenario: 长表单对话框
- **WHEN** 在 390 宽度打开长表单对话框
- **THEN** 表单可滚动到 footer，footer 按钮同高且可点，无横向溢出

#### Scenario: 表格数字列
- **WHEN** 团队/群组表渲染成员与能力计数
- **THEN** header 与数字列右对齐，正文行 44，至少 34px header 高度

### Requirement: Composer 富文本输入

web target 的 Composer SHALL 使用 `RichEditor` 承载输入，并支持 Markdown 快捷输入与
粘贴 HTML 导入；发送时 SHALL 以 Markdown 文本提交，纯文本语义保持不变。TUI 与原生/手机
target MAY 保留纯文本 `Input`（终端不承载富文本；原生 Enter 另行接入）。

发送路径（队列/引导、附件、停止、`/learn`、`$` 补全、空态预填）MUST 与纯文本路径一致；
web 的 Enter MUST 发送、Shift+Enter MUST 换行；输入高度 MUST 自适应并在 5 行后滚动。

#### Scenario: 粘贴富文本

- **WHEN** 用户把一段带粗体/列表的 HTML 粘进 Composer
- **THEN** 输入区显示对应格式，发送的消息文本为等价 Markdown，纯文本粘贴仍按纯文本处理

#### Scenario: 终端 target

- **WHEN** 同一份代码在 `--target tui` 运行
- **THEN** Composer 仍使用纯文本输入，Enter 发送与既有键位不变

### Requirement: Keel 深链路由

桌面客户端 MUST 声明 `keel` scheme，并解析：

- `keel://session/<uuid>`：打开该会话；
- `keel://session/<uuid>/decision/<id>`：打开该会话并提示审批位置；
- `keel://settings`：打开设置页；
- 其它或非法链接 MUST NOT 导航，并 MUST 给出可读提示。

链接来自任意应用，MUST 视为不可信输入；会话 id MUST 通过 UUID 校验后才传给 store。
单实例第二次启动 MUST 聚焦已有窗口，不创建第二个进程。

#### Scenario: 深链打开会话
- **WHEN** 系统把 `keel://session/<uuid>` 交给客户端
- **THEN** 已有窗口被聚焦并打开该会话

#### Scenario: 非法链接
- **WHEN** 系统交给客户端 `keel://session/not-a-uuid`
- **THEN** 不打开任何会话，界面给出可读提示

### Requirement: The workspace chat surface is the embeddable component

The Keel workspace MUST render `KeelHarnessChatView` in its conversation slot
instead of a workspace-only conversation screen. The app MUST pass its own
`onNavigate` sink, the layout word derived from its single-column breakpoint,
and MUST leave every opt-in visibility entry, collaboration mode, composer
override and read-only flag at the component's defaults. The app's header,
sidebar, status pane, session list, settings, plugins and chapter routes MUST
remain the shell's own.

#### Scenario: workspace unchanged
- **WHEN** the reader opens the Keel workspace at 1440 or 390
- **THEN** the same header, sidebar/list, conversation, composer, approvals and
  status pane appear as before; no collaboration rail or navigation row is
  added

#### Scenario: one navigation sink
- **WHEN** a chat navigation entry is pressed in the Keel app
- **THEN** the app's sink maps the intent to the existing store route; the
  component itself performs no route read or write

### Requirement: 原生隐藏标题栏与 NativeShell 双 TitleBar 契约

native client MUST 以 `nsh.json` `window` 的
`{ titleBar: { style: "hidden", height: 44, controls: "system" } }` 启动主窗口（**不透明窗口，
MUST NOT 设置 `transparent: true`**），并 MUST NOT 设置 `titleBar.controlsOffset`。
pinned nsh 0.10.1 在 Windows 把 `transparent: true` 实现为无边框（`WS_POPUP`，无
`WS_CAPTION`，`hidden_title_bar()` false），会同时移除 caption buttons 与 `titleBar()`；
不透明隐藏标题栏走 `!frameless && hidden` 分支，nsh 宿主 chrome 在应用上方绘制系统
caption buttons 并报告 `titleBar().right`，macOS 保留交通灯与 `FullSizeContentView`。
窗口 MUST 保持系统框架（`frame` 默认，隐藏标题栏而非无边框），八向缩放保持平台原生，
MUST NOT 绘制假缩放边。

NativeShell MUST 渲染两条相邻原生 `TitleBar` 窗格：侧栏带拥有 macOS 交通灯
（`titleBar().left`），工具条带在 Windows 标题按钮（`titleBar().right`）前结束；非桌面
两侧为 0 并叠加顶部安全区。窗口按钮本身属于平台：pinned nsh 在不透明隐藏标题栏时由
宿主 chrome 在应用上方绘制 caption buttons，macOS 保留交通灯；NativeShell 不拥有也不绘制
窗口按钮，只通过两条 `TitleBar` 让出系统区域。`titleBar.controls: "system"` 不是按钮来源，
它只选择由平台而非应用绘制按钮。
`AuthGate` 位于 NativeShell 之外，原生未登录面 MUST 自带显式高度（`rowHeight.base`）的
stock `nsh/base` `TitleBar` 拖动条（Web 登录页不渲染该条），不依赖 `titleBar().top`，
否则隐藏标题栏的 native 窗口在登录前无法用鼠标拖动。
Keel MUST NOT 再创建 `SystemBar`/自定义产品 `TitleBar`，也 MUST NOT
在启动时调用 `installWindowMaterial()` 或绘制根壳材质背景；NativeShell 在所有宿主绘制 token
背景，不透明窗口下显式传 `nativeGlass={false}` 选择 sg 的 view 材质回退到 token 填充。

#### Scenario: macOS 隐藏标题栏
- **WHEN** macOS 客户端打开主窗口
- **THEN** 不存在额外 32pt 系统标题栏；`titleBar()` 报告高度 44 且左侧非零
- **AND** NativeShell 侧栏带为交通灯预留左侧空间；交通灯由平台保留

#### Scenario: Windows 隐藏标题栏
- **WHEN** Windows 客户端在不透明隐藏栏下打开主窗口
- **THEN** `titleBar().right` 非零，NativeShell 工具条带在标题按钮前结束
- **AND** nsh 平台 chrome 绘制 caption buttons 且窗口保持系统框架（`titleBar.controls: "system"` 选择平台按钮，不使透明窗口获得框架）
- **AND** `transparent` 不设置；Windows 11 系统模糊（需 transparent）与 Windows 10 无模糊边界记入残余

#### Scenario: 拖动、双击与原生缩放
- **WHEN** 读者拖动 NativeShell 标题栏窗格、原生 `AuthGate` 的拖动条，或双击
- **THEN** 窗口移动 / 执行系统标题栏默认动作
- **AND** 拖动窗口边角由平台原生缩放，无 app 绘制假缩放柄

### Requirement: 窗口控制只来自平台原生控件

应用 MUST NOT 绘制最小化/最大化/关闭按钮，也 MUST NOT 调用 `windowControl` 等应用级窗口
控制 API：窗口按钮由平台（macOS 交通灯；Windows 由 nsh 宿主 chrome 在隐藏栏下绘制并命中
测试 caption buttons）拥有，NativeShell 只通过两条 `TitleBar` 窗格让出系统区域；Web 与
TUI 不绘制任何假按钮。旧全屏无系统控件分支的应用自绘按钮与 `system-bar-metrics` MUST 删除。

#### Scenario: 所有宿主
- **WHEN** macOS、Windows、Web 或 TUI 渲染产品壳
- **THEN** 不存在 `system-bar-window-controls` 或 Keel 自绘窗口按钮
- **AND** native 宿主只显示平台自身的窗口按钮，Web/TUI 不显示任何窗口按钮
- **AND** 不得声称 NativeShell 绘制或拥有 native 窗口按钮

### Requirement: 浮层壳下全路由保持 fill 与无外层滚动

`floatingCanvas` 开启时全部产品路由（workspace/board/teams/settings/plugins/
records/identity）MUST 继续以 `contentMode="fill"` 渲染在卡片内容列内：无可滚动
的 `native-shell-scroll`，页面/列各自拥有内部滚动且高度有界；390 无横向溢出；
390/768/1024 的卡片内容宽度 MUST 由实测断言（768 约 560 px，390 约 374 px）。

#### Scenario: 1440 路由遍历

- **WHEN** 1440 依次打开 workspace/settings/board/teams/plugins
- **THEN** 每路由 `native-shell-fill` 存在、`native-shell-scroll` 不存在，
  `native-canvas` 保持

#### Scenario: 390 单列

- **WHEN** 390 打开工作区会话
- **THEN** 页面内容对齐卡片内容宽度（约 374 px），无横向溢出，底部手机导航仍在

### Requirement: 浮层卡片内会话与输入区几何

会话页在浮层卡片内 MUST 保持既有几何契约：header 下沿与 `conversation-viewport`
上沿对齐，dock 在视口之外；390 的 20 px gutter 与 ≥44 px 触控保持；1440 右栏
关闭/开启两种状态下忙碌输入区 发送/停止/模式控件不溢出。上述断言 MUST 以卡片
内容坐标重写，MUST NOT 硬编码窗口宽度 390。

#### Scenario: 390 对齐

- **WHEN** 390 打开长会话
- **THEN** `conversation-viewport` 的 x 与宽度等于浮层卡片内容（实测 x=8、w=374），
  位于 `native-toolbar`（整窗 chrome 条）下沿之下；消息叶不越出卡片内容边界，无横向溢出
  （实测 2026-12-23：header 是 NativeShell 的整窗工具条 x=0/w=390，卡片在 8 pt inset
  之下，故以卡片内容坐标断言 viewport，不断言 header 等于卡片宽度）

#### Scenario: 右侧栏打开

- **WHEN** 1280 打开会话并展开右栏
- **THEN** `composer-send`/`composer-stop`/`composer-mode`/placeholder 全部位于
  `composer-surface` 内且不裁剪

### Requirement: 对话行、推理、工具与分隔符原样消费 sg AI Elements

转录行 MUST 原样消费 pinned sg AI 组件且不向 sg 传绘制/几何覆盖：用户输入为
`Message`/`BubbleGroup`/`Bubble`/`BubbleContent`，助手头为
`MessageHeader`/`MessageAvatar`（`spark`→`sparkles`），操作为 `MessageFooter`，
推理为 `Reasoning`，工具为 `Tool`，组/家族折叠为 `Trace`（或
`StepGroup`/`StepList`/`StepRow`），分隔为 `Marker`。

#### Scenario: 推理与工具

- **WHEN** 打开含思考、工具组与失败调用的会话
- **THEN** 推理折叠/展开、工具组默认收束并可展开、工具状态与结果可读（中英文
  chrome 无混语）；`Tool` 内保留插件渲染器与 MCP App 子槽位

### Requirement: Markdown 正文与虚拟化长会话保持既有实现

Markdown 正文 MUST 保持 `nsh/base` `TextView`（`chat-markdown` 规格）；虚拟化
`List`、滚动意图/恢复、`maintainVisibleContentPosition` 与 1000 条消息窗口上限
MUST 保持（sg `MessageScroller` 非虚拟化，不挂载）。既有 testID（`reasoning-*`、
`activity-group-*`、`conversation-list`、`conversation-viewport`）保持或有记录的
替代。复制/重试/时间、错误横幅、离线、插件/MCP/OAR 槽位、命令行与只读冻结 MUST
保持原行为。

#### Scenario: 长会话与滚动

- **WHEN** 打开 1000 条消息会话并滚动
- **THEN** 挂载行数保持受限窗口，贴底跟随、上翻暂停、返回会话锚点恢复不变

#### Scenario: 正文流式

- **WHEN** 助手流式输出 Markdown/代码块/表格到提交
- **THEN** 同一渲染器不重排，`chat-markdown` 断言全部保持

### Requirement: 运行中指示器由 #601 决定可见性并以 sg 图形呈现

运行中 loading 的显示条件、时间戳与结束隐藏 MUST 由 #601 决定，本 change MUST
NOT 复制或改动其逻辑；呈现 MUST 使用 sg `StatusGlyph`/`DotLoader`/`TurnStatus`/
`RollingNumber`，`label` 本地化，MUST NOT 混入英文 `formatDuration` 秒数。

#### Scenario: 工作中到结束

- **WHEN** 回合运行（含流式与工具调用中）到结束
- **THEN** 指示器可见性随 #601 断言一致，结束后消失；中英文界面无英文时长串

### Requirement: Composer 壳与附件接入 sg 组件并保持输入契约

Composer MUST 保留 `ComposerSurface` 与 web `RichEditor`（纯文本宿主保持
`Input`）、队列/引导、命令表单/菜单、`$` 补全、草稿恢复与全部
`composer-*` testID；工具栏行 MAY 使用 sg `ComposerFooter`/`ComposerFooterEnd`，
附件 chip MUST 使用 sg `Tag`。

#### Scenario: Composer 既有契约

- **WHEN** 队列/引导切换、停止、发送或 Enter/Shift+Enter
- **THEN** 原行为与 `composer-*` 断言保持，RichEditor 路径不变

### Requirement: 附件行使用 sg Attachment 家族且保留五态与权限面

`AttachmentRow` MUST 使用 sg `Attachment` 家族并保留五态、权限面、缩略图生命
周期、插件预览、投递事实与 `attachment-*` testID；缩略图 `Image` 保留为 Keel
块（sg `AttachmentMedia` 不渲染 children）。

#### Scenario: 附件移除

- **WHEN** 添加并移除附件
- **THEN** chip 使用 sg `Tag`，移除改变列表；附件五态与权限面断言保持

### Requirement: 欢迎建议使用 sg Suggestion 且只预填不发送

欢迎建议 MUST 使用 sg `Suggestion` 且点击只预填不发送，保留 56/44 px 触控与
`conversation-welcome-suggestion-N` 可达。

#### Scenario: 建议预填

- **WHEN** 点击欢迎建议
- **THEN** 输入框被预填且不发送，行高与 390 触控达标

### Requirement: 审批卡与模型选择器保留 Keel 协议能力并记录上游缺口

`ApprovalCard` 与 `SessionModelPicker` MUST 保持现有协议状态机：审批期限倒计时、
暂停/继续与 typing-pause 自愈、敏感屏蔽/显示、批问独立锁定、skip、推荐、只读、
冲突/超时/取消/已答回执；模型选择器会话/租户对比、重置、能力事实、surface 切换
确认与空/错态。MUST NOT 在 sg 缺少对应能力时强换为 `Confirmation`/`AskCard`/
`Questionnaire`/`ModelSelector`；缺口 MUST 记录为上游请求。

#### Scenario: 审批全状态

- **WHEN** 审批处于开放/暂停/敏感/批问/超时/只读/冲突/已答
- **THEN** 既有 `approval-*` 断言全部通过，行为不变

### Requirement: 无投影数据的 sg AI 组件不伪造挂载

`ContextRing`/`Context`、`Sources`/`InlineCitation` 与无投影数据的 `Plan`/`Task`/
`Checkpoint`/`StackTrace`/`TestResults`/`FileTree`/`Terminal`/`Subagent`/
`TaskNotice`/`DiffView` MUST NOT 伪造数据挂载，缺口 MUST 写入 change 记录。

#### Scenario: 不伪造上下文用量

- **WHEN** 会话无权威 used-context 事实
- **THEN** 不渲染 `ContextRing`/伪造用量，记录数据缺口

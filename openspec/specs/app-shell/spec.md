# app-shell Specification

## Purpose
Keel 网页客户端的应用外壳与信息架构：zcode 同构的三区布局（会话栏、主区、右侧状态栏）、窄屏单列/抽屉与全局命令面板，覆盖会话列表、对话面、输入区、设置面与插件面；同一信息架构在 web 与 TUI 保持同等结构与回归。

## Requirements

### Requirement: 应用外壳与信息架构

应用 MUST 采用 zcode 同构外壳：左侧会话栏（264px 起、可拖动、可折叠）+ 主区（≥320px）+
右侧状态栏（≥1280 显示，45% 展开、可收起）；窄屏 ≤767px 为单列/抽屉；
标题栏 h-12；全局 Command Palette（Cmd/Ctrl+K）承载会话切换/模型切换/设置/插件入口。

#### Scenario: 宽屏三区
- **WHEN** 1280 视口打开 Harness
- **THEN** 会话栏、对话列、右侧状态栏同屏；收起侧栏后主区占满且对话列按 zcode 宽度档位重排

#### Scenario: 窄屏单列
- **WHEN** 视口 ≤767
- **THEN** 只显示一个主视图（列表/对话/设置），返回路径显式；无横向滚动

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

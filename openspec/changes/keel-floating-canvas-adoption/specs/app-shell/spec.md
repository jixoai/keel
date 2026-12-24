# Spec delta: app-shell (keel-floating-canvas-adoption, #602)

## ADDED Requirements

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

### Requirement: 设置二级导航在浮层卡片内保持原生 slot

设置路由 MUST 继续使用 `NativeShell` 的 `secondaryNav`（六组分组列），浮层模式下
该列由 sg 的 `FloatingCard.leading` 挂在卡片内；MUST NOT 改映射为
`floatingPanels.right`。手机 ≤767 仍隐藏该列并以内容内分组首页可达；分组点击 MUST
切换设置内容且保持选中态与可访问名称。

#### Scenario: 桌面设置分组切换

- **WHEN** 在 1440/1280/1024/768 打开设置并点击一个分组行
- **THEN** `native-secondary-nav` 位于 `native-canvas` 内，点击后设置内容变化并
  保持该组选中

#### Scenario: 手机设置

- **WHEN** 视口 ≤767 打开设置
- **THEN** 不渲染 `native-secondary-nav`，分组首页与返回路径仍在内容内可达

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
sg-v2.3.0（当前 pin sg-v2.4.1 同样包含）中；native 验收 MUST 重测 headerMeta/headerActions 按压，无 AppKit
host 的切片记录为 deferred（不宣称通过），不得把 #603 当作未修阻塞。

#### Scenario: 切片证据门

- **WHEN** 某切片 PR 提交
- **THEN** 矩阵 1440/1280/1024/768/390 × light/dark 覆盖 workspace/settings/
  `/kit`/preview，断言非空转，`UNCOVERED=0`，`sourceDirtyAtCapture=[]`，
  `check-citations` 与 `kit-disposition` 无变化

# Spec delta: client-shell (keel-approval-card-header-layout, #760)

## MODIFIED Requirements

### Requirement: NativeShell 全局壳与日常导航

产品路由（native、Web、TUI，`/kit` 除外）MUST 原样消费 pinned `nsh-solid-glass` 的
`NativeShell`（classic，无样式覆盖）：两条原生 `TitleBar` 带（侧栏带负责 macOS 交通灯、
工具条带在 Windows 标题按钮前结束）、分组侧栏、工具条与手机底栏/「更多」sheet。Keel
MUST NOT 保留自定义 `SystemBar`/`TitleBar`/一级导航 rail/手机 `BottomBar`，也 MUST NOT
给 sg 外壳组件添加 surface、ink、hover 或几何覆盖。`theme.solid-glass.json` MUST 保持
stock sg 主题。

`App.tsx` MUST 把 `KeelMark` 品牌、`items`/`activeId`/`onNavigate`（唯一 `nav-model`
表与能力门）、`title`/`subtitle`、完整本地化 `labels`、`headerMeta`（插件 top-band、
连接提示、手机「更多」中的非关键全局操作）、`toolbarActions`（桌面同一组非关键动作，
落在 sg 工具栏动作胶囊内）与 `headerActions`（最小关键工作区操作）映射到 NativeShell
槽位。桌面 MUST NOT 渲染 `工作台 › <会话>` 面包屑/位置上下文；工具条只保留一处主标题。
所有包裹路由 MUST 使用 `contentMode="fill"`；手机底栏 MUST 传
`mobileNavMax={mobilePrimaryMax(count)}` 与
`forceMobile={singleColumn() ? true : undefined}`（MUST NOT 显式传 `false`）。外观 MUST
走内置 `appearanceToggle` + `onAppearanceChange` 并持久化 `keel:appearance`。未登录
`AuthGate` MUST 在 NativeShell 之外作为全表面根面渲染；`/kit` MUST 绕过 NativeShell
直接渲染 `KitGallery`，不得出现双壳。插件 top-band 贡献 MUST 继续渲染且空态不得留下
空白假面板。

日常主导航 MUST 只包含工作 / 任务 / 团队与最后的设置分组/项；身份 / 记录 MUST 仍是设置页
的「管理入口」，保留原路由、权限门与可访问名称。手机 390 MUST 显示前三个日常 tab +
「更多」，设置位于「更多」sheet；390/768/1024/1440 MUST 无横向溢出。收起偏好 MUST 只在
NativeShell 首次挂载前异步读取 `keel:shell:primary-nav-collapsed` 并作为
`defaultCollapsed` 传入；sg 无 `onCollapsedChange` 时 MUST NOT 伪造写回或自绘切换按钮。

#### Scenario: 桌面 NativeShell 壳
- **WHEN** 读者在桌面视口打开工作区
- **THEN** 单一 NativeShell 提供分组侧栏与工具条，品牌为 KeelMark，非关键全局动作
  （声音/通知/命令）位于 `native-toolbar` 的 sg `toolbarActions` 胶囊（`app-chrome-actions`），
  外观为内置切换
- **AND** `railFooter` 只作内容槽；设置是最后一个分组/条目
- **AND** 工具条只有一处主标题，不出现 `app-chrome-location` 或 `工作台 › <会话>`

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
- **THEN** `headerActions` 保持最小关键集合并与内置 31pt 外观圆钮一起适配宽度；
  手机工具条不渲染 `toolbarActions` 胶囊
- **AND** 非关键手机动作位于 `headerMeta`（手机「更多」可见），桌面位置上下文不在「更多」中出现

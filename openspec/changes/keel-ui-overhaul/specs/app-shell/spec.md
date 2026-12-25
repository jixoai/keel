# app-shell delta: keel-ui-overhaul

## MODIFIED Requirements

### Requirement: 应用外壳与信息架构

应用 MUST 采用 zcode 同构外壳：左侧固定 80px 文字导航 rail（桌面；不提供拖动或折叠，
Phase 1 #228 以固定 rail 取代 `keel-pane-resize` 的左导航可调条款；`design/UI-DIRECTION.md`
§5 的稳定槽位决定）+ 会话列表栏（264px 起、可拖动、可折叠）+ 主区（≥320px）+
右侧状态栏（≥1280 显示，45% 展开、可收起）；窄屏 ≤767px 为单列/抽屉；
标题栏 h-12；全局 Command Palette（Cmd/Ctrl+K）承载会话切换/模型切换/设置/插件入口。

#### Scenario: 宽屏三区
- **WHEN** 1280 视口打开 Harness
- **THEN** 固定 80px 导航 rail、会话列表栏、对话列与右侧状态栏同屏；收起会话列表栏后主区占满
  且对话列按 zcode 宽度档位重排

#### Scenario: 固定导航 rail
- **WHEN** 桌面视口（≥1025）打开任意工作区路由
- **THEN** 80px 导航 rail 始终渲染，且不绘制左导航拖拽 grip、不恢复左导航宽度
- **AND** 会话列表栏与右侧状态栏仍各自保留 splitter、键盘调整与宽度持久化

#### Scenario: 窄屏单列
- **WHEN** 视口 ≤767
- **THEN** 只显示一个主视图（列表/对话/设置），返回路径显式；无横向滚动

# app-shell delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: 设置首页与工作索引的信息架构

设置页桌面布局 MUST 按当前地址区分：`/settings`（首页）为分组栏 + 首页内容两列；
`/settings/<section>` 为分组栏 + section 栏 + 内容卡三栏；768 与 390 保持原合同。
首页的每个分组卡片 MUST 直接列出该组全部 section 入口（可点、带图标），不得因去重
隐藏任何功能（Owner #381 信号）；≥1280 首屏 MUST 以两列网格显示全部六组与 14 个入口。
右侧状态栏打开、主列收窄时，工作区头部的状态/模型 chip MUST 让位给右侧状态栏承载，
保证收起按钮始终可达。缺少 `session.read` 时宽屏 MUST 只渲染一份工作列权限面，
MUST NOT 在侧栏与主区重复渲染，也 MUST NOT 显示 New / New project / 模式切换 / 搜索。
工作列 MUST 提供单一主创建入口（新建会话），项目创建作为次级入口；搜索 MUST 是带图标、
边框和圆角的字段。390 会话态的系统栏面包屑 MUST 只显示章节名，避免截断会话标题。

#### Scenario: 设置首页与二级页
- **WHEN** 1280 先打开 `/settings`，再打开 `/settings/models`
- **THEN** 首页无 section 栏；二级页出现 section 栏且可切换同组 section
- **AND** 返回首页后不再重复显示 section 栏

#### Scenario: 工作列创建入口
- **WHEN** 读者在工作列点击「新建」或「新建项目」
- **THEN** 各走既有创建/项目 sheet 路径，能力门与行为不变
- **AND** 主按钮样式仅出现在「新建」
- **AND** 390 列表/欢迎/输入/设置共用 20px gutter，项目 chip 触控高度 ≥44px

#### Scenario: 390 会话顶栏
- **WHEN** 390 打开一个会话
- **THEN** 顶栏只显示章节名；会话标题与模型信息由工作区头部承担
- **AND** 返回列表、共享、右侧栏入口仍可达

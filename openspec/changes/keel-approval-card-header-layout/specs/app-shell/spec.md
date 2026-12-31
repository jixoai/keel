# Spec delta: app-shell (keel-approval-card-header-layout, #760)

## MODIFIED Requirements

### Requirement: 应用外壳与信息架构

应用 MUST 采用 pinned `nsh-solid-glass` `NativeShell`（classic，无样式覆盖）作为全局壳：
分组侧栏作为一级导航（唯一 `nav-model` 表 + 能力门：工作 / 任务 / 团队 + 最后设置
组/项）；工具条只承载一处主标题（`title`/`subtitle`，会话标题即 `title`），MUST NOT
叠加页面内面包屑或位置上下文。桌面非关键全局动作（声音/通知/命令/插件页设置门）MUST
经 sg `toolbarActions` 槽位渲染为一个胶囊，与右侧最小关键 `headerActions` 分组对齐；
手机 ≤767px 为单列/抽屉，底栏为前三个日常 tab + 「更多」，同一组动作在「更多」的
`headerMeta` 内。全部产品路由 MUST 使用 `contentMode="fill"`；工作区内容页
（`workspace-columns.tsx`）在 fill 内挂载 WorkNavigation 列、主列与可选 SessionStatusPane
列，各自滚动；`SettingsFrame` 保持有界。标题/状态/返回入口由 `title`/`subtitle`/
`toolbarLeading` 承载。未登录 `AuthGate` MUST 在壳外；`/kit` MUST 绕过 NativeShell；
Command Palette 仍是根层 overlay；路由与能力门禁不变。

#### Scenario: 宽屏三区
- **WHEN** 1280 视口打开 Harness
- **THEN** NativeShell 一级侧栏、WorkNavigation 会话列表列、对话列与可选右侧状态栏同屏；
  列表列宽度可拖拽/键盘/双击复位并持久化，右侧栏由工具条动作展开
- **AND** `native-shell-fill` 存在而 `native-shell-scroll` 不存在，内容列各自滚动有界
- **AND** 工具条只出现一处主标题，不渲染 `app-chrome-location` 面包屑

#### Scenario: 窄屏单列
- **WHEN** 视口 ≤767
- **THEN** 只显示一个主视图（列表/对话/设置），返回路径显式；工作区内容页不挂载分割列；无横向滚动
- **AND** 一级导航在底部以三个日常 tab + 「更多」呈现，设置位于「更多」sheet

### Requirement: 工作列与 390 顶栏

工作列 MUST 提供单一主创建入口（新建）；新建项目为次级 ghost 入口。390 列表/欢迎/输入
MUST 共用 20px gutter，项目 chip 触控高度 MUST ≥44px。NativeShell 在手机工具条隐藏
`headerMeta`/`toolbarActions`/`toolbarSearch`；非关键全局动作经「更多」的 `headerMeta`
可达，手机 MUST NOT 出现桌面位置上下文或面包屑。最小关键 `headerActions` 与内置 31pt
外观圆钮 MUST 在 390 内无溢出；右侧状态栏打开、主列收窄时，头部状态/模型 chip MUST
让位，保证收起按钮可达。工作区草稿路由在 ≤767 保留 NativeShell 底栏（无
hide-bottom-bar-only prop 的已接受差异），内容与操作 MUST 不被底栏遮挡。设置首页 MUST
保持基线不变（Owner 2026-12-17 对 #381 裁决）；1280 权限态双工作列是基线既有问题，本
slice MUST NOT 声称修复。

#### Scenario: 工作列创建入口
- **WHEN** 读者在工作列点击「新建」或「新建项目」
- **THEN** 各走既有创建/项目 sheet 路径，能力门与行为不变
- **AND** 主按钮样式仅出现在「新建」
- **AND** 390 列表/欢迎/输入共用 20px gutter，项目 chip 触控高度 ≥44px

#### Scenario: 草稿与员工详情不保留上一会话的壳标题
- **WHEN** 已打开会话后进入工作草稿或员工详情
- **THEN** NativeShell 标题分别为「新对话 · <员工>」或员工名
- **AND** 不显示上一会话的副标题或任何 `工作台 › <会话>` 位置上下文
- **AND** `headerActions` 不挂载（该面自己的头部/返回入口仍在）

#### Scenario: 390 顶栏与 More
- **WHEN** 390 打开一个会话
- **THEN** 工具条只保留标题/返回等最小关键元素与内置外观圆钮；模型事实在副标题可读，
  非关键动作在「更多」
- **AND** 不出现桌面面包屑上下文，插件 top-band 贡献仍可在桌面头部与手机「更多」到达
- **AND** 返回列表、共享可达；右侧栏入口只在 >1024 桌面出现

#### Scenario: 草稿底栏不遮挡
- **WHEN** ≤767 打开工作草稿
- **THEN** NativeShell 底栏保留（已接受 `hideBottomBar` 差异）
- **AND** 草稿内容/操作保持在底栏上方且可到达

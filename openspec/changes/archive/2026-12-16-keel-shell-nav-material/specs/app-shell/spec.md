# app-shell delta: keel-shell-nav-material

## MODIFIED Requirements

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

## ADDED Requirements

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

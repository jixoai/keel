# ui-craft delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: Studio 工作区外壳与行操作层级

外壳 MUST 遵循 `design/UI-V3.md` §1：一级导航/手机底栏选中项 MUST 有 3px 玉色竖条 +
accent 底 + semibold；工作列头 MUST 只有一个实心主动作（新建），新建项目为 ghost。
桌面行 `...` 仅 hover/聚焦/当前行可见且保持挂载可聚焦；触控（非桌面 idiom 或 ≤767）与
终端 MUST 常显。会话行 MUST 两行主体，第三行仅在项目/共享事实存在时出现；标题 MUST 保有
最小宽度，英文长徽标 MUST NOT 挤掉 TUI/窄列标题。

#### Scenario: 桌面端点击主操作
- **WHEN** 1280px 打开工作区
- **THEN** 列头主动作是「新建」实心按钮；「新建项目」为 ghost
- **AND** 未 hover/聚焦的行不渲染可见的 `...` 图标，但键盘 Tab 到行后操作可见可点

#### Scenario: 390 触控
- **WHEN** 390×844 打开工作列表
- **THEN** 每行操作入口可见，所有可点目标 ≥44×44，无横向溢出

#### Scenario: 选中态
- **WHEN** 当前章节为工作、当前会话为某行
- **THEN** 导航项有 3px 玉色竖条 + accent 底 + semibold；会话行有 3px 玉色竖条 + 选中底

### Requirement: 欢迎页与输入面的构图

欢迎页 MUST 在阅读列内居中左对齐，最大宽 600px（`workshop.welcomeMeasure = 600`）：
kicker + 40px 主句 + 17px 说明 + 一个 16px 圆角、1px `border` 边框的容器收纳三条建议行。
建议行 MUST 高 ≥56px，由图标块、15px 文案（允许两行，不截断英文）和右箭头组成，行间以
hairline 分隔；点击 MUST 只预填不发送。输入面 `ComposerSurface` MUST 有 1px 边框与轻阴影，
hover MUST NOT 改变其底色；focus-within 保留 2px 品牌色环。390 宽度下欢迎块、建议组、
普通会话输入面 MUST 与工作列/设置内容共用 20px 手机 gutter。忙碌且输入面窄于 420px 时，
工具条 MUST 折为两行且发送按钮 MUST 完整位于输入面矩形内。

#### Scenario: 1280 欢迎页
- **WHEN** 无打开会话且列表加载完成
- **THEN** 欢迎块垂直居中、最大宽 ≤600，建议组为一个整体边框容器
- **AND** 输入面有可见边界且 hover 不改变底色

#### Scenario: 390 建议行
- **WHEN** 390×844 打开欢迎页
- **THEN** 三条建议行高 ≥56px、不裁切、不横向溢出，点击第一条只预填输入框

### Requirement: 设置首页不重复导航

桌面 ≥1280 的 `/settings` 首页 MUST 只渲染「分组栏 + 首页分组内容」两列；二级
section 栏 MUST NOT 在首页出现；宽屏首页分组卡片 MUST 为两列网格，六组与 14 个 section
入口 MUST 全部落在 1280×900 首屏内。打开任一 section 时 MUST 恢复三栏（分组栏 / section 栏 /
内容卡），768–1279 与 ≤767 的现有布局 MUST 保持不变。

#### Scenario: 1280 打开设置首页
- **WHEN** 直接访问 `/settings`（无 section）
- **THEN** 页面显示分组栏与六个分组卡片；`settings-sections` 不渲染
- **AND** 任一分组/二级页仍可到达，地址与返回路径不变

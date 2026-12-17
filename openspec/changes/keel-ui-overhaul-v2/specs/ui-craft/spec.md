# ui-craft delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: Studio 工作区外壳与行操作层级

工作区外壳 MUST 遵循 `design/UI-V3.md` §1 的三层平面与单一主动作规则：
- 一级导航与手机底栏的选中项 MUST 同时有 3px 玉色竖条/品牌色图标、`sidebar-accent` 底与
  semibold 文字（非仅浅色底）；未选中项 MUST 使用 muted 墨色。
- 工作列头部在任一时刻 MUST 只有一个实心主按钮（「新建」/ New）；「新建项目」/ New project
  为 ghost，能力门与 testID 保持不变。
- 桌面端会话行的 `...` 操作 MUST 仅在 hover、键盘聚焦或当前会话时可见；它 MUST 保持挂载、
  可聚焦、可被测试按下；触控布局与终端 host MUST 常显，不得依赖 hover。
- 会话行 MUST 以两行主体呈现（标题 15 semibold、预览 13 muted、时间 11 tabular）；
  第三行项目/归属仅在存在该项目/共享事实时出现。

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

欢迎页 MUST 在阅读列内居中左对齐，最大宽 600px：kicker + 40px 主句 + 17px 说明 +
一个 16px 圆角、1px `border` 边框的容器收纳三条建议行。建议行 MUST 高 ≥56px，
由图标块、15px 文案和右箭头组成，行间以 hairline 分隔；点击 MUST 只预填不发送。
输入面 `ComposerSurface` MUST 有 1px 边框与轻阴影，hover MUST NOT 改变其底色；
focus-within 保留 2px 品牌色环。

#### Scenario: 1280 欢迎页
- **WHEN** 无打开会话且列表加载完成
- **THEN** 欢迎块垂直居中、最大宽 ≤600，建议组为一个整体边框容器
- **AND** 输入面有可见边界且 hover 不改变底色

#### Scenario: 390 建议行
- **WHEN** 390×844 打开欢迎页
- **THEN** 三条建议行高 ≥56px、不裁切、不横向溢出，点击第一条只预填输入框

### Requirement: 设置首页不重复导航

桌面 ≥1280 的 `/settings` 首页 MUST 只渲染「分组栏 + 首页分组内容」两列；二级
section 栏 MUST NOT 在首页出现。打开任一 section 时 MUST 恢复三栏（分组栏 / section 栏 /
内容卡），768–1279 与 ≤767 的现有布局 MUST 保持不变。

#### Scenario: 1280 打开设置首页
- **WHEN** 直接访问 `/settings`（无 section）
- **THEN** 页面显示分组栏与六个分组卡片；`settings-sections` 不渲染
- **AND** 任一分组/二级页仍可到达，地址与返回路径不变

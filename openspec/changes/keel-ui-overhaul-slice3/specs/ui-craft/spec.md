# ui-craft delta (keel-ui-overhaul-slice3)

## ADDED Requirements

### Requirement: Board 工具层收敛与队列节奏

Board 首屏 MUST 只保留一层工具带：视图切换、通道上下文与筛选入口 MUST 收在头部同一区域，
MUST NOT 在 390 首屏堆出三层以上的筛选/状态行。队列行在 390 MUST 以标题为主行，
状态/ID 为次行，元信息最多两行；每一行与行内动作 MUST 是 ≥44×44 的可点目标。

#### Scenario: 1280 队列首屏
- **WHEN** 1280×900 打开 Board 队列
- **THEN** 标题、状态 tabs、筛选带与队列行在首屏可见，工具层不重复渲染通道选择

#### Scenario: 390 队列行
- **WHEN** 390×844 打开同一队列
- **THEN** 每行标题完整可读，状态与 ID 同一行，元信息不超过两行，无横向溢出
- **AND** 行、状态 chip、筛选按钮的命中区均 ≥44px

### Requirement: 管理列表去噪

Bots 与 Teams 的索引 MUST NOT 把裸 UUID 作为主列常驻副行，MUST NOT 保留没有数据源的
常驻空列（「最近活动」「最近运行」）及其解释段。主列 MUST 以名字与一句可扫读事实为主；
390 MUST 使用卡片化布局且行内动作 ≥44px。

#### Scenario: 1280 列表
- **WHEN** 1280×900 打开 Bots 或 Teams 索引
- **THEN** 主列只显示名字与可读事实，表格没有常驻空列

#### Scenario: 390 列表
- **WHEN** 390×844 打开同一索引
- **THEN** 每个条目是一张可整行点开的卡片，名字、状态与关键事实可读，无横向溢出

### Requirement: 内容页与登录门五态

本 slice 触及的 Board、Bots/Teams、设置内容页、插件页与登录门 MUST 具备五态：
loading（同形骨架）、empty（标题+说明+最多一个动作）、error（原因+重试）、
permission（缺失能力与管理员下一步，不提供假操作）、success（真实数据与当前选择）。
五态 MUST 使用同一标题/说明/动作结构，MUST NOT 只显示裸错误或空白。

#### Scenario: 错误态
- **WHEN** 列表或内容读取失败
- **THEN** 页面就地说明原因并提供重试，已有内容不被清空

#### Scenario: 权限态
- **WHEN** 读取被 403 拒绝
- **THEN** 页面说明缺失的能力与管理员下一步，不渲染不可执行的按钮

### Requirement: 390 触控基线

本 slice 触及的 390 表单、列表行内动作、审批 Pause/Details 与登录门按钮/输入 MUST 是
≥44×44 的命中目标；英文命令面板的占位 MUST 单行省略，不出现半截词。

#### Scenario: 390 审批控件
- **WHEN** 390×844 打开审批板
- **THEN** Pause/Resume 与 Details 的命中区均 ≥44px，窄板文字不裁切

#### Scenario: 390 英文命令面板
- **WHEN** 英文 locale、390 打开命令面板
- **THEN** 占位文案单行省略，不出现半个单词

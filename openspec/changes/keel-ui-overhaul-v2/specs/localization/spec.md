# localization delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: 工作区与外壳文案双语一致

本次改动的外壳/工作列默认视图（Sessions、Bots 分组、行状态、相对时间、搜索与空/错/载/权限态）、
欢迎页与输入区的可见文案（标题、按钮、模式切换、搜索占位、建议行、无障碍标签）MUST 通过
`t(key)` 渲染，并在 `web/locales/en.json` 与 `web/locales/zh-CN.json` 同时存在同参数 key。
中文 MUST 保持既有产品字面；英文 MUST 完整，不得回退为中文。fixture 的用户内容
（会话标题、审批问题、Bot 名称）可保持原文。同一屏中 MUST NOT 混用未翻译的英文外壳与
中文主区（或反之）。Projects 深层列表/Project 表单与对话正文/审批卡仍属后续 slice，
本 change 的 `tasks.md` 必须逐项记录，不得冒充已迁移。

#### Scenario: 英文环境工作区
- **WHEN** 以 `locale: "en"`（或英文系统）打开 `/?fixture=1`
- **THEN** 顶栏、一级导航、工作列头/模式/搜索/空态/欢迎页/输入面占位均为英文
- **AND** 除 fixture 用户内容外，无中文硬编码标签

#### Scenario: 中文环境不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一路由
- **THEN** 工作区关键文案保持既有中文字面（工作、新建、新建项目、搜索工作等）
- **AND** 切换语言后无需刷新即生效

#### Scenario: 390 顶栏不截断
- **WHEN** 390 宽度打开会话
- **THEN** 顶栏面包屑仅显示章节名（当前语言）
- **AND** 不出现被截断的会话标题单字

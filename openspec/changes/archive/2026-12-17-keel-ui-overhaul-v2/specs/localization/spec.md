# localization delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: 工作区与外壳文案双语一致

本次改动的外壳、工作列默认视图（Sessions/Bots/权限态等）、欢迎页、输入区、右侧状态栏事实文案、
`reasoningLabel` 与错误面文案 MUST 经 `t(key)` 渲染并在 `en`/`zh-CN` 同时存在同参数 key；
中文保持既有字面，英文完整。fixture 用户内容可保持原文；错误原因 MUST 走 locale 且不得
出现 `fixture` 等内部词。模型选择器对话框、对话正文/审批卡、Projects 深层与 Project 表单
留待 Slice 2/4，MUST 在 tasks.md 与 PR 列明。

#### Scenario: 英文环境工作区
- **WHEN** 以 `locale: "en"`（或英文系统）打开 `/?fixture=1`
- **THEN** 顶栏、一级导航、工作列头/模式/搜索/空态/欢迎页/输入面占位、右侧状态栏事实与模型思考档均为英文
- **AND** 除 fixture 用户内容外，无中文硬编码标签；错误面不含 `fixture` 内部词

#### Scenario: 中文环境不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一路由
- **THEN** 工作区关键文案保持既有中文字面（工作、新建、新建项目、搜索工作等）
- **AND** 切换语言后无需刷新即生效

#### Scenario: 390 顶栏不截断
- **WHEN** 390 宽度打开会话
- **THEN** 顶栏面包屑仅显示章节名（当前语言）
- **AND** 不出现被截断的会话标题单字

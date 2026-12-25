# Spec delta: client-shell (keel-ai-elements-adoption, #604)

## ADDED Requirements

### Requirement: 对话行、推理、工具与分隔符原样消费 sg AI Elements

转录行 MUST 原样消费 pinned sg AI 组件且不向 sg 传绘制/几何覆盖：用户输入为
`Message`/`BubbleGroup`/`Bubble`/`BubbleContent`，助手头为
`MessageHeader`/`MessageAvatar`（`spark`→`sparkles`），操作为 `MessageFooter`，
推理为 `Reasoning`，工具为 `Tool`，组/家族折叠为 `Trace`（或
`StepGroup`/`StepList`/`StepRow`），分隔为 `Marker`。

#### Scenario: 推理与工具

- **WHEN** 打开含思考、工具组与失败调用的会话
- **THEN** 推理折叠/展开、工具组默认收束并可展开、工具状态与结果可读（中英文
  chrome 无混语）；`Tool` 内保留插件渲染器与 MCP App 子槽位

### Requirement: Markdown 正文与虚拟化长会话保持既有实现

Markdown 正文 MUST 保持 `nsh/base` `TextView`（`chat-markdown` 规格）；虚拟化
`List`、滚动意图/恢复、`maintainVisibleContentPosition` 与 1000 条消息窗口上限
MUST 保持（sg `MessageScroller` 非虚拟化，不挂载）。既有 testID（`reasoning-*`、
`activity-group-*`、`conversation-list`、`conversation-viewport`）保持或有记录的
替代。复制/重试/时间、错误横幅、离线、插件/MCP/OAR 槽位、命令行与只读冻结 MUST
保持原行为。

#### Scenario: 长会话与滚动

- **WHEN** 打开 1000 条消息会话并滚动
- **THEN** 挂载行数保持受限窗口，贴底跟随、上翻暂停、返回会话锚点恢复不变

#### Scenario: 正文流式

- **WHEN** 助手流式输出 Markdown/代码块/表格到提交
- **THEN** 同一渲染器不重排，`chat-markdown` 断言全部保持

### Requirement: 运行中指示器由 #601 决定可见性并以 sg 图形呈现

运行中 loading 的显示条件、时间戳与结束隐藏 MUST 由 #601 决定，本 change MUST
NOT 复制或改动其逻辑；呈现 MUST 使用 sg `StatusGlyph`/`DotLoader`/`TurnStatus`/
`RollingNumber`，`label` 本地化，MUST NOT 混入英文 `formatDuration` 秒数。

#### Scenario: 工作中到结束

- **WHEN** 回合运行（含流式与工具调用中）到结束
- **THEN** 指示器可见性随 #601 断言一致，结束后消失；中英文界面无英文时长串

### Requirement: Composer 壳与附件接入 sg 组件并保持输入契约

Composer MUST 保留 `ComposerSurface` 与 web `RichEditor`（纯文本宿主保持
`Input`）、队列/引导、命令表单/菜单、`$` 补全、草稿恢复与全部
`composer-*` testID；工具栏行 MAY 使用 sg `ComposerFooter`/`ComposerFooterEnd`，
附件 chip MUST 使用 sg `Tag`。

#### Scenario: Composer 既有契约

- **WHEN** 队列/引导切换、停止、发送或 Enter/Shift+Enter
- **THEN** 原行为与 `composer-*` 断言保持，RichEditor 路径不变

### Requirement: 附件行使用 sg Attachment 家族且保留五态与权限面

`AttachmentRow` MUST 使用 sg `Attachment` 家族并保留五态、权限面、缩略图生命
周期、插件预览、投递事实与 `attachment-*` testID；缩略图 `Image` 保留为 Keel
块（sg `AttachmentMedia` 不渲染 children）。

#### Scenario: 附件移除

- **WHEN** 添加并移除附件
- **THEN** chip 使用 sg `Tag`，移除改变列表；附件五态与权限面断言保持

### Requirement: 欢迎建议使用 sg Suggestion 且只预填不发送

欢迎建议 MUST 使用 sg `Suggestion` 且点击只预填不发送，保留 56/44 px 触控与
`conversation-welcome-suggestion-N` 可达。

#### Scenario: 建议预填

- **WHEN** 点击欢迎建议
- **THEN** 输入框被预填且不发送，行高与 390 触控达标

### Requirement: 审批卡与模型选择器保留 Keel 协议能力并记录上游缺口

`ApprovalCard` 与 `SessionModelPicker` MUST 保持现有协议状态机：审批期限倒计时、
暂停/继续与 typing-pause 自愈、敏感屏蔽/显示、批问独立锁定、skip、推荐、只读、
冲突/超时/取消/已答回执；模型选择器会话/租户对比、重置、能力事实、surface 切换
确认与空/错态。MUST NOT 在 sg 缺少对应能力时强换为 `Confirmation`/`AskCard`/
`Questionnaire`/`ModelSelector`；缺口 MUST 记录为上游请求。

#### Scenario: 审批全状态

- **WHEN** 审批处于开放/暂停/敏感/批问/超时/只读/冲突/已答
- **THEN** 既有 `approval-*` 断言全部通过，行为不变

### Requirement: 无投影数据的 sg AI 组件不伪造挂载

`ContextRing`/`Context`、`Sources`/`InlineCitation` 与无投影数据的 `Plan`/`Task`/
`Checkpoint`/`StackTrace`/`TestResults`/`FileTree`/`Terminal`/`Subagent`/
`TaskNotice`/`DiffView` MUST NOT 伪造数据挂载，缺口 MUST 写入 change 记录。

#### Scenario: 不伪造上下文用量

- **WHEN** 会话无权威 used-context 事实
- **THEN** 不渲染 `ContextRing`/伪造用量，记录数据缺口

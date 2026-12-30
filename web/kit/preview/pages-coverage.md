# ComponentsPreview page & composite coverage

Single source for the Owner scope in issue #464: every product route/page and
every page-level composite is either a real preview entry (`preview`, with the
entry name in the `entry` column) or explicitly `uncovered` with the reason and
owner slice. Counts and the UNCOVERED list are computed by
`scripts/pages-coverage.mjs` from this table, the real route union and the real
preview manifest/registry; do not copy counts into prose.

`owner` names the follow-up slice and the owner identity. `P-2` / `P-3` are the
remaining slices from issue #464.

| id | kind | status | entry | owner | note |
|---|---|---|---|---|---|
| workspace | route | preview | WorkspacePage | @preview-lane | 真实 WorkspaceColumns（WorkNavigation + KeelHarnessChatView/Conversation + SessionStatusPane）由真实 store + fixture 驱动；Conversation/WorkNavigation/SessionList 仍有独立复合条目。 |
| settings | route | preview | SettingsScreen | @preview-lane | 真实 SettingsScreen：模型接入 section + 两级导航树 + fixture store；loading/empty/error/permission 由真实 store 信号驱动。 |
| plugins | route | preview | PluginsScreen | @preview-lane | 真实 PluginsScreen：插件清单 + 详情折叠 + 触发器；loading/empty/error/403 由真实 store.loadPlugins + fixture 传输驱动。 |
| kit | route | uncovered | | @warbler1 | 开发专用 /kit 路由：ComponentsPreview 自身就是预览宿主，不再嵌套预览。 |
| board | route | preview | BoardPage | @preview-lane | 真实 BoardPage/BoardSurface：queue/task/sync/automation 四个视图；loading/empty/error/permission/disabled 由真实 boardStore + 失效传输驱动。 |
| gone | route | preview | GonePage | @preview-lane | 真实 GonePage：已退役 /superagent 地址的 404 占位页。 |
| teams | route | preview | TeamsChapter | @preview-lane | 真实 TeamsChapter：团队索引 + 团队页；loading/empty/error/permission 由真实 botAccess + fixture 身份传输驱动。 |
| identity | route | preview | IdentityChapter | @preview-lane | 真实 IdentityChapter：账号/权限组索引列 + 对象详情；loading/empty/error/permission 由真实 identityAccess + fixture 驱动。 |
| records | route | preview | RecordsChapter | @preview-lane | 真实 RecordsChapter：审计台账 + 详情；loading/empty/error/403/unavailable 由真实 identityAccess + fixture 驱动。 |
| auth-gate | gate | preview | AuthGate | @preview-lane | 真实 LoginScreen/AuthGate：checking/required/bootstrap/must-change/offline/403/success notice 由真实 store 状态渲染，无假登录提交。 |
| work-navigation | composite | preview | WorkNavigation | @warbler1 | 真实 WorkNavigation 屏幕：Bots/Projects/Sessions 三种模式、Pin、搜索与权限/加载/空/错误面。 |
| session-list | composite | preview | SessionList | @warbler1 | 真实 SessionList 屏幕：真实行、来源筛选、搜索、加载/空/错误/权限面。 |
| conversation | composite | preview | Conversation | @warbler1 | 真实 Conversation 屏幕：会话列 + 时间线 + ComposerDock；真实 ConversationView fixture。 |
| messages-turn-row-tool-rows | composite | preview | Conversation | @warbler1 | Conversation 预览以真实 fixture 渲染 Messages / TurnRow / 工具行，不另设手写副本。 |
| approval-card | composite | preview | Conversation | @warbler1 | Conversation fixture 含 open decision，ApprovalCard 真实渲染并可按（回答动作走真实 store）。 |
| composer | composite | preview | Conversation | @warbler1 | Conversation 预览挂载真实 Composer；输入/队列/发送禁用态可见。 |
| composer-dock | composite | preview | ComposerDock | @warbler1 | kit 布局块已有独立 Components 条目；组合形态由 Conversation 覆盖。 |
| session-status-pane | composite | preview | SessionStatusPane | @preview-lane | 真实 SessionStatusPane：模型/用量/连接/工具/插件/交付物。 |
| system-bar | composite | preview | SystemBarOverlays | @preview-lane | 真实 SystemBarOverlays：根层通知面板与声音设置浮层。 |
| settings-screen | composite | preview | SettingsScreen | @preview-lane | 真实 SettingsScreen 整页。 |
| settings-frame | composite | preview | SettingsFrame | @preview-lane | 真实 SettingsFrame：内容框架 + 两级导航树 + 首页分组卡片。 |
| board-queue | composite | preview | BoardPage | @preview-lane | BoardPage queue 视图（真实 BoardSurface）。 |
| board-task | composite | preview | BoardPage | @preview-lane | BoardPage task 详情视图（真实 BoardSurface）。 |
| board-automation | composite | preview | BoardPage | @preview-lane | BoardPage automation 视图（真实 BoardSurface）。 |
| board-sync | composite | preview | BoardPage | @preview-lane | BoardPage sync 视图（真实 BoardSurface）。 |
| books-chrome | composite | preview | BooksChapterRoute | @preview-lane | 真实 BooksChapterRoute 章路由（NativeShell 由宿主提供）。 |
| books-chapters | composite | preview | BooksChapterRoute | @preview-lane | 真实 BooksChapterRoute 章路由内容。 |
| books-bots | composite | preview | EmployeeDetailPanel | @preview-lane | 真实 EmployeeDetailPanel：Bot 详情（身份/能力/密钥/会话 tab）。 |
| books-teams | composite | preview | TeamsChapter | @preview-lane | 真实 TeamsChapter：Teams 章。 |
| books-runs | composite | preview | TeamRunPage | @preview-lane | 真实 TeamRunPage：团队运行拓扑。 |
| plugins-screen | composite | preview | PluginsScreen | @preview-lane | 真实 PluginsScreen 页面主体。 |
| command-palette | composite | preview | CommandPalette | @preview-lane | 真实 CommandPalette：会话/任务/命令/模型/设置/插件行；loading/empty/error 由 fixture 传输驱动。 |
| model-picker | composite | preview | SessionModelPicker | @preview-lane | 真实 SessionModelPicker dialog：当前选择/租户默认/模型列表；loading/empty/error 由真实 registry 驱动。 |
| share-dialog | composite | preview | ShareDialog | @preview-lane | 真实 ShareDialog：共享列表 + 添加候选 + 撤销确认。 |
| freeze-dialog | composite | preview | FreezeDialog | @preview-lane | 真实 FreezeDialog：冻结/解除冻结原因对话框。 |
| delete-dialog | composite | preview | DeleteDialog | @preview-lane | 真实 DeleteDialog：删除会话确认（kit AlertDialog）。 |
| sandbox-tree | composite | preview | SandboxesSection | @preview-lane | 真实 SandboxesSection：设备 Sandbox 树 + 详情。 |
| message-markdown | composite | preview | Conversation | @warbler1 | Conversation fixture 的 assistant 输出包含真实 Markdown，由生产 MessageMarkdown 渲染。 |
| text-view | composite | preview | Conversation | @warbler1 | 文本/代码块由 Conversation 的 TurnRow 真实 TextView 渲染。 |
| attachment-row | composite | preview | AttachmentRow | @preview-lane | 真实 AttachmentRow：附件行五态 + 真实 source 注入。 |
| chat-view-embed | composite | preview | ChatViewEmbed | @preview-lane | 真实 KeelHarnessChatView：会话主列 + 可选导航/协作栏。 |

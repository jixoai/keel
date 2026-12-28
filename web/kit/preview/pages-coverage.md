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
| workspace | route | uncovered | | P-2 · @warbler1 | 工作区整页由 NativeShell contentMode=fill 内的内容列（WorkNavigation / 主列 / 可选 SessionStatusPane）与 ChatView embed 组合；本切片只覆盖其 Conversation / WorkNavigation / SessionList 复合入口。 |
| settings | route | uncovered | | P-2 · @warbler1 | SettingsScreen / settings-frame 页面切片（P-2）；需要 sections 的 fixture 与设备/凭据只读门。 |
| plugins | route | uncovered | | P-2 · @warbler1 | PluginsScreen 页面切片（P-2）；插件清单读取与 403 面需要独立 fixture。 |
| kit | route | uncovered | | @warbler1 | 开发专用 /kit 路由：ComponentsPreview 自身就是预览宿主，不再嵌套预览。 |
| board | route | uncovered | | P-2 · @warbler1 | Board queue/task/automation/sync 四个视图的页面切片（P-2）。 |
| gone | route | uncovered | | P-3 · @warbler1 | 已退役 /superagent 地址的 404 占位页；没有独立产品内容可预览。 |
| teams | route | uncovered | | P-2 · @warbler1 | Books Teams / Runs 页面切片（P-2）。 |
| identity | route | uncovered | | P-2 · @warbler1 | Identity accounts/groups 页面切片（P-2）。 |
| records | route | uncovered | | P-2 · @warbler1 | Records 章节页面切片（P-2）。 |
| auth-gate | gate | uncovered | | P-3 · @warbler1 | Login/AuthGate 依赖真实凭据与引导流程；P-3 切片处理，不用假登录。 |
| work-navigation | composite | preview | WorkNavigation | @warbler1 | 真实 WorkNavigation 屏幕：Bots/Projects/Sessions 三种模式、Pin、搜索与权限/加载/空/错误面。 |
| session-list | composite | preview | SessionList | @warbler1 | 真实 SessionList 屏幕：真实行、来源筛选、搜索、加载/空/错误/权限面。 |
| conversation | composite | preview | Conversation | @warbler1 | 真实 Conversation 屏幕：会话列 + 时间线 + ComposerDock；真实 ConversationView fixture。 |
| messages-turn-row-tool-rows | composite | preview | Conversation | @warbler1 | Conversation 预览以真实 fixture 渲染 Messages / TurnRow / 工具行，不另设手写副本。 |
| approval-card | composite | preview | Conversation | @warbler1 | Conversation fixture 含 open decision，ApprovalCard 真实渲染并可按（回答动作走真实 store）。 |
| composer | composite | preview | Conversation | @warbler1 | Conversation 预览挂载真实 Composer；输入/队列/发送禁用态可见。 |
| composer-dock | composite | preview | ComposerDock | @warbler1 | kit 布局块已有独立 Components 条目；组合形态由 Conversation 覆盖。 |
| session-status-pane | composite | uncovered | | P-2 · @warbler1 | SessionStatusPane 是工作区内容列的右侧栏，需要打开的会话与 usage/tool/plugin 读取 fixture；P-2。 |
| system-bar | composite | uncovered | | P-3 · @warbler1 | SystemBar/Overlays 是 app 根层 UI，需要完整的 notices/overlay 宿主；P-3。 |
| settings-screen | composite | uncovered | | P-2 · @warbler1 | SettingsScreen 整页（P-2）。 |
| settings-frame | composite | uncovered | | P-2 · @warbler1 | settings-frame 的内容框架（设置导航树由页面自绘：≥1280 停靠树列、<1280 首页单列树/左抽屉；P-2）。 |
| board-queue | composite | uncovered | | P-2 · @warbler1 | Board queue 视图（P-2）。 |
| board-task | composite | uncovered | | P-2 · @warbler1 | Board task 详情（P-2）。 |
| board-automation | composite | uncovered | | P-2 · @warbler1 | Board automation 视图（P-2）。 |
| board-sync | composite | uncovered | | P-2 · @warbler1 | Board sync 视图（P-2）。 |
| books-chrome | composite | uncovered | | P-2 · @warbler1 | Books 章节的壳层内容（S2-A 起由 NativeShell 包裹；P-2）。 |
| books-chapters | composite | uncovered | | P-2 · @warbler1 | Books 章节路由内容（P-2）。 |
| books-bots | composite | uncovered | | P-2 · @warbler1 | Books Bots 章（P-2）。 |
| books-teams | composite | uncovered | | P-2 · @warbler1 | Books Teams 章（P-2）。 |
| books-runs | composite | uncovered | | P-2 · @warbler1 | Books Runs 章（P-2）。 |
| plugins-screen | composite | uncovered | | P-2 · @warbler1 | PluginsScreen 页面主体（P-2）。 |
| command-palette | composite | uncovered | | P-3 · @warbler1 | 全局命令面板（P-3）。 |
| model-picker | composite | uncovered | | P-3 · @warbler1 | SessionModelPicker 的 dialog 面（P-3）。 |
| share-dialog | composite | uncovered | | P-3 · @warbler1 | ShareDialog（P-3）。 |
| freeze-dialog | composite | uncovered | | P-3 · @warbler1 | FreezeDialog（P-3）；冻结后的会话内容已由 Conversation 的 frozen 状态覆盖。 |
| delete-dialog | composite | uncovered | | P-3 · @warbler1 | 删除确认 dialog（P-3）。 |
| sandbox-tree | composite | uncovered | | P-3 · @warbler1 | SandboxTree（P-3）。 |
| message-markdown | composite | preview | Conversation | @warbler1 | Conversation fixture 的 assistant 输出包含真实 Markdown，由生产 MessageMarkdown 渲染。 |
| text-view | composite | preview | Conversation | @warbler1 | 文本/代码块由 Conversation 的 TurnRow 真实 TextView 渲染。 |
| attachment-row | composite | uncovered | | P-3 · @warbler1 | AttachmentRow 需要附件/文件 ticket fixture；P-3。 |
| chat-view-embed | composite | uncovered | | P-3 · @warbler1 | KeelHarnessChatView 的宿主/embed 包装（P-3）；其会话主列已由 Conversation 覆盖。 |

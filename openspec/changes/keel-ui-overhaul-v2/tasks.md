# Tasks: keel-ui-overhaul-v2（Slice 1 · Studio shell & workspace）

## 1. 审计与方向
- [x] 1.1 真实打包产物（`origin/main` `f72f4caa`）跑 1280/390 × dark/light × 主要路由截图，核对 console/溢出（28 张）。
- [x] 1.2 写 `design/UI-V3.md`：审计表（file:line + 证据）、Keel Studio 方向与数值规则、slice 路线、后端/上线需求。
- [x] 1.3 在 `jixoai/keel` issue #228 记录审计、方向、首版范围与需要的上线/复核支持（comment 7794640353）。

## 2. 外壳与导航（呈现层）
- [x] 2.1 `books/shell.tsx`：一级导航/手机底栏选中态（3px 玉色竖条 + accent 底 + semibold）；保留 testID 与能力门。
- [x] 2.2 `system-bar.tsx`：390 会话态面包屑只保留章节名，修复 `Work > 发` 截断；桌面面包屑不变。
- [x] 2.3 `settings-frame.tsx`：桌面 `/settings` 首页只渲染分组栏 + 首页内容，隐藏二级 section 栏；分组卡片内仍直接列出全部 section 入口（#381 信号）；打开 section 仍为三栏，768/390 保持原合同。
- [x] 2.3a `App.tsx`：右侧状态栏打开、主列收窄时，状态徽标与模型 chip 让位给右侧状态栏，收起按钮保持可见可达（修复 baseline 中 toggle 被面板覆盖的问题）。
- [x] 2.4 权限态去重：`session.read` 缺失时宽屏只渲染一份工作列权限面（无侧栏重复），并隐藏 New / New project / 模式 Tab / 搜索等不可用操作；`state-permission-*` 证据与断言确认 `workNavCount=1`、`newButtons=0`、`searchFields=0`。
- [x] 2.5 390 统一 gutter=20（`workshop.mobileGutter`）：工作列头/模式/搜索/行、欢迎块、欢迎与普通会话 ComposerDock、设置内容同用 20px；项目 chip 在触控布局 ≥44px；P2 修正 `shell.tsx` activeStyle 未选中按下态与欢迎块 `welcomeMeasure=600` 数值同步。

## 3. 工作区 / 会话索引
- [x] 3.1 `work-navigation.tsx` 头部：本地化标题、唯一实心「新建」（plus），「新建项目」ghost；保留 `session-new`/`work-new-project` testID 与能力门。
- [x] 3.2 搜索框：搜索图标 + 1px 边框 + 10px 圆角 + 34px（390 44px）；`session-search` testID 与输入行为不变。
- [x] 3.3 行结构：两行主体 + 条件第三行（项目 chip/共享归属）；选中竖条/选中底；桌面端行尾 `...` 仅 hover/聚焦/当前行可见（保持挂载可聚焦，TUI/触控常显）；390 无横向裁切。
- [x] 3.4 分组/置顶 caption、空/错/载/权限态统一层级与文案；Projects 顶层空/错/权限态一并双语化；保留既有 testID 与本地化 key。
- [x] 3.5 TUI 行操作收口：终端 host 行尾菜单改为短文字 Button（`work.row.menuShort` = 操作/More，无障碍标签仍完整）而非宽图标按钮；行标题 `minWidth: space["4xl"]`。修复英文长状态徽标挤掉 TUI 行标题（CI `command-palette`）与 TUI 行中心命中宽菜单按钮（CI `composer-queue-preview`；症状是 stop 未出现，根因是行点击打开菜单而未进入会话，并非 Stop 控件缺失）两个根因。`composer-queue-preview` 断言加强：必须进入 `conversation-panel`，运行中与排队后 `composer-stop`/`composer-send` 均挂载可见不裁切。

## 4. 欢迎页与输入面
- [x] 4.1 `messages.tsx` `EmptyConversation`：居中左对齐最大宽 560 的欢迎块（kicker + 40px 主句 + 17px 说明 + 边框容器内三条 56px 建议行，图标块/文案/箭头，hairline 分隔）；保留 testID/预填语义/56px 行高。
- [x] 4.2 `composer-dock.tsx` `ComposerSurface`：1px 边框、轻阴影、去掉 hover 底色变化、保留 focus-within ring；不改 dock 几何。
- [x] 4.3 `composer.tsx`：输入占位/提示/附件/队列卡/发送/停止/投递方式/发送快捷键文案双语化并保持既有行为（工具条重排留 Slice 2）。
- [x] 4.4 `App.tsx`：无打开会话时不再渲染冗余「Keel」header 与空状态栏开关，由欢迎区拥有整列。
- [x] 4.5 窄输入区（右侧状态栏打开的 1280 主列/390 忙碌）：工具条自动两行，Stop+Send 固定在第二行右侧且完整落在 `composer-surface` 内；`conversation.web.test.tsx` 新增 1280 状态栏忙碌 + 390 gutter/chip 回归断言。
- [x] 4.6 欢迎建议行允许两行（英文 390 不截断），高度仍 ≥56px。

## 5. 文案与本地化
- [x] 5.1 新增/复用 `web/locales/{zh-CN,en}.json` key：外壳/导航、工作列默认视图（Sessions/Bots 分组/行状态/相对时间/搜索与空错载权限态/Projects 顶层空错权限态）、欢迎页、输入区；中文保持现有字面，英文完整。
- [x] 5.2 英文 locale（`?fixture=1` 系统 en）下 workspace 截图确认 chrome 与主区均为英文（fixture 数据除外）；中文 locale 不回归（`zh-*` 截图）。
- [x] 5.3 记录未迁移项（留待 Slice 2/4，不冒充完成）：**右侧状态栏事实文案（`session-status-pane.tsx`）、`reasoningLabel`（头部模型 chip 的「· 高」）、模型选择器对话框（`model-picker.tsx`）**、对话正文与审批卡、Projects 深层列表/Project 表单、Board/Bots/Teams/Settings 内容页已有硬编码文案；**英文一致性验收范围收窄为 welcome + work list 路由**。受本地化标签影响的既有测试补 `zh-CN` locale pin（或用中文断言替换英文默认），包括 CI #49982029541 暴露的 `chat-view.tui.test.tsx`、`commands-blocked.test.tsx`；`command-palette.tui.test.tsx` 的根因是英文长状态徽标在 TUI 挤掉行标题（非断言漂移），已通过行标题 `minWidth: space["4xl"]` 修复并保留英文断言。
- [x] 5.4 错误文案走 locale：`errorMessageOf` 的 503 前缀与 fixture 导航失败原因均经 `t()`（中文保持「服务暂不可用：…」，英文无中文/无 `fixture` 内部词）；`state-error-*` 元素级断言确认。

## 6. 测试、证据与收口
- [x] 6.1 更新/新增测试（本地实际结果）：`work-navigation`（12/12）、`conversation-welcome.layout`（1/1，pin zh-CN）、`settings-ia`（10/10，1280 首页去重+section 入口断言）、`settings-page-gate`（3/3）、`system-bar`（8/8）、`App.tui`（28/28）、`conversation.tui`（18/18）、`conversation.web`（10/10，新增 1280 状态栏忙碌发送按钮 + 390 gutter/chip 回归）、`share.tui`（3/3）、`embed/chat-view.tui`（14/14，pin zh-CN）、`commands-blocked`（2/2，pin zh-CN）、`command-palette.tui`（3/3，行标题 min-width 修复）、`approval-prompt.tui`（15/15）、`approval-layout`/`approval-answered-layout`（skip on TUI）、`approval-visibility`（1/1）、`commands.tui`（8/8）、`composer-queue-preview`（1/1，终态修复）、`oar-run`（8/8）、`open-intelligent-render`（5/5+1 skip）、`open-intelligent.tui`（6/6）、`books.tui`（34/34）、`board.web`（11/11）、`run-state`（4/4）。CI run `49982029541` 的 5 个失败（chat-view 2、commands-blocked 2、command-palette 1）已修复；run `49990426821` 中 `web-tests (b)`/`web-tests (c)`/`kit`/`gates`/`web-extras` 已过，`web-tests (a)` 暴露 `composer-queue-preview` 的 TUI 行中心命中宽菜单按钮问题，由 3.5 修复并在本地 1/1 复验；未声称全量单机运行，CI 全 10 job 以新 run 为准。
- [x] 6.2 打包 before（`origin/main`）与 after（本分支）；脚本 `evidence/capture.mjs` 生成 1280/390 × dark/light、五态（before/after）、zh-CN、per-file 覆盖与 HTML 报告；结果 **49/49 checks、87 shots、UNCOVERED=0、console errors 0/0、overflow 0**（目录 `evidence/20261217-studio-shell/`）；新增 permission 单面/无假操作、390 gutter/chip、1280 状态栏忙碌 Send/收起按钮、英文错误面、设置 1280 首屏 6 组/14 入口等断言。
- [x] 6.3 运行 `cd web && nsh check`（0）、kit lints（ui-alignment / kit-size / kit-icon / kit-imports 全 clean）、`openspec validate keel-ui-overhaul-v2 --strict`（valid）、`git diff --check`（clean）；回收本地 server/Chrome 进程。
- [x] 6.4 提交（带 `🤖jixoai/keel@quarry49⌨️`）、push 分支、开 PR 并在 issue #228 写清证据、取舍（#371/#381）与需要主线程的 alpha 预览/独立 A/B/C 复核；不自行合并。
- [ ] 6.5 主线程 alpha 预览部署（`alpha-keel-*.fde2e.com`）与独立 A/B/C 复核 MERGE 后合并；本 change 归档待合并/验收后处理。

## 已知后续（Slice 2/4，非本 PR 声称）
- 对话正文/审批卡/工具组英文文案、忙碌输入工具条层级与审批板视觉（Slice 2）。
- Board 工具层收敛与 390 行节奏、Bots/Teams 表格去噪与空列、Settings 内容页/插件/登录五态（Slice 3–5）。
- `keel-work-ia-reduction`（#371）的 `/bots` 章节删除、花名册/建会话流程合并留待该 change，本 PR 只做视觉与层级，不预占 IA 决定。
- Owner 对设置 A/B/C 的最终答复（#381）后，再定设置首页更深的形态；当前保证所有 section 首页直出可点。
- Alpha 静态托管没有 SPA deep-link fallback：`/settings`、`/board` 等直接深链 404 是托管形态，不是源码缺陷；预览请从根路径导航（PR/issue 已注明）。
- 右侧状态栏事实文案 / `reasoningLabel` / 模型选择器对话框 / 对话正文与审批卡 / Projects 深层与 Project 表单仍为英文未迁移项（Slice 2/4）。

# Keel Studio — UI Direction v3（issue #228 · 2026-12-17）

> 范围：Keel web/TUI 客户端前端彻底升级的**唯一设计方向源**。前两版
> `design/UI-DIRECTION.md`（Quiet Workshop）与 `design/DESIGN-LANGUAGE-V2.md`
> （Editorial Workshop）的数值与构图被本文件继承或替换的地方，以本文件为准。
> 流程：现状审计（真实打包产物截图）→ 方向 → 逐 slice 实现与独立验收。
> 不使用 OpenDesign；组件只用 `web/src/ui/kit`（shadcn 一手来源 + 主题令牌 + lucide 单色）。

## 0. 审计：当前真实界面（2026-12-17，main `f72f4caa` 打包产物）

证据：`openspec/changes/keel-ui-overhaul-v2/evidence/audit-before/`（脚本驱动 CDP，1280×900 与
390×844 × dark/light × workspace/board/bots/teams/settings/plugins，28 张；`audit.json` 记录
console/page 错误 0、横向溢出 0）。截图只作事实记录，不替代产品验收。

### 0.1 跨路由 / 外壳

| # | 问题 | 证据（file:line） | 观察 |
|---|---|---|---|
| A1 | **同一屏中英混排**：外壳串走 `t()`，工作区/欢迎/输入区硬编码中文；系统为英文时顶栏、侧栏、面板是英文，主区是中文 | `web/src/ui/locale.ts:1-49`（跟随系统）；`web/src/weights/books/shell.tsx`（审计时 f72f4caa 的 `screens/books/shell.tsx:52-53,145`）；`web/src/screens/work-navigation.tsx:95,1035-1047,1071-1097`；`web/src/screens/messages.tsx:2344-2368` | `workspace-list-1280-dark.png`、`conversation-390-dark.png`：顶栏 "KEEL Work"，列表标题「工作」、按钮「新建」、标签 "Bots/Projects/Sessions"。英文用户无法获得一致界面 |
| A2 | **390 顶栏面包屑被截成单字**：会话打开时顶栏塞入 `Work > <会话名>`，被右侧四个图标挤成 `Work > 发` | `web/src/screens/system-bar.tsx:236-294`；`padLeft/Right` `:128-150` | `conversation-390-dark.png` 顶部 |
| A3 | **设置首页 1280 重复导航**：`/settings` 同时渲染分组栏、分组二级栏、以及内容卡里重复的六个分组卡片 | `web/src/screens/settings-frame.tsx:58-60,144-176,371,388-490` | `settings-1280-dark.png`：三列中第二列与第三列语义重复，首屏像三层导航叠在一起 |
| A4 | **一级导航选中态过弱**：选中仅浅色药丸底（light 下与背景差 < 2% 亮度），无当前位置的纵向标记；caption 极小 | `web/src/weights/books/shell.tsx`（审计时 f72f4caa 的 `screens/books/shell.tsx:56-99,112-180`）；`web/theme.json` `sidebar-accent` | `workspace-list-1280-dark.png` / `-light.png`；390 底部栏同理（审计时 f72f4caa 的 `shell.tsx:196-275`） |
| A5 | **顶栏动作平铺**：桌面端 4 个图标动作（声音/通知/主题/命令）与文字标记、面包屑同权；390 仍保留 4 个图标 | `web/src/screens/system-bar.tsx:300-420` | `workspace-list-390-dark.png` 顶栏 |

### 0.2 工作区 / 会话索引

| # | 问题 | 证据（file:line） | 观察 |
|---|---|---|---|
| B1 | **头部两个创建动作竞争**：高频「新建」是 ghost，低频「新建项目」是实心主按钮 | `web/src/screens/work-navigation.tsx:1034-1040` | `workspace-list-1280-dark.png`：视觉主动作是「+ 新建项目」，违反「每区域一个主动作」 |
| B2 | **每行常驻操作与噪声**：每行右侧 `...` 永远可见；标题行常驻多种 Badge；预览行再带时间；第三行再挂项目 chip → 单行 3–4 行高、8+ 可点区域 | `web/src/screens/work-navigation.tsx:263-324` | `workspace-list-1280-dark.png`：列表像调试列表，不像可扫读的会话索引 |
| B3 | **搜索框无焦点语言**：纯填色块、无搜索图标、无边框，与上方分段托盘叠成两层灰色块 | `web/src/screens/work-navigation.tsx:1046-1048` | `workspace-list-1280-dark.png` / `-light.png` |
| B4 | **空态/错误态是通用组件原样**：缺标题层级与下一步主操作设计；加载骨架与行结构不对应 | `web/src/screens/work-navigation.tsx:1049-1097` | 依赖 `Empty` 默认居中，390 与桌面观感未调 |

### 0.3 欢迎 / 对话 / 输入区

| # | 问题 | 证据（file:line） | 观察 |
|---|---|---|---|
| C1 | **欢迎页松散**：40px 标题悬浮在左上，下方三条 56px 建议行无容器、图标与文字失衡，输入区远在底部 | `web/src/screens/messages.tsx:2343-2397`；`web/src/ui/kit/layout/composer-dock.tsx:88-160` | `workspace-list-1280-dark.png` / `-light.png`：留白没有被组织，像未完成的空白页 |
| C2 | **输入区 hover 变色**：鼠标移入整个 ComposerSurface 变 `color.hover`，写作面在指针下变色；无边框，light 下与画布边界消失 | `web/src/ui/kit/layout/composer-dock.tsx:210-241` | `conversation-1280-light.png`；`-dark.png` 中 hover 也会变成灰绿 |
| C3 | **输入区工具条在 390 过载**：附件 + 队列/引导 + 实心红「停止」+ 绿「发送」四组同权同排 | `web/src/screens/composer.tsx:902-1010` | `conversation-390-dark.png` 底部 |
| C4 | **会话头与正文重复状态**：头部 Badge「等待确认」+ 审批卡内「等待确认/剩余时间」；模型 chip 文本长 | `web/App.tsx:327-420`；`web/src/screens/model-picker.tsx:110-170`；`web/src/screens/messages.tsx` 审批卡 | `conversation-1280-dark.png` / `conversation-390-dark.png` |

### 0.4 任务板 / 管理页 / 明暗

| # | 问题 | 证据（file:line） | 观察 |
|---|---|---|---|
| D1 | **看板首屏工具层堆叠**：主状态 Tab、子状态 Tab、5 个筛选 Select、归档按钮占满上半屏；1280 头部右侧半屏空 | `web/src/screens/board/queue.tsx:87-140`；`web/src/screens/board/page.tsx` | `board-1280-dark.png`、`board-390-dark.png`：390 列表前有三行筛选，行内元信息换行不齐 |
| E1 | **员工/团队表信息质量低**：主列展示裸 Bot ID 副行；常驻「最近活动」空列并附解释长句；表头/行分隔弱、大片空画布 | `web/src/weights/books/bots.tsx`（审计时 f72f4caa 的 `screens/books/bots.tsx:470-506`）；`web/src/weights/books/teams.tsx` | `bots-1280-dark.png`、`teams-1280-dark.png` |
| E2 | **Light 模式平面差不足**：sidebar `#edf1e9` / background `#f7f8f5` / panel `#f0f3ee` 彼此接近，选中底 `#dce9d9` 弱；无边框的输入/导航边界靠猜 | `web/theme.json` light 组 | `workspace-list-1280-light.png`、`conversation-1280-light.png` |

**保留的优点**：语义令牌 + 能力门 `can()`；720px 阅读列；v2 字号体系（15/17/13/40）；
390 底部 4 项 + 更多与 44px 触控；SSE 实时更新；无横向溢出；fixture 仅开发态。

## 1. 方向：Keel Studio · Quiet Precision

**一句话**：像一间整理过的专业工作室——深色墨绿石墨与暖纸两种底，克制的玉色只标「现在」和
「主要动作」；字号和留白建立层级，不用卡片和描边堆信息；每一屏都能一眼看到下一步。

「高端大气」来自：单一画布上的三层平面（画布 / 面板 / 浮动输入面）、明确的字号阶梯、
统一的 4px 节奏、干净的选中指示与极少量玉色。
「接地气易用」来自：每个区域只有一个主动作、行内操作按需出现、空/错/载/权限/成功都有
人话与下一步、界面语言一致、390 单手可完成主路径。

### 1.1 数值规则（可验收）

| 项 | 规则 |
|---|---|
| 平面 | 画布 `background` → 面板 `panel`/`sidebar` → 浮层 `card`/`popover`。默认无卡片框；1px 线只做结构分隔（header 下沿、面板边界、输入面边界） |
| 字号 | Display 40/46（仅欢迎主句）；Section 20/26；Row 15/22；Meta 13/18；Key 11–12 仅缩写/数字。中文正文 ≥13px，不用 10px |
| 间距 | 4/8/12/16/24/32/40；面板内边距 16，页面节间距 ≥32，欢迎块间距 32 |
| 圆角 | 控件 10，面板/输入面 16，欢迎建议组 16，浮层 20，药丸 999 |
| 颜色 | 玉色只用于：每区域唯一主按钮、当前导航选中竖条/图标/文字、焦点环。其余用 ink/muted。状态色只出现在小徽标或点 + 词 |
| 阴影 | 只有浮动面（输入区、弹层）有阴影；列表/内容/导航零阴影 |
| 动效 | 120–180ms ease-out；只做颜色/透明度/按压反馈；`prefers-reduced-motion` 下为 0 |
| 触控 | ≤767 所有可点目标 ≥44×44；390 边距 20 |

### 1.2 外壳与导航（Slice 1）

- **顶栏 52px**：左品牌 + 面包屑；390 打开会话时面包屑只保留章节名（会话名已在工作区头部），
  不再出现截断的单字。右侧动作保持图标按钮 28px（390 为 44px），顺序不变。
- **一级导航 208px**：仍是带图标与文字的列表；选中行 = 3px 玉色竖条 + `sidebar-accent` 底 +
  semibold 墨色文字 + 品牌色图标；未选中 = `shell-material-muted`。分组 caption 保留
  testID，12px、muted；Settings 固定底部。手机底栏选中同样用玉色图标/文字 + tint。
- **设置首页**：**本 slice 不改设置首页（Owner 2026-12-17 对 #381 裁决：先不动，先上线
  原生材质与 shell 导航）**；桌面设置首页去重/两列网格/手机 gutter 等改动已回退，
  设置页保持基线形态。后续按 Owner 反馈另立 slice。
- **权限态**：1280 缺少 `session.read` 时基线在侧栏与主区各渲染一次工作列（ABC 复核确认
  为 `f72f4caa` 既有问题）；**本 slice 明确不修**，不作为通过证据；若需修复另立 change。
- **右侧状态栏打开时**：主列收窄到 320px 下限，头部的运行状态徽标与会话模型 chip 让位
  （右侧状态栏已显示同一事实），保证「收起右侧状态栏」按钮始终可见可点。

### 1.3 工作区 / 会话索引（Slice 1）

- **列头**：17px semibold「工作」/ "Work" + 唯一实心主按钮「新建」（icon plus）；「新建项目」
  降为 ghost 文本按钮（其能力门不变）。高度 52px，下沿 1px hairline。
- **模式切换**：Bots / Projects / Sessions 保持 kit Tabs，分段托盘统一；
  搜索框带搜索图标、1px `border` 边框、10px 圆角、34px 高（390 为 44px）。
- **行**：两行主体（标题 15 semibold + Badge，预览 13 muted + 右对齐 11px 等宽时间）；
  仅当有项目 chip 或共享归属时出现第三行。行高 ≥56px，内边距 8/10，10px 圆角；
  选中 = 左侧 3px 玉色竖条 + `selected` 底；hover = `hover` 底。
- **按需操作**：桌面端行尾 `...` 仅在 hover / 聚焦 / 当前会话时可见（保持挂载与可访问，
  键盘 Tab 可达）；触控布局与 TUI 保持常显。Bot 分组标题、置顶分组 caption 使用
  12–13px semibold muted；空态/错误/加载/权限四态使用同一结构：标题 + 一句说明 + 一个动作。
- **文案**：外壳、工作列默认视图（Sessions/Bots 分组、行状态、相对时间、搜索与空/错/载/权限态、
  Projects 顶层状态）、欢迎页、输入区、**右侧状态栏事实文案与 `reasoningLabel`（模型 chip
  的思考档）**、错误面（含 503 前缀与 fixture 失败原因，不出现 `fixture` 内部词）全部进
  `web/locales/{zh-CN,en}.json`；中文保持既有字面，英文提供同等质量文案。英文一致性验收
  覆盖上述面；模型选择器对话框、对话正文/审批卡、Projects 深层与 Project 表单留待
  Slice 2/4（见 tasks.md §5.3 与 PR 声明）。

### 1.4 欢迎页与输入区（Slice 1）

- **欢迎块**：在阅读列内垂直居中、左对齐，最大宽 600；kicker（12px 玉色点 + 文案）+
  40px 主句「从一件事开始」+ 17px 说明；下方一个整体边框容器（1px `border`、16px 圆角、
  `card` 底）收纳三条 56px 建议行：28px 图标块 + 15px 文本 + 右箭头，行间 hairline。
  点击只预填、不发送；`conversation-welcome-suggestion-{1..3}` 与 56px 高度不变。
- **输入面**：`ComposerSurface` 改为 16px 圆角 + 1px `border` + 轻阴影；hover 不再改变底色；
  focus-within 用品牌色 2px ring；`padding 12px`、内部间距 8px。390 下 44px 触控。
- **390 统一 gutter = 20px**（`workshop.mobileGutter`）：工作列头部/模式/搜索/行、欢迎块、
  欢迎与普通会话的 ComposerDock 同用这一边距（设置页不改，见上）。
- **窄输入区（右侧状态栏打开的主列 / 390 忙碌）**：工具条自动折成两行（附件+投递方式 /
  停止+发送右对齐），发送按钮始终位于输入面内。权限态布局本 slice 不改（1280 基线重复
  工作列由 ABC 复核确认属既有问题，out-of-scope）。
- **忙碌工具条**（后续 slice 继续收）：本期仅保证输入面与欢迎页构图；队列/引导切换、
  停止与发送的层级在 Slice 2 处理。

### 1.5 五态（每个改动的面都要有）

| 态 | 设计 |
|---|---|
| Loading | 与实际行结构同形的骨架块，放在内容区内，不伪造列表 |
| Empty | 一句标题 + 一句说明 + 最多一个动作（欢迎页用建议组作为动作） |
| Error | 就地说明原因 + 重试；保留草稿/已有内容 |
| Permission | 明确缺失的能力 key 与只读原因，不提供假操作 |
| Success | 真实数据呈现 + 明确的当前选择；不加装饰性插画 |

## 2. Slice 路线（每片独立可验收、独立 PR）

| Slice | 范围 | 验收重点 |
|---|---|---|
| **1 · Studio shell & workspace（本次 PR）** | 一级导航/顶栏选中与 390 面包屑、工作索引（列头/搜索/行/按需操作）、欢迎页构图、输入面边框与 hover、状态栏事实/reasoning/错误面双语化、390 gutter 与项目 chip 触控 | 1280/390 × dark/light 截图；五态；每改动文件 before/after；`UNCOVERED=0` |
| 2 · 对话与输入 | 消息层级/工具活动脊/审批决策板、忙碌输入工具条层级、会话头的状态与模型 chip | 长/短/失败/审批/只读滚动与 TUI |
| 3 · Board | 工具层收敛（主/子状态、筛选进入渐进披露）、队列行与任务线程、空/错/权限/加载 | 1280/390、键盘、SSE 写回链路 |
| 4 · 人与组织 | Bots/Teams/Identity/Records：表列去噪、行内主信息、详情层级、空态 | 列表密度、权限、390 卡片化 |
| 5 · 设置/插件/登录 | 设置内容页、插件页、登录/bootstrap 五态；light 平面与对比度收口 | 所有设置 section、真实权限面、表单错误 |
| 6 · 跨宿主收口 | TUI 可读性、原生/触控实测、键盘/减弱动态、全量回归与发布证据 | 真实设备/宿主证据，不以 fixture 冒充 |

## 3. 后端 / DB / 上线需求

- **Slice 1 不改 API、不改 DB**：纯呈现层 + 信息架构 + 双语文案；设置首页保持基线不动（Owner #381 裁决）。
- 后续 slice 若出现前端驱动的契约需求（例如任务板聚合计数、会话活动摘要、偏好云同步），
  在 `jixoai/keel` 开独立 issue 写明请求/响应、迁移与回滚，再由后端 lane 实现；前端先用
  既有契约/mock 推进，不等后端。
- **上线支持**：需要主线程把 PR 构建产物发布到 `alpha-keel-*.fde2e.com` 供 Owner 查看；
  合并前需要独立 A/B/C 复核（安全/链路/视觉）。不把 localhost 链接给 Owner。

## 4. 验收门（本 slice）

1. `cd web && nsh check`；`cd web/kit && nsh check`；kit lints 脚本。
2. 相关 `nsh test --target tui` 文件：工作导航、欢迎布局、设置 IA、系统栏、App、分享等；
   `cd web && nsh test --target web src/screens/board/board.web.test.tsx`。
3. `openspec validate keel-ui-overhaul-v2 --strict`；`git diff --check`。
4. 真实打包产物 before/after 截图：1280×900 与 390×844 × dark/light；工作区列表、欢迎、
   会话、Board（设置首页仅作未改动回归对照）；五态；每个改动生产 UI 文件映射到截图（UNCOVERED=0）；
   HTML 报告由脚本生成；console/page 错误 0、无横向溢出。
5. 独立复核 MERGE 后由主线程合并；本 PR 不自行合并。

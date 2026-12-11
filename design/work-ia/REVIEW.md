# 设计评审包：Keel 工作 IA（Bots / Projects / Sessions）

> change：`keel-work-ia` · issue #195 · 2026-12-11
> 设计正文：`design/work-ia/DESIGN.md`
> 设计板：`design/work-ia/index.html`（单文件、无外部资源、无网络）
> 截图：`design/work-ia/shots/`（2x；每张底部有「设计样例 · 非生产数据」板记）
> 状态：**设计包完成；第三轮 re-review 与第四轮 P1/P2/P3 修复已处理，待 Owner 拍板 6 项决策；不含生产代码**

---

## 0. 结论与记分卡

| 维度 | 分数 | 依据 |
|---|---|---|
| Product coherence | **9 / 10** | 三模式是同一批 Session 的投影；Bot 真源在「员工」、Board 真源在 keel-board、Project 只做 channel 前缀映射；工作面板不编辑 Bot，也不把 Board 画成项目行。 |
| Journey continuity | **8.5 / 10** | 模式切换保留主区会话；chip 跳转有清搜索 → 展开 → 滚动 → 高亮 → 焦点 → 返回；390 项目 drill-in 保留列表状态。扣分项：共享元素与工作区实时流仍是待能力/数据面，板上只做 CSS 形态演示。 |
| IA integrity | **9 / 10** | 「一个概念一个真源」在三种投影里成立；Pin 推荐默认是账号级跨模式层（待 #195 决策 4），不是项目属性；Project 与 Board 正交。 |
| Interaction clarity | **9 / 10** | 每一级独立菜单；右键/`⋯`/`Shift+F10` 同 items；只有不可逆动作进确认。创建 Sheet 的错误/提交中/失败重试、项目改名/只读、置顶与 chip 跳转都可复现；权限态可返回。扣分项：「关联到项目」「共享」「导出」沿用现有流程，只给入口与文案，不展开 Sheet。 |
| State visibility | **9 / 10** | 加载/空/错/权限/成功五态；断线/重连/重连失败；部分失败只坏一块。空态与权限态不再显示计数、置顶或会话内容；权限态明确标注深链 403。 |
| Visual quality | **8.5 / 10** | 深色令牌、hairline、20/48/60/68 的行节奏、单一白色主操作；项目 Logo 是唯一局部色。扣分项：会话主区样例偏空；移动端与项目树是滚动容器，最后一行以 fade +「向下滚动」提示；Projects L3 长标题允许 5px 省略。 |
| **VERDICT** | **SHIP（设计包，第三轮修复后自检）** | 无核心维度 < 7；IA/Journey 无结构性失败。独立复审仍由评审方执行，本表不自称替代复审。 |
| **发布会截图测试** | **能** | 工作面板的 Bots/Sessions/768 帧达到发布会截图水准；创建/设置 Sheet 是内部工具流程，不作为发布会主视觉。 |

**一句话**：这不是「加三个 tab」，而是把「工作」做成同一批会话的三种收纳方式，并把 Project、Pin、Board 三个容易打架的概念各自钉回真源。

---

## 0.1 第二轮 FIX 处理记录

> 评审结论为 FIX、无 P0。以下按评审单的 P1/P2/P3 归类；「已修」均有板面行为与截图/脚本证据。

### P1 — 全部已修

| # | 问题 | 处理 | 证据 |
|---|---|---|---|
| 1 | 新建项目 Sheet 只有静态外观，输入是样例、无真实状态 | Sheet 改为真实输入：名称/说明/文件夹路径；名称必填、上传失败、路径越界、提交中、提交失败、重试都可复现；关闭/取消在提交中仍可退出 | 板面 `Overlay → 新建项目` + `Sheet state`；`1440-projects-create`、`1440-create-*` |
| 2 | 提交中把用户困住：主按钮、关闭、取消一起禁用 | 提交中只禁用主操作与字段；X/取消保持可用；主按钮 `disabled`，文案「创建中…」 | 审计：`primaryDisabled:true`、`closeDisabled:false`、`cancelDisabled:false`；`1440-create-loading` |
| 3 | 模式/项目 chip 跳转没有历史，Back 回不去 | 模式切换与 chip 跳转 `pushState`；`popstate` 恢复 mode/project/session；URL 显示 `?view=projects&project=…&session=…` | 审计：jump URL 正确；Back 回到 `?view=sessions&session=s1`；`1440-project-jump-release` |
| 4 | 菜单/浮层内联 `stopPropagation` 导致按钮无响应 | 移除全部内联 `stopPropagation`，统一事件委托；X/取消/创建/保存/删除/移出/文件夹/色板均可操作；文件夹 Sheet 的四个 tab 可用 | 审计：菜单打开并成功置顶；文件夹 tab 切换；`1440-menus`、`1440-project-folders` |
| 5 | 动效章节把 Web 端 CSS 演示写成已执行的原生 LayoutAnimation / 共享元素 | 统一文案与控件：板上回退是 CSS 淡出 120ms + FLIP 180ms；共享元素按钮只演示形态；生产规格与 e2e 断言留在 `DESIGN.md §7.3` | 板面 `06 动效` lede、按钮、卡片、caption；`1440-motion` |

### P2 — 11 项全部已修

| # | 问题 | 处理 |
|---|---|---|
| 1 | 截图未覆盖新建错误/提交中/失败、五态、chip 跳转、Bot 回复等 | 截图扩到 31 张，覆盖核心三模式、创建 5 态、项目设置/文件夹/Board、chip 跳转/+N、四类 live 状态、Bot 回复、菜单/五态/动效/决策变体 |
| 2 | 1440 行标题被 Pin 标记/状态 Badge 挤到省略；`.row-meta` 与 `⋯` 重叠 | Bots L2 / Projects L3 隐藏重复 Pin 标记；latest 的「最新」移到预览行；`.latest-row .row-hit` 补回 34px 右内边距；审计 0 条 meta/kebab 重叠 |
| 3 | 768 框有 1px 边框吃宽度，列变成 60/300/406 | `.t-app` 改 inset 阴影描边，内容精确 768 = 60 + 300 + 408 |
| 4 | 768 Pin/会话标题被截断 | 会话行右内边距 54→50；Pin 与 L2 标题 147/147、150/150，完整显示 |
| 5 | 768 仍有 20px 小目标 | tab/筛选/`⋯`/图标/发送全部 44；余下 5 个可见 chip（3 个项目 chip + 2 个 `+N`）为 20px，仅指针设备（768–1023 按 pointer-first），已在 `DESIGN.md §8.3` 与本节声明 |
| 6 | 390 Sessions 标成「置顶区展开」，实际默认折叠 | 改为「置顶区折叠」，与 `sessionsPinOpen:false` 一致 |
| 7 | 768 图标 rail 隐藏文字后无可访问名称 | 5 个 rail item 均加 `aria-label`（工作/任务/员工/团队/设置） |
| 8 | 空/加载/权限态仍显示计数、置顶或会话内容 | 空态：Pin 0、筛选 0/0/0、无行、无会话内容；加载：Pin 骨架、筛选禁用、无计数；错误：Pin 错误 + 重试、筛选禁用；权限：无 tab/搜索/筛选/置顶，会话区不泄露内容 |
| 9 | 「最新」标签占标题宽度 | 移到预览行前；latest 标题完整 |
| 10 | 1440 截图与 artifact 清单缺新状态 | `index.html.artifact.json` 列出全部 31 张；截图全部重录并加「设计样例」板记 |
| 11 | 1024/768 缺口没有在同一处说清 | 本文件 §5.3 明确：768 Bots 有视觉帧；768 Projects/Sessions 与 1024 全宽仍只有规范表，留 L5 |

### P3 — 廉价项已修；剩余明确 deferred

已修：静态菜单「共享…」置灰并写「仅所有者」；文件夹 Sheet 四个 tab；状态卡按模式显示 4/3/7、空 0、加载/错误/权限「—」；`+N` chip 可展开；`查看其余 N 条会话` 文案；焦点环/`aria-current`；图表去掉 `#9a9a9a`；页面无水平溢出。

Deferred（有原因，不在本轮偷偷改设计）：

| 项 | 原因 / 下一步 |
|---|---|
| 原生 LayoutAnimation 与共享元素 | 板面只做 CSS 模拟；`measureInWindow`/overlay clone/`animateTo` 能力未证实。先落回退并写 e2e，再决定增强；见 `DESIGN.md §7.3` |
| 工作区级实时流 | 数据面不存在；板面用 demo 模拟 `session.updated/created`、`pin.changed`、`project.changed` |
| `SessionSummary` bot 摘要/chips | 服务端投影缺失；前端不能 N+1，需契约补充 |
| Project Logo 上传存储/裁剪 | 独立存储/API 设计；板上只演示失败回退 |
| per-bot Board grant | 需要单独授权/订阅层；板上如实写「需要授权」 |
| 1024 全宽、768 Projects/Sessions 视觉帧 | L5 补；当前 768 Bots 已可评审 |
| undo toast 的撤销按钮 | 板面只有文本 toast；生产规格是 undo + 2.8s，未画控件 |
| TUI golden | 只有规格，无终端快照 |
| 消息全文搜索 | 只在 Sessions；全局搜索需要命令面板，不塞进工作面板 |

---

## 0.2 第三轮 re-review 处理记录

> re-review of `d0378cde`：FIX，无 P0。以下为第三轮修复；`REVIEW` 只记录设计包证据，不替代独立复审。

### P1 — 2/2 已修

| # | 问题 | 处理 | 证据 |
|---|---|---|---|
| 1 | Project 改名缺失：基本 tab 全只读，和 DESIGN 的可编辑/改名提示矛盾 | 基本 tab 改为真实表单：名称（必填、`maxlength=40`）、说明（`maxlength=80`）、保存/取消；名称空/超长校验；保存后项目行、Project chips、静态菜单同步更新；新增只读态（无 `project.manage`）时字段与 Logo 控件全部禁用、保存消失 | 行为审计：改名为「客户成功」后项目行与 chips 立即更新；只读态 `nameDisabled:true`、无保存按钮；`1440-project-settings`、`1440-project-settings-readonly` |
| 2 | 失败重试是 no-op：`重试` 又走同一 failure 分支 | 重试清除 forced failure → 进入「创建中…」→ 650ms 后成功关闭 Sheet；主按钮 `aria-busy`，失败态文案「重试」；取消/关闭仍可中断 | 审计：重试中按钮「创建中…」且 disabled，随后 overlay 关闭、toast「项目已创建」；`1440-create-failure` |

### P2 — 9 已修，1 明确 deferred，1 接受并记录

| # | 问题 | 处理 |
|---|---|---|
| 1 | 1440 Projects 只看到 2 个项目，第三行 5px，无滚动提示 | 列表底部加渐隐 +「向下滚动 · 3 个项目」提示；滚到底自动消失；审计 `771/702` 时可复现 |
| 2 | `1440-menus.png` 还有自动加入旧文案 | 改为「之后的新会话不会自动加入，关联始终在会话菜单里显式完成」；重录 `1440-menus` |
| 3 | 768 实际有 5 个 20px chip，不是 4 个 | 明确为 5 个（3 个项目 chip + 2 个 `+2`），全部 pointer-first；主控件 44。REVIEW/DESIGN 计数统一 |
| 4 | `1440-chip-more.png` 没拍到 +N popover | +N popover 改为 app 内定位，普通 app 截图即包含；已重录 `1440-chip-more` |
| 5 | DESIGN 仍把账号级 Pin 写成硬默认 | 改为「推荐默认，待 #195 决策 4」；§0、§1.2、§3.6 与决策变体一致 |
| 6 | 1440 Projects L3 仍有 5px 标题省略 | 接受为一行省略（131/126）；写入 artifact `knownLimitations`，不再宣称「全部标题完整」 |
| 7 | spec 的 Bots 排序 MUST 指向「待决项」，不可测 | spec 改为可测的条件口径：推荐默认 `last_user_message_at`；若改选则 `created_at`；两个 scenario 都可断言 |
| 8 | spec 没有 Project 成员要求 | 新增「Project membership」requirement + 零会话成员/移除成员两个 scenario；明确显式成员是推荐默认，改选派生时删除成员 UI |
| 9 | 文件夹/Board 浮层没有五态 | **明确 deferred**：本轮只做创建 Sheet 五态；文件夹/Board 的 empty/error/permission 留给 L5 组件化，不在板面假装已覆盖 |
| 10 | 名称/说明的 40/80 字没有 maxlength/校验 | 创建与设置两处输入都加 `maxlength=40/80`；设置保存前再校验空/超长；说明超长有 `descError` |
| 11 | 权限态渲染工作导航 + 卡片，和「无 session.read 不渲染工作章」冲突 | 明确为**深链 403**：正常导航不出现工作章，只有深链/直接 URL 才显示；面板加「深链 403」Badge，DESIGN §6.3 同步 |

### P3 — 已修 / 明确保留

已修：chip 计数 5；DESIGN `#9a9a9a` 改为 `--dim` token；self-check 补 768 行；spec Pin 不再写死「当前操作账号」；390 创建/菜单帧加「静态样式」标签并按 cell 截图；pin 菜单加 `aria-pressed`；新增 polite live region，播报模式切换、置顶/取消置顶、chip 跳转定位。

保留：原生 LayoutAnimation/共享元素能力、工作区实时流、`SessionSummary`、Logo 存储、per-bot Board grant、1024/768 全量帧、undo toast、TUI golden、全局消息搜索、文件夹/Board Sheet 五态。

---

## 0.3 第四轮 P1/P2/P3 修复（PR #202）

| # | 问题 | 处理 | 证据 |
|---|---|---|---|
| P1 | 从项目菜单打开设置总落到「售后支持」：`setOverlay` 把 `openProject` 重置为 `prj-support`，标题显示支持，但 `projectDraft`/保存目标是点击的项目 | 项目菜单显式传 `projectId` + 目标 tab；`setOverlay` 只在没有项目作用域时回落 support；基本/成员状态按项目计算；文件夹与 Board 面板读取目标项目的挂载根与 channel；Logo 也随项目初始化并在保存时写回 | `design/work-ia/verify.mjs`：88/88；发布质检、知识库整理分别改名后仅目标行与 chip 更新；`1440-project-settings`、`1440-project-folders`、`1440-project-boards` 以发布质检重录 |
| P2 | REVIEW 把 Pin 写成账号级结论 | 第 0 节与第 2 节改为「推荐默认，待 #195 决策 4」，与 DESIGN/spec 一致 | 本文件 §0、§2 |
| P3 | 零会话项目成员只有代码路径、样例数据未覆盖；DESIGN 自检漏 768 | 知识库整理新增零会话成员「文档校对」，项目树/成员 tab 显示「还没有会话」；DESIGN 补充验收与自检加入 768 帧 | 审计 `prj-kb:bot-docs` 行与「还没有会话」；`1440-projects-tree`、`390-projects` 重录；`DESIGN.md §12/§15` |

> 复核命令：`PLAYWRIGHT_MODULE=<playwright> CHROMIUM_PATH=<chrome-headless-shell> node design/work-ia/verify.mjs --shots`（`--shots` 只用 headless 重录受影响帧并复用原板记，不读取图片内容）。

---

## 1. 怎么看

1. 直接用浏览器打开 `design/work-ia/index.html`；无构建、无网络、无外部字体/图片。
2. 顶部导航跳到 `01 1440`、`02 768 平板`、`03 390`、`04 菜单`、`05 五态`、`06 动效`、`07 决策变体`、`08 规范`。
3. 1440 舞台控制条：
   - **Mode**：Bots / Projects / Sessions；
   - **State**：成功 / 加载 / 空 / 错误 / 权限 / 断线；
   - **Overlay**：无 / 新建项目 / 文件夹 / Project Board；
   - **Sheet state**：正常 / 空名称 / 上传错误 / 路径错误 / 提交中 / 提交失败；
   - **Pin motion**：回退（CSS 模拟）/ 共享元素（仅形态演示）；
   - **Demo**：实时重排 / Bot 回复（不跳）/ 置顶下一条 / 取消一条置顶 / 重置。
4. 板面内也可直接操作：模式 tab、展开 Bot/项目、`⋯`、右键、Project chip、筛选、置顶菜单、项目创建/文件夹/Board 浮层。
5. 768 帧为 768 × 1024 的平板带（rail 60 + 工作面板 300 + 会话主区 408），只覆盖 Bots；Projects/Sessions 的 768 与 1024 全宽仍是规范表。
6. 390 帧为独立视口（390 × 844），第二行是项目详情、创建 Sheet、会话菜单底 Sheet；不含手机状态栏/浏览器 chrome。

**数据纪律**：所有姓名、会话、时间、计数、channel 路径均为设计样例；每张截图底部有「设计样例 · 非生产数据」板记。生产界面必须来自真实接口，不得复用这些字符串。

---

## 2. 设计主张（评审时先看这五条）

1. **同一批 Session，三种投影。** 任一 Session 在 Bots / Projects / Sessions 的标题、预览、时间一致；计数来自同一投影；切换模式不重复读、不复制。
2. **Bots 只回答「我和谁在干活」。** 一级 Bot 按 Owner 最近发言排序；Bot 回复不跳；名册去「员工」；只显示有可见会话的 Bot。
3. **Projects 只回答「这件事归在哪个目标下」。** Project → 成员 Bot → 最新（按 `create_time`）+ 查看其余；Project 拥有成员/文件夹/Logo/前缀映射，不拥有 Board 行、不拥有 Bot/Session。
4. **Pin 推荐默认是账号级快捷层（待 #195 决策 4）。** 三模式顶部都在；Bots/Projects 原位保留，Sessions 从普通列表移除并动画进入；共享元素待勘察，先保证 LayoutAnimation 回退（板上为 CSS 模拟）。
5. **Board 与 Project 正交。** Board 是 keel-board 的 channel 路径；项目只记录前缀；分发给 Bot 需要 per-bot 授权；归档/删除项目不影响 Board。

---

## 3. 六项决策变体（#195）

> 正文按推荐默认设计；每项都给出「若 Owner 改选，设计上确切改什么」。完整表格见 `DESIGN.md §11`。

| # | 决策 | 推荐默认 | 备选 | 设计变化（摘要） |
|---|---|---|---|---|
| 1 | Bots 排序键 | **Owner 最近一次发言**（`last_user_message_at`） | 最近一次新建会话 | 列表头「按你最近发言」→「按最近新建」；行时间换键；重排触发从 Owner 消息改为 `session.created`；IA 不变 |
| 2 | Project ↔ Bot 成员 | **显式成员** | 从项目会话派生 | 创建/设置 Sheet 删除成员段；Project-Bot 菜单删除「移出项目」；删除历史成员区；项目空态改「项目里还没有会话」；文件夹权限只能按会话推断 |
| 3 | Project 文件夹 | **登记宿主目录 + 项目内共享一个挂载** | Keel 托管创建 | 文件夹字段变「名称 + 根目录 + 配额」；空态/错误/说明全换；新增备份/清理/迁移设计；创建 Sheet 同改 |
| 4 | Pin 范围/排序 | **账号级 + `pinned_at` 倒序** | 租户级 / 手动排序 | header「团队置顶」；行显示 pin 人；菜单「置顶（团队可见）」；或增加 drag handle + 键盘排序 + 冲突提示 |
| 5 | Project Logo | **生成式（首字 + 颜色 + 形状）+ 上传** | 只生成 / 只上传 | 只生成：删除上传与图片错误；只上传：删除颜色/形状/换一个样式，空 Logo 显示上传占位；存储设计不变 |
| 6 | 全部/我的/共享给我 | **每模式过滤条（Bots/Sessions），Projects 隐藏** | 分类取代过滤 | 删除过滤行；Bots 只显示我的会话；Sessions 增加「我的 / 共享给我」分段；共享会话从工作主路径降级 |

**结构影响**：#2、#3、#6 为大（布局/字段/过滤改变）；#4 为中（置顶区 header/行 meta/排序模式）；#1、#5 为小（排序文案/控件可见性）。三项大影响的并排小样在板面 `07 决策变体`。

---

## 4. 验收映射（OpenSpec scenarios）

| Scenario | 设计落点 | 板面/截图如何看 |
|---|---|---|
| **switch modes without data divergence** | `DESIGN.md §2.2–2.4`；三模式读同一 Session 投影 | `#bots` / `#projects` / `#sessions` 切换；同一 s1 的标题/预览/时间一致；计数 9/8/1 不变 |
| **bot list does not jump on bot replies** | 排序键 `last_user_message_at`；Bot 回复只更新 L2 `updated_at` | `Demo → Bot 回复（不跳）`；审计 before/after 顺序均为 support → release → orders → kb；`1440-bot-reply` |
| **project chip navigates** | `DESIGN.md §3.4` 十步协议 | `1440-project-jump-release`：chip → Projects 展开、滚动、项目头 + 会话行高亮；Back 回 Sessions |
| **latest session chosen by creation time** | `DESIGN.md §3.2`；L2 按 `create_time`，L3 按 `updated_at` | Projects 树「最新」行；验收用例需两条 create/update 交叉的数据（s5 created 101 / updated 78） |
| **flat list shows cross-bot sessions** | `DESIGN.md §3.3` | `#sessions` 平铺 7 条未置顶（+2 置顶），跨 4 个 Bot，按 `updated_at` |
| **pin moves the row only in Sessions** | `DESIGN.md §3.6` | `#sessions` 置顶后 s1 只在置顶区；`#bots` 顶部 + 原位两处都在；审计 `pin_after`：inZone true / inNormal false |
| **unpin restores the row** | 按 `updated_at` 计算插入位置 | `#sessions` 菜单「取消置顶」；行回到 7 条普通列表的对应位置 |
| **project menu differs from session menu** | `DESIGN.md §4` 矩阵 | `04 菜单`：Bot / Session / Project / Project-Bot / Project-Session 五套 items 不重叠 |
| **board survives project archive** | `DESIGN.md §5.4`；Project 只存前缀 | `Overlay → Project Board`：常驻说明 + channel 前缀 + 关联 Board + per-bot 授权；归档/删除项目说明不影响 Board |
| **reorder on push** | `DESIGN.md §7.2`；`LayoutAnimation.configureNext({duration:180})` | `Demo → 播放实时重排`；Sessions 中 s3/s4 上移，FLIP 180ms，不重建行 |
| **补充：五态 + 断线** | `DESIGN.md §6` | `05 五态`；live `空/加载/错误/权限` 四张截图；断线卡 + 舞台 `State → 断线` |
| **补充：创建项目校验** | `DESIGN.md §5.2`；名称必填、路径必须在挂载内、提交中可退出 | `Sheet state` 五张错误/加载/失败截图；路径错误文案可见 |
| **补充：390 触控** | `DESIGN.md §8.2` | 三个 390 帧 + 项目详情/创建/菜单；触控审计 0 个 <44×44 |

**已知验收缺口**：共享元素能力未证实（板上仅 CSS 形态）；工作区级实时流未实现（板面模拟）；`SessionSummary` 缺 bot 摘要/chips（服务端投影待补）；Project Logo 上传存储未设计；per-bot Board grant 未展开；1024/768 全量视觉帧未做。

---

## 5. 截图与几何验证

### 5.1 截图清单（31 张，全部 2x；每张底部 +32px 板记）

| 文件 | 内容 | 最终像素 |
|---|---|---|
| `shots/1440-bots.png` | Bots 成功态；Pin 区 + 客服一号展开 + 3 条会话 + chips | 2880 × 1866 |
| `shots/1440-projects-tree.png` | Projects 树（无浮层） | 2880 × 1866 |
| `shots/1440-projects-create.png` | Projects 树 + 新建项目 Sheet | 2880 × 1866 |
| `shots/1440-create-empty-name.png` | 空名称错误 | 2880 × 1866 |
| `shots/1440-create-upload-error.png` | 上传错误 + 生成式回退 | 2880 × 1866 |
| `shots/1440-create-folder-error.png` | 路径越界错误 | 2880 × 1866 |
| `shots/1440-create-loading.png` | 提交中；主按钮禁用，取消可用 | 2880 × 1866 |
| `shots/1440-create-failure.png` | 提交失败 + 重试 | 2880 × 1866 |
| `shots/1440-project-settings.png` | 项目设置 · 基本（发布质检）：可编辑名称/说明，保存/取消；标题、字段与 Logo 均指向目标项目 | 2880 × 1866 |
| `shots/1440-project-settings-readonly.png` | 项目设置 · 基本：无 `project.manage` 只读态 | 2880 × 1866 |
| `shots/1440-project-folders.png` | 项目设置 · 文件夹（发布质检）：项目专属挂载与路径校验 | 2880 × 1866 |
| `shots/1440-project-boards.png` | Project Board（发布质检）：项目 channel 前缀 + per-bot 授权说明 | 2880 × 1866 |
| `shots/1440-sessions-pin.png` | Sessions；置顶区 + 7 条普通会话 | 2880 × 1866 |
| `shots/1440-project-jump-release.png` | chip 跳转 Release 项目 + 行高亮 | 2880 × 1866 |
| `shots/1440-chip-more.png` | `+N` chip 展开项目列表 | 2880 × 1866 |
| `shots/1440-live-empty.png` | Sessions 空态；Pin 0、筛选 0/0/0、无会话内容 | 2880 × 1866 |
| `shots/1440-live-loading.png` | Sessions 加载；Pin 骨架、筛选禁用 | 2880 × 1866 |
| `shots/1440-live-error.png` | Sessions 错误；Pin 错误 + 重试 | 2880 × 1866 |
| `shots/1440-live-permission.png` | 权限态；无 tab/搜索/筛选/置顶，会话区不泄露 | 2880 × 1866 |
| `shots/1440-bot-reply.png` | Bot 回复后 Bots L1 顺序不变 | 2880 × 1866 |
| `shots/768-bots.png` | 768 平板带 Bots；rail 60 + 面板 300 + 聊天 408 | 1536 × 2114 |
| `shots/390-bots.png` | Bots 390；Pin header + 展开 | 780 × 1754 |
| `shots/390-projects.png` | Projects 390 列表 | 780 × 1754 |
| `shots/390-sessions.png` | Sessions 390；置顶区折叠 | 780 × 1754 |
| `shots/390-project-detail.png` | 390 项目详情（drill-in） | 780 × 1754 |
| `shots/390-project-create.png` | 390 新建项目全屏 Sheet；带「静态样式」帧标签 | 780 × 1806 |
| `shots/390-session-menu.png` | 390 会话菜单底 Sheet；带「静态样式」帧标签 | 780 × 1806 |
| `shots/1440-menus.png` | 五级菜单 + 三个确认对话框 | 2880 × 1788 |
| `shots/1440-states.png` | 五态 + 断线 | 2880 × 1852 |
| `shots/1440-motion.png` | 置顶故事板 + 动效令牌 | 2880 × 1644 |
| `shots/1440-decision-variants.png` | 六项决策变体 | 2880 × 2112 |

### 5.2 几何/触控自检结果（Playwright，Chromium headless，2x）

| 检查 | 结果 |
|---|---|
| 1440 舞台 | `1440 × 900`；工作面板 `360`；会话主区 `872`；无水平溢出（`scrollWidth == clientWidth`） |
| 1440 Bots 列表 | 内容 `668 / 668`，最后一行完整；Bot `60`、Session `48/68`、Project `68`；标题 0 条溢出 |
| 1440 Sessions 列表 | `668 / 668`，7 条普通 + 2 条置顶完整；列表头 `全部会话 7`；标题 0 条溢出 |
| 1440 Projects 列表 | 树可滚动（`771 / 702`）；底部渐隐 +「向下滚动 · 3 个项目」提示，滚到底自动消失；L3 s3 标题 131/126（5px 省略，允许），`.row-meta` 与 `⋯` 0 重叠 |
| 768 Bots 帧 | `768 × 1024`；rail `60` + 工作面板 `300` + 会话主区 `408`；无水平溢出；列表 `753 / 753`，4 Bot + 3 会话 + 1 置顶完整；标题 sw==cw（0 溢出）；Pin 1 行 +「全部 2 条」 |
| 768 目标 | tab/筛选/`⋯`/图标/发送均 44；余下 5 个可见 chip（3 个项目 chip + 2 个 `+2`）为 20px，仅指针设备；无其他 <44 目标 |
| 390 帧 | 6 个内容帧均 `390 × 844`，无水平溢出（`388 / 388`）；创建/菜单截图另带 27px「静态样式」帧标签（图片高 871），列表纵向滚动 |
| 触控目标（390） | 自动审计：**0** 个可见 `button/input/[role=button]/[role=radio]/[role=tab]` 小于 `44 × 44`（搜索输入 44，chips 视觉 28 / 热区 44，菜单项 44） |
| 状态真实性 | 空：Pin 0、筛选 0/0/0、0 行、无会话内容；加载：Pin 骨架、筛选禁用、0 计数；错误：Pin 错误 + 重试、筛选禁用；权限：0 tab/搜索/筛选/置顶、会话区不泄露 |
| 交互 | 新建项目可输入；空名称/上传/路径错误可见；提交中主按钮禁用但 X/取消可用；失败重试进入 loading 后成功；项目设置从 发布质检/知识库整理 打开时标题/名称/说明/Logo 均指向该项目，保存只更新目标行与 chips；零会话成员显示「还没有会话」；只读态禁用全部字段/Logo；菜单可置顶；chip 跳转后 Back 可回；Bot 回复顺序不变；`+N` popover 入镜 |
| 可访问性 | 模式切换/置顶/chip 跳转有 polite live region 播报；pin 菜单有 `aria-pressed`；390 触控 0 个 <44；768 主控件 44 |
| 控制台 | 0 page error / console error |
| 外部资源 | 0 `<link>` / `<img>` / `http(s)` / fetch / @font-face；系统字体 + 内联 SVG sprite |
| 截图板记 | 每张底部有「设计样例 · 非生产数据」；最终高度 = 内容 2x + 64px |

**说明**：Projects 树在 1440 需要纵向滚动才能看到第三个项目；Bots/Sessions 在 1440 一屏完整。390 的 Bots/Sessions 列表也纵向滚动，最后一行以 fade 表示可继续滚动；这不是水平裁切或文字重叠。若评审要求「390 一屏看到全部 4 个 Bot + 展开 3 条会话」，需要把 Pin header 合并进列表头或减少示例数据；当前保留 Pin 区三模式一致性，选择滚动。

### 5.3 1024 / 768 缺口（明确）

- 768 **Bots** 有视觉帧（本包）；768 **Projects/Sessions** 没有独立视觉帧，只有 `DESIGN.md §8.3` 的规范表。
- 1024 全宽没有视觉帧；`DESIGN.md §8.1` 给出 320 工作面板与 1 chip 的规则。
- 补帧放在 L5，不在本轮伪造「已覆盖」；768 Bots 已足够验证平板带的主结构（rail 图标 + 300 面板 + 聊天）。

---

## 6. 已知缺口与待验证

| 缺口 | 影响 | 下一步 |
|---|---|---|
| **原生 LayoutAnimation / 共享元素能力未证实** | 板上只能用 CSS 模拟回退与共享元素形态 | NSH 0.9 能力勘察：`measureInWindow` / overlay clone / `animateTo`；先落回退并写 e2e |
| **工作区级实时流不存在** | 重排/新会话提示无真实数据源 | 数据面：`work` SSE 或等价事件；契约 `session.updated/created`、`pin.changed`、`project.changed` |
| **`SessionSummary` 缺 botId 摘要/chips** | 三模式无法真实渲染 | 服务端投影补 bot 摘要、`lastUserMessageAt`、chips；前端不 N+1 |
| **Project Logo 上传存储/裁剪** | 板面只能演示 | 独立 API/存储设计；MIME/大小限制；失败回退 initials |
| **per-bot Board grant** | Board 面板只能「去授权」 | 二阶段单独设计 grant/订阅层；不在本 change 假装可一键分发 |
| **文件夹/Board Sheet 五态** | 本轮只覆盖创建 Sheet 的加载/空/错/权限/成功；文件夹/Board 只有默认与行内错误 | 明确 deferred；L5 把文件夹/Board 抽成同一 Sheet 组件时补 empty/error/permission/loading 与截图 |
| **文件夹托管变体** | 若 Owner 选 Keel 托管，需要配额/备份/清理 | 单独存储设计；本 change 不展开 |
| **1024 / 768 全量视觉帧** | 已补 768 Bots；768 Projects/Sessions 与 1024 全宽仍只有规范表 | L5 补 `1024 × 768` 与 768 Projects/Sessions 帧；768 Bots 已可评审 |
| **390 Bots 滚动** | 4 个 Bot + 展开 3 条会话不能一屏 | 保留滚动 + fade；或在移动端把 Pin header 合并进列表头，需 Owner 确认 |
| **390 项目详情底部** | 成员/文件夹/Board 纵向排列，Board 说明需滚动看全 | 详情页滚动 + 板面 `Project Board` 浮层给完整说明；L5 可把 Board 改为 44px 折叠行 |
| **undo toast 仅文本** | 板面归档/移除会话的 toast 没画撤销按钮 | 生产规格是 undo 按钮 + 2.8s 超时；板面只验证状态与文案 |
| **消息全文搜索只在 Sessions** | Bots/Projects 不搜正文 | 若 Owner 要全局搜索，做命令面板；不塞进工作面板 |
| **TUI 只有规格** | 没有终端 golden | L5 补 TUI 截图/快照 |
| **Board 样例授权状态** | “可被 2 个 Bot 访问”是样例 | 生产必须来自真实 grant 投影；无数据时不显示该句 |

---

## 7. 自检清单

- [x] 三模式读同一批 Session；标题/预览/时间/计数一致。
- [x] Bots L1 只按 Owner 最近发言；Bot 回复不跳（设计规则 + 数据 + 审计顺序不变）。
- [x] Projects L2 按 `create_time` 选最新；L3 按 `updated_at`。
- [x] Session 行含标题、预览、时间、chips、运行/排队/待确认/失败 Badge（有则显示）。
- [x] chips 不换行；1440 2 个、1024 1 个、390 1 个 + `+N`；`+N` 可展开。
- [x] 置顶三模式出现；Sessions 移除普通行；Bots/Projects 原位保留；空态/搜索规则成立。
- [x] 每一级菜单独立；`⋯` / 右键 / `Shift+F10` 同 items；破坏性动作有确认。
- [x] Project 创建 1 屏：Logo（生成/上传/颜色/形状）、名称、说明、成员、文件夹；错误/提交中/失败可复现；失败重试进入 loading 后成功。
- [x] Project 设置 · 基本可改名/改说明（40/80 maxlength），保存后项目行与 chips 更新；只读态字段与 Logo 控件全部禁用。
- [x] 文件夹管理：登记路径 + 读写/只读 + 共享挂载语义 + 移除说明；路径必须在挂载内。
- [x] Board 面板：不是行、需要 per-bot grant、归档/删除项目不影响 Board。
- [x] 五态 + 断线 + 部分失败；空/加载/错误/权限不显示不该显示的计数、置顶或会话内容；权限态标「深链 403」。
- [x] 390 触控 0 个 <44；无水平溢出；项目 drill-in；底部 tab 4+设置；创建/菜单静态帧有标签。
- [x] 768 主控件 44；5 个 20px chip（3 项目 + 2 个 `+2`）为 pointer-only 并已声明；列宽 60/300/408。
- [x] Projects 1440 有底部渐隐 +「向下滚动 · 3 个项目」提示，滚到底消失。
- [x] 模式切换/置顶/chip 跳转有 polite live region；pin 菜单有 `aria-pressed`。
- [x] TUI 无图片、状态带文字、时间保留、菜单文本化。
- [x] 文案人话、无内部 id、无 AI 味、无假指标；所有样例与截图标注。
- [x] `web/`、`internal/` 未改；本 PR 只有 `design/work-ia/` 与 `openspec/changes/keel-work-ia/`。

---

## 8. 改动范围与证明

- 修改/新增 `design/work-ia/`：`DESIGN.md`、`index.html`、`index.html.artifact.json`、`REVIEW.md`、`shots/*.png`（31 张）。
- 包含 `openspec/changes/keel-work-ia/` 的设计先行 change（proposal/tasks/spec）；实现任务仍为规划。
- 未改 `web/`、`internal/`；未提交任何生产代码或密钥。
- 设计板无外部资源、无网络请求；所有图标为内联 lucide path，字体为系统字体。
- 提交前 `git status --short` 应只显示 `design/work-ia/` 与 `openspec/changes/keel-work-ia/`。

---

## 9. 给 Owner 的拍板清单

1. Bots 排序：Owner 最近发言（推荐）/ 最近新建会话。
2. Project 成员：显式（推荐）/ 会话派生。
3. Project 文件夹：登记宿主目录 + 共享挂载（推荐）/ Keel 托管。
4. Pin：账号级 + 时间序（推荐）/ 租户级 / 手动排序。
5. Logo：生成式 + 上传（推荐）/ 只生成 / 只上传。
6. 过滤：每模式过滤条（推荐）/ 分类取代。

> 拍板后按 `openspec/changes/keel-work-ia/tasks.md` 的 A → B → C → E 切片推进；A.3（SessionSummary bot 摘要/chips）与 A.4（工作区实时流）是数据面前置。共享元素只在能力勘察通过后启用，回退必须先绿。

# 设计评审包：Keel 工作 IA（Bots / Projects / Sessions）

> change：`keel-work-ia` · issue #195 · 2026-12-11
> 设计正文：`design/work-ia/DESIGN.md`
> 设计板：`design/work-ia/index.html`（单文件、无外部资源、无网络）
> 截图：`design/work-ia/shots/`（2x）
> 状态：**设计包完成，待 Owner 拍板 6 项决策；不含生产代码**

---

## 0. 结论与记分卡

| 维度 | 分数 | 依据 |
|---|---|---|
| Product coherence | **9 / 10** | 三模式是同一批 Session 的投影；Bot 真源在「员工」、Board 真源在 keel-board、Project 只做 channel 前缀映射；工作面板不编辑 Bot，也不把 Board 画成项目行。 |
| Journey continuity | **8 / 10** | 模式切换保留主区会话；chip 跳转有清搜索 → 展开 → 滚动 → 高亮 → 焦点 → 返回；390 项目 drill-in 保留列表状态。扣分项：共享元素与工作区实时流仍是待能力/数据面。 |
| IA integrity | **9 / 10** | 「一个概念一个真源」在三种投影里成立；Pin 是账号级跨模式层，不是项目属性；Project 与 Board 正交。 |
| Interaction clarity | **8 / 10** | 每一级独立菜单；右键/`⋯`/`Shift+F10` 同 items；只有不可逆动作进确认。扣分项：板面里「关联到项目」「共享」「导出」等沿用现有流程，只给入口与文案，不展开 Sheet。 |
| State visibility | **9 / 10** | 加载/空/错/权限/成功五态；断线/重连/重连失败；部分失败只坏一块（chips/置顶/成员）。 |
| Visual quality | **8.5 / 10** | 深色令牌、hairline、20/48/60/68 的行节奏、单一白色主操作；项目 Logo 是唯一局部色。扣分项：会话主区样例偏空；移动端与项目树是滚动容器，最后一行以 fade 表示可继续滚动。 |
| **VERDICT** | **SHIP（设计包）** | 无核心维度 < 7；IA/Journey 无结构性失败。可交 Owner 拍板，不是生产验收。 |
| **发布会截图测试** | **能** | 工作面板的 Bots/Sessions 帧达到发布会截图水准；创建/设置 Sheet 是内部工具流程，不作为发布会主视觉。 |

**一句话**：这不是「加三个 tab」，而是把「工作」做成同一批会话的三种收纳方式，并把 Project、Pin、Board 三个容易打架的概念各自钉回真源。

---

## 1. 怎么看

1. 直接用浏览器打开 `design/work-ia/index.html`；无构建、无网络、无外部字体/图片。
2. 顶部导航跳到 `01 1440`、`02 768 平板`、`03 390`、`04 菜单`、`05 五态`、`06 动效`、`07 决策变体`、`08 规范`。
3. 1440 舞台的控制条：
   - **Mode**：Bots / Projects / Sessions；
   - **State**：成功 / 加载 / 空 / 错误 / 权限 / 断线；
   - **Overlay**：无 / 新建项目 / 文件夹 / Project Board；
   - **Demo**：播放实时重排 / 置顶下一条 / 取消一条置顶 / 重置。
4. 板面内也可直接操作：模式 tab、展开 Bot/项目、`⋯`、右键、Project chip、筛选、置顶菜单、项目创建/文件夹/Board 浮层。
5. 768 帧为 768 × 1024 的平板带（rail 60 + 工作面板 300 + 会话主区 408），只覆盖 Bots；Projects/Sessions 的 768 与 1024 全宽仍是规范表。
6. 390 帧为独立视口（390 × 844），第二行是项目详情、创建 Sheet、会话菜单底 Sheet；不含手机状态栏/浏览器 chrome。

**数据纪律**：所有姓名、会话、时间、计数、channel 路径均为设计样例，板面与截图均标注「设计样例」；生产界面必须来自真实接口，不得复用这些字符串。

---

## 2. 设计主张（评审时先看这五条）

1. **同一批 Session，三种投影。** 任一 Session 在 Bots / Projects / Sessions 的标题、预览、时间一致；计数来自同一投影；切换模式不重复读、不复制。
2. **Bots 只回答「我和谁在干活」。** 一级 Bot 按 Owner 最近发言排序；Bot 回复不跳；名册去「员工」；只显示有可见会话的 Bot。
3. **Projects 只回答「这件事归在哪个目标下」。** Project → 成员 Bot → 最新（按 `create_time`）+ 查看其余；Project 拥有成员/文件夹/Logo/前缀映射，不拥有 Board 行、不拥有 Bot/Session。
4. **Pin 是账号级快捷层。** 三模式顶部都在；Bots/Projects 原位保留，Sessions 从普通列表移除并动画进入；共享元素待勘察，先保证 LayoutAnimation 回退。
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
| **bot list does not jump on bot replies** | 排序键 `last_user_message_at`；Bot 回复只更新 L2 `updated_at` | `DESIGN.md §2.6`；板面数据中 release 的 Bot 回复不改变 Bots L1 顺序 |
| **project chip navigates** | `DESIGN.md §3.4` 十步协议 | 在 Bots/Sessions 点「售后支持」chip → Projects 展开、滚动、项目头 + 会话行高亮；Back 回原模式 |
| **latest session chosen by creation time** | `DESIGN.md §3.2`；L2 按 `create_time`，L3 按 `updated_at` | Projects 树「最新」行；验收用例需两条 create/update 交叉的数据 |
| **flat list shows cross-bot sessions** | `DESIGN.md §3.3` | `#sessions` 平铺 7 条未置顶（+2 置顶），跨 4 个 Bot，按 `updated_at` |
| **pin moves the row only in Sessions** | `DESIGN.md §3.6` | `#sessions` 置顶后 s1 只在置顶区；`#bots` 顶部 + 原位两处都在；板面「置顶下一条」可看动画 |
| **unpin restores the row** | 按 `updated_at` 计算插入位置 | `#sessions` 菜单「取消置顶」；行回到 7 条普通列表的对应位置 |
| **project menu differs from session menu** | `DESIGN.md §4` 矩阵 | `04 菜单`：Bot / Session / Project / Project-Bot / Project-Session 五套 items 不重叠 |
| **board survives project archive** | `DESIGN.md §5.4`；Project 只存前缀 | `Overlay → Project Board`：常驻说明 + channel 前缀 + 关联 Board + per-bot 授权；归档/删除项目说明不影响 Board |
| **reorder on push** | `DESIGN.md §7.2`；`LayoutAnimation.configureNext({duration:180})` | `Demo → 播放实时重排`；Sessions 中 s3/s4 上移，FLIP 180ms，不重建行 |
| **补充：五态 + 断线** | `DESIGN.md §6` | `05 五态` 切换 Bots/Projects/Sessions；断线卡 + 舞台 `State → 断线` |
| **补充：390 触控** | `DESIGN.md §8.2` | 三个 390 帧 + 项目详情/创建/菜单；触控审计 0 个 <44×44 |

**已知验收缺口**：共享元素能力未证实（回退已设计）；工作区级实时流未实现（板面模拟）；`SessionSummary` 缺 bot 摘要/chips（服务端投影待补）；Project Logo 上传存储未设计；per-bot Board grant 未展开。

---

## 5. 截图与几何验证

### 5.1 截图清单（全部 2x，PNG）

| 文件 | 内容 | 像素 |
|---|---|---|
| `shots/1440-bots.png` | Bots 成功态；Pin 区 + 客服一号展开 + 3 条会话 + chips | 2880 × 1802 |
| `shots/1440-projects-create.png` | Projects 树 + 新建项目 Sheet | 2880 × 1802 |
| `shots/1440-sessions-pin.png` | Sessions；置顶区 + 7 条普通会话 | 2880 × 1802 |
| `shots/768-bots.png` | 768 平板带 Bots；rail 60 + 面板 300 + 聊天 408 | 1536 × 2050 |
| `shots/390-bots.png` | Bots 390；Pin header + 展开 + chips | 780 × 1690 |
| `shots/390-projects.png` | Projects 390 列表 | 780 × 1690 |
| `shots/390-sessions.png` | Sessions 390；置顶区展开 | 780 × 1690 |
| `shots/1440-projects-tree.png` | Projects 树（无浮层） | 2880 × 1802 |
| `shots/1440-project-folders.png` | 项目设置 · 文件夹 | 2880 × 1802 |
| `shots/1440-project-boards.png` | Project Board（二阶段 + per-bot 授权说明） | 2880 × 1802 |
| `shots/390-project-detail.png` | 390 项目详情（drill-in） | 780 × 1690 |
| `shots/390-project-create.png` | 390 新建项目全屏 Sheet | 780 × 1690 |
| `shots/390-session-menu.png` | 390 会话菜单底 Sheet | 780 × 1690 |
| `shots/1440-menus.png` | 五级菜单 + 三个确认对话框 | 2880 × 1724 |
| `shots/1440-states.png` | 五态 + 断线 | 2880 × 1788 |
| `shots/1440-motion.png` | 置顶故事板 + 动效令牌 | 2880 × 1542 |
| `shots/1440-decision-variants.png` | 六项决策变体 | 2880 × 2048 |

### 5.2 几何/触控自检结果（Playwright，Chromium headless，2x）

| 检查 | 结果 |
|---|---|
| 1440 舞台 | `1440 × 900`；工作面板 `360`；会话主区 `872`；无水平溢出（`scrollWidth == clientWidth`） |
| 1440 Bots 列表 | 内容 `666 / 666`，最后一行完整；Bot `60`、Session `48/68`、Project `68` |
| 1440 Sessions 列表 | `666 / 666`，7 条普通 + 2 条置顶完整；列表头 `全部会话 7` |
| 768 Bots 帧 | `768 × 1024`；rail `60` + 工作面板 `300` + 会话主区 `408`；无水平溢出；Bots 列表 `803 / 803`，4 Bot + 3 会话完整；chips 1 + N |
| 1440 Projects 列表 | 树可滚动（`scrollHeight 749 / clientHeight 700`）；最后一个项目在视口下方，属于列表滚动而非水平裁切 |
| 390 帧 | 6 帧均 `390 × 844`，无水平溢出（`388 / 388`）；列表纵向滚动，底部 14px fade 作为滚动提示 |
| 触控目标（390） | 自动审计：**0** 个可见 `button/input/[role=button]/[role=radio]/[role=tab]` 小于 `44 × 44`（搜索输入 44，chips 视觉 28 / 热区 44，菜单项 44） |
| 文字/菜单重叠 | 1440 与 390 的 `.row-meta` 与 `⋯` 左边界均不重叠（脚本 0 条）；chips 不换行、不越界 |
| 控制台 | 0 page error / console error |
| 外部资源 | 0 `<link>` / `<img>` / `http(s)` / fetch / @font-face；系统字体 + 内联 SVG sprite |

**说明**：Projects 树在 1440 需要纵向滚动才能看到第三个项目；Bots/Sessions 在 1440 一屏完整。390 的 Bots/Sessions 列表也纵向滚动，最后一行以 fade 表示可继续滚动；这不是水平裁切或文字重叠。若评审要求「390 一屏看到全部 4 个 Bot + 展开 3 条会话」，需要把 Pin header 合并进列表头或减少示例数据；当前保留 Pin 区三模式一致性，选择滚动。

---

## 6. 已知缺口与待验证

| 缺口 | 影响 | 下一步 |
|---|---|---|
| **共享元素能力未证实** | Pin 只能用 LayoutAnimation + CSS 克隆演示 | NSH 0.9 能力勘察：`measureInWindow` / overlay clone / `animateTo`；先落回退并写 e2e |
| **工作区级实时流不存在** | 重排/新会话提示无真实数据源 | 数据面：`work` SSE 或等价事件；契约 `session.updated/created`、`pin.changed`、`project.changed` |
| **`SessionSummary` 缺 botId 摘要/chips** | 三模式无法真实渲染 | 服务端投影补 bot 摘要、`lastUserMessageAt`、chips；前端不 N+1 |
| **Project Logo 上传存储/裁剪** | 板面只能演示 | 独立 API/存储设计；MIME/大小限制；失败回退 initials |
| **per-bot Board grant** | Board 面板只能「去授权」 | 二阶段单独设计 grant/订阅层；不在本 change 假装可一键分发 |
| **文件夹托管变体** | 若 Owner 选 Keel 托管，需要配额/备份/清理 | 单独存储设计；本 change 不展开 |
| **1024 / 768 未做全量视觉帧** | 已补 768 Bots；768 Projects/Sessions 与 1024 全宽仍只有规范表 | L5 首轮补 `1024 × 768` 与 768 Projects/Sessions 帧；768 Bots 已可评审 |
| **390 Bots 滚动** | 4 个 Bot + 展开 3 条会话不能一屏 | 保留滚动 + fade；或在移动端把 Pin header 合并进列表头，需 Owner 确认 |
| **390 项目详情底部** | 成员/文件夹/Board 纵向排列，Board 说明需滚动看全 | 详情页滚动 + 板面 `Project Board` 浮层给完整说明；L5 可把 Board 改为 44px 折叠行 |
| **undo toast 仅文本** | 板面归档/移除会话的 toast 没画撤销按钮 | 生产规格是 undo 按钮 + 2.8s 超时；板面只验证状态与文案 |
| **消息全文搜索只在 Sessions** | Bots/Projects 不搜正文 | 若 Owner 要全局搜索，做命令面板；不塞进工作面板 |
| **TUI 只有规格** | 没有终端 golden | L5 补 TUI 截图/快照 |
| **Board 样例授权状态** | “可被 2 个 Bot 访问”是样例 | 生产必须来自真实 grant 投影；无数据时不显示该句 |

---

## 7. 自检清单

- [x] 三模式读同一批 Session；标题/预览/时间/计数一致。
- [x] Bots L1 只按 Owner 最近发言；Bot 回复不跳（设计规则 + 数据）。
- [x] Projects L2 按 `create_time` 选最新；L3 按 `updated_at`。
- [x] Session 行含标题、预览、时间、chips、运行/排队/待确认/失败 Badge（有则显示）。
- [x] chips 不换行；1440 2 个、1024 1 个、390 1 个 + `+N`；`+N` 可展开。
- [x] 置顶三模式出现；Sessions 移除普通行；Bots/Projects 原位保留；空态/搜索规则成立。
- [x] 每一级菜单独立；`⋯` / 右键 / `Shift+F10` 同 items；破坏性动作有确认。
- [x] Project 创建 1 屏：Logo（生成/上传/颜色/形状）、名称、说明、成员、文件夹。
- [x] 文件夹管理：登记路径 + 读写/只读 + 共享挂载语义 + 移除说明。
- [x] Board 面板：不是行、需要 per-bot grant、归档/删除项目不影响 Board。
- [x] 五态 + 断线 + 部分失败；权限不足隐藏 Projects、只读态写原因。
- [x] 390 触控 0 个 <44；无水平溢出；项目 drill-in；底部 tab 4+设置。
- [x] TUI 无图片、状态带文字、时间保留、菜单文本化。
- [x] 文案人话、无内部 id、无 AI 味、无假指标；所有样例标注。
- [x] `web/`、`internal/` 未改；本 PR 只有 `design/work-ia/`。

---

## 8. 改动范围与证明

- 只新增/修改 `design/work-ia/`：`DESIGN.md`、`index.html`、`index.html.artifact.json`、`REVIEW.md`、`shots/*.png`。
- 未改 `web/`、`internal/`、`openspec/`；未提交任何生产代码或密钥。
- 设计板无外部资源、无网络请求；所有图标为内联 lucide path，字体为系统字体。
- 提交前 `git status --short` 应只显示 `design/work-ia/`（以及本工作区先前存在的 `openspec/changes/keel-work-ia/` 未跟踪目录，未纳入本 PR）。

---

## 9. 给 Owner 的拍板清单

1. Bots 排序：Owner 最近发言（推荐）/ 最近新建会话。
2. Project 成员：显式（推荐）/ 会话派生。
3. Project 文件夹：登记宿主目录 + 共享挂载（推荐）/ Keel 托管。
4. Pin：账号级 + 时间序（推荐）/ 租户级 / 手动排序。
5. Logo：生成式 + 上传（推荐）/ 只生成 / 只上传。
6. 过滤：每模式过滤条（推荐）/ 分类取代。

> 拍板后按 `openspec/changes/keel-work-ia/tasks.md` 的 A → B → C → E 切片推进；A.3（SessionSummary bot 摘要/chips）与 A.4（工作区实时流）是数据面前置。共享元素只在能力勘察通过后启用，回退必须先绿。

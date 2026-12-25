# Keel 工作 · 产品设计（三模式 IA）

> change：`keel-work-ia`　阶段：设计先行（实现前冻结）
> 输入：`openspec/changes/keel-work-ia/proposal.md`、`tasks.md`、`specs/work-navigation/spec.md`、#195 的 Owner 评论与模型更正
> 设计板：`design/work-ia/index.html`（静态单文件；所有数据为设计样例，非生产数据）
> 既有语言：`design/PRODUCT-DESIGN.md` §9、`web/theme.json`、`web/src/ui/kit/tokens.ts`
> 本文只定义产品与界面；同 change 的 proposal/tasks/specs 承载 OpenSpec 增量，生产代码不在本 PR。

---

## 0. 一页结论

1. **这是同一批 Session 的三种投影，不是三个列表。** 「工作」章取代「工作区」；二级导航从「会话」标题 + 单一列表，换成 `Bots | Projects | Sessions`。三种模式共享一个会话存储、一套行契约、一套置顶规则；切换不复制、不重读、不新造会话。
2. **Bots 是「我和谁在干活」的索引。** Bot 一级、Session 二级；只出现有可见会话的 Bot（Bot 名册的真源仍是「员工」）。一级按 Owner 最近主动发言排序（已确认），Bot 回复不让列表跳动。共享会话只出现在 Sessions，不进入 Bots/Projects。
3. **Projects 是「这件事归在哪个目标下」的容器。** Project 一级、Bot 二级、Session 三级；Project 拥有成员、Sandbox 授权组、Logo 与 channel 前缀映射，**不拥有** Sandbox、Board 行、Bot 或 Session。
4. **Device / Sandbox 是正交基础设施。** 设备本身就是该设备的根 Sandbox（内置 SSH client 连接，密钥只在设备管理）；一个 Sandbox 只属于一个设备，是纯配置（父地址 + 所有者 + 路径/命令白黑名单，不含密钥）。Project/Bot/Session 各自独立关联 Sandbox，不做派生；Project 只是「围绕项目授权一组 Sandbox」的便利层。
5. **Sessions 是唯一平铺检索面。** 所有可见 Bot 的会话按 `updated_at` 排，共享会话也只在这里出现；消息全文检索只在这里出现，避免三处各搜一遍。
6. **Pin 是账号级 Session 快捷层（已确认）。** 三模式顶部都出现；Bots/Projects 原位保留，Sessions 从普通列表移除并动画进入置顶区；支持拖拽排序（键盘可操作，409 冲突刷新）。共享元素是「待能力勘察」，设计同时给出 `LayoutAnimation` 回退，回退路径不依赖未证实能力。
7. **每一级有独立菜单。** Bot / Session / Project / Project-Bot / Project-Session 各用自己的菜单，不复用一套万能菜单；Device/Sandbox 管理与 Project/Bot/Session 的 Sandbox 关联各有入口；破坏性动作进确认，可逆动作优先 undo toast；删除会话虽有 4 秒撤销，仍保留 AlertDialog 并明确写出撤销窗口。
8. **Board 与 Project 正交。** Board 仍是 keel-board 的 tenant channel 路径；Project 只记录前缀映射。「把 Board 分发给 Bot」需要 per-bot grant，设计板如实显示「需要授权」，不把 Board 画成项目里的行。

### 0.1 关键判断与证据

| 判断 | 证据 | 等级 | 说明 |
|---|---|---|---|
| 三模式是同一批 Session 的投影 | `specs/work-navigation/spec.md` Requirement「three-mode secondary navigation」；#195 正文 | A（一手需求，已冻结） | 不得各维护一套会话副本 |
| 现有 `SessionSummary` 缺 bot 摘要与 Project chips | `web/src/data/contract.ts` 的 `SessionSummary`；#195 评论 | A（现有代码） | 数据面第一批任务 |
| `boards.project_id` 不成立 | #195 Owner 更正；`resource_relations.subject_type` 只有 account/group/team_bot | A（一手模型更正） | 只能做 project→channel 前缀映射 |
| 列表行、五态、字号、触控与令牌 | `design/PRODUCT-DESIGN.md` §5/§8/§9；`web/theme.json`；`web/src/ui/kit/tokens.ts` | A（项目验收判据与现有令牌） | 沿用，不另起一套 |
| 现有工作区是 264px 会话侧栏 + 会话主区 | `web/App.tsx` `Workspace`；`web/src/ui/kit/layout/sidebar.tsx` | A（现有代码） | 新三模式需要把工作面板加宽到 360/320 |
| 工作区级实时列表流尚不存在 | #195 评论；`proposal.md` §5 | A（Owner 陈述 + change 范围） | 设计假设 SSE `work` 事件，API 待落 |
| Device/Sandbox 正交、显式成员、账号级 Pin + 拖拽、复合 Logo、共享只进 Sessions | #195 Owner 决策回复（2026-12-11T12:21:05Z） | A（已拍板） | 本文按确认结论重做，不再保留待决变体 |
| 设备本身是 Sandbox；Sandbox 纯配置、一个设备、父地址、所有者、路径/命令白名单 | #195 Owner 决策回复；CLI-first 要求 | A（一手模型） | 数据模型与 CLI 验收见 §5.5 |
| 「Bots 只显示有会话的 Bot」 | 本文判断 | C（设计判断） | 最小验证：5 人可用性测试，任务「找到上周和某 Bot 的会话」是否更短 |
| Pin 区默认只展示 3 条 | 本文判断 | C（设计判断） | 最小验证：置顶 8 条时列表可用高度是否仍 ≥ 4 行 |

---

## 1. 目标、边界与用户

### 1.1 这次改什么

- 章节文案「工作区」→「工作」；路由 id 可保留 `workspace`。
- 二级导航：三模式切换器 `Bots | Projects | Sessions`，默认模式持久化到本机；共享会话只进 Sessions，不再有过滤条。
- 引入 Project：显式成员、Sandbox 授权组、复合 Logo、channel 前缀映射；Session ↔ Project 多对多；Session ↔ Bot 仍严格 1-1。
- 引入 Device / Sandbox：设备本身是 Sandbox；Sandbox 纯配置、一设备、父地址、所有者、路径/命令白名单；Project/Bot/Session 独立关联表；OwnerBot 对当前设备全能力；CLI 先验收。
- 引入 Pin：账号级 Session 置顶 + 拖拽/键盘排序（已确认）；三模式可见；Sessions 内移入置顶区。
- 引入复合 Logo 控件：前景文字/emoji 自动换行、字号、背景图案、可调渐变与颜色、形状。
- 每一级独立菜单；右键与右侧按钮同一套 items；Device/Sandbox 与关联面板有独立入口。
- 五态、断线态、390 触控与 TUI 回退。

### 1.2 这次不做什么

- 不做第二套会话数据，不做「工作」实体。
- 不在工作面板编辑 Bot 的人设、模型、能力；这些真源在「员工」。Sandbox 授权是权限动作，不是编辑人设。
- 不把 Board 变成 Project 的子实体，不假设 `boards` 表存在。
- 不把 Sandbox 建模成 Project 的子实体，也不把目录挂载写成项目属性；关联表独立。
- 不做跨租户 Project、多 Profile/多窗口、Project 数据迁移。
- 不做 Project 内自动建会话、自动分配 Bot；创建项目只建容器。
- 不做租户级共享 Pin；Pin 固定账号级 + 拖拽排序。
- 不做「共享中心」一级页面；共享会话只出现在 Sessions。
- 不实现真实 SSH 连接/密钥托管；本 change 定义设备管理面、数据模型与 CLI 语义，运行时在后续切片。

### 1.3 用户与 JTBD

| 角色 | 在工作里要做的事 | 成功的样子 | 失败的样子（要防的） |
|---|---|---|---|
| **Owner / 高频使用者** | 同时盯多个 Bot、多个项目的会话；把常看的固定在顶部；从项目反查某条会话 | 3 秒内找到「上次那个退款会话」；切模式不迷失；置顶永远在 | 列表自己跳；置顶在 Sessions 消失；点项目标签跳到空页 |
| **团队成员** | 看共享给自己的会话；在 Sessions 里找到别人分享的会话 | 共享会话只出现在 Sessions，行内标「共享」并写来源；不会把它当成自己的 | 在 Bots/Projects 里找不到共享会话；误以为可以删除/共享 |
| **项目负责人** | 建项目、拉 Bot、把项目关联到一组 Sandbox、把会话归到项目 | 建项目 1 屏完成；成员可以先于会话加入；Project 只是 Sandbox 授权组，权限在 Sandbox/设备 | 项目里出现「幽灵 Bot」；把 Sandbox 当项目目录；删项目误删 Sandbox |
| **审计/旁观者** | 只读查看项目结构 | 只读条常驻；写操作隐藏或禁用并写原因 | 点得到按钮、点了才 403 |

### 1.4 设计原则（落到判据）

| # | 原则 | 判据 |
|---|---|---|
| P1 | **一个 Session，三种投影** | 任一 Session 在三个模式里的标题、最后内容、时间必须一致；计数来自同一投影 |
| P2 | **一个概念一个真源** | Session 真源在工作；Project 真源在 Projects；Bot 真源在员工；Board 真源在 keel-board。工作里的 Bot 行是只读索引 + 跳转 |
| P3 | **层级靠结构，不靠颜色** | Bots 用头像 + 展开；Projects 用 Logo + 缩进 + 「最新」行；Sessions 用平铺 + 置顶区。遮住标签也能分辨 |
| P4 | **状态始终可见** | 加载/空/错/权限不足/成功五态；断线不假装实时；部分失败只坏一块 |
| P5 | **克制即专业** | 行 52–68px、hairline、单一白色主操作；不用渐变、发光、彩色图标、装饰动效 |

---

## 2. 信息架构

### 2.1 对象与真源

| 对象 | 用户语言 | 唯一真源 | 在工作里的出现方式 |
|---|---|---|---|
| Session | 会话 | 工作 → 任一模式打开会话 | 三种投影 + 置顶区；Bots/Projects 里是二级/三级行；共享会话只在 Sessions |
| Bot | Bot / AI 员工 | 员工 → Bot 详情 | 只读索引行（头像/名字/头衔）；菜单跳员工 / Sandbox 授权；不在这里编辑人设 |
| Project | 项目 | 工作 → Projects → 项目详情/项目设置 | 一级行 + 会话上的 Project chip + 创建/设置 Sheet |
| ProjectSession | 项目里的会话 | 同上（关联关系） | 三级行；`project_sessions` 多对多 |
| ProjectMember | 项目成员 | 项目设置 → 成员 | 二级 Bot 行；显式成员可先于会话存在 |
| Device | 设备 | 设备与 Sandbox（内置 SSH client） | 设备管理 Sheet；设备本身是顶层 Sandbox；密钥与 known_hosts 只在设备管理 |
| Sandbox | Sandbox | 设备与 Sandbox / 项目设置 / Bot / Session 面板 | 纯配置：`device_id`、`parent_address`、所有者 Bot、路径/命令白名单；不含密钥 |
| ProjectSandbox | 项目授权组 | 项目设置 → Sandbox | `project_sandboxes(project_id, sandbox_id, access)`；不是目录挂载 |
| BotSandbox | Bot 额外授权 | Bot 菜单 → Sandbox 授权 | `bot_sandboxes(bot_id, sandbox_id, access)`；与项目授权组并集 |
| SessionSandbox | Bash 可用集合 | 会话菜单 → Bash Sandbox | `session_sandboxes(session_id, sandbox_id)`；必须是 Bot 有效授权的子集 |
| Pin | 置顶 | 会话菜单 → 置顶 | 三模式置顶区；账号级；支持拖拽/键盘排序与 409 冲突刷新；不是项目属性 |
| BoardChannel | Board | keel-board 模块 | 项目设置 → Board 里的 channel 前缀映射；**不是行** |
| RunState / Queue | 运行中 / 排队中 / 失败 | 会话运行事实 | 行尾 Badge；不新增实体 |

**真源纪律**：工作面板里任何「编辑 Bot」「改模型」「改人设」入口都不存在；任何「Board 列表」都不存在于项目树。工作只做索引、分组、跳转、置顶与授权。Project/Bot/Session 与 Sandbox 的关联是独立表，不从项目成员或会话推导；Session 的 Sandbox 集合不自动继承项目。

### 2.2 章节与工作面板

```
┌ 章节带 48 ─────────────────────────────────────────────────────────────┐
│ K Keel   acme·生产            搜索  实时  设置  李                      │
├ 章节导航 208 ┬ 工作面板 360 ────────────────┬ 会话 872 ─────────────────┤
│ 01 工作  ←   │ 01 / 工作            +  ⤢    │ 退款流程里客户要求换货     │
│ 02 任务      │ ┌ Bots │ Projects │ Sessions ┐│ 客服一号 · 客服专员  运行中 │
│ 03 员工      │ │ AI员工│  项目    │  会话    ││ ─────────────────────────  │
│ 04 团队      │ └──────┴──────────┴──────────┘│  [消息]                    │
│ 05 设备      │ ⌕ 搜索 Bot 或会话              │                            │
│              │ ▴ 置顶 · 2   ⋮⋮ 拖动排序        │                            │
│              │   退款流程…        14:32       │                            │
│              │   发布前检查…      13:05       │                            │
│              │ ── Bots · 4 ─────── 按你最近发言│                            │
│              │ ▾ 客服一号  客服专员   14:32   │                            │
│              │    退款流程…  14:32  #售后支持 │                            │
│              │    整理客服周报 昨天  #售后支持 │                            │
│              │    发票模板…   周一            │                            │
│              │ ▸ 发布守门员 发布检查   13:05   │                            │
│              │ ▸ 订单查询   订单与退款 昨天    │                            │
│              │ ▸ 知识库小助手 资料维护 昨天    │                            │
│              │ 实时 · 已同步 14:32            │                            │
└──────────────┴────────────────────────────────┴────────────────────────────┘
```

- **章节带**：沿用现有全局系统栏；「01 工作」替换「01 工作区」。章节导航在 ≥1280 为 208 宽，768–1279 为 60 宽，≤767 变底部 tab；新增「05 设备」打开设备与 Sandbox 管理。
- **工作面板**：从现有 264px 会话侧栏升级为 360px（≥1280）/ 320px（1024–1279）/ 300px（768–1023）；可拖拽范围 320–480（≥1024）。390 全宽单列。
- **会话主区**：保持现有 WorkspaceShell 的会话视图；切模式不关闭当前会话，主区不重建。
- **工作面板不是页面**：没有独立「工作首页」。它就是工作区侧栏，三模式在同一个面板里换投影。

### 2.3 三模式的层级

| 模式 | L1 | L2 | L3 | 平铺？ | 搜索范围 | 共享会话 |
|---|---|---|---|---|---|---|
| **Bots** | Bot（有可见 Session 的 Bot） | 该 Bot 的 Session | — | 否 | Bot 名/头衔 + 会话标题/预览 | 不出现 |
| **Projects** | Project | 项目成员 Bot | 该 Bot 在项目下的 Session；“查看其余 N 条”展开 | 否 | 项目名/说明 + 成员 Bot 名 | 不出现 |
| **Sessions** | Session | — | — | 是 | 会话标题/预览 + 服务端消息命中 | 只在这里出现，标「共享」 |

**视觉区分**（不读标签也能认）：

- Bots：左侧 32px 圆形 initials 头像，一行一个 Bot；展开后会话缩进 44，且**不再重复头像**。
- Projects：左侧 40px 方形 Logo（有颜色/形状）+ 明显的三级缩进（0/16/36）+ 「最新」窄条；行与行之间有一个更重的 project 底边。
- Sessions：左侧 28px 圆头像 + 平铺无缩进 + 顶部置顶区；没有 Bot/Project 容器行。

### 2.4 持久化与状态归属

| 状态 | 范围 | 存放 | 何时重置 |
|---|---|---|---|
| 当前模式 `bots/projects/sessions` | 本机、跨启动 | `Storage`：`keel:work:mode` | 用户再选 |
| 当前模式内的展开项 | 本次应用会话、按模式各一份 | 内存 signal | 应用重启；chip 跳转可覆盖 |
| 当前模式内的滚动位置 | 本次应用会话、按模式各一份 | 内存 | 应用重启；Back 恢复 |
| 当前模式内的搜索词 | 本次应用会话、按模式各一份 | 内存 | 应用重启；chip 跳转清空 |
| 置顶顺序 | 账号级、服务端 | `session_pins.sort_key` + `sort_version` | 拖拽/键盘保存；409 刷新 |
| Sandbox 管理页签/草稿 | 本次应用会话 | 内存 | 关闭 Sheet |
| 工作面板宽度 | 本机、跨启动 | 复用 `keel:workspace-shell:sidebar-width-px` | 拖拽；clamp 320–480 |
| 当前会话 | 路由/状态 | 现有 store/URL | 用户切换 |
| `view/project/session/overlay` 深链 | URL query | 浏览器历史 | 用户导航 |

规则：

1. **切模式不改变当前会话**；主区保持打开，工作面板只换投影。
2. **每个模式各自记住展开、滚动、搜索**；切回来不从头开始。
3. **chip 跳转是一次显式导航**：清空目标模式的搜索、展开目标路径、定位并高亮，然后 push 一条历史；Back 回到跳转前。
4. **默认模式跨启动持久化**；首次进入默认 Bots（有可见 Bot 时），没有 Bot 但有 Project 时落 Projects，否则 Sessions。默认值只在没有存储时生效。
5. **不持久化草稿**：新建项目 Sheet 关闭时若有未保存输入，确认「放弃这个项目的草稿？」。

### 2.5 搜索

**一个搜索框，按模式换作用域；没有全局搜索。** 全局搜索仍由命令面板承担。

| 模式 | 占位文案 | 匹配 | 结果行为 | 消息全文 |
|---|---|---|---|---|
| Bots | 搜索 Bot 或会话 | Bot 名/头衔 + 会话标题/预览 | 匹配 Bot 自动展开；只显示命中的会话；清空后恢复原展开 | 不在这里；结果底部给「在 Sessions 中搜索消息」 |
| Projects | 搜索项目或成员 | 项目名/说明 + 成员 Bot 名 | 匹配项目展开；显示命中的 Bot；不匹配的收起 | 不在这里；同上 |
| Sessions | 搜索会话或消息 | 会话标题/预览 + 服务端消息命中 | 平铺结果；消息命中在列表上方，沿用现有 `MessageHits` | 是 |

- 搜索是**当前模式的过滤**，不改变数据；切换模式时该模式的搜索词还在，但输入框显示的是目标模式自己的词。
- **没有「全部/我的/共享给我」过滤条**（已确认由分类取代）：Bots 与 Projects 不渲染共享会话；Sessions 是唯一包含共享会话的 tab。
- **chip 跳转清空 Projects 搜索**，否则目标项目可能被搜索隐藏。
- 搜索中隐藏置顶区（避免同一行出现两次）；Sessions 的搜索结果**包含已置顶会话**，行首带 pin 图标，保证搜索覆盖面。清空搜索后置顶区回来，已置顶行从普通列表移除。
- 搜索无结果：标题「没有匹配的{对象}」，说明「换个关键词，或清除搜索。」动作「清除搜索」；Bots/Projects 追加「在 Sessions 中搜索消息」链接（需 `session.search`）。
- **共享会话**：只出现在 Sessions，行内标「共享」并在预览保留来源短语；Bots/Projects 的会话投影排除 `shared`，计数也不含共享。
- **置顶区**：只受搜索影响，不受来源影响；账号级 Pin 在三个模式都在。
- 计数是「当前投影内的会话数」，不是 Bot 数；Projects 不显示计数条。

### 2.6 排序与实时

| 层级 | 排序键 | 方向 | 实时重排 |
|---|---|---|---|
| Bots L1 | `last_user_message_at`（Owner 最近一次发言） | 倒序 | 只有 Owner 发言推进；Bot 回复/后台事件不动 |
| Bots L2 | Session `updated_at` | 倒序 | 新消息推进则重排 |
| Projects L1 | 该项目可见 Session 的最大 `updated_at`；无会话项目排后；已归档最后 | 倒序 | 会话活动推进 |
| Projects L2 | 该 Bot 在项目下 Session 的最大 `create_time`（即二级展示的「最新」） | 倒序 | 新会话创建推进；已有会话的新消息不改变二级位置 |
| Projects L3 | Session `updated_at` | 倒序 | 新消息推进 |
| Sessions | Session `updated_at` | 倒序 | 新消息推进 |
| 置顶区 | `sort_key`（账号级，拖拽/键盘维护）；新 pin 按 `pinned_at` 放到顶部 | 自定义 | 拖动/键盘保存；`sort_version` 409 时重载服务端顺序 |
| Project chips | 项目最近活动（项目内最大 `updated_at`） | 倒序 | 服务端返回顺序即权威，前端不再排序 |

- **并列 tie-breaker**：`sessionId` / `projectId` 升序，保证两次推送顺序稳定，不让行抖动。
- **不因状态变化重排**：`running → done` 不改变 `updated_at`；行内换 Badge，不换位置。
- **不重建行**：以 `sessionId` / `projectId` 为 key；动画只做位置变换，不重挂载。
- **焦点保护**：键盘焦点所在行因推送移动时，焦点跟随该行并播报新位置；菜单打开或正在输入时不应用重排，关闭后一次性应用。
- **滚动保护**：读者在列表深处时，上方重排不自动滚动；只有自己发起 chip 跳转/新会话才滚动。
- **新会话提示**：读者不在顶部时，新会话到达显示「N 条新会话 · 查看」的 28px 窄条；点击回顶。不自动抢滚动。

### 2.7 与现有壳的关系

| 现状 | 新设计 | 影响 |
|---|---|---|
| 章节「工作区」 | 「工作」 | locale `shell.chapter.workspace`；路由 id 保留 `workspace` |
| 工作区侧栏 264 + 会话列表 | 工作面板 360/320/300 + 三模式 | `SessionList` 拆成 `WorkPanel` + 三个投影；`WorkspaceShell` 侧栏宽度与 min 调整 |
| 侧栏标题「会话 / AI 员工会话」 | 模式切换器 + 搜索 | 标题不再重复；过滤条删除 |
| 会话行：标题/预览/时间/状态 | 会话行 + Bot 头像 + Project chips + 共享 Badge（仅 Sessions） | `SessionSummary` 增加 bot 摘要/chips；行组件统一 |
| 章节导航 01–04 | 01 工作 / 02 任务 / 03 员工 / 04 团队 / 05 设备 | 05 打开设备与 Sandbox 管理 |
| 设置页 | 设备与 Sandbox 也提供全局入口；项目/Bot/Session 各有授权面板 | 独立关联表，不在工作面板里编辑 Bot 人设 |
| 刷新按钮 | 不保留手动刷新，实时流 + 错误重试 | 吸收 #185 |
| 「工作区」文案 | 「工作」 | 设置页「返回工作区」同步改「返回工作」 |

---

## 3. 模式规格

### 3.1 Bots 模式

**目的**：回答「我和哪些 Bot 在干活、最近聊到哪」。不是 Bot 名册；名册去「员工」。

**层级**：Bot L1 → Session L2。

**L1 Bot 行（60px）**
- 32px 圆形 initials 头像（无头像资源；取名字首字，Latin 取首字母大写）。
- 名字 14/500，单行截断；头衔 12/muted，单行截断。
- 右侧：排序时间（Owner 最近发言）12/mono 数字；第二行 `3 个会话` 12/muted。
- 展开指示：右侧 chevron，展开时向下；整行可点，chevron 不是独立按钮。
- 右侧按钮：`⋯` 28×28，hover/focus/当前展开时出现；右键整行同一菜单。
- 选中态：当前会话所属 Bot 自动展开，行用 `sidebar-accent` wash + 左侧 2px 前景条；不是卡片。

**L2 Session 行（48px；有 chips 68px）**
- 缩进 44px（头像中心对齐）；左侧一条 1px 竖直 guide，从 Bot 行底部到最后一个会话，颜色 `border`。
- 标题 14/500 单行；右侧时间 12。
- 预览 12/muted 单行；标题行尾可带运行/排队 Badge。
- Project chips 单独一行：20px 高，最多 2 个 + `+N`；超出走 Popover；永不换行。
- 置顶行原位保留；Sessions 平铺行在标题前保留 12px pin 图标（宽度足够）；Bots L2/Projects L3 不重复 pin 图标，窄列优先标题完整，置顶区 header 是主指示。
- 行操作：`⋯` 28，hover/focus/选中出现；右键同一菜单。

**展开规则**
- 单展开：同一时间只展开一个 Bot（accordion）。进入模式时自动展开当前会话所属 Bot；没有当前会话时展开最近活动的 Bot。
- 展开状态按模式记忆；chip 跳转不改 Bots 展开。
- 折叠行仍显示「3 个会话」与排序时间，保持可扫。
- Bot 无会话但被搜索命中（名字命中）：显示 Bot 行 + 空行「这个 Bot 还没有会话」+「新建会话」；不进入默认列表（默认只显示有会话的 Bot）。
- 列表底部若有「无会话的 Bot」，只给一行「还有 2 个 Bot 没有会话 · 去员工」，不展开成行；`bot.read` 缺失时这行不出现。

**排序说明**
- 列表头右侧的排序说明是常驻小字：`按你最近发言`；不是 tooltip。
- 行时间就是排序键（Owner 最近发言）。Bot 回复不刷新这个时间；会话行内的时间才是最后消息时间。该排序键已由 Owner 确认，不再提供变体。
- 共享会话不进入 Bots：`botSessions` 排除 `shared`；共享只出现在 Sessions。

**空态**
- 没有任何可见会话：「还没有 Bot 和你对话」/「去『员工』看看有哪些 AI 员工，或新建一个会话。」动作「新建会话」；有 `bot.read` 时给「去员工」。
- 搜索无结果：见 §2.5。

### 3.2 Projects 模式

**目的**：回答「这件事归在哪个项目、谁在做、最近做到哪」。

**层级**：Project L1 → Bot L2 → Session L3。

**L1 Project 行（68px）**
- 40px Logo：生成式（名字首字 + 颜色 + 形状）或上传图；无图回退 initials + neutral。
- 名字 14/500；说明 12/muted 单行（可空）。
- 右侧：`2 Bot · 4 会话` 12/muted；展开 chevron；归档徽章「已归档」在中性 Badge。
- 右侧按钮 `⋯` 28；右键同一菜单。
- 单展开 accordion：进入模式时展开最近活动的项目；chip 跳转展开目标项目并收起上一个。
- 已归档项目收进列表底部「已归档 · 1」折叠区；展开后行只读，Logo 降 60% 不透明度，仍可打开与跳转。

**L2 Project-Bot 行（56px）**
- 缩进 16px；28px 圆形 initials 头像；名字 13.5/500；头衔 12/muted。
- 右侧：该 Bot 在项目里最新会话的时间 12；`⋯` 28。
- 下方「最新」行（48px；有 chips 68px）：
  - 缩进 36px；`最新` 标签 12px 放在预览行前（muted，不是 Badge）；标题 13/500；预览 12；时间 12；chips 20。
  - 「最新」按 `create_time` 最大选，不按 `updated_at`；标题右侧不再重复时间时，时间仍在行尾。
  - 如果该 Bot 在项目里没有会话：不显示「最新」行，改一行 `还没有会话 · 新建会话` 32px；这是显式成员才可能出现的状态。
- 「查看其余 N 条会话」32px（390 为 44px）：
  - 只在 N>0 时出现；N = 项目内该 Bot 会话数 − 1。
  - 展开后列出其余会话（L3），按 `updated_at` 倒序；已经展示的「最新」不重复。
  - 展开状态每个项目内单开一个 Bot；再点另一个 Bot 的「查看其余」会收起前一个（保持树的可读）。
- L3 Session 行：48/68px，缩进 36px；不重复 Bot 头像；chips **排除当前项目**（避免在同项目里重复一个显而易见的 chip），保留其他项目 chips；没有其他 chip 时不占行。
- 项目内的 Bot 行不显示「运行中」等会话状态；状态在最新/会话行上。

**成员（已确认显式）**
- 项目成员可以先于会话存在；成员行即使没有会话也显示（带「还没有会话」）。
- 只有成员 Bot 出现在 L2；非成员 Bot 的会话不能关联到项目（关联时先加成员）。
- 移除成员：已有会话留在项目（`project_sessions` 不删），成员行消失；项目树下方出现「历史成员 · 1」折叠区，列出已移出成员及其会话，标注「已移出」。否则那些会话在项目里变成孤儿。
- 已确认不使用「从会话派生」；不存在该变体。

**空态**
- 没有项目：「还没有项目」/「项目把一个目标下的 Bot、会话和 Sandbox 放在一起。」动作「新建项目」（有 `project.manage`）；无权限时只说明缺什么。
- 项目没有成员且没有会话：「这个项目还没有成员」/「先添加 Bot，或把已有会话关联进来。」动作「添加 Bot」。
- 项目有成员但没有会话：成员行 + 「还没有会话」；项目头下一行提示「成员可以先于会话加入；在会话菜单里『关联到项目』。」不自动创建会话。
- 归档项目全部收起时：底部「已归档 · 1」一行。

### 3.3 Sessions 模式

**目的**：回答「最近所有会话是什么、我要找的那条在哪」，并承担全文消息检索。

**层级**：Session 平铺。

- 行 48px（有 chips 68px；390 为 52/96）。
- 28px Bot 圆形头像；标题 14/500 + 时间 12；预览 12；chips 20 单独一行。
- 已置顶会话**不在**普通列表出现；只在置顶区。搜索时例外：搜索结果包含置顶会话并带 pin 图标。
- 排序 `updated_at` 倒序；运行/排队/失败 Badge 沿用现有 `rowBadgeOf` 规则。
- 消息命中区在普通列表上方（沿用现有 `MessageHits`），显示「消息结果 · N 条 / 搜索中… / 没有匹配的历史消息」。
- 列表头：`全部会话 · 7` + `按最近更新` 小字；置顶区单独计数 2，两者相加等于筛选总数 9。
- 空态：见 §6。

### 3.4 Project chip 的跳转协议

**触发**：Bots/Sessions 行的 Project chip；项目内会话的「其他项目」chip。

**协议**
1. 检查 `project.read`；无权限时 chip 不渲染（不是禁用）。
2. 切到 Projects 模式；120ms 内容淡入；模式切换器指示器 180ms 滑动。
3. 清空 Projects 搜索（没有过滤条）。
4. 展开目标项目；收起其他项目；展开目标 Bot 的「查看其余会话」如果目标是二级 Bot 的会话？**不**：先展开项目，定位到该会话；如果该会话在「最新」位置，直接高亮；否则展开对应 Bot 的「查看其余」使该会话可见。
5. 滚动到目标项目（`scrollIntoView({block:"nearest"})`，260ms；reduced motion 瞬间），再滚动到目标会话。
6. 高亮：项目头 1.6s info-tint 左侧 2px 条；目标会话 2.4s info-tint + 2px 左侧条。高亮只变颜色，不做缩放。
7. 焦点：键盘触发时把焦点移到目标会话行（`accessibilityLabel` 含项目名）；指针触发时焦点留在 chip，但播报定位结果。
8. 播报：「已在项目 售后支持 中定位会话 退款流程里客户要求换货。」
9. 历史：push 一条 `view=projects&project=...&session=...`；Back 回到原模式、原滚动、原展开。
10. 失败：项目已归档 → 定位但只读，顶部条「项目已归档，内容只读」；会话已不在项目 → 定位到项目并显示「这条会话不在项目里，可能已被移出。」+「打开会话」；项目已删除 → chip 不会由服务端返回；若仍点击（缓存），toast「这个项目已不存在」。

**chips 规格**
- 高度 20（390 为 28，触控热区 44）；Logo 14；名称 12；max-width 112（1024 为 88；390 为 96）；单行省略。
- 1440 最多 2 个 + `+N`；1024 最多 1 个 + `+N`；390 最多 1 个 + `+N`。
- `+N` 是按钮，打开 Popover（390 为底部 Sheet），列出全部项目（Logo + 名称 + 已归档标记），行高 44 on mobile；点行执行同一跳转协议。
- 顺序由服务端按项目最近活动返回；前端不重排。当前项目在 Projects 模式里省略。
- 已归档项目 chip 仍显示，带小 archive 图标；跳转后只读。

### 3.5 行规格（三档）

| 元素 | 1440（面板 360） | 1024（面板 320） | 390（全宽） |
|---|---|---|---|
| Bot L1 | 60px；头像 32；名字 14/500；头衔 12；时间 12；session 数 12 | 60px；头像 28；头衔 12；时间 12 | 64px；头像 32；`⋯` 44；行点击区扣除 44 |
| Session 行 | 48px / 68 有 chips；标题 13；预览 12；时间 12；chips 20×2 | 48/64；chips 20×1 + `+N` | 52/96；chips 28×1 + `+N`，触控热区 44 |
| Project L1 | 68px；Logo 40；名字 14；说明 12；meta 12 | 64px；Logo 36；说明 12；meta 12 | 72px；Logo 40；说明 12；`⋯` 44 |
| Project-Bot L2 | 56px；头像 28；名字 13.5；头衔 12；时间 12 | 56px；头像 28；头衔 12（可省时间） | 64px；头像 32；时间 12 |
| 「最新」行 | 48/68；缩进 36；`最新` 11 | 48/64；缩进 32 | 88/104；缩进 16 |
| 「查看其余」 | 32px | 32px | 44px |
| 置顶区 header | 28px | 28px | 44px（可折叠） |
| 模式切换 | 36px | 36px | 44px |
| 搜索 | 34px | 34px | 44px |
| Pin drag handle | 22×26（行内） | 22×26 | 44×44（长按拿起） |
| `⋯` | 28×28 | 28×28 | 44×44 |
| 菜单项 | 30px | 30px | 44px |
| Project 创建 Sheet | 560px 宽 | 560px 宽 | 全屏 Sheet |

**列行为**
- 1440：Bot 头衔第二行；Project 说明第二行；Session 预览第二行；chips 2；时间常显；`⋯` hover/focus/选中。
- 1024：头衔/说明仍保留；Project meta 保留；chips 收 1；时间常显；`⋯` hover/focus/选中。
- 390：头衔/说明保留；chips 1 + `+N`；时间常显；`⋯` 常显（触屏无 hover），44×44；行高加大承载第三行。
- 任何宽度都不出现：伪造时间、`0` 计数、占位头像图、假项目色块。

**共享标记**
- 共享会话**只出现在 Sessions**；行内给「共享」中性 Badge，预览保留「由 李娜 共享 · 可编辑」来源短语。
- Bots/Projects 不渲染共享会话；因此不会出现「同一共享会话在三处重复」。
- 只读会话：行不显示锁，打开会话后由会话头说明；列表不制造第二个状态。

### 3.6 Pin（置顶）

**归属（已确认）**：账号级（`session_pins(tenant_id, owner_account_id, session_id, pinned_at, sort_key, sort_version)`）。同一租户不同账号互不影响；不做租户级共享 Pin。

**出现**
- 三模式顶部都有置顶区，结构与会话行同构：Bot 头像、标题、预览、时间、chips、运行 Badge。
- 置顶区 header：`置顶 · 2`；pin 图标；>1 条时显示「拖动排序」；右侧「全部 N 条」（N>3 时）或折叠 chevron。
- 默认最多展示 3 条；第 4 条起收进「全部 N 条」，展开后继续滚动；展开状态按模式记忆。
- 空置顶：一行 32px（390 44px）「置顶会话会固定在这里。在会话菜单里选择『置顶』。」不放大空态卡片。
- 搜索中隐藏置顶区（Sessions 搜索结果包含置顶行）。
- 置顶区随当前模式的可见集合：Bots/Projects 只显示非共享会话的 Pin，共享会话的 Pin 只出现在 Sessions；共享会话也只能在 Sessions 置顶。账号级 Pin 本身仍只受搜索影响。

**行为**
- Bots/Projects：非共享的置顶会话在置顶区出现，**同时**在原 Bot/项目层级原位保留；共享会话的 Pin 不进入这两个模式。这是刻意的重复，用置顶区 header 解释；Bots L2/Projects L3 不重复 pin 图标（窄列优先标题），Sessions 平铺行保留 pin 图标。
- Sessions：置顶后从普通列表移除，动画进入置顶区；取消置顶后按 `updated_at` 回到普通列表应在的位置。
- 首次在 Bots/Projects 置顶时 toast：「已置顶。它在其他视图顶部也会出现，原位保留。」Sessions 置顶 toast：「已置顶，已移到顶部。」
- 取消置顶：菜单项；无确认（可逆）；toast「已取消置顶」。
- 置顶一条当前打开的会话：主区不跳，列表动画；行仍保持打开态。
- 删除会话：服务端删除 pin；置顶区行 120ms 淡出，不弹错误。
- 断线：置顶菜单禁用并写「断线时不能修改置顶」；已置顶状态保留。

**排序（已确认：拖拽 + 键盘 + 冲突处理）**
- 账号级 `sort_key` 决定置顶区顺序；新 pin 放在置顶区顶部。
- 置顶行右侧有 22×26 的 drag handle（390 为 44×44 热区，长按拿起）；指针拖拽时显示 before/after 插入线。
- 键盘：focus handle 后 Space/Enter 拿起，`↑/↓` 移动，Space/Enter 放下，Esc 取消；播报「置顶移到第 N 条」并把焦点留在 handle。
- 保存：`PUT /v1/pins/order` 带 ordered session ids + `sort_version`；成功更新本地顺序。
- 冲突：`409` 返回服务端最新顺序；客户端一次性替换并 toast「置顶顺序已被另一台设备更新；已刷新为最新顺序」，不覆盖别人的修改。
- 断线：禁用拖拽/键盘提交并写原因；已加载顺序保留。
- 不做「恢复按置顶时间」作为主路径；如需重置，用菜单里的显式「按置顶时间重置」（后续）。

**共享元素动效计划**
- **生产机制（待能力勘察）**：测量源行与目标行的 `measureInWindow`；若 NSH 0.9 能提供 overlay clone + `animateTo`/共享元素等价物，克隆头像 + 标题 + chips 的视觉块，从源矩形到目标矩形 260ms `cubic-bezier(0.2,0,0,1)`；源/目标在落地前隐藏，落地后显形。
- **回退（必须实现）**：
  1. 记录 pin 前顺序；
  2. 源行 opacity 1→0（120ms），然后提交移除；
  3. 提交前后调用 `LayoutAnimation.configureNext({duration:180})`，让普通列表行上移；
  4. 置顶区挂载新行：高度参与 layout animation，内容 opacity 0→1 + 4px 上移（180ms）；
  5. 目标行 2.4s info-tint 高亮；若该行有 pin 标记则渐显（120ms）。
- **取消置顶**：反向播放；先淡出置顶行，再提交，`LayoutAnimation` 让普通列表让位，新行 120ms 淡入；按 `updated_at` 计算插入位置。
- **滚动**：目标不在视口时先滚动到置顶区再播放；不在屏幕外的行上做动画。
- **减弱动态**：所有位移/共享元素瞬间完成；保留 1.6s 颜色高亮与焦点移动；不播放缩放/克隆。
- **焦点**：键盘从菜单激活时，焦点移到新置顶行并播报「已置顶，位于置顶区第 1 条」；指针激活时焦点保持在原位置的下一条（Sessions 源行消失），播报结果。
- **不打断**：菜单打开、输入中、正在滚动时不播放；等交互结束。

**键盘与右键**
- 行聚焦后 `Shift+F10` / `Menu` 键打开同一菜单；菜单首项是「置顶会话」/「取消置顶」。
- `Enter` 打开会话；`Space` 不绑定（避免滚动冲突）。
- 置顶区行与普通行同一套键盘路径；不设独立快捷键，避免与输入冲突。

---

## 4. 菜单矩阵

**总规则**
- 每一级一个菜单；items、顺序、图标、危险样式按列表种类定义；不分「右键版」和「按钮版」。
- 右侧 `⋯` 与右键/长按打开同一菜单；键盘 `Shift+F10` 同一菜单。
- 不可用项：**禁用 + 行内原因**，不是静默消失；完全无路径的动作（如无 `bot.read` 的「打开 Bot 详情」）隐藏。
- 分隔线只分组，不装饰；危险项固定最后，红色文字 + 危险图标。
- 菜单宽度 220；项 30px；390 为底部 Sheet，项 44px。

| 级别 | 行 | 菜单项（顺序） | 权限/禁用 | 确认 |
|---|---|---|---|---|
| **Bot** | Bots L1 | 新建会话；打开 Bot 详情；Sandbox 授权…；复制 Bot 名称 | 新建需 `bot.invoke`；详情需 `bot.read`；Sandbox 授权面板读取需 `sandbox.read`、写入需 `sandbox.manage` | 无 |
| **Session** | Bots L2 / L3 / Sessions / 置顶区 | 打开会话；置顶/取消置顶；关联到项目…；Bash Sandbox…；共享…；导出会话；删除会话 | 置顶需 `session.pin`；关联需 `project.read` + `project.manage`；Bash Sandbox 需 `session.write`；共享仅 owner/`canShare`；导出需 `session.export`；删除仅 owner/`session.delete` | 删除会话：AlertDialog + 4 秒撤销 |
| **Project** | Projects L1 | 新建会话…；管理成员；管理 Sandbox；项目设置…；归档项目；删除项目 | 新建/管理需 `project.manage`；Sandbox 授权组读取需 `project.read`、关联增删需 `project.manage`（候选列表另需 `sandbox.read`）；删除需 `project.manage` + 二次确认 | 删除项目：AlertDialog；归档：无确认，undo toast |
| **Project-Bot** | Projects L2 | 新建会话；打开 Bot 详情；Sandbox 授权…；移出项目 | 新建需 `bot.invoke` + 成员关系；详情需 `bot.read`；Sandbox 授权面板读取需 `sandbox.read`、写需 `sandbox.manage`；移出需 `project.manage` | 移出成员：AlertDialog（已有会话仍留项目） |
| **Project-Session** | Projects L3 | 打开会话；置顶/取消置顶；在 Bots 中定位；从项目移除；Bash Sandbox…；共享…；导出会话；删除会话 | 同 Session；「在 Bots 中定位」只是切投影；「从项目移除」需 `project.manage` | 从项目移除：无确认，undo toast |

**Device / Sandbox 入口**
- 章节导航「05 设备」打开「设备与 Sandbox」Sheet：设备 tab（list/add/remove/probe）与 Sandbox tab（树/create/update/delete/grant）。
- 项目设置 → Sandbox tab：列出 `project_sandboxes`，添加/移除只改授权组，不删除 Sandbox。
- Bot 菜单 → Sandbox 授权：列出项目授权组 + Bot 额外授权；可添加/移除 `bot_sandboxes`。
- Session 菜单 → Bash Sandbox：从 Bot 有效授权里选择 `session_sandboxes`；不允许超出有效授权。

**为什么这些不放进工作菜单**
- 「编辑 Bot」「改模型」「改人设」→ 员工章；工作里只跳转。
- 「管理 Board」「分发 Board」→ 二阶段项目设置；工作树不放 Board 行。
- 「删除 Bot」→ 员工章；工作里不提供。
- 「重命名会话」→ 当前产品没有会话重命名实体；不发明。
- 「新建项目」不在 Session 菜单里直接建；「关联到项目…」弹层里给「新建项目」入口，创建后把当前会话加入项目；用户从「关联到项目」入口进入，视为显式关联（一个动作闭合）。会话 Bot 必须先是项目成员：已有项目先弹「加入成员并关联」确认；新建项目把会话 Bot 预先加入成员，关联期间不可移除。

**右键与按钮一致性**
- 同一菜单组件，同一 items 数组；按钮触发与 contextmenu 触发只差锚点。
- 390 长按 500ms 打开同一菜单（底部 Sheet）；同时保留 `⋯`，因为长按不可发现。
- 菜单打开时按 `Esc` 关闭并把焦点还给行；选择后焦点回到行（删除则回到下一条）。

**破坏性确认**
| 动作 | 可逆？ | 交互 | 文案 |
|---|---|---|---|
| 删除会话 | 4 秒内可撤销 | AlertDialog，主按钮 `删除会话` 危险色 | 「删除这个会话？」/「对话记录会从列表移除，4 秒内可以在提示里撤销。」 |
| 删除项目 | 否（关联丢失） | AlertDialog，主按钮 `删除项目` | 「删除这个项目？」/「只移除项目分组、成员与 Sandbox 关联；会话、Bot 和 Board 都不会被删除。」 |
| 移出项目成员 | 可逆（重新加入）但影响未来 | AlertDialog | 「把 客服一号 移出项目？」/「它已有的会话仍留在项目里；新的会话只有在会话菜单里显式「关联到项目」时才会加入。」 |
| 归档项目 | 可逆 | 即时 + undo toast | 「已归档 售后支持 · 撤销」 |
| 从项目移除会话 | 可逆 | 即时 + undo toast | 「已从项目移除 · 撤销」 |
| 取消置顶 | 可逆 | 即时 | 「已取消置顶」 |

---

## 5. Project 创建与设置

### 5.1 创建流程（单 Sheet，不是向导）

**入口**：Projects 模式头部 `+`；Projects 空态「新建项目」；Session 菜单「关联到项目… → 新建项目」（创建后把当前会话加入项目；用户从「关联到项目」入口进入，视为显式关联）。从会话创建时，会话 Bot 预先加入成员并在表单中可见；关联期间移除它会被阻止并说明原因。

**权限**：`project.manage`；无权限时入口隐藏，空态只说明缺什么，不给假按钮。

**表单（560px；390 全屏 Sheet）**

1. **Logo（64px，复合控件）**
   - 预览：前景文字/emoji + 背景渐变/图案 + 形状；名字为空时默认 `项`。
   - 控件：文字输入（最多 8 字，自动换行，可放 1 个 emoji）、字号 3 档（小/中/大）、图案 4 选 1（无/网格/圆点/斜纹）、渐变 4 个预设 + 起止色 picker + 0–360 角度、形状 3 选 1（圆角方 12 / 圆形 / 方角 4）。
   - `上传图片` 只作为品牌图补充；上传失败字段级错误「这张图读不了。换一张 PNG 或 JPG。」复合控件始终可用，无图片也能成立。
   - NSH 实现：线性渐变 + 重复线性/径向图案 + 文本自动换行；不依赖图片资源。
2. **名称**（必填，40 字）
   - 自动聚焦；placeholder「例如：售后支持」；实时计数 `0 / 40`。
   - 空：「给项目起一个名字。」
   - 重名：允许，但行内提示「已有一个同名项目；建议在说明里写清区别。」
3. **一句话说明**（可选，80 字）
   - placeholder「这个项目在做什么、边界是什么」；显示在项目行第二行。
4. **成员 Bots（已确认显式）**
   - 已选 chips（头像 + 名字 + 移除）；`添加 Bot` 是显式下拉选择器（名字/头衔；只列可调用 `bot.invoke` 且未加入的 Bot），不是按数组顺序猜。
   - 说明：「成员可以先于会话加入；移除成员不删除已有会话，也不会自动关联新会话。」
   - 无可用 Bot：「还没有可调用的 Bot。先去『员工』创建或获取调用权。」链接到员工。
   - 允许 0 个成员创建（先建容器）；但创建后项目行显示「还没有成员」。
5. **Sandbox（授权组，不是文件夹）**
   - 已选 chips（Sandbox 名称 + 地址 + 移除）；`添加 Sandbox` 打开选择器，列出按设备分组的 Sandbox。
   - 说明：「Project 只把 Sandbox 授权给成员 Bot；不拥有目录、不保存密钥。Project/Bot/Session 是独立关联表。」
   - 每个已选 Sandbox 在创建时写入 `project_sandboxes`；Sandbox 访问默认 `read,write`，可在「Sandbox 访问」选择器改为只读/读写删。创建后再补或行内调整。
   - 「Sandbox 访问」会应用到本次所有已选 Sandbox；可跳过；创建后项目设置 → Sandbox 或 CLI 再补。
   - 错误：设备离线/无授权时行内「这个 Sandbox 当前不可用：设备离线或授权不足。先探测设备，或换一个 Sandbox。」
6. **底部**
   - 次按钮 `取消`；主按钮 `创建项目`（唯一白色实心）。
   - 创建中：按钮 loading，表单禁用；失败保留输入 + 错误条 + 重试。
   - 成功：Sheet 关闭；Projects 模式首次渲染把新项目行插到顶部（68px 淡入 120ms）并展开，之后回到按最近活动排序；toast「项目已创建」。
   - 从会话菜单创建：成功后自动把该会话关联到新项目，toast「项目已创建，会话已加入」；会话 Bot 已在成员中，因此不会落入「历史成员」。

**字段错误**：全部行内，不用 toast 代替；顶部汇总只在提交时出现。

### 5.2 项目设置（同一表单 + 分节）

桌面：从项目菜单「项目设置…」打开 560px Sheet，顶部 4 个分节（基本 / 成员 / Sandbox / Board）；390 全屏 Sheet 用顶部 segmented。真实内容分节，不把所有字段堆一页。

- **基本**：复合 Logo、名称（必填，40 字）、说明（80 字）、状态；名称/说明可编辑，保存后项目行与 Project chips 同步更新，取消丢弃。
- **成员**：成员列表（头像/名字/头衔/会话数）+ 添加/移除；移除确认。
- **Sandbox**：见 5.3。
- **Board**：见 5.4；模块关闭时整节隐藏。

**只读态**：无 `project.manage` 时，名称/说明/Logo 控件只读、保存按钮消失、顶部条「只读预览。需要『管理项目』能力…」；Sandbox/Board 同样只读。

### 5.3 项目 Sandbox（授权组，不是文件夹）

**语义**：Project ↔ Sandbox 是独立关联表 `project_sandboxes(project_id, sandbox_id, access)`。项目把一组 Sandbox 授权给项目成员 Bot；Sandbox 仍属于设备，有父地址与所有者，不含密钥。项目不拥有目录，也不拥有 Sandbox。

```
项目 售后支持
├── sandbox://local/support   所有者 OwnerBot · 项目授权 读写
└── sandbox://local/kb        所有者 OwnerBot · 项目授权 只读
```

- 每行：Sandbox 名称、地址（mono 12）、设备、所有者、项目授权（读/写/删）、移除；「移除」只撤销项目授权组，不删除 Sandbox，也不影响其他关联。
- 添加：打开 Sandbox 选择器（按设备分组），选择后写 `project_sandboxes`；默认 `read`，可在行内改为 `read,write` / `read,write,delete`。
- 成员 Bot 的有效授权 = 项目授权组 ∪ Bot 额外授权；Project 不自动把 Sandbox 写进 Bot 表，也不写进 Session。
- 成员/会话关联仍独立：移除成员不影响 `project_sessions`；移除项目不影响 Sandbox。
- 空态：「还没有关联 Sandbox」/「项目只是 Sandbox 的授权组；需要时再添加。」+「添加 Sandbox」。
- CLI 对应：`keel project sandbox add|remove <project> <sandbox> [--access ...]`；详见 §5.6。

**为什么不是文件夹**
- 一个 Sandbox 只属于一个设备；设备本身是该设备的根 Sandbox，根 Sandbox 的 parent 为空。Project 可以关联多台设备上的 Sandbox。
- 路径/命令白黑名单属于 Sandbox；项目层不重复配目录或密钥。
- Bot 可以收到项目之外的额外 Sandbox；Session 只选择 Bash 可用集合。三者独立，不做派生。

### 5.4 项目 Board（与 Project 正交，二阶段）

**事实**：Keel 没有自有 board 行；Board 是 keel-board 模块里按 tenant 的 channel 路径（`BoardChannelView.path`）；`resource_relations.subject_type` 只有 `account | group | team_bot`，没有 bot。因此：

- Project 只记录 **channel 路径/前缀**，例如 `#acme-support`。
- Board 仍可独立存在、拆分、归档；归档/删除项目不影响 Board。
- 把 Board 分发给 Bot 需要**新增 per-bot/team grant 或订阅层**；现有 channel/owner 语义不能直接表达。

**面板（项目设置 → Board；模块关闭时隐藏）**。新项目还没有 Board 时显示「这个项目还没有关联 Board」，不渲染占位 channel 子路径。

```
项目 Board                        [二阶段]
Board 不属于项目。项目只记录 channel 前缀；
Board 仍由 keel-board 管理，可独立归档、拆分。
────────────────────────────────────────────
Channel 前缀   #acme-support                  [保存]
────────────────────────────────────────────
关联 Board
  #acme-support/退款     打开   授权状态未接入
  #acme-support/换货     打开   需要 per-bot 授权   [去授权]
────────────────────────────────────────────
归档或删除项目不会影响这些 Board。
```

- 顶部信息条必须常驻，不用 tooltip；它解释「为什么项目里看不到 Board 行」。
- 前缀校验：`#` + 小写 slug；重复/非法行内错误；保存需 `project.manage` + Board 管理权限。
- 关联 Board 列表是只读索引；「打开」跳 Board 模块；「去授权」进入后续的 per-bot grant 流程（本期不设计细节，入口不假装可一键分发）。
- 没有关联：「还没有关联 Board」/「Board 可以独立存在；需要时再把 channel 前缀挂到项目上。」+「关联 channel 前缀」。
- **不做**：Board 行、Board 卡片、Board 看板预览、把 Board 塞进项目树。

---

### 5.5 Device / Sandbox 管理面

**入口**：章节导航「05 设备」打开「设备与 Sandbox」Sheet；`#devices` / `#sandboxes` 深链；项目设置 → Sandbox、Bot 菜单 → Sandbox 授权、Session 菜单 → Bash Sandbox 打开关联面板。权限：`device.read` / `device.manage` / `sandbox.read` / `sandbox.manage` / `project.manage` / `session.write`。

**设备 tab**
- 顶部常驻说明：「设备本身就是一个 Sandbox。内置 SSH client 连接；密钥与 known_hosts 只在设备管理，Sandbox 不含密钥。OwnerBot 对当前设备全能力。」
- 行：状态点（online/offline/probing）、设备名（当前设备 Badge）、SSH 连接地址（`ssh://user@host:port` 或「本机」）、来源（本机/SSH 配置/手动）、Sandbox 数、最近探测；动作「探测」「移除」。
- 地址分两层：`ssh_address` 是设备的 SSH 连接目标，用于探测/连接；`root_address` 是设备根 Sandbox 的地址（`device://<id>`），只在建根 Sandbox 时生成。设备行展示 SSH 地址，Sandbox 树展示根/子 Sandbox 地址；两者不互相覆盖。
- 添加设备：名称、SSH 地址、从本机 SSH 配置导入（只导入地址/用户，不导入密钥内容）；地址必须是 `ssh://user@host:port`，重复地址返回 `device_exists`，格式/连通失败返回 `device_probe_failed`；**默认先探测可达性，通过才可添加**；`--no-probe` / `skipProbe` 跳过探测，此时设备以 `probed=false`、`status=unverified` 保存，界面与 CLI 都明确标注「未验证」，不得伪装成可达；添加时保留 SSH 地址，并自动生成 `device://<id>` 根 Sandbox，OwnerBot 获得完整能力。
- 移除设备（#252 源 → 派生语义）：根 Sandbox 是设备准入的一部分，不算「设备还有 Sandbox」；若存在子 Sandbox 或任一 Session 选用该设备的 Sandbox，**默认拒绝**，结构错误 `device_has_dependencies` 逐项列出 Sandbox / 会话选用 / Project 授权 / Bot 授权及原因（不是裸 conflict），且不写任何行；依赖清单带 `planHash`。`--force` 必须携带该 hash；删除事务按稳定顺序先对设备行与全部 Sandbox 行 `SELECT … FOR UPDATE`（并发 insert 的 FK KEY SHARE 要么先提交进清单、要么等删除提交后失败），再重算清单：hash 不一致返回 `device_dependencies_changed` + 新清单，**不重规划、不删任何行**；一致才在同一事务内移除设备、清单内全部 Sandbox 与关联，任一失败全回滚；成功回显实际执行的清单。GUI AlertDialog 读取同一份 `GET /v1/devices/{id}/dependencies` 清单与 hash：确认 = force + hash，取消 = 用户自理；409 时刷新新清单并要求再次确认。`keel device deps` 是它的 CLI 只读投影，`keel device remove --force --plan <hash>` 是脚本入口。旧的 `device_current_immutable` 在本切片显式让位：Keel 尚无「当前设备」标记，无法实现该守卫；它落地时是独立检查，不能替代 `planHash`。
- CLI：`keel device list|add|remove|deps|probe`。

**Sandbox tab**
- 按设备分组树；行：名称、地址（mono）、父地址、所有者 Bot、路径/命令白名单与限制数、授权数；动作「授权」「+ 子 Sandbox」。
- 新建/编辑 Sandbox：父 Sandbox 选择（设备根或已有 Sandbox）、名称、所有者 Bot、允许/禁止路径、允许/禁止命令、默认访问（读/写/删）；地址由父地址 + 名称生成。
- 约束：一个 Sandbox 只属于一个设备（父与子同设备）；非根 Sandbox 的 `parent_address` 必须指向同一设备上的父 Sandbox，父链无环并最终到达该设备的根 Sandbox；设备根 Sandbox 的 `parent_address` 为 null（不是「必须有一个父设备地址」）。Sandbox 不含密钥；删除有子级或 Session 在用的 Sandbox 拒绝。
- 授权：选 Bot + 访问（read/write/delete）；默认不给删除；项目授权组与 Bot 额外授权都是独立表。
- 五态：
  - 加载：设备行骨架 + Sandbox 树骨架；探测按钮禁用。
  - 空：设备 tab「还没有设备」+「添加设备」；Sandbox tab「这台设备还没有子 Sandbox」+「新建 Sandbox」。
  - 错：设备行内「探测失败 · 重试」；Sandbox 树保留已加载项，行内条「Sandbox 没读到 · 重试」。
  - 权限：只读条「你可以查看，但不能修改设备或 Sandbox」；写操作禁用并写原因。
  - 成功：设备状态 + Sandbox 树 + 授权数；探测成功 toast。
- 验收口径：以上五态是实现与评审的规格；设计板演示成功/探测与列表五态帧，不声称 Device/Sandbox 每个状态都有独立截图。

**关联面板**
- **项目设置 → Sandbox**：`project_sandboxes`；添加/移除只改授权组；成员 Bot 的有效授权见 Bot 面板。
- **Bot 菜单 → Sandbox 授权**：按有效集合逐行列出（项目授权组 / Bot 额外授权 / 所有者 / OwnerBot 当前设备）；所有者行只读并显示完整读/写/删；只有 Bot 额外授权行可改访问或移除；有效授权 = 并集；删除只移除对应关联。
- **Session 菜单 → Bash Sandbox**：列出 Bot 有效授权的 Sandbox，勾选写 `session_sandboxes`；不在有效授权内的不可选；保存的是显式子集，不运行时推导。
- 三张表都显示「独立关联」说明；空态给下一步，不显示假计数。

**URL / 深链**
- `?overlay=devices` / `?overlay=sandboxes`：设备 / Sandbox tab。
- `?overlay=project-basic|project-members|project-sandboxes|project-board&project=<id>`。
- `?overlay=bot-sandboxes&bot=<botId>`。
- `?overlay=session-sandboxes&session_panel=<sessionId>`。
- hash 别名：`#devices`、`#sandboxes`、`#project-sandboxes`、`#bot-sandboxes`、`#session-sandboxes`。

### 5.6 CLI 流程与验收（先于 UI）

**原则**：UI 的每个对象必须能在 CLI 里独立操作；CLI 成功/失败语义就是数据模型的可执行证明。所有命令支持 `--json` 输出；错误返回非零退出码与稳定 `code`。

| 命令 | 语义 | 关键校验 / 错误 |
|---|---|---|
| `keel device list` | 列设备与 Sandbox 数 | 无 |
| `keel device add --name <n> --address ssh://user@host:port [--no-probe]` | 默认先探测可达性，通过后保存 SSH 连接地址并生成独立的 `device://<id>` 根 Sandbox；`--no-probe` 跳过探测，以 `probed=false`、`status=unverified` 保存，并明确打印 `reachability NOT verified` | 地址必须是 SSH；探测失败 `device_probe_failed`；重复地址 `device_exists` |
| `keel device remove <device> [--force [--plan <planHash>]]` | 默认保守：有子 Sandbox 或 Session 选用即拒绝并列出全部依赖；`--force` 必须携带清单 hash（省略时先读取并打印清单），服务端重算后一致才在同一事务内删除设备、清单内 Sandbox 与 Project/Bot/Session 关联，失败全回滚 | 有依赖且未加 `--force`：`device_has_dependencies`（带 `dependencies`）；清单在读取后变化：`device_dependencies_changed`（带新 `dependencies` 与 `planHash`，不删任何行）；设备不存在 `device_not_found`；根 Sandbox 本身不阻止删除 |
| `keel device deps <device>` | 只读投影 `GET /v1/devices/{id}/dependencies`：列出 `--force` 将删除的全部对象、原因与 `planHash` | 设备不存在 `device_not_found` |
| `keel device probe <device>` | 探测 SSH/认证/主机指纹 | 失败 `device_probe_failed` |
| `keel sandbox list [--device <d>] [--parent <addr>]` | 列 Sandbox 树 | 无 |
| `keel sandbox create --parent <addr> --name <n> --owner <bot> [--allow-path ...] [--deny-path ...] [--allow-command ...] [--deny-command ...] [--access read,write,delete]` | 在父 Sandbox 下建子 Sandbox；父必须是同一设备上、可到达设备根的 Sandbox；地址由父地址生成 | 父不存在 `sandbox_parent_not_found`；跨设备 `sandbox_device_mismatch`；父链不能到达设备根/父地址类型不对 `sandbox_parent_not_device`；重名 `sandbox_exists` |
| `keel sandbox update <sandbox> [--parent ...] [--name ...] [--owner ...] [--allow-path ...] ...` | 改配置/父级 | 父链有环 `sandbox_parent_cycle`；跨设备 `sandbox_device_mismatch`；无 `sandbox.manage` `permission_denied` |
| `keel sandbox delete <sandbox>` | 删除 Sandbox | 有子级 `sandbox_has_children`；Session 在用 `sandbox_in_use`；根 Sandbox `sandbox_device_root` |
| `keel sandbox grant --project <project> --sandbox <sandbox> [--access ...]` | 项目授权组（`POST /v1/projects/{id}/sandboxes`） | 无 `project.manage` `permission_denied`；Sandbox 不存在 |
| `keel project sandbox add\|remove <project> <sandbox> [--access ...]` | 项目授权组（设计目标；当前由 `keel sandbox grant\|revoke --project` 承担） | 无 `project.manage` `permission_denied`；Sandbox 不存在 |
| `keel bot sandbox add\|remove <bot> <sandbox> [--access ...]` | Bot 额外授权（设计目标；当前由 `POST /v1/bots/{id}/sandboxes` 承担） | 无 `sandbox.manage` `permission_denied`；不能删除项目授权组行（需从项目移除） |
| `keel session sandbox set <session> <sandbox...>` | 覆盖 Session 的 Bash 可用集合 | 超出 Bot 有效授权 `sandbox_not_authorized`；Session 不存在 `session_not_found` |
| `keel session sandbox list <session>` | 列当前集合与来源（project/bot） | 无 |

**CLI 验收故事（必须在实现前跑通）**
1. `device add` 当前设备 → `device://local` 根 Sandbox 出现；OwnerBot `sandbox list` 能看到根。
2. `sandbox create --parent device://local --name support` → 子地址 `sandbox://local/support`；`sandbox create --parent device://prod/...` 返回 `sandbox_device_mismatch`。
3. `sandbox update` 把父指向自己的后代 → `sandbox_parent_cycle`。
4. `sandbox grant --project <project> --sandbox <sandbox>` 建立项目授权组；`keel sandbox show <address>` 的授权段显示该组（Bot 额外授权与 Session 选用各自独立成表）。
5. `project sandbox add` 后，项目成员 Bot 的 effective 集合包含该 Sandbox；移除项目关联后，仅保留 Bot 额外授权。
6. `session sandbox set` 选择未授权 Sandbox → `sandbox_not_authorized`；选择授权子集成功，`session sandbox list` 显示显式行。
7. 删除有子级/Session 在用的 Sandbox → 拒绝；删除后 `device list` 计数更新。

## 6. 五态与断线

### 6.1 页面级矩阵（按列表）

| 列表 | 加载 | 空 | 错 + 重试 | 权限不足 | 成功 |
|---|---|---|---|---|---|
| **置顶区** | 2 行骨架（60/68） | 「置顶会话会固定在这里。在会话菜单里选择『置顶』。」 | 32px 行内条「置顶没读到 · 重试」；普通列表不受影响 | 无 `session.pin` → 整个置顶区隐藏 | 置顶行 + header 计数；下一步「打开会话」 |
| **Bots L1** | 4 行 64 骨架 | 「还没有 Bot 和你对话」/「去『员工』看看有哪些 AI 员工，或新建一个会话。」 | 「没能读到 Bot 列表。服务暂时没有响应。」+ 重试 + 编号 | 无 `session.read` → 工作章不渲染；无 `bot.read` → 仍显示 Bots（会话投影带摘要），隐藏「打开 Bot 详情」 | Bot 行 + 展开会话；下一步「打开会话」 |
| **Bots L2** | 3 行 48/68 骨架（缩进 44） | 「这个 Bot 还没有会话」+「新建会话」 | 行内条「会话没读到 · 重试」；Bot 行仍可展开 | 只读/共享来源照常显示；不能删除/共享的项禁用并写原因 | 会话行 + chips + Badge；下一步「打开会话」 |
| **Projects L1** | 3 行 68 骨架 | 「还没有项目」/「项目把一个目标下的 Bot、会话和 Sandbox 放在一起。」+「新建项目」 | 「没能读到项目列表。」+ 重试 | 无 `project.read` → 模式隐藏；深链 → 403 面板「需要『查看项目』能力」+「返回会话」 | 项目行 + meta；下一步「打开项目」 |
| **Projects L2/L3** | 项目头 + 2 个 Bot 骨架 | 「这个项目还没有成员」+「添加 Bot」；有成员无会话 → 「还没有会话」 | 项目头仍显示，正文行内错误条 + 重试 | 只读条「你可以查看，但不能修改项目」；管理项禁用 | 成员行 + 最新 + 查看其余；下一步「新建会话」或「查看会话」 |
| **Sessions** | 6 行 48/68 骨架 | 「还没有会话」/「新建一个会话，Keel 会从第一条消息开始。」+「新建会话」 | 「没能读到会话列表。」+ 重试 + 编号 | 无 `session.read` → 不渲染；共享撤销后行消失，不弹错 | 平铺行 + chips + Badge；下一步「打开会话」 |
| **消息命中** | 「搜索中…」 | 「没有匹配的历史消息。」 | 行内红字 + 重试 | 无 `session.search` → 不出现 | 命中列表 + 「继续搜索」 |

**部分失败**：会话列表成功、chips 失败 → 行照常显示，列表底部 28px「项目标签暂时没读到 · 重试」；不整页报错。项目列表成功、成员失败 → 项目行可点，展开后行内错误。置顶失败 → 只坏置顶区。

### 6.2 空态文案与动作

| 场景 | 标题 | 说明 | 动作 |
|---|---|---|---|
| Bots 完全空 | 还没有 Bot 和你对话 | 去「员工」看看有哪些 AI 员工，或新建一个会话。 | 新建会话 / 去员工（有 `bot.read`） |
| Bots 搜索空 | 没有匹配的 Bot 或会话 | 换个关键词，或清除搜索。 | 清除搜索 / 在 Sessions 中搜索消息 |
| Projects 空 | 还没有项目 | 项目把一个目标下的 Bot、会话和 Sandbox 放在一起。 | 新建项目（有权限）/ 了解项目 |
| Projects 搜索空 | 没有匹配的项目或成员 | 换个关键词，或清除搜索。 | 清除搜索 / 在 Sessions 中搜索消息 |
| 项目无成员 | 这个项目还没有成员 | 先添加 Bot，或把已有会话关联进来。 | 添加 Bot |
| 项目成员无会话 | 还没有会话 | 成员可以先于会话加入；在会话菜单里「关联到项目」。 | 新建会话 |
| Sessions 空 | 还没有会话 | 新建一个会话，Keel 会从第一条消息开始。 | 新建会话 |
| Sessions 搜索空 | 没有匹配的会话 | 换个关键词，或清除搜索。 | 清除搜索 |
| 置顶空 | — | 置顶会话会固定在这里。在会话菜单里选择「置顶」。 | 无（Sessions 给「打开会话菜单」提示） |

### 6.3 权限不足

| 场景 | 表现 | 文案 |
|---|---|---|
| 无 `project.read` | Projects 模式从切换器消失；深链 403 面板 | 「你没有查看项目的权限。」/「需要『查看项目』能力。找项目管理员把你加入有该能力的成员组。」+「返回会话」/「复制申请说明」 |
| 无 `project.manage` | 项目可见只读；创建/管理/归档/删除隐藏或禁用 | 顶部条「你可以查看，但不能修改项目。」；禁用项行内写「需要『管理项目』能力」 |
| 无 `session.pin` | 置顶区与置顶菜单项隐藏 | 不显示假按钮 |
| 无 `bot.read` | Bots 模式可用（会话投影带 Bot 摘要）；「打开 Bot 详情」隐藏 | 无 |
| 无 `bot.invoke` | Bot/项目成员菜单「新建会话」禁用 | 「你需要这个 Bot 的调用权。」 |
| 无 `session.search` | 消息命中区不出现；本地标题/预览搜索仍可用 | 占位仍是「搜索会话」 |
| 无 `session.export` | 导出项隐藏 | 无 |
| 无 `session.delete` / 非 owner | 删除项隐藏 | 无 |

**深链 403**：无 `session.read` 时，正常工作导航不出现「工作」章；只有深链或直接 URL 进入时才渲染 403 面板（截图的权限态即深链态）。不要把 403 当成常规入口。

**不泄露原则**：权限态与空态下，会话主区不保留样例会话内容。权限态显示中性的「没有可显示的会话」，空态只提示从左侧新建；避免「列表说没有会话、右侧还在展示会话」的自相矛盾。

### 6.4 断线 / 实时降级

- **连接中**：工作面板底部 28px「连接中…」+ 细 spinner；列表骨架。
- **已断开**：搜索仍可用（本地数据）；顶部 32px 条「实时已断开，正在重连…」+ wifi-off 图标，**不用琥珀**（琥珀留给未保存/待办）；写操作（置顶、关联、创建项目、移出成员、Sandbox 授权）禁用并写原因「断线时不能修改」。
- **重连失败**：条变「重连失败 · 手动重试」+ 重试按钮；不自动弹窗。
- **恢复**：条换「已恢复」1.6s 后消失；未读的变更一次性应用，只播一次重排动画；不逐条跳动。
- **服务端拒绝写**：保留本地状态回滚 + toast「置顶没有保存，已恢复」；不静默。
- **不假装实时**：断线时列表不显示「实时」绿点；不发假成功 toast。

### 6.5 成功态

- 列表有行、计数与排序说明；当前会话行有选中 wash；展开的 Bot/项目有明确 chevron。
- 底部状态：`实时 · 已同步 14:32`（真实同步时间；不编造）。
- 下一步永远可见：Bot/项目行有新建会话；空态有主操作；错误态有重试。

---

## 7. 动效

### 7.1 令牌

沿用 `web/src/ui/kit/tokens.ts`：`motion.fast 120`、`base 180`、`slow 260`；`ease.standard cubic-bezier(0.2,0,0,1)`、`ease.emphasis cubic-bezier(0.3,0,0,1.1)`、`ease.exit cubic-bezier(0.4,0,1,1)`。只动 opacity/transform/height（布局动画），不动颜色以外的装饰。

| 事件 | 属性 | 时长 | 缓动 | 减弱动态 |
|---|---|---|---|---|
| 模式切换 | 内容 opacity 0→1；指示器 translateX | 120ms / 180ms | standard | 瞬间 |
| 列表重排（推送） | 位置/高度（LayoutAnimation） | 180ms | standard | 瞬间 |
| 行进入 | opacity + translateY(4→0) | 120ms | standard | 瞬间 |
| 行退出 | opacity + 高度 | 120ms / 180ms | exit | 瞬间 |
| 置顶共享元素 | 克隆位置/尺寸/opacity | 260ms | emphasis | 瞬间 + 高亮 |
| 置顶回退 | 源淡出 120 + LayoutAnimation 180 + 目标淡入 180 | 180ms 主段 | standard | 瞬间 |
| chip 跳转 | 模式 120 + 滚动 260 + 高亮 1.6s/2.4s | — | standard | 瞬间滚动；保留高亮 |
| 项目 Sheet | opacity + scale(0.98→1) | 180ms | standard | 瞬间 |
| 移动端 Sheet | translateY(24→0) + opacity | 260ms | emphasis | 瞬间 |
| 断线条 | 高度/opacity | 120ms | standard | 瞬间 |
| 骨架 pulse | opacity 0.45↔0.8 | 1.6s 循环 | linear | 静态 |

**禁止**：循环装饰动画、发光脉冲、列表整页淡入、每行错峰入场、按钮渐变。

### 7.2 实时重排

- 消费工作区级事件（`session.updated`、`session.created`、`pin.changed`、`project.changed`）；按 id 合并，不整表替换。
- 计算新顺序 → 若与当前不同，且没有菜单/输入/滚动交互，调用 `LayoutAnimation.configureNext({duration:180})` 后提交新顺序。
- 被移动的行不重建；只改变位置；行内 Badge/时间可以先更新，再布局。
- 如果读者正在看底部，重排不改变可视锚点（浏览器/NSH 的 layout animation 负责），不自动滚到顶部。
- 新会话在顶部外到达：显示「N 条新会话 · 查看」窄条；点击平滑回顶并清除。
- 键盘焦点行移动：焦点跟随，`aria-live="polite"` 播报「客服一号 移到第 1 位」；不播报每次时间变化。

### 7.3 置顶动效的可验证断点

1. **能力探测**：`measureInWindow`、overlay 容器、`animateTo`/共享元素 API、`LayoutAnimation.configureNext`、`ViewRef.animateLayout` 是否可用；探测失败走回退。
2. **回退必须先绿**：先实现 LayoutAnimation + 淡入淡出；共享元素是增强，不是前提。
3. **不阻塞写入**：动画与 `pin` 请求并行；请求失败回滚并 toast，动画反向。
4. **可测试**：e2e 在 pin 后 300ms 断言置顶区含该 session id、普通列表不含（Sessions）；在 Bots/Projects 断言两处都在。
5. **reduced motion**：`reduceMotion()` 为真时，`duration=0`，不创建克隆；高亮与焦点仍然发生。

**板上演示的边界**：设计板只做视觉模拟——回退用 CSS 淡出 120ms + FLIP 180ms，不调用原生 `LayoutAnimation`；共享元素用 CSS 克隆演示形态，不代表能力已证实。板上时间条是令牌示意，不是原生实测；实现验收仍以 §7.3 的探测与 e2e 断言为准。

---

## 8. 响应式

### 8.1 断点

| 视口 | 章节导航 | 工作面板 | 会话主区 | 模式/行行为 |
|---|---|---|---|---|
| ≥1440 | 208 标签 | 360（320–480 可拖） | 872 | 全列；chips 2；时间常显；`⋯` hover/focus |
| 1024–1439 | 60 图标 | 320（320–400） | 644 | 全列；chips 1 + `+N`；头衔/说明保留 |
| 768–1023 | 60 图标 | 300 固定 | 408 | 全列；chips 1；项目树不 drill-in；`⋯` hover/focus |
| 390–767 | 底部 4 tab + 设置 | 全宽单列 | 全屏会话（push） | 项目 drill-in；chips 1 + `+N`；触控 44；`⋯` 常显 |
| 375–389 | 同上 | 同上 | 同上 | 行内边距减 4；标题仍单行 |

### 8.2 390 规则

- 顶部系统栏 44；工作头 44（标题「工作」+ 当前模式的主操作）；模式切换 44；搜索 44；列表头 28；行高见 §3.5。
- 项目模式是 **drill-in**：项目列表 → 项目详情页（返回「项目」+ 项目名 + `⋯`）；项目详情里成员/会话/Sandbox/Board 纵向排列。不在 390 用三级 accordion 硬塞。
- 置顶区在 390 默认折叠为 44px header；展开后行 96/108；不占满屏。
- 底部导航 4 章 + 设置：工作 / 任务 / 员工 / 团队 + 齿轮；标签 11.5，图标 18；不换行，不塞第 6 项。
- 所有可点目标 ≥44×44：模式 tab、搜索、行、`⋯`、chips、链接、Sheet 主按钮、Pin grip。chips 视觉 28 高，热区纵向扩到 44；`+N` 最小宽度 44。
- 行内最多 2 个可点区域：整行 + `⋯`；chips 是行内第三类可点区域，因此移动端每行最多 2 个 chips 目标（1 个 chip + `+N`），且行点击区从 chips 区域下方开始，避免误触。
- 键盘：390 也支持外接键盘；Tab 顺序同桌面；`Shift+F10` 打开菜单。
- 会话打开为全屏；返回后回到原模式、滚动与展开。

### 8.3 1024 / 768 规则

- 1024：工作面板 320；项目树仍单列 accordion；不改成双栏索引；`⋯` 在 hover/focus 出现（指针设备）。
- 768：工作面板 300；Bot 头衔可截断；项目说明可截断；chips 1；不显示「全部 N 条」的第二行文字，只显示计数。视觉帧见设计板 `02 768`（仅 Bots）；Projects/Sessions 仍按本节实现。
- 768–1023 按 **pointer-first**：每行 chips 1（+`+N`），当前帧共 5 个可见 chip（3 个项目 chip + 2 个 `+2`），视觉 20px、可点区域随行容器，不强制扩到 44；tab/`⋯`/图标/发送仍 44。只有 390–767 的触控断点强制所有目标 ≥44。
- 项目设置 Sheet 在 768 为 520 宽居中；≤767 全屏。

### 8.4 尺寸验收

| 视口 | 必须看到 | 不许出现 |
|---|---|---|
| 1440×900 | 章节导航 + 360 工作面板 + 会话主区；三模式可切；Bot 展开；项目三级；置顶区；chips 2 | 工作面板 > 480；主区 < 560；行文字重叠；chips 换行 |
| 1024×768 | 60 图标导航 + 320 工作面板 + 主区；chips 1；项目树可展开 | 两列卡片挤成窄条；`⋯` 遮标题；时间折行 |
| 768×1024 | 60 + 300 + 主区；Bots 视觉帧已出；项目树可展开；`⋯` 可用 | 横向滚动；项目说明挤压名字；底部被遮挡 |
| 390×844 | 顶部栏 + 三模式 + 搜索 + 置顶 + 列表 + 底部 tab；项目 drill-in；触控 44 | 横向滚动；按钮折行；chips 换行；`⋯` 与标题重叠；底部 tab 盖住最后一行 |
| 375×812 | 同上，间距更紧 | 同上；标题被 `⋯` 截成 1 字 |

---

## 9. 可访问性与 TUI

### 9.1 语义与焦点

- 模式切换器：`tablist` + 三个 `tab`（`aria-selected`），关联 `tabpanel`；左右箭头切换，Home/End 到首尾；Enter/Space 激活。虽然内容不是独立页面，仍用 tab 语义，因为它切换的是同一面板的投影。
- 搜索：`search` role，`aria-label="搜索{对象}"`；清除按钮 44 on mobile。
- 列表：不用 ARIA `tree`（行同时是导航与菜单，tree 的键盘模型会冲突）；用 disclosure 列表：
  - Bot/Project 行：`button` + `aria-expanded` + `aria-controls`。
  - 展开区域：`role="group"` + `aria-label="客服一号 的会话"`。
  - 会话行：`button`（打开会话），`aria-current="page"` 表示当前打开；不是 `link`。
  - 行内 `⋯`：独立 `button`，`aria-label="会话操作 退款流程里客户要求换货"`；不嵌套在行 button 内（用并排容器，避免嵌套交互）。
- 置顶区：`region` + `aria-label="置顶会话"`；header 是 `button`（折叠/展开）。
- 焦点顺序：模式切换 → 搜索 → 置顶 header → 置顶行（含 drag handle）→ 列表头（不可聚焦）→ 项目/ Bot 行 → 展开区 → `⋯`。展开区的 `⋯` 在行后，不打断阅读顺序。
- 行快捷键：`Enter` 打开；`Shift+F10` / `Menu` 菜单；`←/→` 折叠/展开（焦点在父行时）；`↑/↓` 在行间移动焦点（可选增强，不替代 Tab）。
- 焦点环：2px `focus-line`，1px offset；不使用浏览器默认蓝。
- 菜单：`menu` / `menuitem`；方向键循环，Esc 关闭，选择后焦点回行。
- 跳转后焦点：chip 跳转的目标会话行；pin 后新置顶行（键盘触发）；删除后下一行或空态主按钮。

### 9.2 标签与播报

- Bot 行：`aria-label="客服一号，客服专员，3 个会话，按你最近发言 14:32，已展开"`。
- 会话行：`aria-label="打开会话 退款流程里客户要求换货，客服一号，14:32，项目 售后支持"`。
- Project 行：`aria-label="售后支持，3 个 Bot，5 个会话，已展开"`。
- 置顶按钮：`aria-pressed` + label「置顶会话 退款流程里客户要求换货」/「取消置顶会话 …」。
- live region（polite）：模式切换「已切换到 Projects」；chip 跳转定位结果；置顶/取消置顶；拖拽/键盘排序「置顶移到第 N 条」；409「置顶顺序冲突，已刷新」；断线/恢复。
- 不用 `aria-live` 播报每次时间变化或每次后台推送，避免噪音。

### 9.3 对比度与字号

- 正文 `#d4d4d4` on `#161616`；次级 `#b5b5b5`；11px mono 标签用 `--dim`（当前映射 `--muted-fg`，`#b5b5b5`，≥4.5:1）。
- 禁止 10px 中文；chips/时间/计数 ≥12（mono 时间可 11.5，但中文项目名 ≥12）。
- 状态不只靠颜色：Badge 带文字（运行中/排队中/失败/待确认）；置顶带 pin 图标 + 「置顶」文本。
- 选中态不只靠底色：左侧 2px 前景条 + `aria-current`。
- 项目 Logo 的颜色不作为唯一识别：名称总在；Logo 形状只是辅助。

### 9.4 TUI 回退（无图片）

```
01 工作   [Bots] [Projects] [Sessions]
⌕ 搜索 Bot 或会话
[全部 9] [我的 8] [共享给我 1]
▴ 置顶 · 2
  [客] 退款流程里客户要求换货   14:32  #售后支持
  [发] 发布前检查 0.16.0        13:05  #发布质检
▾ 客服一号  客服专员  3 个会话  14:32
   退款流程里客户要求换货  14:32  #售后支持
   整理客服周报            昨天
   发票模板字段核对        周一
▸ 发布守门员  发布检查  13:05
```

- Logo 用 `[售]`、头像用 `[客]`；不输出图片/颜色块。
- 置顶用 `▴` + 「置顶」文字；状态用文字 Badge（运行中/排队中/失败），不用颜色点。
- 菜单在 TUI 用文本列表（编号 1–N）+ 方向键；`Esc` 关闭。
- 宽度不足时：先截断预览，再截断时间？不：时间保留，预览截断；标题保留至少 8 个 CJK 字；`⋯` 在 TUI 用 `:` 或 `▸` 文本入口。
- TUI 不做共享元素动画；pin 用「已置顶」文本提示 + 列表重排（终端无布局动画则瞬时）。

---

## 10. 文案与 i18n

### 10.1 词表

| 技术/英文 | 界面词 | 说明 |
|---|---|---|
| Workspace | **工作** | 章节名；路由 id 可保留 `workspace` |
| Bots mode | **Bots** | 产品名词；副标题「AI 员工」 |
| Projects mode | **Projects** | 产品名词；副标题「项目」 |
| Sessions mode | **Sessions** | 产品名词；副标题「会话」 |
| Project | 项目 | 不叫「工作区」「空间」 |
| Project chip | 项目标签 | 正文里可简称「项目」 |
| Pin | 置顶 | 不叫「收藏」「固定」 |
| Member Bot | 成员 | 项目里的 Bot；不叫「成员机器人」 |
| Device | 设备 | 内置 SSH 连接；设备本身是顶层 Sandbox |
| Sandbox | Sandbox | 纯配置：父地址、所有者、路径/命令白名单；不含密钥 |
| Folder | — | 不再作为项目属性；路径只属于 Sandbox |
| Channel prefix | Channel 前缀 | Board 面板里保留技术词，附一句解释 |
| Archived | 已归档 | 不叫「停用」 |
| Shared session | 共享会话 | 只出现在 Sessions；行内标「共享」 |
| Run state | 运行中 / 排队中 / 失败 / 待确认 | 沿用 `run-state` 词表 |

### 10.2 文案表（zh）与 i18n key

| Key | 中文 | 备注 |
|---|---|---|
| `work.chapter` | 工作 | 章节带 |
| `work.kicker` | 01 / 工作 | mono kicker |
| `work.mode.label` | 工作视图 | tablist aria-label |
| `work.mode.bots` | Bots | tab |
| `work.mode.bots.subtitle` | AI 员工 | tab 副标题 |
| `work.mode.projects` | Projects | tab |
| `work.mode.projects.subtitle` | 项目 | tab 副标题 |
| `work.mode.sessions` | Sessions | tab |
| `work.mode.sessions.subtitle` | 会话 | tab 副标题 |
| `work.search.bots` | 搜索 Bot 或会话 | placeholder |
| `work.search.projects` | 搜索项目或成员 | placeholder |
| `work.search.sessions` | 搜索会话或消息 | placeholder |
| `work.search.clear` | 清除搜索 | |
| `work.search.emptyTitle` | 没有匹配的%{object} | `%{object}` = Bot/项目/会话 |
| `work.search.emptyBody` | 换个关键词，或清除搜索。 | |
| `work.search.messages` | 在 Sessions 中搜索消息 | Bots/Projects 结果底部 |
| `work.shared.badge` | 共享 | 只出现在 Sessions |
| `work.sort.bots` | 按你最近发言 | 常驻小字 |
| `work.sort.sessions` | 按最近更新 | 常驻小字 |
| `work.list.bots` | Bots | 列表头 |
| `work.list.projects` | Projects | 列表头 |
| `work.list.sessions` | 全部会话 | 列表头 |
| `work.list.count` | %{count} 个会话 | |
| `work.pin.title` | 置顶 | 带计数「置顶 · 2」 |
| `work.pin.empty` | 置顶会话会固定在这里。在会话菜单里选择「置顶」。 | |
| `work.pin.all` | 全部 %{count} 条 | |
| `work.pin.toast` | 已置顶，已移到顶部。 | Sessions |
| `work.pin.toastKeep` | 已置顶。它在其他视图顶部也会出现，原位保留。 | Bots/Projects |
| `work.pin.unpinned` | 已取消置顶 | |
| `work.pin.failed` | 置顶没有保存，已恢复。 | 回滚 |
| `work.pin.offline` | 断线时不能修改置顶 | 禁用原因 |
| `work.row.sessions` | %{count} 个会话 | Bot/Project meta |
| `work.row.latest` | 最新 | 项目二级最新行 |
| `work.row.more` | 查看其余 %{count} 条会话 | |
| `work.row.less` | 收起 | |
| `work.row.noSession` | 这个 Bot 还没有会话 | |
| `work.row.noMembers` | 这个项目还没有成员 | |
| `work.row.archived` | 已归档 | |
| `work.row.sharedBy` | 由 %{name} 共享 | 沿用现有 |
| `work.row.new` | 新建会话 | |
| `work.empty.bots.title` | 还没有 Bot 和你对话 | |
| `work.empty.bots.body` | 去「员工」看看有哪些 AI 员工，或新建一个会话。 | |
| `work.empty.bots.sharedTitle` | 没有共享给你的会话 | |
| `work.empty.bots.sharedBody` | 别人把会话分享给你后，会出现在这里。 | |
| `work.empty.projects.title` | 还没有项目 | |
| `work.empty.projects.body` | 项目把一个目标下的 Bot、会话和 Sandbox 放在一起。 | |
| `work.empty.projectMembers.title` | 这个项目还没有成员 | |
| `work.empty.projectMembers.body` | 先添加 Bot，或把已有会话关联进来。 | |
| `work.empty.sessions.title` | 还没有会话 | |
| `work.empty.sessions.body` | 新建一个会话，Keel 会从第一条消息开始。 | |
| `work.empty.search.body` | 换个关键词，或清除搜索。 | |
| `work.error.list` | 没能读到%{object}。服务暂时没有响应。 | `%{object}` = Bot 列表/项目列表/会话列表 |
| `work.error.retry` | 重试 | |
| `work.error.request` | 如果一直失败，把编号 %{id} 给管理员。 | |
| `work.error.chips` | 项目标签暂时没读到 | 行内条 |
| `work.error.pin` | 置顶没读到 | 行内条 |
| `work.error.offline` | 实时已断开，正在重连… | |
| `work.error.reconnectFailed` | 重连失败 | |
| `work.error.reconnected` | 已恢复 | |
| `work.synced` | 实时 · 已同步 %{time} | 底部 |
| `work.perm.projects.title` | 你没有查看项目的权限 | |
| `work.perm.projects.body` | 需要「查看项目」能力。找项目管理员把你加入有该能力的成员组。 | |
| `work.perm.projects.back` | 返回会话 | |
| `work.perm.copy` | 复制申请说明 | |
| `work.perm.readonly` | 你可以查看，但不能修改项目。 | 顶部条 |
| `work.perm.create` | 需要「管理项目」能力 | 禁用原因 |
| `work.perm.invoke` | 你需要这个 Bot 的调用权。 | 禁用原因 |
| `work.menu.open` | 打开会话 | Session |
| `work.menu.pin` | 置顶会话 | |
| `work.menu.unpin` | 取消置顶 | |
| `work.menu.linkProject` | 关联到项目… | |
| `work.menu.share` | 共享… | |
| `work.menu.export` | 导出会话 | |
| `work.menu.delete` | 删除会话 | 危险 |
| `work.menu.bot.newSession` | 新建会话 | Bot |
| `work.menu.bot.open` | 打开 Bot 详情 | |
| `work.menu.bot.copy` | 复制 Bot 名称 | |
| `work.menu.bot.sandboxes` | Sandbox 授权… | |
| `work.menu.session.sandboxes` | Bash Sandbox… | |
| `work.menu.project.newSession` | 新建会话… | Project |
| `work.menu.project.members` | 管理成员 | |
| `work.menu.project.sandboxes` | 管理 Sandbox | |
| `work.menu.project.settings` | 项目设置… | |
| `work.menu.project.archive` | 归档项目 | |
| `work.menu.project.delete` | 删除项目 | 危险 |
| `work.menu.projectBot.newSession` | 新建会话 | |
| `work.menu.projectBot.open` | 打开 Bot 详情 | |
| `work.menu.projectBot.remove` | 移出项目 | |
| `work.menu.projectSession.locate` | 在 Bots 中定位 | |
| `work.menu.projectSession.remove` | 从项目移除 | |
| `work.confirm.deleteSession.title` | 删除这个会话？ | |
| `work.confirm.deleteSession.body` | 对话记录会从列表移除，4 秒内可以在提示里撤销。 | |
| `work.confirm.deleteSession.action` | 删除会话 | 危险 |
| `work.confirm.deleteProject.title` | 删除这个项目？ | |
| `work.confirm.deleteProject.body` | 只移除项目分组、成员与 Sandbox 关联；会话、Bot 和 Board 都不会被删除。 | |
| `work.confirm.deleteProject.action` | 删除项目 | 危险 |
| `work.confirm.removeMember.title` | 把 %{bot} 移出项目？ | |
| `work.confirm.removeMember.body` | 它已有的会话仍留在项目里；新的会话只有在会话菜单里显式「关联到项目」时才会加入。 | |
| `work.confirm.removeMember.action` | 移出项目 | |
| `work.confirm.discardDraft` | 放弃这个项目的草稿？ | 创建 Sheet 关闭 |
| `work.project.create.title` | 新建项目 | |
| `work.project.create.name` | 名称 | |
| `work.project.create.namePlaceholder` | 例如：售后支持 | |
| `work.project.create.desc` | 一句话说明 | |
| `work.project.create.descPlaceholder` | 这个项目在做什么、边界是什么 | |
| `work.project.create.logo` | Logo | 复合控件 |
| `work.project.create.logoText` | 文字 / emoji | 最多 8 字，自动换行 |
| `work.project.create.logoSize` | 字号 | 小/中/大 |
| `work.project.create.logoPattern` | 图案 | 无/网格/圆点/斜纹 |
| `work.project.create.logoGradient` | 渐变 | 起止色 + 角度 |
| `work.project.create.upload` | 上传图片 | 可选品牌图 |
| `work.project.create.members` | 成员 Bots | |
| `work.project.create.addBot` | 添加 Bot | |
| `work.project.create.membersNote` | 成员可以先于会话加入；移除成员不删除已有会话，也不会自动关联新会话。 | |
| `work.project.create.sandboxes` | Sandbox | |
| `work.project.create.addSandbox` | 添加 Sandbox | |
| `work.project.create.sandboxNote` | Project 只把 Sandbox 授权给成员 Bot；不拥有目录、不保存密钥。 | |
| `work.project.create.sandboxError` | 这个 Sandbox 当前不可用：设备离线或授权不足。 | |
| `work.project.create.submit` | 创建项目 | |
| `work.project.create.created` | 项目已创建 | |
| `work.project.create.createdLinked` | 项目已创建，会话已加入 | |
| `work.project.settings.title` | 项目设置 | |
| `work.project.settings.basic` | 基本 | |
| `work.project.settings.members` | 成员 | |
| `work.project.settings.sandboxes` | Sandbox | |
| `work.project.settings.board` | Board | |
| `work.project.sandboxes.emptyTitle` | 还没有关联 Sandbox | |
| `work.project.sandboxes.emptyBody` | 项目只是 Sandbox 的授权组；需要时再添加。 | |
| `work.project.sandboxes.removeToast` | 已撤销项目授权 · 不删除 Sandbox | |
| `work.project.sandboxes.note` | 项目授权组只影响成员 Bot；Sandbox 仍属于设备。 | |
| `work.project.board.title` | 项目 Board | |
| `work.project.board.badge` | 二阶段 | |
| `work.project.board.note` | Board 不属于项目。项目只记录 channel 前缀；Board 仍由 keel-board 管理，可独立归档、拆分。 | |
| `work.project.board.prefix` | Channel 前缀 | |
| `work.project.board.linked` | 关联 Board | |
| `work.project.board.needsGrant` | 需要 per-bot 授权 | |
| `work.project.board.grant` | 去授权 | |
| `work.project.board.emptyTitle` | 还没有关联 Board | |
| `work.project.board.emptyBody` | Board 可以独立存在；需要时再把 channel 前缀挂到项目上。 | |
| `work.project.board.survives` | 归档或删除项目不会影响这些 Board。 | |
| `work.chip.open` | 在 Projects 中打开 %{project} | chip aria-label |
| `work.chip.archived` | 已归档项目 %{project} | |
| `work.chip.more` | 还有 %{count} 个项目 | `+N` |
| `work.jump.announce` | 已在项目 %{project} 中定位会话 %{session}。 | live region |
| `work.jump.missing` | 这条会话不在项目里，可能已被移出。 | |
| `work.jump.archived` | 项目已归档，内容只读。 | |
| `work.pin.announce` | 已置顶，位于置顶区第 %{index} 条。 | |
| `work.reorder.announce` | %{name} 移到第 %{index} 位。 | 焦点行 |
| `work.newSessions` | %{count} 条新会话 · 查看 | |
| `work.a11y.bot` | %{name}，%{headline}，%{count} 个会话，%{state} | |
| `work.a11y.session` | 打开会话 %{title}，%{bot}，%{time}%{projects} | |
| `work.a11y.project` | %{name}，%{bots} 个 Bot，%{sessions} 个会话，%{state} | |
| `work.a11y.pin` | 置顶会话 %{title} | |
| `work.a11y.unpin` | 取消置顶会话 %{title} | |
| `work.a11y.menu` | %{kind}操作 %{name} | |
| `shell.chapter.workspace` | 工作 | 替换「工作区」 |
| `settings.backToWorkspace` | 返回工作 | 替换「返回工作区」 |

| `work.device.title` | 设备与 Sandbox | 章节 05 |
| `work.device.tab.devices` | 设备 | |
| `work.device.tab.sandboxes` | Sandbox | |
| `work.device.add` | 添加设备 | |
| `work.device.probe` | 探测 | |
| `work.device.probeOk` | 探测通过 | |
| `work.device.probeFailed` | 连不上这台设备。检查地址、网络与设备管理里的密钥。 | |
| `work.device.note` | 设备本身就是一个 Sandbox。密钥只在设备管理，Sandbox 不含密钥。 | |
| `work.device.removeBlocked` | 先删除或迁移它的 Sandbox | |
| `work.sandbox.create` | 新建 Sandbox | |
| `work.sandbox.parent` | 父 Sandbox | |
| `work.sandbox.owner` | 所有者 Bot | |
| `work.sandbox.paths` | 允许路径 / 禁止路径 | |
| `work.sandbox.commands` | 允许命令 / 禁止命令 | |
| `work.sandbox.grant` | 授权 | |
| `work.sandbox.granted` | 已授权 · %{bot} | |
| `work.sandbox.note` | 一个 Sandbox 只属于一个设备；非根 Sandbox 的父链必须无环并最终到达设备根，根 Sandbox 的父地址为空。 | |
| `work.sandbox.notAuthorized` | 不在 Bot 有效授权内 | |
| `work.sandbox.inUse` | 有子级或会话在用，不能删除 | |
| `work.pin.drag` | 拖动排序 | |
| `work.pin.dragHint` | 空格拿起，上下键移动，回车放下 | |
| `work.pin.conflict` | 置顶顺序已被另一台设备更新；已刷新为最新顺序。 | |
| `work.logo.composite` | 文字 / emoji · 字号 · 图案 · 渐变 | 复合 Logo |
| `work.device.schema` | `keel device list\|add\|remove\|probe` | CLI |
| `work.sandbox.schema` | `keel sandbox list\|create\|update\|delete\|grant` | CLI |
| `work.assoc.project` | 项目 Sandbox 授权组 | |
| `work.assoc.bot` | Bot 额外 Sandbox | |
| `work.assoc.session` | Bash Sandbox | |

**文案纪律**：不用「智能」「一键」「秒级」「赋能」；不写内部 id、`project_id`、fixture；错误说清「发生了什么 / 缺什么 / 找谁 / 下一步」。

---

## 11. 已确认决策与落地

> #195 Owner 回复（2026-12-11T12:21:05Z）已拍板；不再保留推荐/备选变体。以下写清每项决定与设计落地。

| # | 决策 | Owner 结论 | 设计落地 |
|---|---|---|---|
| 1 | Bots 排序键 | Owner 最近一次主动消息（`last_user_message_at`） | 列表头「按你最近发言」；行时间同键；Bot 回复不改变 L1；无变体 |
| 2 | Project ↔ Bot 成员 | 显式成员，零会话成员允许 | 成员段 + 零会话「还没有会话」；移除成员保留会话；不从会话派生 |
| 3 | Sandbox | 正交于 Project/Bot/Session；设备本身是根 Sandbox；一个 Sandbox 只属于一个设备；纯配置（父地址/所有者/白名单，不含密钥）；Project 是授权组，Bot 可额外，Session 只选 Bash 可用集合；CLI 先验收 | 设备/Sandbox 管理 Sheet；项目 Sandbox tab；Bot/Session 面板；§5.5/§5.6 数据模型与 CLI |
| 4 | Pin | 账号级 + 拖拽排序；键盘可操作；冲突处理 | `sort_key` + `sort_version`；grip + Space/↑↓/Enter/Esc；409 刷新；§3.6 |
| 5 | Logo | 通用复合控件：前景文字/emoji 自动换行、字号、背景图案、可调渐变/颜色 | `logoPick` 5 组控件；项目行/chip 同步；NSH 渐变+图案+文本；§5.1 |
| 6 | 分类取代过滤 | 移除全部/我的/共享给我；共享会话只进 Sessions | Bots/Projects 排除 `shared`；Sessions 标「共享」；§2.5 |

**正交模型的落地秩序**
1. Device 是 SSH 连接目标；设备本身是顶层 Sandbox（`device://…`），OwnerBot 有当前设备完整能力。
2. Sandbox 由 OwnerBot 从父级切出：路径/命令白名单 + 黑名单；有 `parent_address` 与所有者 Bot；不含密钥。
3. Project 关联 Sandbox 是授权组；Bot 可收项目外额外 Sandbox；Session 只选择 Bash 可用集合；三者独立表。
4. 权限决定读/写/删；删除默认不随授权给出；非根 Sandbox 的父链无环、跨设备拒绝、最终到达设备根；根 Sandbox 的父地址为空。
5. CLI 先跑通 §5.6 的验收故事，再落 UI；UI 的每个对象都能在 CLI 独立操作。

## 12. 验收映射（OpenSpec scenarios）

| Scenario | 设计如何满足 | 可验证点 |
|---|---|---|
| **switch modes without data divergence** | 三模式读同一 `store.sessions` 投影；标题/预览/时间不按模式重算；切模式不触发新读 | 同一 session 在三个模式的文本一致；切换不产生新请求（除首次加载） |
| **bot list does not jump on bot replies** | Bots L1 排序键 `last_user_message_at`；Bot 回复只更新 L2 会话的 updated_at | 推送一条 bot message，Bots L1 顺序不变；Sessions 顺序变 |
| **project chip navigates** | §3.4 十步协议：切模式、清搜索、展开、滚动、高亮、焦点、历史、失败分支 | 点击 chip 后 Projects 模式展开目标项目并高亮目标会话；Back 回原模式 |
| **latest session chosen by creation time** | Projects L2「最新」按 `create_time` 最大；L3 按 `updated_at` | 两条会话，一条 create 早但 update 晚；L2 显示 create 晚的那条 |
| **flat list shows cross-bot sessions** | Sessions 平铺所有可见 Bot 的会话，按 updated_at | 列表包含多个 Bot 的会话；排序正确 |
| **pin moves the row only in Sessions** | 三模式置顶区；Bots/Projects 原位保留并过滤共享 Pin；Sessions 排除普通列表 | Sessions pin 后普通列表不含；Bots/Projects 两处都在；共享 Pin 只在 Sessions |
| **unpin restores the row** | 取消后按 updated_at 计算插入位置；回退动画 | unpin 后行回到正确位置 |
| **project menu differs from session menu** | §4 矩阵：不同 items/权限/确认 | 打开两个菜单，items 不重叠（除通用打开） |
| **board survives project archive** | §5.4：Board 不在项目实体里；归档只影响项目行 | 归档项目后，Board 仍按 channel 路径可打开 |
| **reorder on push** | §7.2：LayoutAnimation 180ms；按 id 合并；不重建行 | 推送新消息后顺序变化且有动画；DOM/视图节点不整表重建 |
| **shared sessions only in Sessions** | §2.5/§3.3：Bots/Projects 投影排除 `shared`，其 Pin 也排除；Sessions 平铺包含并标「共享」 | Bots 无 s9；Sessions 有 s9 + 共享 Badge；共享 Pin 只在 Sessions |
| **pin drag/keyboard order + 409** | §3.6：`sort_key` + `sort_version`；grip 拖拽；Space/↑↓/Enter；409 刷新 | 拖拽/键盘后顺序变化；模拟冲突刷新且 toast；不覆盖他人 |
| **composite logo** | §5.1：文字/emoji、字号、图案、渐变、形状；项目行/chip 同步 | 修改 5 组控件后保存，项目行和 chip 的文本/背景更新 |
| **sandbox one device / acyclic / root device** | §5.5/§5.6：`device_id` 单值；非根父链环检测并到达设备根；根父地址为空 | CLI 跨设备/环/非根父级无效分别返回稳定错误码 |
| **project/bot/session associations independent** | §5.3/§5.5：三张独立表；有效授权并集；Session 子集 | 项目移除不删 Sandbox；Bot 额外授权保留；Session 超集拒绝 |
| **device/sandbox CLI acceptance** | §5.6 验收故事 1–7 | 命令按序执行，状态与错误码符合表；状态落库可复查 |

**补充验收**（不属于 OpenSpec，但设计板必须成立）：
- 1440/1024/768/390 无横向滚动、无文字重叠、chips 不换行；768 Bots 帧已落板（rail 60 + 面板 300 + 会话 408）。
- 390 所有交互目标 ≥44×44；768 主控件 ≥44，20px chips 仅指针设备并已声明。
- 五态 + 断线在 Bots/Projects/Sessions 都可到达。
- 菜单右键与 `⋯` 同 items；`Shift+F10` 可打开。
- TUI 无图片、状态带文字。

---

## 13. 已知缺口与待验证

| 缺口 | 影响 | 下一步 |
|---|---|---|
| 共享元素能力未证实 | Pin 动画只能用回退 | NSH 0.9 能力勘察：measure/overlay/clone/animateTo；先落 LayoutAnimation 回退 |
| 工作区级实时流未实现 | 重排/新会话提示无数据源 | 数据面：`work` SSE 或等价事件；契约先定 `session.updated/created`、`pin.changed`、`project.changed` |
| `SessionSummary` 无 bot 摘要/chips | 三模式无法渲染 | 服务端投影补 `bot` 摘要、`lastUserMessageAt`、chips；前端不 N+1 |
| Project Logo 上传存储/裁剪未设计 | 上传只能存在于设计板；复合控件本身不依赖图片 | 单独 API/存储设计；限制 MIME/大小；失败回退 |
| per-bot Board grant 未设计 | Board 面板只能「去授权」 | 二阶段单独设计 grant/订阅层 |
| SSH 连接/密钥托管未实现 | 设备管理面只有设计样例与 CLI 语义 | 运行时切片：SSH client、known_hosts、探测与错误映射 |
| Sandbox 策略执行未实现 | 路径/命令白名单只有配置与 CLI 校验 | 运行时在 Bash 执行层接策略；本 change 先冻结模型 |
| 1024 / 768 未做全量视觉帧 | 已补 768 Bots；768 Projects/Sessions 与 1024 全宽仍只有规范表，长文案截断可能过度 | L5 补 1024×768 与 768 Projects/Sessions 帧；必要时 1024 隐藏头衔第二行 |
| 全局搜索 | Bots/Projects 只本地搜，消息只在 Sessions | 若 Owner 要全局，做命令面板，不塞进工作面板 |
| TUI 原型 | 只有规格，无终端截图 | L5 前补 TUI golden |
| 浅色主题 | 锁定深色 | 不在本 change |

---

## 14. 视觉方向简报（给执行方）

- **赛道**：Convention（工具型、日常高频）。不因「三模式」做创新视觉；结构差异已经足够。
- **基调五刻度**：
  - Energy：**quiet**。强调色 <10% 面积；主操作单一白色；项目 Logo 是唯一的局部色。
  - Finish：**polished**。沿用已发布 Keel 深色令牌、1px hairline、6/12 圆角、14px 正文。
  - Density：**balanced-dense**。行 52–68；一屏 8–10 条会话；不牺牲可扫性换密度。
  - Weight：**medium**。标题 500/600；正文 400；深色底不用细体。
  - Seriousness：**serious**。动效只做状态与空间连续性；不做装饰。
- **结构**：章节导航 + 工作面板 + 会话主区；工作面板内部靠「模式切换 + 搜索 + 置顶 + 树/平铺」四段，不铺卡片；05 设备打开设备与 Sandbox 管理。
- **组件来源**：shadcn 官方件经 `web/src/ui/kit/` 收编；行用 `View` + `Text` + `Badge` + `DropdownMenu`/`ContextMenu`；菜单/Sheet/Dialog 不手写仿制；图标 lucide 单色 1.8pt。
- **禁止**：UI 表面渐变、发光、玻璃叠玻璃、彩色图标、紫色 AI 味、卡片套卡片、行内投影、假数据、假 chrome。
- **例外**：Project Logo 复合控件的背景渐变/图案是唯一允许的渐变；它只存在于 40–64px Logo 内部，不扩散到行/面板。
- **记忆点**：置顶区是唯一「跨模式常驻」的层；项目 Logo + 三级缩进让 Projects 一眼不同于 Bots/Sessions；chips 是会话与项目的唯一横向连接；Sandbox 树用设备 → 父子地址表达正交关系。

---

## 15. 自检清单

- [ ] 三模式是否读同一批 Session，文本/计数一致？
- [ ] Bots L1 是否只按 Owner 发言排序，Bot 回复不跳？
- [ ] Projects L2 是否按 `create_time` 选最新，L3 是否按 `updated_at`？
- [ ] 每条 Session 行是否有标题、预览、时间、chips、状态（有则显示）？
- [ ] chips 是否永不换行，1440/1024/768/390 分别 2/1/1/1 + `+N`？
- [ ] 置顶是否三模式出现；Sessions 排除；Bots/Projects 原位保留；空态与搜索规则是否成立？
- [ ] Pin 是否账号级 + 拖拽/键盘排序；409 是否刷新而不覆盖？
- [ ] Device/Sandbox 是否一个 Sandbox 只属于一个设备、设备本身是根 Sandbox、非根父链无环并到达设备根、根父地址为空、不含密钥？
- [ ] Project/Bot/Session 的 Sandbox 关联是否三张独立表；Session 是否只取有效授权子集？
- [ ] CLI 是否跑通 §5.6 的 7 个验收故事与稳定错误码？
- [ ] 共享会话是否只出现在 Sessions，Bots/Projects 是否无过滤条？
- [ ] 每一级菜单是否独立；右键/`⋯`/`Shift+F10` 是否同一套？
- [ ] 删除会话/删除项目/移出成员是否有确认；归档/移除会话是否有 undo？
- [ ] Project 创建是否 1 屏完成；复合 Logo/成员/Sandbox 是否都有空态与错误？
- [ ] Board 面板是否明确「不是行」「需要 per-bot grant」「归档项目不影响 Board」？
- [ ] 五态 + 断线是否每个列表都有；部分失败是否只坏一块？
- [ ] 390 是否所有触控 ≥44；是否无横向滚动；项目是否 drill-in？
- [ ] TUI 是否无图片、状态带文字、时间不截断？
- [ ] 文案是否人话、无内部 id、无 AI 味、无假指标？
- [ ] 是否未改 `web/` 与 `internal/`？

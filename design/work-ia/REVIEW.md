# 设计评审包：Keel 工作 IA（Bots / Projects / Sessions / Device + Sandbox）

> change：`keel-work-ia` · issue #195 · 2026-12-12
> 设计正文：`design/work-ia/DESIGN.md`
> 设计板：`design/work-ia/index.html`（单文件、无外部资源、无网络）
> 截图：`design/work-ia/shots/`（2x；每张底部有「设计样例 · 非生产数据」板记）
> 状态：**Owner 六项决策已答复；Sandbox 正交模型已重做；终审 P1/P2 已修正，设计包自检通过，待独立复审**

---

## 0. 结论与记分卡

| 维度 | 分数 | 依据 |
|---|---|---|
| Product coherence | **9 / 10** | 三模式是同一批 Session 的投影；Bot 真源在「员工」、Board 真源在 keel-board、Device/Sandbox 正交于 Project/Bot/Session；Project 只做授权组/channel 前缀映射。 |
| Journey continuity | **8.5 / 10** | 模式切换保留主区会话；chip 跳转有清搜索 → 展开 → 滚动 → 高亮 → 焦点 → 返回；390 项目 drill-in 保留列表状态。扣分项：共享元素与工作区实时流仍是待能力/数据面。 |
| IA integrity | **9.5 / 10** | 「一个概念一个真源」在三种投影 + Device/Sandbox 里成立；Pin 账号级 + 拖拽；Project/Bot/Session 的 Sandbox 关联是三张独立表，不做派生；共享会话只进 Sessions。 |
| Interaction clarity | **9 / 10** | 每一级独立菜单；右键/`⋯`/`Shift+F10` 同 items；破坏性动作进确认，可逆动作优先 undo；删除会话的 4 秒撤销在对话框里明写。创建/设置/设备/Sandbox/Pin 拖拽/复合 Logo 都可复现；权限态可返回。扣分项：「关联到项目」「共享…」「导出」沿用现有流程，只给入口与文案。 |
| State visibility | **8.5 / 10** | 列表五态与断线/重连/重连失败；部分失败只坏一块。Device/Sandbox 五态矩阵是 DESIGN §5.5 的验收规格；设计板演示成功/格式预检，不声称真实 SSH 探测或逐态截图。 |
| Visual quality | **8.5 / 10** | 深色令牌、hairline、20/48/60/68 的行节奏、单一白色主操作；Project Logo 是唯一局部色。扣分项：会话主区样例偏空；移动端与项目树是滚动容器；Projects L3 长标题允许 5px 省略。 |
| **VERDICT** | **SHIP（设计包，修订模型）** | 无核心维度 < 7；IA/Journey 无结构性失败。独立复审仍由评审方执行，本表不自称替代复审。 |
| **发布会截图测试** | **能** | Bots/Sessions/768 帧达到发布会截图水准；创建/设置/设备/Sandbox 是内部工具流程，不作为发布会主视觉。 |

**一句话**：这不是「加三个 tab」，而是把「工作」做成同一批会话的三种收纳方式，并把 Project、Pin、Device/Sandbox、Board 四个容易打架的概念各自钉回真源。

---

## 0.1 Owner 已确认的六项决策

| # | 决策 | 确认结论 | 设计落地 |
|---|---|---|---|
| 1 | Bots 排序 | Owner 最近一次主动消息（`last_user_message_at`） | 列表头「按你最近发言」；Bot 回复不改变 L1；无变体 |
| 2 | Project ↔ Bot | 显式成员；零会话成员允许 | 成员段 + 零会话「还没有会话」；移除成员保留会话；不从会话派生 |
| 3 | Sandbox | 正交于 Project/Bot/Session；设备本身是根 Sandbox；一个 Sandbox 只属于一个设备；纯配置（父地址/所有者/白名单，不含密钥）；Project 是授权组，Bot 可额外，Session 只选 Bash 可用集合；CLI 先验收 | 设备/Sandbox 管理 Sheet；项目 Sandbox tab；Bot/Session 关联面板；CLI 验收故事见 DESIGN §5.6 |
| 4 | Pin | 账号级 + 拖拽排序；键盘可操作；冲突处理 | `sort_key` + `sort_version`；Space/↑↓/Enter/Esc；409 刷新并 toast |
| 5 | Logo | 通用复合控件：文字/emoji 自动换行、字号、背景图案、可调渐变/颜色 | `logoPick` 五组控件；项目行/chip/预览同步；NSH 渐变 + 图案 + 文本 |
| 6 | 过滤 | 分类取代过滤；共享会话只进 Sessions | Bots/Projects 排除 `shared`；Sessions 标「共享」；过滤条删除 |

**Sandbox 正交模型（Owner 更正）**：Device 保存独立的 SSH 连接地址，本身是该设备的根 Sandbox（`parent_address = null`）；非根 Sandbox 有 `device_id`、指向同设备父级的 `parent_address`、所有者 Bot、路径/命令白名单，不含密钥；Project/Bot/Session 的 `*_sandboxes` 关联表彼此独立，Project 只是授权组；直接授权写 `bot_sandboxes`。CLI 是数据模型的可执行证明。

---

## 0.2 本轮修订范围

- `DESIGN.md`：重写 §2/§3/§5/§11/§12/§13/§15；新增 Device/Sandbox 管理面、CLI 流程与验收故事；删除文件夹/挂载语义与过滤条。
- `index.html`：设备/Sandbox 管理 Sheet、项目 Sandbox tab、Bot/Session 关联面板、Pin 拖拽/键盘/409、复合 Logo、共享只进 Sessions；URL 支持 `?overlay=devices|sandboxes|project-sandboxes|bot-sandboxes|session-sandboxes` 与 hash 别名。
- `openspec/changes/keel-work-ia/`：proposal/tasks/`work-navigation` spec 更新；新增 `device-sandbox` spec 与 CLI 验收 scenario。
- `verify.mjs`：193 条设计板断言；`--shots` 重录 35 张图并执行 329 条检查（不读取图片内容）。
- `REVIEW.md`：本文。

---

## 1. 怎么看

1. 直接用浏览器打开 `design/work-ia/index.html`；无构建、无网络、无外部字体/图片。
2. 顶部导航：`01 1440`、`02 768`、`03 390`、`04 菜单`、`05 五态`、`06 动效`、`07 决策`、`08 设备与 Sandbox`、`09 规范`。
3. 1440 舞台控制条：
   - **Mode**：Bots / Projects / Sessions；
   - **State**：成功 / 加载 / 空 / 错误 / 权限 / 断线；
   - **Overlay**：无 / 新建项目 / 设备 / Sandbox / 项目 Sandbox / Project Board；
   - **Sheet state**：正常 / 空名称 / 上传错误 / Sandbox 错误 / 提交中 / 提交失败；
   - **Pin motion**：回退 / 共享元素（仅形态）；
   - **Demo**：实时重排 / Bot 回复 / 置顶下一条 / 取消一条置顶 / 模拟置顶冲突 / 重置。
4. 板面内可直接操作：模式 tab、展开 Bot/项目、`⋯`、右键、Project chip、置顶拖拽/键盘、设备/Sandbox 管理、项目/Bot/Session 的 Sandbox 面板、复合 Logo。
5. 深链：`?overlay=devices`、`?overlay=sandboxes`、`?overlay=project-sandboxes&project=prj-release`、`?overlay=bot-sandboxes&bot=bot-release`、`?overlay=session-sandboxes&session_panel=s2`；hash 别名 `#devices`、`#sandboxes`、`#project-sandboxes`、`#bot-sandboxes`、`#session-sandboxes`。切换设备/Sandbox tab 会同步 URL。
6. 768 帧为 768 × 1024 平板带，覆盖 Bots；390 帧为 390 × 844，包含项目详情、创建 Sheet、会话菜单。

---

## 2. 设计主张

1. **同一批 Session，三种投影。** 任一 Session 在 Bots / Projects / Sessions 的标题、预览、时间一致；切换模式不重复读、不复制。
2. **Bots 只回答「我和谁在干活」。** 一级 Bot 按 Owner 最近发言排序；Bot 回复不跳；只显示有可见会话的 Bot；共享会话不进入 Bots。
3. **Projects 只回答「这件事归在哪个目标下」。** Project → 成员 Bot → 最新（按 `create_time`）+ 查看其余；Project 拥有成员、Sandbox 授权组、复合 Logo、channel 前缀映射，不拥有 Sandbox/Board/Bot/Session。
4. **Device/Sandbox 是正交基础设施。** 设备本身是根 Sandbox；Sandbox 纯配置、只属于一个设备、非根父链到达设备根、根父地址为空、所有者与路径/命令策略；Project/Bot/Session 独立关联；Session 只选 Bash 可用集合。
5. **Pin 是账号级快捷层 + 拖拽排序。** 三模式顶部都在；Bots/Projects 原位保留且不显示共享会话 Pin，Sessions 从普通列表移除并承载共享 Pin；拖拽/键盘/Esc 回退/409 都有设计。
6. **Sessions 是唯一平铺检索面。** 共享会话只在这里出现；消息全文检索只在这里出现。
7. **Board 与 Project 正交。** Board 是 keel-board 的 channel 路径；Project 只记录前缀；分发给 Bot 需要 per-bot grant。
8. **复合 Logo 是唯一允许的渐变。** 只在 40–64px Logo 内部，不扩散到行/面板。

---

## 3. 验收映射（OpenSpec scenarios）

| Scenario | 设计如何满足 | 可验证点 |
|---|---|---|
| switch modes without data divergence | 三模式读同一投影；标题/预览/时间不按模式重算 | 同一 session 在三个模式文本一致；切换不新增读取 |
| shared sessions only in Sessions | Bots/Projects 排除 `shared`；Sessions 标「共享」 | Bots 无 s9；Sessions 有 s9 + 共享 Badge |
| bot list does not jump on bot replies | Bots L1 `last_user_message_at`；Bot 回复只更新 L2 | 推送 bot message，L1 顺序不变 |
| project chip navigates | 清搜索 → 展开 → 滚动 → 高亮 → 焦点 → 返回 | chip 跳转与 Back 可复现 |
| latest session chosen by creation time | Projects L2 按 `create_time` 最大；L3 按 `updated_at` | 交叉数据下 L2 选对 |
| zero-session member allowed | 显式成员 + 空行「还没有会话」 | kb 的「文档校对」行 |
| pin moves row only in Sessions | 三模式置顶区；Sessions 排除普通行；Bots/Projects 过滤共享 Pin | pin 后 Sessions 普通列表不含；Bots/Projects 两处都在；共享 Pin 只在 Sessions |
| pin drag/keyboard/409 | `sort_key` + `sort_version`；grip + Space/↑↓/Enter；409 刷新 | 拖拽/键盘顺序变化；模拟冲突刷新 |
| composite logo | 文字/字号/图案/渐变/形状；项目行/chip 同步 | 修改后保存，行与 chip 更新 |
| project sandbox grant independent | `project_sandboxes` 只授权；不写 Bot/Session 表 | 移除项目关联后 Bot 额外授权保留 |
| sandbox one device / acyclic / root device | `device_id` 单值；非根父链环检测并到达设备根；根父地址为空 | CLI 错误码：device_mismatch / parent_cycle / parent_not_device |
| device/sandbox CLI acceptance | DESIGN §5.6 七步故事 | 命令按序执行，状态与错误码符合表 |
| board survives project archive | Board 不在项目实体里；归档只影响项目行 | 归档后 Board 仍按 channel 打开 |
| reorder on push | LayoutAnimation 180ms；按 id 合并 | 顺序变化且有动画，不整表重建 |

**补充验收（设计板）**
- `verify.mjs`：193/193；1440 app 1440×900（rail 208 / work 360 / chat 872）；768 768×1024（60/300/408）；390 390×844；无横向溢出；all six 390 `.m-app` frames 的可见交互目标 ≥44×44；0 console error。
- 设备/Sandbox：设备 3 → 添加后 4 → 移除后 3；根 Sandbox 地址为 `device://…` 且与 SSH 地址分离；Sandbox 7 → 创建后 8；重名返回 `sandbox_exists`；直接授权写 `bot_sandboxes` 并出现在 Bot/Session 面板；项目关联添加/移除；Session 显式集合。
- Pin：键盘与拖拽顺序变化；Esc 恢复拿起前顺序；冲突 demo 刷新顺序并 toast；共享 Pin 不进入 Bots/Projects。
- 共享：Bots 无 s9、Sessions 有 s9；无过滤条；零会话 Bot 可搜索并在 Bots 底部提示「还有 N 个 Bot 没有会话」。

---

## 4. 截图与几何验证

### 4.1 截图清单（35 张，全部 2x）

| 文件 | 内容 | 最终像素 |
|---|---|---|
| `shots/1440-bots.png` | Bots 成功态；无过滤条；s9 不在 Bots | 2880 × 1866 |
| `shots/1440-projects-tree.png` | Projects 树；复合 Logo | 2880 × 1866 |
| `shots/1440-projects-create.png` | 新建项目 Sheet；复合 Logo + Sandbox 授权组 | 2880 × 1866 |
| `shots/1440-create-empty-name.png` | 空名称错误 | 2880 × 1866 |
| `shots/1440-create-upload-error.png` | 上传错误 + 复合回退 | 2880 × 1866 |
| `shots/1440-create-sandbox-error.png` | Sandbox 不可用错误 | 2880 × 1866 |
| `shots/1440-create-loading.png` | 提交中；取消可用 | 2880 × 1866 |
| `shots/1440-create-failure.png` | 提交失败 + 重试 | 2880 × 1866 |
| `shots/1440-project-settings.png` | 项目设置 · 基本（发布质检）；复合 Logo | 2880 × 1866 |
| `shots/1440-project-settings-readonly.png` | 无 `project.manage` 只读态 | 2880 × 1866 |
| `shots/1440-project-sandboxes.png` | 项目设置 · Sandbox 授权组 | 2880 × 1866 |
| `shots/1440-project-boards.png` | Project Board（发布质检） | 2880 × 1866 |
| `shots/1440-sessions-pin.png` | Sessions；Pin grip + 共享会话 | 2880 × 1866 |
| `shots/1440-project-jump-release.png` | chip 跳转 Release + 行高亮 | 2880 × 1866 |
| `shots/1440-chip-more.png` | `+N` chip 展开 | 2880 × 1866 |
| `shots/1440-live-empty.png` | Sessions 空态 | 2880 × 1866 |
| `shots/1440-live-loading.png` | Sessions 加载 | 2880 × 1866 |
| `shots/1440-live-error.png` | Sessions 错误 + 重试 | 2880 × 1866 |
| `shots/1440-live-permission.png` | 权限态；无内容泄露 | 2880 × 1866 |
| `shots/1440-bot-reply.png` | Bot 回复不改变 L1 顺序 | 2880 × 1866 |
| `shots/1440-devices.png` | 设备管理；当前设备/OwnerBot 说明 | 2880 × 1866 |
| `shots/1440-sandboxes.png` | Sandbox 树；设备/父地址/策略 | 2880 × 1866 |
| `shots/1440-bot-sandboxes.png` | Bot 的项目授权 + 额外授权 | 2880 × 1866 |
| `shots/1440-session-sandboxes.png` | Session 的 Bash Sandbox 子集 | 2880 × 1866 |
| `shots/768-bots.png` | 768 平板带 Bots；无过滤条 | 1536 × 2114 |
| `shots/390-bots.png` | 390 Bots；Pin 折叠 | 780 × 1754 |
| `shots/390-projects.png` | 390 Projects 列表；复合 Logo | 780 × 1754 |
| `shots/390-sessions.png` | 390 Sessions；共享行 | 780 × 1754 |
| `shots/390-project-detail.png` | 390 项目详情；Sandbox 段 | 780 × 1754 |
| `shots/390-project-create.png` | 390 新建项目；静态帧 | 780 × 1806 |
| `shots/390-session-menu.png` | 390 会话菜单；Bash Sandbox | 780 × 1806 |
| `shots/1440-menus.png` | 五级菜单 + 三确认（section capture） | 2880 × 1848 |
| `shots/1440-states.png` | 五态 + 断线（section capture） | 2880 × 1852 |
| `shots/1440-motion.png` | 置顶故事板 + 动效令牌（上一轮） | 2880 × 1644 |
| `shots/1440-decisions.png` | 六项已确认决策（section capture） | 2880 × 2094 |

### 4.2 几何/触控/控制台

| 检查 | 结果 |
|---|---|
| 1440 舞台 | `1440 × 900`；rail 208；work 360；chat 872；无水平溢出 |
| 768 帧 | `768 × 1024`；rail 60 + work 300 + chat 408；无水平溢出 |
| 390 帧 | `390 × 844`；无水平溢出 |
| 390 触控 | 六个 `.m-app` 帧的可见 `button/input/select/[role=button]/[role=radio]/[role=tab]` 均 ≥44×44（自动审计） |
| 控制台 | 0 page error / console error |
| 外部资源 | 0 `<link>` / `<img>` / `http(s)` / fetch / @font-face；系统字体 + 内联 SVG sprite |
| 截图板记 | 每张底部有「设计样例 · 非生产数据」；2x |

**说明**：`1440-menus/states/decisions` 是 section 截图，尺寸与 app 帧不同；`1440-motion` 沿用上一轮（本轮未改其内容）。Projects 树在 1440 需要纵向滚动才能看到第三个项目；Bots/Sessions 一屏完整。`verify.mjs` 审计 193/193；带 `--shots` 的完整运行 329/329。

---

## 5. 已知缺口与待验证

| 缺口 | 影响 | 下一步 |
|---|---|---|
| 共享元素能力未证实 | Pin 动画只能用 LayoutAnimation + fade 回退 | NSH 0.9 能力勘察；先落回退 e2e |
| 工作区级实时流未实现 | 重排/新会话提示无数据源 | 数据面：`work` SSE 或等价事件 |
| `SessionSummary` 无 bot 摘要/chips | 三模式无法渲染 | 服务端投影补 bot 摘要、`lastUserMessageAt`、chips |
| SSH client/密钥托管未实现 | 设备管理只有设计样例 + CLI 语义 | 运行时切片：SSH、known_hosts、探测错误映射 |
| Sandbox 策略执行未实现 | 路径/命令白名单只有配置与 CLI 校验 | Bash 执行层接策略；本 change 先冻结模型 |
| per-bot Board grant 未设计 | Board 面板显示「授权状态未接入」，只保留入口 | 二阶段单独设计 grant/订阅层 |
| Logo 上传存储/裁剪未设计 | 上传只能存在于设计板；复合控件不依赖图片 | 单独 API/存储设计 |
| 1024/768 全量视觉帧 | 768 Bots 有帧；768 Projects/Sessions 与 1024 全宽只有规范 | L5 补帧 |
| Device/Sandbox 五态逐态截图 | 五态矩阵是 §5.5 规格；板上演示成功/格式预检与列表五态帧 | 若要逐态评审，补真实探测失败/权限/加载截图 |
| TUI 原型 | 只有规格，无终端 golden | L5 前补 |
| 浅色主题 | 锁定深色 | 不在本 change |

---

## 6. 自检清单

- [x] 三模式读同一批 Session；标题/预览/时间/计数一致。
- [x] Bots L1 按 Owner 最近发言；Bot 回复不跳。
- [x] Projects L2 按 `create_time` 选最新；L3 按 `updated_at`。
- [x] 共享会话只出现在 Sessions；Bots/Projects 无过滤条、无共享行；共享 Pin 只在 Sessions。
- [x] Pin 三模式出现；Sessions 排除普通行；拖拽/键盘/409 可复现。
- [x] Device/Sandbox：一个 Sandbox 只属于一个设备、设备本身是根 Sandbox、非根父链无环并到达设备根、根父地址为空、无密钥；三张关联表独立；设备移除级联根 Sandbox。
- [x] Session Sandbox 只选 Bot 有效授权子集；项目移除不删 Sandbox/Bot 额外授权。
- [x] 项目设置从 发布质检/知识库整理 打开时标题/字段/Logo/Sandbox 指向目标项目；保存只更新目标。
- [x] 复合 Logo 五组控件可操作；保存后项目行/chip 同步。
- [x] 创建项目持久化所选 Sandbox 组与访问；零成员可创建；从 Session 入口创建后会话加入新项目；新项目首次插入顶部，随后按最近活动排序。
- [x] 会话关联项目前 Bot 必须是成员：已有项目先确认加入成员；从会话创建预加成员并阻止移除。
- [x] 新项目 Board 为空时显示空态，不渲染 undefined channel 子路径。
- [x] 设备添加做地址格式/重复预检（validation-only，`device_probe_failed` / `device_exists`）；真实 SSH 连通/认证探测失败仍是运行时切片；设备移除有级联确认。
- [x] 每一级菜单独立；右键/`⋯`/`Shift+F10` 同 items；Sandbox 入口在对应对象。
- [x] 创建/设置/设备添加/Pin 拖拽有错误、重试或成功态；Device/Sandbox 五态矩阵按 DESIGN §5.5 规格验收，不声称逐态截图。
- [x] 六个 390 帧触控 0 个 <44；无水平溢出；项目 drill-in。
- [x] 768 主控件 44；列宽 60/300/408。
- [x] 文案人话、无内部 id、无 AI 味、无假指标。
- [x] 未改 `web/` 与 `internal/`；本 PR 只有 `design/work-ia/` 与 `openspec/changes/keel-work-ia/`。

---

## 7. 改动范围与证明

- `design/work-ia/`：`DESIGN.md`、`index.html`、`index.html.artifact.json`、`REVIEW.md`、`verify.mjs`、`shots/*.png`（35 张）。
- `openspec/changes/keel-work-ia/`：`proposal.md`、`tasks.md`、`specs/work-navigation/spec.md`、`specs/device-sandbox/spec.md`。
- 未改 `web/`、`internal/`；未提交生产代码或密钥。
- 设计板无外部资源、无网络请求；图标内联 lucide，字体系统字体。
- 复核：`PLAYWRIGHT_MODULE=<playwright> CHROMIUM_PATH=<chrome-headless-shell> node design/work-ia/verify.mjs --shots`。

---

## 8. 后续实现切片

1. A：三模式导航 + SessionSummary 投影 + 共享只进 Sessions + 实时重排。
2. B：Project/成员/ProjectSession + 复合 Logo + 项目 Sandbox 授权组。
3. C：Device/Sandbox 数据 + CLI + 运行时 SSH/策略。
4. D：Pin 拖拽/键盘/409 + 复合 Logo 落地。
5. E：Board channel 映射与 per-bot grant（二阶段）。

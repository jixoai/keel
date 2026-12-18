# Tasks: keel-ui-overhaul-slice4（人与组织 + Slice 3 P2）

## 1. 方向与契约
- [x] 1.1 读 `design/UI-V3.md` §0.4/§2 Slice 4–5、Slice 3 证据 README 的 P2 清单与
  #228 合并回执，确认本批范围。
- [x] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict`
  通过；不改不归档 slice3/v2。
- [x] 1.3 在 #228 记录本批范围、后端/证据需求与需主线程的 alpha/复核支持。

## 2. Records
- [x] 2.1 全量双语：标题/描述/事实、范围与类型/结果筛选、搜索、表头、事件类型与结果词、
  五态、详情事实/动作、CSV 表头、a11y；中文保持既有字面。
- [x] 2.2 表格去噪：三列（时间 · 事件 · 结果）；事件主行 + 操作者 → 对象次行；
  超级管理员标记并入次行；时间单行；事件不被截成半句。
- [x] 2.3 详情层级：标题/徽标、事实、拒绝原因、相关动作四段；动作保留既有 testID。
- [x] 2.4 390 卡片：事件主行、时间 · 操作者 · 对象次行、结果右上；触控 ≥44px。
- [x] 2.5 五态（loading/empty/error/permission/unavailable）同一标题+说明+动作结构，
  保留既有 testID。

## 3. Identity（账号 / 权限组 / 记录）
- [x] 3.1 账号表去掉重复「类型」列，类型并入账号副行；英文标题用 `Accounts`。
- [x] 3.2 权限组表统一类型徽标；英文成员数复数正确；列宽不再挤压名称。
- [x] 3.3 账号/权限组详情与 390 卡片：标题、事实、动作层级稳定；五态与 44px 不回归。
- [x] 3.4 英文用例覆盖账号/组列表与详情的标题、列名、空/错/权限态，无中文硬编码。

## 4. Bots / Teams P2
- [x] 4.1 Bots 合并 Model kind 与 Default model 为一列；kind 仅在非 text 时出现，
  provider 为次行；表头不折行。
- [x] 4.2 Teams 使命列加宽、成员列收窄，1280 不再只剩 12 字；英文列头不折行。
- [x] 4.3 错误态不显示 0 计数徽标；空态只保留一个 Add（头部创建动作让位空态主动作）。
- [x] 4.4 390 卡片与详情不回归；相关 TUI/web 用例更新。

## 5. Board 1280
- [x] 5.1 工具层收敛：主状态 tabs 一行；子状态 chips 与 Filters(n) 一行；五个筛选与
  通道管理收进同一个渐进披露；活动筛选 chips 保留。
- [x] 5.2 390 保持 Filters 按钮 + BottomSheet 方向；触控 ≥44px。
- [x] 5.3 行内 `No dependencies` 噪声清理：无依赖时不渲染该词。
- [x] 5.4 #473：评估 390 长会话顶表头；真修产品并恢复严格断言，或如实记录不做。

## 6. 设置与审批 P2
- [x] 6.1 单 section 组不渲染重复 section tab（390 Model access 不再三连）。
- [x] 6.2 价格/计费单位不再孤立断行（`per 1M tokens`、`·（unit）` 整体）。
- [x] 6.3 密钥 loading 改同形骨架（非 spinner）；密钥行两行布局，Delete 不折行；
  storage-disabled 场景如实命名。
- [x] 6.4 审批已答回执：缺审批事实时只说明不可撤销，不重复「已记录」。

## 7. 测试与证据
- [x] 7.1 更新/新增 TUI/web 测试：Records 双语与结构、Identity 列与英文、Bots/Teams
  P2、Board 工具层与无依赖、设置模型/密钥、审批回执。
- [x] 7.2 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints、`git diff --check`。
- [x] 7.3 打包 before/after，脚本生成 1280/390 × light/dark × zh/en、五态、per-file audit、
  HTML 报告；UNCOVERED=0、console/overflow 0；light/dark 亮度断言。
- [x] 7.4 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；在 #228 写
  证据/取舍/未覆盖项。

## 8. 结果记录（2026-12-18）

- 代码：Records 全量双语（标题/筛选/表头/事件与结果词/五态/详情/CSV/a11y），表格收敛为
  时间 · 事件（主行 + 操作者 → 对象次行）· 结果，详情分「事实 → 拒绝原因 → 相关动作」，
  390 卡片带计数页脚；Identity 账号表删重复类型列并在副行显示 kind、标题改 Accounts、
  组员复数、SectionLabel 在 390 换行；Bots 合并 Model kind 与 Default model、Teams 使命列
  加宽、错误态无 0 计数、空态单一 Add；Board 1280 状态行 + Filters 渐进披露、无依赖噪声
  清理；设置 390 单 section 不重复、价格单位整体、密钥骨架/两行（引用串留在次行）/场景命名；审批回执去重。
- 测试（本地实跑）：`web nsh check` 0；`web/kit nsh check` 0；kit 48/48；kit lints
  （ui-alignment / kit-size / kit-icon / kit-imports 含 self-test）clean；
  `git diff --check` clean；`openspec validate keel-ui-overhaul-slice4 --strict` valid。
- 套件：books 36/36、bots-teams 34/34、books English i18n 12/12、table-geometry 3/3、
  board TUI 45/45、board web 14/14、settings-models TUI 30/30、settings-secrets 5/5、
  settings-ia 9/9、approval receipt 2/2、approval prompt 15/15、approval batch 6/6、
  conversation TUI 18/18、conversation web 1280 3/3 + failure banner 1/1、App TUI 28/28。
- A/B/C + vision 复核修正：Board 的 Filters 入口提到 StateTabs 行级，五个主 tab 都可见并能
  打开同一个 Sheet（1280/390 各有逐 tab 用例）；Sheet 内选中的筛选在关闭后保留
  （NSH overlay 关闭会 pop 它打开期间写入的地址，close 后恢复 query，1280/390 用例）；Records 1280 补整行选中态（默认第一条 +
  同名第二行切换，390 卡片原有选中态不变）；Records 403 改为整页权限门禁；
  390 账号卡「最近活动」独立成行；390 模型窄版把价格与单位放进同一句。证据新增
  Filters 打开/计数态与 Records 选中态截图。
- P2 未修登记：390 页头主操作孤立成行；表格加载骨架文本条不足；Board「频道与视图」
  折叠行与错误态 Live 文案；Teams Mission 仍两行截断且无 tooltip；英文错误态仍可能
  带出后端中文句子；五态证据仍是 harness 壳层而非真实 App 壳；Records 1280 只有事件格
  可点。以上不影响本批 P0/P1 结论，留给后续 change。
- 证据：`evidence/20261218-slice4/` 547/547 checks、316 shots（307 unique by sha256）、
  UNCOVERED=0、console 0/0、overflow 0；base `d94a2748`、codeCommit `82dd13d4`（capture source）、
  `captureStartedAt`/`generatedAt`、`sourceDirtyAtCapture=[]`；成功面 1280/390 ×
  light/dark × zh/en before/after，五态 after-only 4 变体矩阵；light/dark luma 与配对
  断言通过；9 组 before/after 同图均为整页未变的 390 卡片/组成功面（状态保留，不是差异）。
- 已知基线失败（非本 change 引入）：`settings-models.web.test.tsx` 的「390 诊断触发器」
  在 base `d94a2748` 同样失败（`scrollIntoView` 未命中，返回 null）；本批未改该滚动逻辑。
- #473：未修，沿用 Slice 3 的已知基线缺陷说明；该浏览器用例继续排除在 CI 门之外。
- 未覆盖：五态为 after-only（before 状态 harness 不带新 testID）；真实后端/DB、原生窗口、
  真机触控与 #466 的 `web/src/ui/kit/**` 预览 lane 不在本批。

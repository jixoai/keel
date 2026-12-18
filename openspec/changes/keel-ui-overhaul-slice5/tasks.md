# Tasks: keel-ui-overhaul-slice5（跨宿主收口 + 剩余 P2）

## 1. 方向与契约
- [x] 1.1 读 `design/UI-V3.md` §2 Slice 5/6、Slice 4 tasks 结果记录与 #228 合并回执，
  确认本批范围：TUI、键盘/焦点/减弱动态、Slice 3/4 剩余 P2。
- [x] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict` 通过；
  不归档 slice2/3/4，不改设置首页与 `web/src/ui/kit/**`。
- [x] 1.3 在 #228 记录本批范围、终端证据口径、out-of-scope 与需主线程支持。

## 2. 键盘 / 焦点 / 减弱动态
- [x] 2.1 Board Filters 的 Escape 与 queue/page 的关闭统一走 `requestFilterSheetClose`：
  关闭后仍保留已选筛选；补 1280/390 用例（按 `/` 打开、选归档、Escape、断言计数与 chip）。
- [x] 2.2 焦点环由 kit 的 `focusStyle` 与既有组件测试覆盖；Board/Records 的可点目标均带
  focusStyle。**Tab 顺序未新增单测**（NSH 测试 API 不暴露当前焦点），本项按现状登记。
- [x] 2.3 `prefers-reduced-motion`：`work-navigation` 列表动画在 reduced 下为 0；
  App 内固定时长过渡收敛到 0/即时。**单测 pin 纯函数，未新增 App 级动画集成断言**；
  现有 kit motion 用例覆盖组件层。
- [x] 2.4 每个新断言先记录未修复代码的失败输出，再在修复后通过。

## 3. TUI 可读性（对话 / Board / Records / 审批）
- [x] 3.1 Board 队列：终端下选中行有显式前缀标记（不依赖背景色）；标题与元信息保持
  一层主行 + 一层次行；长标题截断不半词；工具条下增加终端快捷键提示。
- [x] 3.2 Records：终端下选中行有显式前缀标记；事件主行 + 操作者→对象次行；时间单行；
  键盘提示（Tab 进入列表、j/k 移动、Enter 打开）只在终端显示。
- [x] 3.3 审批选项：终端下当前键盘游标有显式标记（`›`），选项标签与说明分行；
  保留既有 `↑↓ 选择 · Enter 确认`，并在未确认时不显示误导提示。
- [x] 3.4 对话：终端消息层级保持角色/状态/正文三层，长代码块与工具行不挤压正文；
  选中/焦点提示与既有 `Page Up/Down…` 一致。
- [x] 3.5 新增 `slice5-tui.evidence.test.tsx`：真实 `App.tsx` fixture 打开对话/Board/
  Records/审批，截图（cell dump）并生成可读文本 + 原始 JSON；断言选中标记、提示行、
  主/次行不重叠、无横向溢出。

## 4. Slice 3/4 剩余 P2
- [x] 4.1 390 页头主操作独占一行（`SheetHead` 手机 actions 宽度 100%、右对齐、不挤压标题）。
- [x] 4.2 表格 loading 骨架与真实表头/行同形：表头条 + 每行列条 + 行高一致；
  Records/Identity/Bots/Teams 复用；补结构断言。
- [x] 4.3 Board：删除「频道与视图」折叠行，频道切换与管理并入 Filters；错误态不再显示
  绿色 Live（零行 + 读失败 → 未连接/断开），错误态文案与徽标一致；更新 TUI/web 用例。
- [x] 4.4 Teams 使命列 2 行 + 完整 mission tooltip（表格/卡片/详情摘要）；英文不折行标题。
- [x] 4.5 英文错误态不回显后端中文：`errorMessageOf` 与 Board failure 明细在 `en` 下剥离
  CJK；补英文 500/403 用例。
- [x] 4.6 五态真实 App 壳：开发 fixture 增加 `recordsState`（loading/error/forbidden/
  unavailable/empty），证据通过真实 App 系统栏 + 一级导航 + 内容区拍摄；不再用 harness 裸屏。
- [x] 4.7 Records 1280 时间/结果格也可点开详情；390 详情 sheet 提高高度、Related 动作可达。
- [x] 4.8 筛选摘要只保留工具栏一处（`Filters · 1` / `筛选 · 1`），删除重复徽标；
  不新增单复数 key，基线 `1 filters` 随重复件消失。

## 5. 测试与证据
- [x] 5.1 更新/新增 TUI/web 测试：Board Escape/频道/错误 Live、焦点与 Tab、reduced motion、
  TUI 标记与提示、Records 行点击/详情、Teams tooltip、英文错误、筛选计数去重。
- [x] 5.2 `cd web && nsh check`、`cd web/kit && nsh check && nsh test`、kit lints、
  `git diff --check`；相关 `nsh test --target tui` 与 `--target web`。
- [x] 5.3 打包 before/after：1280/390 × dark/light × zh/en；五态真实 App 壳；
  TUI cell dump（文本 + JSON）；per-file audit；UNCOVERED=0；console/overflow 0；
  light/dark 亮度断言；报告写入 `codeCommit` / `baseCommit` / `sourceDirtyAtCapture`。
- [x] 5.4 断言可失败：在未修复提交上运行新用例并记录失败输出（至少 Board Escape、
  Live 错误态、英文中文兜底、TUI 选中标记）。
- [x] 5.5 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；#228 写证据/取舍/
  未覆盖；回收所有本地常驻进程。

## 6. 结果记录（2026-12-18）

- 代码：Board Filters 的所有关闭路径收口到 `requestFilterSheetClose`（Escape 不再绕过
  query 恢复）；删除「频道与视图」二级折叠行，频道切换/管理进入唯一 Filters sheet；
  空白读取失败的 Live 徽标改中性「未连接」；筛选摘要只留一处、不再出现 `1 filters`；390 页头
  主操作独占一行；表格骨架增加表头条且至少 5 行；Teams 使命 2 行 + tooltip/完整
  accessibility；英文错误剥离后端中文；Records 时间/事件/结果三格都可点、390 详情
  提高到 72% 且 Related 可达；TUI 为 Board/Records/审批加显式选中字形与快捷键提示，
  对话/审批沿用既有提示；`prefers-reduced-motion` 下会话列表动画归零、流式光标与
  hover 过渡停止。
- 测试（本地实跑）：`web nsh check` 0；`web/kit nsh check` 0；kit 48/48；
  kit lints（ui-alignment / kit-size / kit-icon / kit-imports）clean；`git diff --check`
  clean；`openspec validate --strict` valid；books 37/37、bots-teams 34/34、i18n 13/13、
  board TUI 43/43、board i18n 5/5、board web 14/14、conversation TUI 18/18、
  conversation web 3/3 + 1/1、approval prompt 15/15、App 28/28、table-geometry 3/3、
  settings-secrets 5/5、http.error 3/3、work-navigation 8/8、filter-close 2/2、
  reduced-motion 2/2、slice5 TUI evidence 4/4、teams.web tooltip 1/1。
  新增：Board Escape 在 `--target web` 与 TUI 都真实关闭并保留筛选；Teams tooltip
  hover 集成用例；Records export 44px 由浏览器证据断言。
- 证据：`evidence/20261218-slice5/` — **829/829 checks、324 shots（301 unique）、5 组
  真实 nsh TUI cell dump、UNCOVERED=0、console 0/0、overflow 0**；成功面
  1280/390 × light/dark × zh/en before/after；Records 五态真实 App 壳（系统栏 + 一级
  导航）after-only；`baseCommit=873ce0c9`（最新 main）、`codeCommit=5ba4ba71`、
  `sourceDirtyAtCapture=[]`；fail-before
  日志证明 Live/频道行/英文中文兜底/`1 filters`/TUI 字形五条断言在基线失败。
- 取舍：Board/Bots/Teams/Identity/Secrets 的非成功态由场景 harness 驱动（真实 fixture
  无法表达这些失败），但 harness 已使用真实 `SystemBar`/`BooksChrome`/`SettingsFrame`
  与同一 pending-approval 徽标；`capture.mjs` 逐张断言系统栏 + 章节导航/设置框 + 徽标。
  Records 五态与普通产品路径走真实 App。Escape 的 overlay 路径由 `FilterSheetEscape`
  在 sheet 内绑定 keymap，`--target web` 与 TUI 用例都断言 Sheet 关闭且筛选保留。
  焦点/Tab 顺序与 App 级 reduced-motion 动画集成未新增单测（NSH 测试 API 不暴露当前
  焦点，动画不可读），已在本文件 §2.2/§2.3 如实降级；团队配合复核时手测。
- 未覆盖：原生窗口/真机触控/真实后端与 DB 不在本机范围；`web/src/ui/kit/**`（#466）与
  设置首页（#381）未动。`fail-before.txt` 与 `probes/baseline-probes.test.tsx` 可复现
  五条基线失败（`.gitignore` 不再吞掉 .txt）。

## 7. 第二轮 vision 复核修复（2026-12-18）

- TUI 证据改为同一次运行产出原始 `.json` 与可读 `.txt`：capture 清空 `tui/` 后从
  `/tmp/keel-slice5-tui` 复制原始 cell dump、由同一 JSON 生成 txt，再回读磁盘上的
  `.json` 重新投影并与 `.txt` 比对；dump 早于证据代码提交时直接失败。report/README
  标注两者关系。
- `PageLoading` 支持 3/4/5 列并用同一组轨道画表头与行（Teams 五列
  `[220,130,300,64,140]`，Groups 五列 `[260,90,90,90,130]`），首列头像与列宽对齐；
  窄屏列表改为卡片骨架；删除页头/筛选下多余的 `180×22 + 55%` 幽灵标题条。
- Secrets harness 壳对齐产品：`SystemBar` 路由为 Settings/设置，面包屑为
  Settings > Account & security > Keys / 设置 > 账号与安全 > 密钥；错误文案按界面语言
  本地化（不再出现证据英文）。
- Board 1280 空白读取错误的副标题改用无实时承诺的文案，与 Disconnected/未连接一致。
- Teams mission tooltip 增加 1280 hover 截图与断言（完整句在气泡中出现第二份）。
- 新增断言：Teams 五列表头/行骨架、390 卡片骨架、Secrets 壳与本地化错误、Board 错误
  副标题；capture 对 TUI JSON/TXT 一致性与新鲜度逐文件检查。

## 8. 第二轮 A/B/C 复核修复（2026-12-18）

- 键盘 P1：新增「关闭 Filters 后在 Sync 按 Escape 回队列」用例；同步修复 Sync/Automation
  页面级 Escape 不生效（`BoardViewEscape` 在 BoardContent 常驻绑定，仅非队列视图处理）。
- 骨架断言：Bots 四列 `[220,150,240,136]`、账号四列 `[220,200,110,120]`、Teams 五列
  `[220,130,300,64,140]` 的表头/行首列（头像占位）均在 TUI 用例中逐条断言；窄屏卡片骨架
  同样有断言。
- 错误态：Board 空白读取错误断言不再出现「等待事件 / Waiting for events」，也不承诺实时
  更新；副标题改用无实时承诺文案。
- 口径统一：`boardFailureOf` 对非 `KeelApiError` 保留前端消息，不再做服务端 CJK 剥离；
  新增数据层用例。
- 清理：删除零引用的 `board.filter.count`、`board.filter.countOne`、`error.unexpected`；
  spec/README 不再声称新增单复数 key，改为「筛选摘要只出现一处、无 `1 filters`」。
- probes 注释不再写死基线 commit，改指 report/README 的 `baseCommit`。
- Board/Records 快捷键提示补 `focusable`，与 role=button 的实际键盘可达一致。

## 9. 第三轮 vision + A/B/C 复核修复（2026-12-18）

- 骨架与真实表共用轨道：`PageLoading` 改为渲染真实 `<Table columns={…}>`，列表传入
  `TEAMS_COLUMNS` / `BOTS_COLUMNS` / `ACCOUNTS_COLUMNS` / `GROUPS_COLUMNS` /
  `RECORDS_COLUMNS` 与 track 数；表头与行用同一 grid，不再有第二套 px。
- 垂直居中：骨架条放进固定 10px 高的 wrapper（`justifyContent: "center"`），不再由
  Skeleton 的 `alignSelf: stretch` 顶到分隔线；窄屏按 `isMobile()` 自动切卡片骨架。
- 新增 Groups loading 截图与状态；Accounts/Groups/Records 390 卡片断言；capture 用真实
  表头 cell x 与骨架 cell x 逐列对比（1280 四变体）：
  Teams `260/513/643/1048/1112`、Bots `260/726/876/1116`、
  Accounts `260/606/1022/1132`、Groups `260/852/942/1032/1122`，均逐列相等。
- Escape 生命周期：`trackFilterEscape` 计数随 bind/unbind 增减，TUI 用例断言关闭
  sheet 后计数回 0、Sync 仍为 0；删除 cleanup 块即红。
- Board 错误态补「不渲染 `board-last-event`」断言，删掉 `!blankQueueError()` 门控即红。
- GroupsPage 加载使用 5 列轨道 + 手机卡片；AccountsPage 手机自动卡片；明细页加载改为
 卡片骨架（不是表格）。
- 快捷键提示补 `focusable`；Tab/焦点仍无测试 API 可断言，按 §2.2 登记为手测项。

## 10. 第四轮 vision + A/B/C 复核修复（2026-12-18）

- ≥1440 索引列骨架改 `shape="rows"`：AccountsIndex/GroupsIndex 在 280px 栏内画单列行列表，
  capture 断言 index=280、rows=271、行首存在，四变体均 PASS；补 1440 截图。
- Board 的 bind/unbind 测试计数只在 fixture 启动时挂到 `accessibilityDescription`，
  生产读屏不再朗读 `filters-escape:0`。
- Records 390 卡片骨架尊重 `leading="none"`：无头像，标题两行 + 结果 pill + 元信息行；
  与真实 RecordsCards 同形。
- 卡片骨架由结构产生高度（不写 fixture px）：Teams `cardLines=[2,1,2,1]` 得到 85/70/85/70，
  Accounts `[2,2,1,1]` 得到 84/84/69/69（1 行差 1px）；Bots 70、Groups 65、Records 64。
  capture 直接测 `fixture=1` 成功卡，逐卡比较全部 ≤8px；并记录五个 harness 包 hash，
  断言每个包都比 UI 源码新。
- 右对齐列骨架条在 65% 盒内右对齐（Teams 成员、Groups 成员/能力）。
- Teams 使命 tooltip 最大宽度改为 `column.aside`，避免末行孤字。
- Board 空白错误副标题去掉重复的 retry 句。
- 390 明细（Bot/Team/Account/Group）loading 截图与卡片断言。
- Records 1280 loading 预留 `column.aside` 详情栏；骨架表与成功表三列 x 逐列相等。

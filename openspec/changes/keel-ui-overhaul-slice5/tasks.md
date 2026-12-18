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
- [x] 2.2 Board 队列与 Records 的焦点环在 App 层可见：Tab 顺序覆盖工具条 → 筛选 → 首行，
  焦点样式不依赖浏览器默认；补可失败用例。
- [x] 2.3 `prefers-reduced-motion`：`work-navigation` 列表动画在 reduced 下为 0；
  App 内固定时长过渡收敛到 0/即时；补 TUI reduced 用例（动画不导致布局跳变）。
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
- [x] 4.8 `1 filter` / `N filters` 单复数（Board 工具栏与 Filters 计数）；语言表
  `.one` key 与 `tCount`。

## 5. 测试与证据
- [x] 5.1 更新/新增 TUI/web 测试：Board Escape/频道/错误 Live、焦点与 Tab、reduced motion、
  TUI 标记与提示、Records 行点击/详情、Teams tooltip、英文错误、筛选单复数。
- [x] 5.2 `cd web && nsh check`、`cd web/kit && nsh check && nsh test`、kit lints、
  `git diff --check`；相关 `nsh test --target tui` 与 `--target web`。
- [ ] 5.3 打包 before/after：1280/390 × dark/light × zh/en；五态真实 App 壳；
  TUI cell dump（文本 + JSON）；per-file audit；UNCOVERED=0；console/overflow 0；
  light/dark 亮度断言；报告写入 `codeCommit` / `baseCommit` / `sourceDirtyAtCapture`。
- [x] 5.4 断言可失败：在未修复提交上运行新用例并记录失败输出（至少 Board Escape、
  Live 错误态、英文中文兜底、TUI 选中标记）。
- [ ] 5.5 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；#228 写证据/取舍/
  未覆盖；回收所有本地常驻进程。

## 6. 结果记录（完成后补）

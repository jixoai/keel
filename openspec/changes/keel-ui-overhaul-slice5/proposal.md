# Proposal: keel-ui-overhaul-slice5

> Issue #228 · 2026-12-18 · Keel Studio Slice 5：跨宿主收口（TUI 可读性、键盘/焦点/减弱动态）
> + Slice 3/4 剩余 P2。本 change 是 #228 整体升级的第五片；`keel-ui-overhaul`、
> `keel-ui-overhaul-v2`、`keel-ui-overhaul-slice2`、`keel-ui-overhaul-slice3` 与
> `keel-ui-overhaul-slice4` 保持已归档/已合并形态不动。
> Owner 裁决：#381 设置首页保持基线（不重排/去重/网格），本 change 只改内容页、列表、
> Board 工具层与终端宿主；`web/src/ui/kit/**`（#466 lane）不改。

## Why

Slice 1–4 已统一外壳/工作区、对话/审批、Board/Bots/Teams/设置/插件/登录、Records/Identity，
但四轮复核仍留下三类跨宿主问题：

- **TUI 只有功能、没有可读性**：对话/Board/Records/审批在终端里行层级靠颜色和背景表达，
  终端不画背景时选中态消失；长句在表格列里折成多行；Board/Records 没有终端快捷键提示。
  Slice 4 的证据只覆盖浏览器，终端宿主没有进入验收。
- **键盘与动效没有收口**：Board Filters 的 Escape 直接 `filterSheetOpen.set(false)`，
  绕过 `closeFilterSheet`，关闭后地址栏回退会把刚选的筛选退掉；焦点环、Tab 顺序与
  `prefers-reduced-motion` 仅部分组件覆盖；`work-navigation` 的列表动画固定 220ms。
- **Slice 3/4 登记未修的 P2**：390 页头主操作孤立成行；表格 loading 骨架只有文本条；
  Board「频道与视图」折叠行与 Filters 内频道筛选重复，错误态仍亮绿色 Live；Teams 使命
  两行截断且无 tooltip；英文错误态带出后端中文；五态证据仍是 harness 裸屏；Records 1280
  只有事件格可点；筛选计数去重、不出现 `1 filters`；390 Records 详情底部裁切。

## What Changes

- **TUI 可读性**：Board 队列、Records 列表、审批选项在终端宿主下增加显式选中标记
  （不依赖背景色）；长句采用「主行 + 次行」而不是在窄列里折行；Board 与 Records 增加
  终端快捷键提示行，并与对话/审批既有提示一致；终端行内元信息保持一层。
- **键盘/焦点/动效**：Board Filters 的 Escape 与页面 Escape 走同一个关闭路径，关闭后
  保留筛选；焦点环在 App 层可验收（Board 工具条、Records 筛选、对话输入面 Tab 顺序），
  `prefers-reduced-motion` 下 `work-navigation` 列表动画归零；补可失败测试。
- **Slice 3/4 P2**：390 页头主操作独占一行；表格 loading 骨架与真实表头/行同形；
  Board 删除「频道与视图」折叠行，频道管理并入 Filters，错误态不再显示绿色 Live；
  Teams 使命 2 行 + 完整 tooltip；英文错误态不回显后端中文；五态证据改在真实 App 壳
  （系统栏 + 一级导航 + 内容区）拍摄；Records 整行（时间/事件/结果）可点；筛选计数只出现一处、不出现
  `1 filters`；390 Records 详情 sheet 提高高度并把 Related 动作滚到可达。
- **不做**：原生窗口/真机触控/真实后端与 DB 无法在本机验证，明确列为 out-of-scope，
  不用 fixture 冒充；设置首页（#381）与 `web/src/ui/kit/**`（#466）不动。

## Capabilities

### Modified Capabilities

- `ui-craft`：Board Filters 关闭路径、390 页头动作、表格骨架、Board 频道/错误态、
  Teams 使命、Records 行点击与 390 详情、筛选计数去重、五态真实壳、焦点/减弱动态。
- `localization`：英文错误态不回显后端中文；筛选计数只出现一处。
- `client-shell`：TUI 行层级、选中态、截断与快捷键提示；终端证据进入验收。

## Impact

- `web/src/screens/board/{page,queue,layout,state}.tsx`
- `web/src/screens/books/{common,teams,records}.tsx`、`web/src/screens/books/books.harness.tsx`
- `web/src/screens/{work-navigation,messages,conversation}.tsx`
- `web/src/data/{http,board,fixture,fixture-identity}.ts`
- `web/locales/{zh-CN,en}.json`
- 测试：board/records/teams/books/conversation/approval 的 TUI 与 web 用例；
  新增终端证据用例与 `keyboard/reduced-motion` 用例
- API/DB：**无迁移、无新接口**。五态真实壳使用开发 fixture 的 evidence-only 开关
  （`?fixture=1&recordsState=…`），产品路径不读取。
- 证据：`openspec/changes/keel-ui-overhaul-slice5/evidence/<date>/`，脚本驱动真实打包产物
  1280×900 / 390×844 × dark/light × zh/en + 真实 nsh TUI cell dump；per-file audit、
  HTML 报告、`UNCOVERED=0`、console/overflow 0、light/dark 亮度断言。

## Acceptance

- `cd web && nsh check`；`cd web/kit && nsh check && nsh test`；kit lints 通过。
- 相关 `nsh test --target tui`、`nsh test --target web`（含 board / conversation 文件）
  与 `git diff --check` 通过。
- `openspec validate keel-ui-overhaul-slice5 --strict` 通过。
- 终端证据是 `nsh test --target tui` 真实绘制的 cell dump（可读文本 + 原始 JSON），
  不是 fixture 拼图；浏览器证据覆盖五态真实 App 壳；`UNCOVERED=0`；console/page 错误 0；
  横向溢出 0；HTML 报告写入 `codeCommit` / `baseCommit` / `sourceDirtyAtCapture`。
- 每个新断言先在未修复代码上失败（记录失败输出），再在修复后通过。

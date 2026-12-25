# Proposal: keel-board-mobile-reachability

> 立项：2026-12-09。来源：#94 的 P0-3（Board › 同步 390 出站失败说明与「重试」不可达）
> 与 P1-2（Board 队列 390 状态页签在屏外）；复核补 P1 回归保护与 P2 选中态对比度。
> 基线：`origin/main` @ `120820ac`。

## Why

Board 是 web + TUI 同源的运维面。390 视口下有两个可达性缺陷：

- **P0-3 同步**：出站失败行把「#消息 → 线程 → 人话原因 → 重试」放在一条 nowrap 行里，
  外层 `overflow-x: hidden` 把它裁掉。实测 390 下说明 right=479、重试按钮
  `x=485..531` 且被裁切；手机上唯一恢复动作不可达。
- **P1-2 队列**：9 个状态页签是一条 612px 单行放在 366px 的横向 `ScrollArea` 里。
  首屏只能看到 5 个，`已完成/已失败/已取消/全部` 在屏外；旧版虽可横向滚动后点中，
  但首屏没有可见提示，「全部」这个逃逸口实际上不可发现。
- **P2 选中态**：≤767 的换行列表去掉了共享 2px 指示条，只留
  `rgba(212,212,212,0.06)` 托盘（约 1.1:1），选中态几乎只靠字重/亮度。
- **320 连带**：「滞后」指标值是长句，320 下单行 right=381 越出视口。

复核还指出：上一版的两条 TUI 用例在撤销修复后仍 14/14 通过——TUI 终端宿主会折行/
压窄而不是裁切，无法证明 web 的 `overflow-x: hidden` 缺陷。因此本 change 把回归保护
放到真实浏览器 target，并把证据、门禁与 OpenSpec 要求一起补齐。

## What Changes

- **同步 390**：出站失败行在 `≤767` 改为纵向两段——说明（`flex:1`、`minWidth:0`、
  自然换行）在上，`重试` 在独立的右侧动作行；`≥768` 保持单行内联。卡片内 nowrap
  文本/行补 `minWidth:0` + `flexShrink:1`。失败行加
  `board-sync-failure-{delivery}` / `-message-` / `-error-` / `-retry-` testID；
  既有 `重试出站失败 814` accessibilityLabel 保留。
- **队列 390**：kit `Tabs` 增加 `wrap` 模式（原生 tablist 换行，省略无唯一底边的
  共享指示条）；`≤767` 的 9 个状态页签换成两行（390 实测 5+4），`全部` 可见可点。
  `≥768` 保持单行 `ScrollArea` + `reveal`。
- **选中非颜色指示**：kit `Tab` 增加 `underline`——选中时在该 tab 自己的底边画 2px
  前景色线（testID `<tab>-underline`），与既有 `selected` 托盘令牌一起使用；
  下划线 `#d4d4d4` 对页面背景 12.2:1、对卡片 9.3:1。桌面 1280 不渲染下划线/托盘，
  原生指示条位置不变。
- **320 滞后指标**：Metric 容器与值补 `maxWidth:"100%"` / `flexShrink:1` /
  `minWidth:0`，长句在卡片内换行（right=381 → 295）；1280 单行不变。
- **回归保护**：新增 `web/src/screens/board/board.web.test.tsx`，用
  `nsh test --target web` 在真实 390×844 浏览器视口量 `layout()` 坐标与裁切；
  撤销任一修复会红，恢复后绿。非 web target 通过 `view.forward()` 探测自动返回
  （只吞 `ERR_NSH_TEST_UNSUPPORTED`，其余错误重新抛出），TUI/headless 的绿是
  **空断言**，不冒充裁切保护。
- **门禁**：把 web 回归命令接入 `scripts/board-phase2-gates.sh`，并在本 change 的
  tasks 与 PR 描述记录合并前 checklist；CI 无 nsh，不跑 web 测试，这一事实在
  PR 描述中写明。
- **证据**：before/after 几何 JSON 与关键截图提交到本 change 的 `evidence/`，
  PR 使用仓库内相对链接；1280 tab 区比较同时给出「原始像素字节 sha256」与
  「PNG 文件 sha256」，避免把两者混为一谈。

范围外：不改 Board 数据层、store、权限模型、`web/src/screens/settings.tsx`（#91）、
CI workflow；不重做任务面设计（沿用 keel-board-v1 Phase 2 方向）。

## Capabilities

### New Capabilities

（无。本次只修既有 Board 客户端的窄屏可达性与选择语义，不新增行为域。）

### Modified Capabilities

- `agent-board`：客户端五态与 web/TUI 同源要求补窄屏可达性约束；新增一条
  「Board 窄屏可达性、页签换行与非颜色选中态」要求，覆盖 390 恢复动作、九态页签、
  320 长句与 ≥768 不变。

## Impact

- `web/src/screens/board/sync.tsx`（失败行/卡片长文本/Metric）
- `web/src/screens/board/queue.tsx`（手机 wrap tabs + 选中下划线）
- `web/src/ui/kit/components/tabs.tsx`（`Tabs wrap`、`Tab underline`）
- `web/src/screens/board/board.web.test.tsx`（新增浏览器回归）
- `web/src/screens/board/board.tui.test.tsx`（两条 390 用例标注为 TUI smoke）
- `web/README.md`（说明 TUI/headless 的 web 用例是空断言）
- `scripts/board-phase2-gates.sh`（接入 web 回归命令）
- `openspec/changes/keel-board-mobile-reachability/`（本 change 与 evidence）

# Tasks: keel-conversation-top-veil

> 只改呈现层与证据。store 契约、`ToolCallView`、`TurnErrorState`、后端一律不动。

## 1. 顶部薄纱

- [x] 1.1 `web/src/screens/conversation.tsx`：`ConversationTopCollar` 由 12px / 三段
      （0.55 / 0.30 / 0.12）改为 56px（17×2px 强段 + 11×2px 渐隐段）；强段 alpha
      0.98 → 0.958（每行 212 满对比字形复合到 ≤ 30 luma），渐隐到 0.04；
      `pointerEvents:"none"`；仍只在 `overflowing() && scroll().offset > 0` 时挂载。
- [x] 1.2 `conversation.tsx`：键盘焦点进入 transcript 时挂起薄纱（`transcriptFocused`
      signal，viewport 的 `onFocusIn/onFocusOut`），离开时恢复；焦点环以全对比绘制，
      并记录该取舍的理由。
- [x] 1.3 薄纱高度由 transcript 最大行盒推导：`TRANSCRIPT_MAX_LINE_BOX = 34`
      （Markdown h1，`TextView` 内建 27px × 1.25；正文 21、代码块/表格 20 更小），
      `TOP_VEIL_STRONG_STEPS = ceil(34/2) = 17`，强段覆盖整个最大行盒。spec 里显式
      声明该上界（不隐式）。
- [x] 1.4 复核 `paddingTop: 24` / `paddingBottom: 8`：保留（正文正常滚动时不贴边，
      薄纱只是兜底），未静默改动。

## 2. 像素断言

- [x] 2.1 `web/src/screens/conversation.web.test.tsx`：`expectNoSlicedGlyphs`（旧名
      `expectVeilCoversStraddlingLines` 已并入并改名）——断言薄纱存在、高度 ≥ 34px
      （最大行盒）、与 clip 顶对齐（±1px）、近边 `viewStyle` alpha ≥ 0.9；并把每条与
      clip 顶边相交的叶子（含 footer / 发送者 / 时间戳，不排除 metadata）列入。
- [x] 2.2 断言非空洞：新增 `alignStraddlingLeafToClipTop` 先把某行推到跨过 clip 顶边，
      再断言 `straddling` 列表**非空**且 `alignedLeaf` 确实在交集内——空列表即失败
      （这正是旧断言「测量 0 个叶子也能过」的缺口）。
- [x] 2.3 像素 oracle 落成可重复门禁：`scripts/conversation-top-veil-evidence.mjs`
      （`--after-only` 模式）解码截图，从 clip 顶边起**整个 34px 强段（34 行）**断言
      (a) 无 luma ≥ 96 的墨、(b) 每行残影 luma ≤ 背景 + 8（≤ 30）；超阈值即
      `process.exit(1)`。门禁同时强制：(c) `heading-at-edge` 状态必须存在且标题 fixture
      会话缺失即判失败（不再静默跳过）；(d) `media-at-edge` 高媒体状态必须存在并通过
      裁切断言；(e) `focus-at-veil` 焦点状态必须存在，环顶笔画低于基线 120 luma 即失败。
      任一日后状态失败或必需状态缺失都退出非 0。已用旧 head `7d1eeb13` 构建验证非零
      退出（负例），修复后退出 0（正例）。
- [x] 2.4 保留既有 `expectNoHeaderBleed`（raw rect ∩ 表头 = ∅）与 `overscanWithoutClip = 0`。

## 3. 证据

- [x] 3.1 `scripts/conversation-top-veil-evidence.mjs`：stress-scroll236 与 stress-max，
      1280/390，before（`7d1eeb13` 构建）与 after，1x 截图；「半行正好落在边界」
      （footer 行滚到 `y=96`）；「最大行盒在边界」（h1 行滚到与顶边相交，
      `?fixture=1&headings=1` 证据专用 fixture，仅 after 构建有）；「高媒体跨过顶边」
      （120px 内联 `<img>` 滚到跨过 `y=96`，断言高 > 34px、确实跨边、视口
      `overflow-y: hidden|clip`（实测 `clip`）、顶边上方命中测试不落在媒体上）。
- [x] 3.2 像素结果进 `evidence/geometry.json`：每状态逐行残影峰值、墨行数、
      残影预算判定、WCAG 对比度、薄纱高 vs 最大行盒。
- [x] 3.3 `focus-ring-top-*` 1280/390 裁剪按实际按钮位置分别裁剪；`stress-max` 记录
      真实 `scrollTop` 并要求到底（非底即 fail），杜绝重复偏移。

## 4. 门禁

- [x] 4.1 `nsh check`（web）0 错。rebase 到 main 的 nsh 0.9.0（#128）后宿主
      `nsh 0.9.0 (24aaed6) check` → `info nsh::check no type errors in …/web`，退出码 0。
- [x] 4.2 `nsh test --target tui src/screens/conversation.tui.test.tsx`（宿主 0.9.0，
      3 passed, 0 failed）；`nsh test --target web src/screens/conversation.web.test.tsx`
      在宿主 0.9.0 编译 `nsh-testing` 时触发上游 `Screen::chain` E0599（与本改动无关，
      任意 web 测试同样失败），故以钉住 0.8.1 运行（`nsh.json` 临时 pin `^0.8.1` 后复原）：
      7 passed, 0 failed。
- [x] 4.3 `node scripts/ui-alignment.mjs --self-test/--web web` 通过（self-test PASS、web clean）。
- [x] 4.4 `node site/scripts/check-citations.mjs` 仍 1490 OK（`CITATIONS OK (1490)`）。
- [x] 4.5 `openspec validate keel-conversation-top-veil --strict` 通过。
- [x] 4.6 `node scripts/conversation-top-veil-evidence.mjs --after-only --after web/dist/web/keel/Keel`
      退出 0（正例）；对旧 head 构建退出 1（负例，多个 after 状态失败）。门禁覆盖
      34 行强段、标题/媒体状态存在性、焦点基线，见 2.3。

# Motion batch 1 · 组件级动效证据

> 批次：#149 的第 1 批（组件级基线；页面级动效不在本批）。由 PR #154 合并
> （merge commit `3a474af5`）；fix-forward PR 更正了本目录的证据口径与
> Sheet / reduced-motion 缺口。
> 生成：本目录的 `report.html` / `geometry.json` / `screens/` 全部由
> `web/scripts/motion-batch1-evidence.mjs` 写入，不得手改；本 README 与
> `openspec/changes/archive/2026-12-11-keel-motion-batch1/` 是手写说明
> （脚本不写它们）。
> 构建：**before = 批次前的 `cd26376d`**；**after = 本修复分支实际打包的源码提交**。
> 传输 `?fixture=1`，无真实密钥、无外网。两个构建各自的 bundle 文件名与源码提交
> 写在 `report.html` / `geometry.json`（`builds` 与 `provenance`）；两个提交都必须
> 显式传入（`E2E_BEFORE_COMMIT` / `E2E_AFTER_COMMIT`），脚本用
> `git cat-file` + 祖先检查证明可达——force-push 后不可达的 SHA 不会再出现。

## 内容

| 文件 | 用途 |
|---|---|
| `report.html` | 断言表、逐面测量、覆盖表、全部帧与 sha256 |
| `geometry.json` | 机器可读：computed `transition-property` / `duration` / `transform`、布局盒、焦点环、原生 `_modal.animation`、对话框/Sheet 的逐帧采样、断言、错误与覆盖 |
| `screens/` | 42 帧（before / after / reduced-motion；1280 与 390；含 1280 的 Sheet 与 gallery 交互卡按压帧） |

## 复算

```bash
# 1. 两个构建（after = 当前工作区；before = cd26376d 的独立 worktree）
cd web && PATH="<wasm-bindgen 0.2.129>:<rust llvm-ar>:$PATH" \
  nsh package --target web -o /tmp/keel-motion-after-app
(cd <worktree-at-cd26376d>/web && PATH=… nsh package --target web \
  -o /tmp/keel-motion-before-app)

# 2. 证据（脚本自己起静态服务、用系统 Chrome、跑完回收）
cd web && E2E_BEFORE_COMMIT=cd26376d E2E_AFTER_COMMIT=<打包源码提交> \
  PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/motion-batch1-evidence.mjs
```

端口：`13693`（仅 `127.0.0.1`，脚本退出即释放）。选口前已 grep
`web/scripts/*.mjs` 与 `scripts/*.mjs`：13691（identity/open-intelligent）、
13692（ui-form）、13695（provider-add）、13696/13697（models-390、
approval-visible、conversation-clipping/top-veil）已被占用，13698/13699 是
`scripts/keel-storage-e2e`。

## 读法（证据边界与这轮更正）

- 「过渡属性 / 时长 / 曲线」来自**打包产物渲染后的 computed style**，不是源码推断。
- 「按压 / 悬停 / 打开」帧是**真实指针交互**后的采样；单帧证明方向与存在性，
  **不证明缓动曲线**。小尺寸反馈（0.4% scale）另给 3× 放大帧（浏览器像素最近邻
  放大，不重绘）。
- **crop 可像素对照**：clip 由静止态的 `offsetWidth/offsetHeight` 与同一 viewport
  矩形推导，before/after 的 clip 逐值断言相同。`getBoundingClientRect()` 会被
  `scale()` 改变，不再用作裁剪尺寸。
- **布局盒**用 `offsetWidth/offsetHeight`（未受 transform 影响）断言「动效不移动/
  不改变布局」。
- **对话框口径（更正）**：before 构建的 `dialog.tsx` 已经写死 `animation="fade"`。逐帧采样显示
  两构建的首个已绘制帧都在 0.05 左右（旧证据 40ms 的单帧是 0.152574——同一淡入中更晚
  的一刻），最小值为 0（首帧布局前）；正常动态下 before/after 的稳定帧 **sha256 相同**。因此那
  两张图是「未变」对照，**不是**「无淡入 → 淡入」。本批对 Dialog 的真实增量是
  reduced-motion 下原生 `animation` 由 `fade` 变为 `none`，以及 Dialog/AlertDialog
  统一走 `overlayAnimation()`。旧报告里的「无淡入 → 淡入」对照已删除，帧改标为「未变」。
- **Sheet**：开合是原生 `SheetMotion`（滑入 + 遮罩淡入）；`nsh/base` 0.9 的
  `SheetProps` 没有 `animation` 字段，不能转发 `overlayAnimation()`。它的
  reduced-motion parity 由原生 `reduceMotion()` 收敛（首帧即稳定位），证据单独
  断言。覆盖率表不再写「AlertDialog / Sheet 同一入口」，而是「Dialog/AlertDialog
  统一入口；Sheet 原生 motion」。**Sheet 在 1280 也存在**：`board/queue.tsx` 的
  `<Sheet>` 无条件渲染，桌面由队列的 `/` keymap 打开（390 的「筛选」按钮是手机
  入口）；两个宽度都测，travel 正常 200pt、减弱动态 0pt。
- **减弱动态**：由浏览器 `prefers-reduced-motion: reduce` 驱动；运行时全局
  `.nsh-reduce` 会把 computed duration 归零，所以**不用时长作判据**。断言状态：
  平台 gate 到达应用（`nsh-reduce`）、按压无 transform、after 构建按压仍有
  opacity 反馈、原生 `_modal.animation === "none"`、Sheet 首帧 y 等于稳定 y。
  片段值（`true|0|none|none|none`）由 `motion.test.tsx` 的 harness 单独断言。
- **覆盖**：`UNCOVERED` 由磁盘上声明的 before/after 帧与对应断言结果计算；
  缺失帧或失败断言会让脚本非零退出。
- **任务卡**：没有 `onPress`，#154 的 1px hover 抬升已撤回。两构建的悬停帧与 crop
  使用同一 viewport 矩形，布局与 `transform` 都不变（文本亚像素渲染可能有
  ≤7/255 的差异，肉眼不可辨）；脚本不断言逐字节相同。
- **焦点环**：按住已聚焦的 Button/会话行时，`activeStyle` 只覆盖 opacity/transform，
  `focusStyle` 的 `outline` 仍在（`solid 2px`），脚本逐宽度断言。
- **重复帧**：`screens/` 有 42 张图、25 个不同 sha256（`geometry.json` 的
  `shot_hashes`）。重复来自终态/跨模式：对话框的稳定帧按宽度各 4 张（两构建 ×
  正常/减弱动态），同宽逐字节相同；任务卡 hover 的 crop 同宽逐字节相同，全帧差异
  只是队列里的墙钟时间（如 `05:50` → `05:51`）。Sheet 的 1280 四张帧本轮逐字节
  相同；390 的 `after-sheet-reduced-open-390.png` 与正常动态帧只差列表里时钟
  `13:58` → `13:59` 的 7×11px 区域，该区域在面板上方，不是 Sheet 面板本身。
  因此「稳定帧是否相同」不是减弱动态的判据——结论来自逐帧轨迹采样（首帧透明度、
  原生 `animation`、面板 y 起点），`report.html` 的每个断言都带对应的采样值。

## 本批结论

- before：会话行 / Button 的 computed `transition-property` 是 `all`、`duration`
  是 `0s`；按压帧 `transform: none`（无过渡、无反馈）。
- after：`opacity, transform` · `0.12s` · `cubic-bezier(0.2, 0, 0, 1)`；会话行按压
  出现 `scale(0.9967)`，Button 按压出现 `scale(0.986…)`，布局盒不变。
- 任务卡：两构建都没有 hover 抬升/过渡（`transform: none`，`transition: all 0s`）；
  #154 的假提示在 after 构建中已不存在。
- 对话框：before 与 after 在正常动态下都以淡入进入（稳定帧 sha256 相同）；真实
  差异是 reduced-motion 下原生 `animation` 从 `fade` 变为 `none`（after 首帧即
  opacity 1）。AlertDialog 与 Dialog 共用同一入口。
- Sheet：正常动态从底部滑入（面板首段 y 低于稳定位）；减弱动态首帧即稳定位。
  它没有走 `overlayAnimation()`，覆盖率如实标注。
- 减弱动态：平台 gate 生效；会话行按压无 `scale`、after 仍有 opacity 反馈；
  对话框 `animation: none`；Sheet 不再滑入；Esc / 「完成」仍可关闭。
- 焦点环：焦点态按住 Button 与会话行，outline 与 transform 同时存在。

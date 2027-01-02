# Proposal: keel-composer-dock-row-layout (#775)

> Owner 2027-01-01（issue #775，聊天原文：「还有这个，你做完后你没自己看一看吗？这是记错的布局问题，你让子代理去处理」）。
> 基线 `origin/main` @ `308ad37c6`。分支 `fix/composer-dock-row-layout`，worktree `/private/tmp/keel-comp-layout`。

## Why

Owner 截图（1050×242，实际中等宽度）显示 composer 顶行：

```
[模型] Auto DeepSeek V4.1 Flash · 高 ▾          355 / 700k        0%      询问 ▾
                                             [Progress]  剩余 700k
```

打包 web 构建在 11 个窗口宽度复现并量了 DOM 矩形（`/private/tmp/keel-comp-diagnose/before/before-geometry.json`）：

1. **固定一行 + `flex:1` 空白**：`ComposerDockControls` 是单行 `row`：模型左、`flex:1` 空白、固定宽
   `ComposerContextReadout`（150/132 px）、`ComposerAccessModeControl` 最右。空白宽度随 composer 宽度线性增长：
   480 下 16 px、640 下 130 px、1024 下 25 px 但 1100 下 101 px、**1280 下 281 px**（模型右缘 736 →
   context 左缘 1017）。三组控件被推到两端，整行左右脱节。
2. **上下文 readout 两行拆散事实**：第一行 `2.2k / 128k` + `2%`（space-between），第二行 `Progress` +
   `剩余 126k`；固定 150 px 里 meter 只有 93 px（1280/390）或 132 px 里 30 px；`355 / 700k` 与 `0%`
   跨整块分散，读不成一个用量单元。
3. **访问模式孤立在右上**：`询问` 单独在最右列，和上下文块没有视觉归属；390 下 ctx 150 px + access 64 =
   壳内 308 px 满铺。
4. **窄档溢出**：宽档标签「完全访问」打开后按钮宽 89 px（`询问` 为 64 px）——320 下 access 右缘 330 > 控件行
   右缘 279（溢出 51 px）；480 下 510 > 439（溢出 71 px）；768 两栏 289 px composer 下 757 > 731（溢出 26 px）；
   1024 下 999 > 983（溢出 16 px）。旧布局只在 `iconOnly` 与 132/150 两档硬扛，未覆盖最宽标签。
5. **零宽度 meter**：`Progress` 在 `flex:1` 内若父级无固定/伸缩宽度可塌到 0（首版复现 1280 下 meter w=0）。

## Amendments

> #781（`keel-composer-dock-en-evidence`）：en locale 行 1 实测（model 237 + gap 8 +
> `Full access` 115 = 360 px）后，narrow/mid 边界由 379 改为 **399**（narrow ≤399、
> mid 400–639、wide ≥640），未测量 width=0 由 wide 改走 **narrow**；本 proposal、
> tasks 与 `composer-dock-controls` delta spec 的数字/语义已同步。

## What changes

- **纯布局函数 `composer-dock-layout.ts`**：按 **composer 测量宽度**（不是窗口宽度：768 两栏下
  composer 只有 289 px，右栏打开时 1280 下为 479 px）分三档：
  - **narrow**（≤399 px，#781 前为 379：320 的 264、390 的 334、768 的 289；#781 后含 380–399）：单行 44 px 触控带——仅图标模型、
    stacked 两行上下文块（`flex:1` 填满中间）、访问模式；行内用显式 `space.sm` 间距而非
    `space-between`，无空白带；上下文块从 150/132 固定宽改为填充（实测 390 下 192、768 下 147），
    「完全访问」89 px 在 320/390/768 均可容纳不溢出。
  - **mid**（400–639 px，#781 前为 380–639：480 的 424、900 的 363、1024 的 479）：**两行**——第 1 行模型 + 访问模式
    （space-between），第 2 行上下文 **inline 单行**（`2.2k / 128k`、`flex:1` Progress、`2%`、`剩余 126k`
    相邻），meter 吸收自由宽度（480 下 250、1024 下 305），没有横向模型→上下文空档。
  - **wide**（≥640 px：1200 的 655、1280 的 735、1440 的 688）：单行三区——模型左、inline 上下文
    填充中间（1280 下 423 px，meter 约 220）、访问模式右；模型→上下文间隙 8 px（旧 281 px）。
- **`ComposerContextReadout` 支持 `layout: "stacked" | "inline"` 与 `width: "fill"`**：布局盒放在
  `Tooltip` 外层（Tooltip 自带 wrapper View，flex 子项必须由外层承担）；inline 时 meter 在
  `flex:1` 里伸缩、`value/percent/remaining` 同基线；unknown 态改单行（`—` + 原因可收缩）。
- **`ComposerDockControls` 不做本地 signal**：`composerDockLayout(composerWidth())` 派生，三档各自
  `testID`（`composer-dock-row` / `composer-dock-row-top`）便于几何断言。
- 保留 `composer-dock-controls` 外层 `height`：narrow ≤44（390/768 断言不变）、wide ≤32；mid 为两行
  （480 下 63、1024 下 51），768 忙碌壳仍 ≤164（smoke 通过）。

## Tests

- `web/src/weights/workspace-chat/composer-dock-layout.test.ts`：三档边界纯函数断言（#775 时 0 预测量走
  wide、边界值 379/380/639/640；#781 改为 0→narrow、边界 399/400，见 `keel-composer-dock-en-evidence`）。
- `web/src/screens/composer-dock-layout-geometry.test.tsx`（headless 像素几何，TUI `test.skip`）：
  390 / 768（289 两栏）/ 480 / 1024 / 1280 五个真实 App 壳用例，逐项断言：
  控件都在 `composer-surface` 内不裁切、同带控件不重叠、390 单行 ≤44 且 44 触控、390 完全访问不溢出、
  narrow 上下文填充（邻接间隙 ≤8）、480/1024 两行（rowTop 在上、context 在下、value/meter/percent/
  remaining 垂直同带、meter≥60/100）、1280 单行 ≤32 且模型→上下文间隙 ≤12（旧 281）。
- 既有绿：`weights.tui.test.tsx` 57/57；`conversation.web.test.tsx`（`--target web`）对话框控件 2/2 +
  768 忙碌 1/1；`open-intelligent-render` 等不受影响（见 PR 测试输出）。
- 基线可失败证明：新几何用例在 `308ad37c6` 上必失败（旧 1280 模型→context 281 px > 12；旧 480/1024
  无 `composer-dock-row-top`；旧 390 完全访问溢出），fix 后 5/5 通过。

## Evidence

- 打包 web 构建（`nsh package --target web`）+ Playwright/Chromium（`?fixture=1`）在 **11 档窗口宽度**
  （320/390/480/640/768/900/1024/1100/1200/1280/1440）before/after 截图与 DOM 几何：
  `/private/tmp/keel-comp-diagnose/before/`、`/final/`（各含 `*-geometry.json` 与 `*-<w>-composer.png`）。
- 关键量化（before → final）：
  - 1280：模型 530..736、上下文 1017..1167 → 744..1167（空档 281 → 8 px；meter 93 → 220）；
  - 1024：上下文 761..911 → 530..983（两行，无空档；meter 93 → 305）；
  - 480：上下文 263..413 → 41..439（两行；完全访问 421..485 溢出 → 375..439 壳内）；
  - 390：上下文 127..277 → 89..281（填充；完全访问 260..349 壳内）；
  - 768（composer 289）：上下文 528..660 → 516..663（填充；完全访问 757 溢出 → 667..731 壳内）；
  - 320：完全访问右缘 330（控件行 279）→ 两行 + narrow 填充后壳内（需在真机/打包复测确认，见 PR）。

## Non-goals

- 不改模型选择器对话框、访问模式菜单项、`PATCH /v1/sessions/{id}/access-mode` 契约或 #745 的状态机。
- 不改 composer 输入区/工具栏（`ComposerFooter`）几何；不改 `composer-surface` padding/圆角。
- 不新增 i18n key（复用 #745 的 `composer.context.*` / `composer.accessMode.*`）。

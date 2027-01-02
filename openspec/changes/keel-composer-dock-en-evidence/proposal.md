# Proposal: keel-composer-dock-en-evidence (#781)

> 来源：PR #780（#775 composer 顶行自适应布局）独立复核 follow-up
> `jixoai/keel#781`。基线 `origin/main` @ `eabaec896`。分支
> `fix/composer-dock-781`，worktree `/private/tmp/keel-781-composer-followup`。

## Why

PR #780 的 `keel-composer-dock-row-layout` 复核（VERDICT MERGE 的残余 P2/P3）：

1. **en locale 未覆盖（P2）**：几何测试只跑 zh-CN
   （`web/src/screens/composer-dock-layout-geometry.test.tsx:28` locale zh-CN）。
   headless 复测 en + 320 + Full access：context 仅 71 px，`2%` 与按钮/「Full
   access」重叠；en mid 边界 composer 380–395（`composer-dock-layout.ts` 的
   `DOCK_NARROW_MAX_PX=379` / `DOCK_WIDE_MIN_PX=640`）row1 溢出 controls ~6 px
   （模型 + 间隙 + 访问模式 > controls 宽）。CI 注释称「widest = 完全访问」，对 en
   （`Full access` 更长）不成立。
2. **证据未入库（P2）**：before/after 只在 `/private/tmp/keel-comp-diagnose/`；change
   内无 `evidence/`；`before-geometry.json` 无 320；`final/` 只 6 档 + final320=7
   不是「11 档」；PR 正文数字失真（22 测 vs 57、5/5 失败 vs 6/6、旧 base/commit）。
3. **首帧闪宽版（P3）**：`composer-dock-layout.ts:45-47` `width=0` 走 wide，窄设备
   （390/768）首帧闪一下宽版再跳 narrow；应让 `width=0` 走 narrow（或首帧不渲染）。

## What changes

- **en 宽度适配（实测驱动）**：
  - **320 + Full access（context 71 px 重叠）**：`ComposerAccessModeControl` 的新增
    可见标签阈值。`composer-dock-layout.ts` 导出
    `DOCK_COMPACT_ACCESS_MAX_PX = 299` 与纯函数 `composerDockAccessCompact(width)`；
    composer ≤ 299 时 "Full access" 的可见标签换成新增 locale key
    `composer.accessMode.fullShort`（en `Full`，zh-CN 与全称同为 `完全访问`）。
    a11y 名称 / 菜单项仍为完整 `Full access`。实测（headless）：en 320 的
    full access 按钮 115 px 缩为 `Full` 67 px，context 由 71 回到 119 px，
    percent 195..208 在 context 89..208 内，与按钮 212..279 不再重叠；zh-CN
    完全访问保持 67 px 不变。选 299 是因为整 11 档中只有 320（composer 264）
    在 300 以下；390（334）仍显示完整 `Full access` 且实测不重叠。
  - **en mid 380–395（row1 溢出 ~6 px）**：`DOCK_NARROW_MAX_PX` 由 379 调为
    **399**，`DOCK_WIDE_MIN_PX` 保持 640。实测（headless）：en mid row1 需要
    模型 237 + gap 8 + Full access 115 = 360 px；composer 380/384 的 controls 只有
    354/358 px（溢出 6/2 px），386 是零余量边界，400 的 controls 374 px 有 14 px
    余量。因此 mid 从 400 开始（旧 380–399 归 narrow 单行，实测 380/384/395 的
    context 137..206 px 且无重叠）。zh-CN 380–399 也走 narrow，实测无回归：App 壳
    headless 在窗口 436/440/451/456（composer 380/384/395/400）下 380/384/395
    保持 narrow 单行、「完全访问」在 controls 内，400 进 mid 两行；打包 Chrome
    evidence 同样捕获 zh-CN 436/440/451/456。
  - **defensive mid row**：`row-top` 里模型控件包一层 `flexShrink: 1, minWidth: 0`，
    access 控件保持 `flexShrink: 0` 且最后渲染：长模型名先让位，而不是把 access
    按钮顶出控件行。实测 composer 400（controls 374）+ 长模型名
    `DeepSeek V4.1 Flash Preview Experimental 2027 · High`（358 px headless）：
    wrapper 缩到 251 px（zh 299 px），但 Button 的居中内容会把 label 画到按钮外
    （en label x -45..313，access 从 267 开始），所以 `ComposerModelControl` 的
    非 iconOnly Button 加 `justifyContent: "flex-start", overflow: "hidden"`：icon
    与 label 起点留在按钮内，label 在按钮右缘裁切。不影响现有 480/1024 几何（模型
    仍 237/217 px，内容本来就左起）。
  - **width = 0 首帧**：`composerDockLayout(0)` 改为 **narrow**（理由：390/768 窄设备
    首帧不能闪宽版；桌面首帧只短暂显示窄版一帧，测量后下一帧即进入真实档；
    用 `windowSize()` 推定会引入第二个宽度源并让 768 两栏 composer 289 px 误判）。
    `composerDockAccessCompact(0)` 同步为 true，首帧即窄版 + 紧凑标签。
- **测试**：`composer-dock-layout-geometry.test.tsx` 增加 en 用例（320 + Full
  access、390 + Full access、composer 380/384/395/400 的 row1 断言，含 399→400
  档位切换），保留 zh-CN 现有 5 例全绿；`composer-dock-layout.test.ts` 更新
  `width=0` 新语义、narrow 边界（380/384/395/399）与 compact 标签阈值；
  `weights.tui.test.tsx` 新增 `composer-dock` pre-measure（width 0）窄首帧用例，
  断言无 row-top、无模型可见 label（icon-only）、meter/remaining 严格在 value 行
  之下（宽/中档 inline 同带会失败）；`weights.harness.tsx` 增加 `mid-long-model`
  （composerWidth 400 + 长模型名 + Full access）供 composer 400 长模型名几何用例；
  `composer-dock-layout-geometry.test.tsx` 同步覆盖 zh-CN 380/384/395/400 边界。
  负向证明（在 eabaec896 旧布局 + 旧 controls 代码上实跑同一套 6 个 en 用例）：
  3/6 失败——en 320 在 compact label 断言 `expected "Full access" to be "Full"`
  先失败；en 380/384 在 row1 溢出 `expected 401 <= 396/400` 失败；en 390（composer
  334，完整标签可容纳）与 en 395/400 在旧布局也通过；修复后 17/17 通过。
- **证据入库**：`openspec/changes/keel-composer-dock-en-evidence/evidence/` 放
  `capture.mjs` + before/after 截图与几何 JSON（11 档窗口
  320/390/480/640/768/900/1024/1100/1200/1280/1440 × en/zh-CN，dark；另
  en/zh-CN 均捕获 mid 边界 436/440/451/456 → composer 380/384/395/400）+
  README（命令、head 绑定、实测数字、进程回收、限制）；before 用 eabaec896 干净树
  构建，after 用本分支代码 head 干净树重打包。
- **OpenSpec**：`keel-composer-dock-en-evidence` change（proposal + tasks +
  `composer-dock-controls` delta：en 宽度 + 首帧不闪宽版）；同时修订仍活跃的
  `keel-composer-dock-row-layout` delta（narrow ≤399 / mid 400–639 / width 0 走
  narrow，替代旧 ≤379 / 380–639 / width 0 走 wide）及其 proposal/tasks 注记，
  避免两个 change 归档后在同一 capability 留互相矛盾的 MUST。

## Non-goals

- 不改 composer 输入区/工具栏/模型选择器/访问模式菜单契约；不改后端。
- 不重做三档信息结构（narrow 单行 / mid 两行 / wide 单行），只调阈值与 en 适配和
  首帧语义。
- 不在本 change 里修 #773 预览适配器或其它 issue。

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

- **en 宽度适配**：
  - `composer-dock-layout.ts`：按 en 最宽标签实测调整 tier 边界（例如
    `DOCK_NARROW_MAX_PX` / `DOCK_WIDE_MIN_PX` 取 en 实测可容纳值；需先量 en
    320/390/mid 边界 380/395 等实际宽度，不能凭猜），或让 access 控件在 mid 行按
    可用宽度自适应（如 access label 在 mid 行溢出时缩略/截断，或在 `row-top`
    用 `flexShrink` 允许模型让位）；以几何断言实测为准。
  - `composer-dock-layout.ts`：`width = 0` 首次测量前走 **narrow**（不再走 wide），
    窄设备首帧不闪宽版；桌面首帧短暂窄版可接受（由测量下一帧变 wide），或按
    `windowSize()` 推定 —— 二选一并写明理由；对应测试更新。
- **测试**：`composer-dock-layout-geometry.test.tsx` 增加 en locale 用例（320 +
  Full access、390、en mid 边界 380–395），断言 context/percent/access 不重叠、
  不溢出 controls/composer；`composer-dock-layout.test.ts` 更新边界断言（若阈值改）
  与 `width=0` 新语义；保留 zh-CN 现有 5 例全绿；负向证明（旧阈值 / 旧 width=0
  语义在 en 用例失败）。
- **证据入库**：`openspec/changes/keel-composer-dock-en-evidence/evidence/` 放
  before/after 截图与几何 JSON（覆盖 320/390/480/640/768/900/1024/1100/1200/1280/1440
  档 + en/zh 关键档；脚本生成，含 `capture.mjs` 或复用 `keel-comp-diagnose` 脚本），
  README 写清命令、绑定 code head、数字（PR body 数字同步修正：不写 57/6/6）。
- **OpenSpec**：`keel-composer-dock-en-evidence` change（proposal + tasks +
  `composer-dock-controls` delta：en 宽度 + 首帧不闪宽版）。

## Non-goals

- 不改 composer 输入区/工具栏/模型选择器/访问模式菜单契约；不改后端。
- 不重做三档信息结构（narrow 单行 / mid 两行 / wide 单行），只调阈值与 en 适配和
  首帧语义。
- 不在本 change 里修 #773 预览适配器或其它 issue。

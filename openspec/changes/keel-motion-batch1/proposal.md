# Proposal: keel-motion-batch1

> 增量批次：#149「组件级共享元素动画：随时间持续打磨，每版合并一批」的第 1 批。
> 本 change 记录已由 PR #154（main `3a474af5`）合并的组件级动效基座，并在
> fix-forward 中修正证据口径与 Sheet/reduced-motion 缺口。页面级动效不在本批。

## Why

#149 要求按核心设计规范补动画：先组件级、再页面级；每批一个 PR，附
before/after 帧、`prefers-reduced-motion` 证据与「无长任务」性能说明，且组件库
提供统一 API，不在页面里散落 transition 字符串。批次 1 已落地 `useMotion()`、
按压/悬停反馈与 Dialog/AlertDialog 入口，但合并后的复核发现三处不实：

1. 证据把 Dialog 的 before 写成「无淡入」。实际 `cd26376d` 的 `dialog.tsx`
   已写死 `animation="fade"`（`geometry.json` 的 before `enteringOpacity` 为 0
   ——首帧布局前；`firstPainted` 约 0.05），before/after 稳定帧逐字节相同；真实
   增量只有 reduced-motion 下 `fade → none` 与统一入口。
2. 批次没有对应的 OpenSpec change，验收无法回溯到规格。
3. 覆盖率表把 Sheet 写成「同一 overlay-motion 入口」，但 `sheet.tsx` 既没有
   传 `animation`，也没有调用 `useMotion()`；`nsh/base` 0.9 的 `SheetProps`
   没有 `animation` 字段（原生 `SheetMotion` 自己处理减弱动态），该声明不成立。

同批复核还发现：证据的 `UNCOVERED=0` 是手写空数组的同义反复；crop 用
`getBoundingClientRect()`（含 transform）导致 before/after 不可像素对照；
减弱动态的「时长 0」断言被运行时全局 `.nsh-reduce` 掩盖；任务卡有悬停抬升但
没有 `onPress`（假提示）；玻璃卡过渡 `transform` 会逐帧重栅格化；
reduced-motion 对话框页没有 `pageerror` 监听；after-SHA 不可达；证据端口与其它
脚本冲突；缺少「按压不丢焦点环」的证据。

## What Changes

### 1. 动效契约（`ui-kit`）

`useMotion()` 是组件动效的唯一入口：时长/曲线只读既有 `motion` 令牌
（`fast=120ms`、`ease.standard`），只动画 `transform`/`opacity`；减弱动态下时长归
零、`active()` 去掉 transform、`lift()` 返回 `null`、`overlayAnimation()` 返回
`"none"`。玻璃面（`backdrop-filter`）只过渡 opacity，不逐帧重栅格化。

### 2. 覆盖层入口

`Dialog` / `AlertDialog` 把 `animation={useMotion().overlayAnimation()}` 交给原生
层（正常 `fade`、减弱动态 `none`）。`Sheet` 的开合是原生 `SheetMotion`（滑入 +
遮罩淡入），`nsh/base` 0.9 的 `SheetProps` 没有 `animation` 入口，不能转发
`overlayAnimation()`；其减弱动态由原生 `reduceMotion()` 直接收敛。覆盖率表按此
如实声明，不再写「Sheet 同一入口」。

### 3. 反馈面

- Button：`activeStyle` 为极小 scale + opacity（link 保持纯透明度）。
- 会话行与 books `PressRow`：scale + opacity，只走 transform/opacity。
- Card：新增可选 `hoverStyle`/`activeStyle`/`focusStyle`/`onPress`；玻璃卡只声明
  opacity 过渡。
- 任务卡（board task card）：撤回 #154 的 1px 悬停抬升——卡片没有 `onPress`，
  抬升是假的可点击提示；回归为纯容器。
- 按压面（Button/行）保持键盘焦点环：`activeStyle` 只覆盖 opacity/transform，
  不声明 outline。

### 4. 证据口径（脚本生成）

- `design/motion-evidence/batch1/` 的 README/report/geometry 统一声明：Dialog 在
  before 构建已淡入（逐帧首个已绘制帧约 0.05，旧证据 40ms 单帧为 0.152574），
  正常动态下两构建稳定帧 sha256 相同；
  reduced-motion 下 before `fade`、after `none`。
- 覆盖率 `UNCOVERED=0` 由磁盘上的 before/after 帧与断言结果计算，不再使用手写
  空数组。
- crop 由 `offsetWidth/offsetHeight` 与静止态 rect 推导固定 clip，before/after
  同一 viewport 矩形。
- 减弱动态断言改为状态（无 transform、opacity-only 按压、对话框 `_modal.animation
  === "none"`、Sheet 首帧即稳定），不再用被 `.nsh-reduce` 掩盖的 computed
  duration。
- 新增 Sheet（board queue 筛选）正常/减弱动态证据与「按压不丢焦点环」断言。
- 端口改用 `13693`（grep `web/scripts/*.mjs` 与 `scripts/*.mjs`：13691/13692/
  13695/13696/13697 已占用；仅 127.0.0.1、脚本退出即释放）。
- evidence 构建提交必须显式传入并校验可达：before `cd26376d`、after 为实际
  打包的源码提交（本 fix-forward 的代码提交），不再出现 force-push 后不可达的
  `5baddcb5`。

## Capabilities

### New Capabilities

- 无（本批把契约写进既有 `ui-kit`）。

### Modified Capabilities

- `ui-kit`：新增动效契约、减弱动态一致性、玻璃面过渡、覆盖层入口与焦点环优先级
  要求。

## Impact

- 代码：`web/src/ui/kit/tokens.ts`（`useMotion()`）、`button.tsx`、`card.tsx`、
  `dialog.tsx`、`alert-dialog.tsx`、`sheet.tsx`（契约注释 + 新增
  `board-filter-sheet-panel` testID 测试钩子，无行为变化）、
  `session-list.tsx`、`books/common.tsx`、`board/task.tsx`（撤回悬停抬升）。
- 证据：`web/scripts/motion-batch1-evidence.mjs`、
  `design/motion-evidence/batch1/`。
- 测试：`motion.test.tsx`、既有 kit/board/books/settings 套件。
- 无布局/尺寸/图标/文案/行为变更；无新依赖；页面级动效留给后续批次。

## Reference

- #149（长期动效路线，保持 open）。
- PR #154（批次 1，merge commit `3a474af5`）。
- 本 change 的 fix-forward PR（修正证据与 Sheet/reduced-motion 口径）。

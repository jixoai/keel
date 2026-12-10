# Tasks: keel-motion-batch1

> 本批是 #149 的第 1 批（组件级基座），由 PR #154 合并（`3a474af5`）；
> fix-forward PR 修正证据口径与 Sheet/reduced-motion 缺口。页面级动效不在本批。

## 1. 动效基座

- [x] 1.1 `web/src/ui/kit/tokens.ts`：新增 `useMotion()`，四个方法只读既有
      `motion` 令牌（`fast=120ms`、`ease.standard`）：`transition()` /
      `active()` / `lift()` / `overlayAnimation()`。
- [x] 1.2 减弱动态：`reduceMotion()` 为真时 `transition()` 时长归零、`active()`
      去掉 transform、`lift()` 返回 `null`、`overlayAnimation()` 返回 `"none"`。
      证据：`motion.test.tsx` 的 harness 读回
      `true|0|none|none|none`（正常态 `false|120|scale(0.98)|translateY(-1px)|fade`）。
- [x] 1.3 只动画 transform/opacity；玻璃卡（`backdrop-filter`）只过渡 opacity，
      避免逐帧重栅格化（fix-forward 修正 `card.tsx`）。

## 2. 反馈面

- [x] 2.1 Button：`activeStyle` 改为极小 scale + opacity（link 保持纯透明度），
      按钮本体声明 `feedback.transition()`。
- [x] 2.2 会话行与 books `PressRow`：`activeStyle` 统一为 scale + opacity，行声明
      `feedback.transition()`。
- [x] 2.3 Card：新增可选 `hoverStyle` / `activeStyle` / `focusStyle` / `onPress` /
      `focusable`；只有交互卡声明 transition，纯容器保持运行时默认。
- [x] 2.4 任务卡（`board/task.tsx`）：撤回 #154 的 `hoverStyle={feedback.lift()}`
      —— 卡片没有 `onPress`，抬升是假提示（fix-forward）。
- [x] 2.5 按压不丢焦点环：`activeStyle` 只声明 opacity/transform，不声明
      outline；浏览器证据在焦点态按住 Button 与会话行，断言 outline 仍为
      `solid 2px` 且 transform 已生效。

## 3. 覆盖层

- [x] 3.1 Dialog / AlertDialog：原生层 `animation` 统一取
      `useMotion().overlayAnimation()`（正常 `fade`、减弱动态 `none`）。
- [x] 3.2 Dialog 进入不位移：卡片仍由 flex 居中，进入过程 rect 不变；焦点在层内，
      Esc 关闭。
- [x] 3.3 Sheet：开合是原生 `SheetMotion`（滑入 + 遮罩淡入），`nsh/base` 0.9 的
      `SheetProps` 没有 `animation` 字段，不能转发 `overlayAnimation()`；
      覆盖率表如实声明「Dialog/AlertDialog 统一入口；Sheet 原生 motion」。
      reduced-motion 由原生 `reduceMotion()` 直接收敛，浏览器证据断言首帧即稳定位，
      TUI `motion.test.tsx` 断言 Sheet 在减弱动态下仍可开/关。

## 4. 证据与验收

- [x] 4.1 `design/motion-evidence/batch1/`：脚本生成的 README/report/geometry，
      before=`cd26376d`（批次前）、after=实际打包源码提交；两个提交必须显式传入
      并经 `git cat-file`/祖先检查可达。
- [x] 4.2 更正 Dialog 口径：before 构建已写死 `animation="fade"`（进入透明度
      约 0.05，旧证据 40ms 单帧为 0.152574），正常动态稳定帧 before/after sha256 相同；
      真实增量是 reduced-motion
      下 `fade → none` 与统一入口。不再写「无淡入 → 淡入」。
- [x] 4.3 `UNCOVERED=0` 由磁盘上的 before/after 帧与断言结果计算；删除手写空数组
      与 `addCheck(..., true, null)`。
- [x] 4.4 crop 由 `offsetWidth/offsetHeight` 与静止态 rect 推导固定 clip，
      before/after 使用同一 viewport 矩形并逐值断言。
- [x] 4.5 减弱动态不再以 computed duration 作判据（运行时 `.nsh-reduce` 会掩盖）；
      改断言状态：无 transform、opacity-only 按压、原生 `animation` 值、
      Sheet 首帧几何。
- [x] 4.6 证据端口改为 `13693`（grep `web/scripts/*.mjs` + `scripts/*.mjs`；
      13691/13692/13695/13696/13697 已占用），仅 127.0.0.1、脚本退出即释放。
- [x] 4.7 证据脚本种子：`nsh package --target web` 的两个构建、`nsh test` 受影响
      文件逐条通过、`nsh check` 通过。

## 5. 回归

- [x] 5.1 布局/尺寸/图标/文案/行为不变：证据断言布局盒不变；`git diff` 只含
      motion 相关样式、注释、测试、证据与 OpenSpec 文件。
- [x] 5.2 既有套件：kit motion/overlay/container/basic/styles、board TUI/web、
      books TUI、settings-models web、gallery TUI 逐文件跑绿。
- [x] 5.3 `openspec validate keel-motion-batch1 --strict` 通过。

## 6. 复核补正（#164 复核轮）

- [x] 6.1 Sheet 在 1280 也有：`board/queue.tsx` 的 `<Sheet>` 无条件渲染，桌面用
      队列的 `/` keymap 打开（筛选按钮是手机入口）。证据补 1280 的正常/减弱动态
      Sheet 帧与断言（travel 200 / 0），删除「1280 为内联 FilterBar，无 Sheet」。
- [x] 6.2 spec 的 `useMotion()` 要求限定在「本批新增/改动的交互面」；仓库既有的
      transition 字面量列为 batch-2 债务（见 `design.md` §D8 与
      `keel-motion-batch2`）。
- [x] 6.3 玻璃卡规则有活体证据：gallery 的 `Card · press` 单元渲染真实交互 Card，
      after 构建实测 `transition-property: opacity`（不含 transform）且按压面只
      改 opacity；before 构建无该单元，记为 absent。
- [x] 6.4 后续批次路线迁到 `openspec/changes/keel-motion-batch2/`，本 change 的
      任务 100% 完成、可归档。


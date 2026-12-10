# Design: keel-motion-batch1

> 决策记录：批次 1 的动效契约、平台边界与证据口径。任何一条被推翻时，先改本文件
> 与 `specs/ui-kit/spec.md`，再改实现。

## D1. 唯一入口与令牌

组件动效只通过 `useMotion()` 取片段；时长/曲线只从 `motion` 令牌读
（`fast=120ms`、`ease.standard=cubic-bezier(0.2, 0, 0, 1)`）。页面不写 transition
字符串，也不自带第二套时长表。`useMotion()` 是 `reduceMotion()` 的响应式读取，
系统设置变化无需每组件挂监听。

被拒绝的方案：每个组件各自声明 `transitionProperty`/`duration`。理由：reduced
motion 会散落成 N 处各自判断，且时长/曲线无法统一回归。

## D2. 只动画 transform/opacity（玻璃面只动 opacity）

反馈必须像反馈：按压/悬停只改变视觉盒内的 `transform`/`opacity`，不改布局盒。
`Card` 是 `backdrop-filter` 玻璃面：对其做 transform 过渡会让浏览器逐帧重栅格化
模糊背景，因此 `Card` 只声明 `transition("opacity")`；若调用方给 transform 面，
它立即生效、不做逐帧插值。颜色/边框的强调不属于本批的过渡属性。

被拒绝的方案：给玻璃卡加 `will-change: transform` 或 `PerformanceObserver` 长任务
测量来“证明没问题”。理由：长任务测量在 CI 机器上不稳定，且不能改变逐帧栅格化的
事实；直接去掉 transform 过渡是更小的承诺。

## D3. 覆盖层入口：平台有 `animation` 才转发

`Dialog`/`AlertDialog` 的原生层接受 `animation: "slide" | "fade" | "none"`，统一
传 `useMotion().overlayAnimation()`（正常 `fade`、减弱动态 `none`）。卡片仍由 flex
居中，进入过程不用 transform，所以 native fade 不会破坏居中。

`Sheet`（`nsh/base` 0.9）的 `SheetProps` **没有** `animation` 字段：原生
`Sheet` 把内部 dialog 层固定为 `ModalAnimation::None`，滑入/遮罩淡入由
`SheetMotion` 自己完成，并在 `reduceMotion()` 为真时直接落到终态。因此：
- 不伪造 `animation` 属性（会报 unknown prop，或在类型层失败）；
- 覆盖率表写「Dialog/AlertDialog 统一入口；Sheet 原生 motion」，并单独证明
  Sheet 的 reduced-motion parity（首帧几何）；
- 若上游未来提供 `animation` 入口，在 batch 2 把它接到 `overlayAnimation()`。

被拒绝的方案：把 Sheet 改写成基于 Dialog 的自定义面板。理由：会丢掉原生
detents/swipe/焦点语义，超出批次范围，也不是「不发明行为」。

## D4. 减弱动态：断言状态，不断言 computed duration

运行时全局 `.nsh-reduce .nsh-v { transition: none !important; animation: none
!important }` 会把所有 computed duration 归零，因此「duration === 0s」不能证明
组件的片段正确。判据改为：
- 片段层：`motion.test.tsx` 的 harness 读回 `true|0|none|none|none`；
- 浏览器层：按住的元素 `transform === "none"`、`after` 构建的按压仍有 opacity 反馈；
- 覆盖层：原生 `_modal.animation` 在 after 构建为 `"none"`（before 为 `"fade"`）；
- Sheet：首帧 y 与稳定 y 相同（无滑入）。

## D5. 焦点环优先级

原生状态顺序是 checked → hover → focus → active（后者覆盖前者的同名属性）。
`activeStyle` 只声明 `opacity`/`transform`，不声明 `outline*`，所以按下已聚焦的
Button/行时焦点环仍由 `focusStyle` 绘制。证据在 1280/390 各按住一次，断言
`outline-style: solid`、`outline-width: 2px` 与 transform 同时存在。

被拒绝的方案：把焦点环复制进 `activeStyle`。理由：未聚焦的鼠标按压会因此显出
焦点环，制造错误状态。

## D6. 反假提示

悬停反馈只在元素真的有动作（`onPress`）时出现。`BoardTaskCard` 没有 `onPress`，
#154 的 1px lift 作为「假的可点击提示」被撤回；卡片回到纯容器，不声明 transition。
`Card` 的交互 API 保留给真正可按的卡片。

## D7. 证据口径

- **provenance**：before/after 的源码提交必须显式传入（`E2E_BEFORE_COMMIT` /
  `E2E_AFTER_COMMIT`），并断言在本仓库可达、且是 HEAD 的祖先。force-push 后
  不可达的 SHA 不能再出现在报告里。
- **对话框**：before 已写死 `animation="fade"`；正常动态的稳定帧 before/after
  sha256 相同，报告把它们标为「未变」而不是「新增淡入」。真实增量是 reduced
  motion 下原生 `animation` 从 `fade` 变 `none`。
- **crop**：以静止态 `offsetWidth/offsetHeight` + 同一 viewport rect 推导固定
  clip；before/after 的 clip 逐值断言相同。任务卡两构建的布局/transform 相同，
  文本亚像素渲染可能有 ≤7/255 的差异，不声称逐字节相同。
- **覆盖**：`UNCOVERED` 由磁盘上声明的 before/after 帧与对应断言结果计算；
  删除手写空数组和 `addCheck(..., true, null)`。
- **端口**：证据脚本使用 13693（仅 127.0.0.1，退出释放）。13691/13692/13695/
  13696/13697 已由兄弟证据脚本占用；13698/13699 是 `scripts/keel-storage-e2e`。
  选口前已 grep `web/scripts/*.mjs` 与 `scripts/*.mjs`。
- **批次边界**：每批一个 PR；本 change 只记录批次 1，不把页面级动效混进来。

## D8. 既有 transition 字面量：不是本批合规，是 batch-2 债务

规格的要求限定在**本批新增/改动的交互面**。仓库仍有既有的手写过渡（均在批次 1
合入前就存在），它们**不满足** `useMotion()` 契约，留给批次 2 收编：

| 位置 | 过渡 | 说明 |
|---|---|---|
| `web/src/ui/kit/components/switch.tsx:63-65` | `transform, background-color` · 120ms · `ease-out` | 拇指位移；`transform` 非玻璃面，可保留位移但应走令牌 |
| `web/src/ui/kit/layout/composer-dock.tsx:222-224` | `border-color, background-color` · `motion.fast` · `ease-out` | 颜色过渡，可收编到 `transition("opacity")` 之外的颜色面 |
| `web/src/ui/kit/layout/settings-shell.tsx:291-292` | `background-color` · `motion.fast` | rail 选中面 |
| `web/src/ui/kit/layout/resizable.tsx:157-159` | `opacity` · `motion.fast` · `ease-out` | 手柄线 |
| `web/src/ui/kit/layout/sidebar.tsx:194-196` | `width, opacity` · 200ms · `ease-out` | 折叠/展开（issue #149 路线 2 明确项） |
| `web/src/ui/primitives.tsx:370-372` | `opacity, background-color` · `motion.fade` | `pressTransition` |
| `web/src/screens/messages.tsx:1080-1081` | `opacity` · `motion.base` | 消息出现 |
| `web/src/open-intelligent/ui/selection.tsx:161-163` | `transform, background-color` | 选区面（非 kit 目录） |

规则：这些点在 batch 2 逐个收编（或明确豁免并写理由）；在收编前，交互面的新
改动 MUST 使用 `useMotion()`，MUST NOT 以「仓库已有先例」为理由新增字面量。
`width` 过渡（侧栏）是唯一需要新 `MotionProperty` 的例外，batch 2 要先扩
`MotionProperty` 或显式记录 `width` 只用于折叠/展开。

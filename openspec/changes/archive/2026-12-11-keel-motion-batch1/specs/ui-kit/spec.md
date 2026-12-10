# ui-kit delta (keel-motion-batch1)

## ADDED Requirements

### Requirement: 本批新增/改动的交互面只走 useMotion() 与 motion 令牌

**范围**：本批新增或改动的交互面（`Button`、会话行、books `PressRow`、
`Card` 的可选反馈 API、`Dialog`/`AlertDialog` 的原生入口）。要求 MUST NOT 被读成
全仓规则：仓库仍有既有的 transition 字面量（`switch.tsx`、`kit/layout/composer-dock.tsx`、
`kit/layout/settings-shell.tsx`、`kit/layout/resizable.tsx`、`kit/layout/sidebar.tsx`、
`src/ui/primitives.tsx`、`src/screens/messages.tsx`、
`src/open-intelligent/ui/selection.tsx`），它们是 batch-2 债务（`design.md` §D8 与
`keel-motion-batch2`），MUST NOT 被本要求判为合规。

上述批次的交互面反馈 MUST 通过 `useMotion()` 取得样式片段，MUST NOT 另写
`transitionProperty`/`transitionDuration` 字符串或第二套时长表。时长与曲线
MUST 只读 `motion` 令牌（`fast=120ms`、`ease.standard`），MUST NOT 写死新的数值。
反馈 MUST 只改变 `transform` 与 `opacity`，MUST NOT 改变布局盒、尺寸、图标或文本。

`reduceMotion()` 为真时，`transition()` 的时长 MUST 为 0、`active()` MUST 去掉
transform（只留 opacity）、`lift()` MUST 返回 `null`、`overlayAnimation()` MUST
返回 `"none"`；交互本身（按压、开合、关闭、焦点）MUST 保持可用。

#### Scenario: 正常动态片段

- **WHEN** 系统未要求减弱动态，组件读取 `useMotion()`
- **THEN** `transition()` 返回 120ms + `cubic-bezier(0.2, 0, 0, 1)`，
  `active(0.98)` 返回 `scale(0.98)` + opacity，`lift()` 返回 `translateY(-1px)`，
  `overlayAnimation()` 返回 `"fade"`

#### Scenario: 减弱动态片段

- **WHEN** 系统要求减弱动态
- **THEN** `transition().transitionDuration` 为 0、`active()` 无 transform、
  `lift()` 为 `null`、`overlayAnimation()` 为 `"none"`
- **AND** 按压仍产生 opacity 反馈，Dialog/Sheet 仍能打开与关闭

#### Scenario: 反馈不移动布局

- **WHEN** 在会话行、Button 或任务卡上按压/悬停
- **THEN** `offsetWidth`/`offsetHeight` 与静止态相同（`getBoundingClientRect()`
  可以被 `scale()` 改变，不得作为布局判据）

### Requirement: 玻璃面只过渡 opacity

带 `backdrop-filter` 的玻璃面（`Card` 及其消费者）MUST 只声明 opacity 过渡；
MUST NOT 对 transform 做逐帧插值，因为那会让浏览器每帧重栅格化模糊背景。
玻璃卡上的颜色/边框强调可以立即生效，MUST NOT 以「长任务测量通过」替代该约束。

`Card` 的 `hoverStyle`/`activeStyle`/`onPress` API 在本批引入时**没有产品调用点**：
它是 API 契约，活体证据是 gallery 的 `Card · press` 单元（`testID:
gallery-card-press`），MUST NOT 把该 API 写成已上产品的行为。

#### Scenario: 玻璃卡悬停（gallery 交互单元）

- **WHEN** 指针悬停/按住在 gallery 的 `gallery-card-press`（真实交互 `Card`）上
- **THEN** 该元素的 `transition-property` 只含 `opacity`（不含 `transform`），
  按压面只改 `opacity`，`transform` 保持 `none`，布局盒不变

#### Scenario: 任务卡是容器

- **WHEN** 指针悬停在没有 `onPress` 的 `BoardTaskCard` 上
- **THEN** 卡片没有 hover 抬升、没有 transition、`transform` 保持 `none`

### Requirement: 覆盖层进入入口与减弱动态一致

`Dialog`/`AlertDialog` MUST 向原生层传
`animation={useMotion().overlayAnimation()}`：正常动态 `fade`，减弱动态 `none`。
进入过程 MUST NOT 位移卡片，焦点 MUST 进入层内，Esc MUST 关闭。

`Sheet` 的开合 MUST 使用原生 `SheetMotion`（从 `side` 滑入 + 遮罩淡入），其减弱
动态 MUST 由原生 `reduceMotion()` 收敛为「首帧即终态」。`nsh/base` 的
`SheetProps` 没有 `animation` 字段时，kit MUST NOT 伪造该属性或声称 Sheet 与
Dialog 走同一 `overlayAnimation()` 入口；覆盖率与证据 MUST 如实写成
「Dialog/AlertDialog 统一入口；Sheet 原生 motion」。

#### Scenario: 正常动态对话框

- **WHEN** 打开设置里的 Provider 配置对话框
- **THEN** 原生层收到的 `animation` 为 `"fade"`，首帧透明度小于 1，稳定后为 1，
  卡片 rect 在进入过程中不变

#### Scenario: 减弱动态对话框

- **WHEN** 在 `prefers-reduced-motion: reduce` 下打开同一对话框
- **THEN** 原生层收到的 `animation` 为 `"none"`，首帧即全不透明，仍可读、Esc 仍关闭

#### Scenario: 减弱动态 Sheet

- **WHEN** 在 `prefers-reduced-motion: reduce` 下打开任务筛选 Sheet
- **THEN** 面板首帧即位于稳定位置（无滑入位移），仍可关闭

### Requirement: 按压不得丢焦点环

交互面的 `activeStyle` MUST NOT 覆盖 `focusStyle` 的 outline 属性
（`outline-style`/`outline-width`/`outline-color`）；按下已聚焦的 Button 或列表行时，
焦点环 MUST 仍然可见，且按压的 transform/opacity MUST 同时生效。

#### Scenario: 焦点态按住会话行

- **WHEN** 键盘焦点落在会话行，指针在行上按下并保持
- **THEN** `transform` 出现 `matrix(0.996…)`，同时 `outline-style` 仍为 `solid`、
  `outline-width` 仍为 `2px`

### Requirement: 只有可按面才有悬停反馈

没有 `onPress` 的表面 MUST NOT 声明 hover 抬升或其它暗示可点击的指针反馈。
`Card` 的 `hoverStyle`/`activeStyle`/`onPress` API MAY 保留给可按卡片，但纯容器
MUST 不声明 transition。

#### Scenario: 非可按任务卡

- **WHEN** 指针悬停在 `BoardTaskCard`（无 `onPress`）上
- **THEN** `transform` 为 `none`、`transition-property` 不含 transform

### Requirement: 动效证据必须可复算且口径如实

动效证据 MUST 由脚本生成；before/after 的源码提交 MUST 显式传入并在仓库中可达
（且为 HEAD 的祖先），MUST NOT 引用 force-push 后不可达的 SHA。
`UNCOVERED` MUST 由磁盘上声明的 before/after 帧与断言结果计算，MUST NOT 使用手写
空数组或恒真断言。像素对照的 crop MUST 使用同一 viewport 矩形（由静止态
`offsetWidth`/`offsetHeight` 推导），MUST NOT 使用被 transform 改变的
`getBoundingClientRect()` 尺寸。减弱动态 MUST 以状态（无 transform、原生
`animation` 值、首帧几何）判定，MUST NOT 以被运行时 `.nsh-reduce` 掩盖的 computed
duration 判定。两构建视觉相同的帧 MUST 标注为「未变」，MUST NOT 叙述成新增的
视觉变化。

#### Scenario: 对话框的 before 口径

- **GIVEN** before 构建的 `dialog.tsx` 已写死 `animation="fade"`
- **WHEN** 比较 before/after 的正常动态稳定帧
- **THEN** 两帧 sha256 相同，报告说明「before 已淡入，本批只统一入口与
  reduced-motion 的 `fade → none`」

#### Scenario: 覆盖率为零

- **WHEN** 证据脚本声明每个改动视觉面所需的 before/after 帧
- **THEN** 任一帧缺失或对应断言失败时 `UNCOVERED` 大于 0 并以非零码退出

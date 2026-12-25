# Proposal: keel-native-header-actions

> 立项：2026-12-23。Issue：jixoai/keel#603（Owner 原生 macOS 实测：顶部右上角按钮全部无法工作）。
> 基线：`origin/main` @ `4c127d8d9`（分支自 `4b2d5efcb` 切出，rebase 到最新 main；evidence 日志在 rebase 前的分支提交 `65b90831e` 采集，见 `evidence/README.md`）。
>
> **状态更新（2026-12-23）：** 上游修复已随 `sg-v2.3.0`（#141 / PR #144）与 nsh 0.11.0
> 交付；`chore/sg-v2.3.0-bump` 把 pin 升到 `sg-v2.3.0` 后，`nsh test --target macos
> src/screens/native-header.test.tsx` 通过（1/1，13.2 s）。#603 的上游阻塞已解除；
> 本 change 保留为原生测试与根因证据记录，issue 关闭由 MainAgent 处理。

## Why

Owner 在原生 macOS 真实窗口里点 NativeShell 顶部右上角的按钮，**全部没有反应**：
声音菜单（`app-chrome-sound`）、通知（`app-chrome-notifications`）、命令面板
（`app-chrome-command`）、模型选择器（`session-model-chip`）、分享
（`workspace-header-share`）、右侧栏开关（`workspace-header-side-pane`）。
TUI 测试（`books.tui.test.tsx`、`app-shell-s2a.tui.test.tsx`）按压同一批控件是绿的，
但那是 terminal host，不是原生窗口；仓库此前**没有任何 `--target macos` 的原生按压
实证**，所以 #603 在合并后一直没被发现。

## 根因（原生 macOS 实测；bisect 复现见下，探针日志未入库）

1. sg `NativeShell` 的顶部栏 `TitleBar` 的 style 由 `toolbarBarStyle()` 提供
   （`third_party/nsh-solid-glass/src/sg/native-shell.tsx:878`），其中
   `height: barHeight()`（`:880`）→ `windowBarHeight(platform.desktop, titleBar().height, insets().top)`
   （`:301-302`）。`titleBar()` 是 `nsh/desktop` 的响应式 memo；同一 `barHeight()`
   也用于侧栏 `sidebarBarStyle`（`:862`）。
2. 这条响应式 style 挂在 **Rust 组件 host** `nsh/base` `TitleBar` 上，
   nsh 0.10.1 会对 host 做 `Op::SetStyle` 拦截（`crates/nsh-core/src/core/components.rs:2702`
   `if self.is_host(id)`）：它只从 `inst.root.attrs` 重新拼 inline style，**不走
   `inst.bound`**。
3. 结果是：在 NativeShell 的 `TitleBar` 槽位（`headerMeta`、`headerActions`、
   `toolbarLeading`、`toolbarActions`）里，**嵌套的 Rust 组件按钮**（nsh/base
   `Button`、kit `IconButton` 等）在 reactive style 更新后**收不到 press**；同一
   slot 里的普通 `View onPress` 仍能触发。
4. 对照实证（`nsh test --target macos`，ScratchShell = 复制 sg `NativeShell`）：
   - `toolbarBarStyle` 用字面量 `height: 44` → `meta-kit` press 触发；
   - `height: barHeight()` / `height: 44 + titleBar().height` → **不触发**（bisect 会话实测；探针日志未入库）；
   - `height: 44 + insets().top`（无 `titleBar()`）→ 触发；
   - `height: windowBarHeight(platform.desktop, 0, 0)`（静态参数）→ 触发；
   - `barFrame` 换成普通 `View`（即使 `desktop={{ windowDrag: true }}`）→ 触发；
   - `windowDrag: false` 包一层 → **不修复**（排除 `window_drag` 吞点击）；
   - 去掉其它 `headerMeta` 引用位置（compact Popover / 手机 More Sheet）→ **不修复**
     （排除 slot 复用）。

## 修复归属（Owner as-is 规则）

这是 **上游 sg + nsh 的 bug，不是 Keel 的 slot 传参/用法错误**：
- sg 侧：`toolbarBarStyle` 把 `titleBar().height` 的响应式读取放进了 `TitleBar` 的
  style 函数。sg 改成**一次性快照** `barHeight`（非响应式）即恢复全部按钮
  （本 change 已实测：同一个 `native-header.test.tsx` 由红转绿，1/1 通过）。
- nsh 侧：Rust 组件 host 上的 reactive style 更新不应丢掉嵌套 Rust 组件按钮的 press；
  `longbridge/nsh` `3adf71b3e`（#6877，0.11.0）在同一 `Op::SetStyle`-on-host 路径上，
  bisect 会话里 nsh nightly 2026-12-22 (`58f2f64`) 仍复现（探针日志未入库），说明不充分。

按 Owner as-is 规则，**不在 Keel 子模块打本地补丁、不改 `third_party/nsh-solid-glass`、
不 fork sg**。本 change 交付：
- 上游 issue：
  - https://github.com/jixoai/nsh-solid-glass/issues/141
  - https://github.com/longbridge/nsh/issues/7518
- target-gated 原生测试 `web/src/screens/native-header.test.tsx`（`nsh test --target macos`
  才注册；TUI/headless 明确 skipped，不算证据）；
- 实证截图与命令日志（`evidence/`）；
- 后续：上游修复后，Keel 以 sg 新 tag / nsh 新版本 pin-bump PR 让该测试转绿并闭合 #603。

## What Changes

- 新增 `web/src/screens/native-header.test.tsx`：原生 macOS 上按压
  `app-chrome-notifications`、`app-chrome-command`、`app-chrome-sound`、
  `session-model-chip`、`workspace-header-share`、`workspace-header-side-pane`，
  断言对应面板/选择器/对话框/侧栏出现；每步写 `evidence/` 截图。TUI/headless
  下 `describe.skip`（`#198/#207`：skipped 不是证据）。
- 新增本 OpenSpec change（proposal/design/tasks/specs 增量 + evidence）。
- **不改** sg 子模块、`web/nsh.json`、`web/nsh.lock`、`third_party/nsh-solid-glass`
  （上游修复后再 pin bump）。
- **不改** 产品代码：根因在上游；Keel 侧无合法 contract 内 workaround
  （`windowDrag:false` 无效；slot 复用非因）。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `native-shell`: 新增原生顶栏按钮按压契约（`headerMeta`/`headerActions` 的每个控件在
  `--target macos` 下必须打开对应面板；TUI 的 press 绿不构成原生证据）。

## Impact

- 测试：`web/src/screens/native-header.test.tsx`（新）。
- 文档/证据：`openspec/changes/keel-native-header-actions/**`。
- 不改：`third_party/nsh-solid-glass`、`web/src/ui/solid-glass.ts`、`web/App.tsx`、
  `web/src/screens/app-chrome.tsx`、`web/nsh.json`、`web/nsh.lock`。

## Non-goals

- 不在 Keel 本地修补 sg `NativeShell` 或 `TitleBar`（Owner as-is；见上）。
- 不把 TUI press 绿当作原生验收（#198/#207、#603）。
- 不在本 change 升级 nsh/sg pin（等上游修复，单独 pin-bump PR）。

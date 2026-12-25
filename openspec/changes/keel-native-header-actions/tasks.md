# Tasks: keel-native-header-actions

## 1. 根因与上游

- [x] 1.1 在原生 macOS 复现 #603：真实 App 中 `app-chrome-notifications` /
  `app-chrome-command` 等 Rust 组件按钮 press 无反应（`native-header.test.tsx`
  基线红，首个超时即 `notifications-panel`）；最终测试断言全部六个控件
  （含 `app-chrome-sound` 打开声音菜单）。在早期 AppHeaderMeta/BarAction 的 bisect 里
  `app-chrome-sound`（`DropdownMenu` 的 Rust trigger press）曾表现不同，说明该
  现象有组件层级差异，以 `native-header.test.tsx` 的原生结果为验收口径。
- [x] 1.2 二分定位：`NativeShell` 的 `TitleBar` 用 `toolbarBarStyle()` 读
  `barHeight()` → `titleBar().height`（响应式）；字面量/静态高度、或把 `barFrame`
  换成 `View` 均恢复 press；`windowDrag: false` 与移除 `headerMeta` 其它引用位置
  均不恢复。bisect 会话里 nsh nightly 2026-12-22 (`58f2f64`) 仍复现、`longbridge/nsh`
  `3adf71b3e` (#6877) 不充分（探针日志未入库）。
- [x] 1.3 给上游开 issue：
  - jixoai/nsh-solid-glass#141
  - longbridge/nsh#7518

## 2. 原生测试与证据

- [x] 2.1 新增 `web/src/screens/native-header.test.tsx`：target-gated（仅
  `--target macos` 注册；TUI/headless `describe.skip`），按
  `app-chrome-notifications`→`notifications-panel`、`app-chrome-command`→
  `command-palette`、`app-chrome-sound`→声音菜单行、`session-model-chip`→
  `session-model-picker`、`workspace-header-share`→`share-dialog`、
  `workspace-header-side-pane`→`session-status-pane`；每步 `writeNativeEvidence`。
- [x] 2.2 基线 red-path 实证（pinned sg + nsh 0.10.1）：
  `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-header.test.tsx` → `exit 1`（`notifications-panel` 8 s 未出现），
  记录 `evidence/before-native-header.txt`。
- [x] 2.3 候选修复实证（sg `barHeight` 一次性快照，仅作证据，**不进 PR**）：
  同测试 `exit 0`，1/1 通过（测试行 12.2 s，日志总计 13.3 s），六张面板截图写入 `evidence/`；记录
  `evidence/after-snapshot-workaround-native-header.txt`。随后恢复 sg 子模块。
- [x] 2.4 TUI 目标不构成证据：`env -u KEEL_AGENT_URL nsh test --target tui
  src/screens/native-header.test.tsx` → `1 skipped`，记录
  `evidence/tui-native-header.txt`。
- [x] 2.5 `evidence/README.md` 写明命令、exit code、截图说明与红/绿路径。
- [x] 2.6 上游修复后复验（2026-12-23，`chore/sg-v2.3.0-bump`）：
  pinned `sg-v2.3.0`（`eaa9a674…`，含 #141/PR #144 TitleBar 高度快照）+ nsh 0.11.0
  （`02c8f4f`）下同一命令 → `exit 0`，`1 passed, 0 failed`（测试行 13.2 s / 日志 15.7 s），
  六个控件全部打开对应面板；#603 上游阻塞解除（PR 只写 `Refs #603`，issue 关闭由
  MainAgent 记录）。复验重拍的六张截图字节不同且会原地改写 evidence，未提交。

## 3. 变更文档与提交

- [x] 3.1 本 change（proposal/design/tasks/specs 增量 + evidence）。
- [x] 3.2 恢复并核对 `third_party/nsh-solid-glass` 无本地改动；
  `web/nsh.json`、`web/nsh.lock` 未改。
- [x] 3.3 提交并开 PR（`Refs #603`，不用 `Closes`；PR 正文写明上游阻塞、
  无 sg pin 补丁、测试与证据先落地、上游修复后 pin-bump 跟进）。不 merge/tag。
  PR #610（`Refs #603`）；上游 jixoai/nsh-solid-glass#141、longbridge/nsh#7518。

## 4. 审查门禁

- [x] A 安全红队：本 change 不改产品传输/权限/秘密面，无新增攻击面；仅新增测试与
  文档。结论：无新增安全面（测试仅 `--target macos` 写 evidence 截图，TUI skip；
  无 logger/secret 改动）。
- [x] B 功能与链路红队：原生 macOS 实证证明六个控件对应面板/选择器/侧栏；
  TUI skip 不冒充证据；未修复处（上游）明确记录，不宣称「完成」。结论：#603
  仍开放（上游阻塞），本 PR 为 `Refs`，测试红在 pinned sg、快照 workaround 绿；
  随后 `sg-v2.3.0` + nsh 0.11.0 bump 复验转绿（2.6）。
- [x] C 视觉与设备红队：六张原生窗口截图（before/after 面板）；Windows 原生未
  实测，标 UNCOVERED。结论：macOS 截图清楚展示各面板；Windows UNCOVERED。
- [x] P0/P1：本 PR 不修复产品（上游阻塞中，PR 为 `Refs` 非 `Closes`），无新增
  P0/P1；#603 保持 open 直到上游修复 + Keel pin-bump。

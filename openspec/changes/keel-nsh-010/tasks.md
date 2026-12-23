# Tasks: keel-nsh-010

> T0 在本 PR 实现并保持绿；T1–T4 只立计划，不在本 PR 写功能代码。
> 每条验证命令都能在没有 CI 的机器上复现；未跑的目标必须标 UNCOVERED。
>
> **状态更新（2026-12-23，sg-v2.3.0 bump）：** 下列 T0 勾选项记录 0.10.0 升级当时的事实；
> 当前 pin 为 **0.11.0**（PR `chore/sg-v2.3.0-bump`：`web/nsh.json` / `web/kit/nsh.json`
> `^0.11.0`、两份 `nsh.lock` `nsh-extra 0.11.0` checksum `sha256-be71f8d9…`、CI/release
> `setup-nsh` `v0.11.0` 与缓存键 `0-0.11.0-ps2-`）。不要把本节的 0.10.0 数值当作现状。
> 0.10.1 是 PR #527 的中间 pin。

## 1. T0 — 工具链与 nshm（本 PR）

- [x] 1.1 `.github/workflows/ci.yml` 的 2 个 web-tests job 与 `.github/workflows/release.yml`
      的 native-macos / native-windows / web-client 三个 job：`native-shell/setup-nsh@v1`
      改为 `with: version: v0.10.0`，安装后断言 `steps.nsh.outputs.version == "0.10.0"`；
      CI 的 `nsh-web-tests-*` 与 release 的 `nsh-native-*` 缓存键从 0.9.0 换到 0.10.0；
      Rust 仍固定 1.100.1。
      验证：`rg -n 'version: v0.10.0' .github/workflows` 5 处；`rg -n '0\\.9\\.0' .github/workflows`
      只剩历史说明；`git diff` 中无残留 `with: version: v0.9.0`。
- [x] 1.2 `web/nsh.json` 的 `nsh-extra` 改为 `^0.10.0`；`web/nsh.lock` 由
      `cd web && nsh update` 重生成，记录 `version: 0.10.0`、
      `checksum: sha256-0f6cbbe929acd115514c2fec4fb2dc323f6346716444c2775683988fc0ef835d`、
      `dir: nsh-extra/0.10.0`。
      验证：`cat web/nsh.lock`；`cd web && nsh check` 0 诊断。
- [x] 1.3 删除 `scripts/patch-nsh-testing-wasm.mjs`、CI shard a 的 patch step、
      `scripts/board-phase2-gates.sh` 的 local 调用，以及 `web/README.md`、
      `web/src/screens/board/board.web.test.tsx`、`openspec/changes/archive/2026-12-16-keel-board-evidence/*`
      的 workaround 文字；统一记为「fixed in nsh 0.10.0」。
      验证：`rg -n 'patch-nsh-testing' . --glob '!node_modules'` 无输出；
      无补丁运行 `nsh test --target web src/screens/board/board.web.test.tsx` 11/11。
- [x] 1.4 `scripts/package-native.sh` 的 `nsh package --target macos` 加 `--sign -`，
      保留 0.9 的 ad-hoc 签名（本仓未配置 `updater`，更新包不是本仓验收项）；
      `scripts/package-web.sh`、
      `scripts/package-native.sh`、`scripts/native-client-package` 的版本门从 0.9.x 改为 0.10.x。
      验证：`bash -n scripts/package-web.sh scripts/package-native.sh`；
      `go test ./scripts/native-client-package/...`；
      `nsh package --target macos --arch arm64 --sign - -o <tmp>`（本机或 CI）。
- [x] 1.5 0.10 typings 变更：`node scripts/kit-size-vocabulary.mjs` 重新生成
      `scripts/kit-size-vocabulary.generated.mjs`（0.10 新增 `verticalAlign: dimension`），
      `--check --require-typings` 与 kit-size/icon/imports lint 全绿。
      验证：`node scripts/kit-size-vocabulary.mjs --check --require-typings` →
      `current (89 members)`；其余 kit gate clean；`web/README.md:295` 的 TUI 事实行号
      位移已用 `node site/scripts/check-citations.mjs --update` 刷新（1506 citations）。
- [x] 1.5b 文档：`web/README.md`（pin 0.10.0 + 0.10 适配行 + 删除 workaround 段）、
      `docs/WEBUI.md`（pin/缓存键/适配）、`NEEDS.md`、`design/UI-DIRECTION.md`、
      `scripts/board-actions-evidence.mjs` 的 0.9 说法更新；`settings-about` fixture 改为
      0.10.0。
      验证：`rg -n '0\\.9\\.0' web/README.md docs/WEBUI.md NEEDS.md design/UI-DIRECTION.md`
      只剩历史对照；`nsh check` 0 诊断。
- [x] 1.6 0.10 breaking-change 审计结论写入 `web/README.md`：
      `Combobox`/`Slider` ref 未用；`nsh.json` 未用新字段；主题未定义 `radius-*`/`text-*`
      步骤令牌；`nav.pop()` 未用 `NavStack`；无 Rust crate（wgpu/updater/package Rust API
      不适用）；`app.type/clear/submit` 相关测试全绿。
      验证：逐条对照 release notes 的 Breaking Changes；完整套件结果见 1.7。

## 2. T0 — 验证门（本 PR）

- [x] 2.1 `nsh --version`：`nsh 0.10.0 (138a434)`。
- [x] 2.2 `cd web && nsh check`：退出码 0，无诊断（29.0s，nshm 重新编译 29.0s）。
- [x] 2.3 `cd web && nsh test --target tui src/screens/board/board.tui.test.tsx`：
      44 tests / 44 passed / 0 failed。
- [x] 2.4 `cd web && nsh test --target web src/screens/board/board.web.test.tsx`：
      11 tests / 11 passed / 0 failed，**未运行 `scripts/patch-nsh-testing-wasm.mjs`**。
- [x] 2.5 `cd web && nsh test --target tui` 完整套件：清理 `web/.nsh/test` 后重跑
      **1290 tests: 1280 passed, 0 failed, 10 skipped (27m 54s)**。首跑 1290/1279/1/10 的
      唯一失败是 `Realtime.test.tsx` 的 `Could not find export 'clone' in module 'nsh:rt'`，
      其前一行是 0.9 字节码 quickjs-ng 0.16.2 vs 0.18.0 的 stale cache 警告；清理后单文件
      `nsh test --target tui realtime.test.tsx` 12/12 passed，确认是本地旧缓存而非 0.10
      功能回归。
- [x] 2.6 `nsh package --target web -o /tmp/keel-nsh010-web`：16.1 MB 静态站点；
      `scripts/inject-web-version.mjs` 注入 `keel 0.22.0, nsh 0.10.0`；`theme.json` 已复制。
      （本机 rustup 二进制缺失，直接调用 `nsh package` 而不是 `scripts/package-web.sh`；
      脚本语法与版本门已用 `bash -n` 验证。）
- [x] 2.7 macOS 原生包：`./scripts/package-native.sh /tmp/keel-nsh010-native` 产出
      `Keel.app`（arm64，0.22.0）与 20M `client.tar.gz`；`codesign -dv` 显示
      `flags=0x2(adhoc)` / `Signature=adhoc`。本仓无 `updater` 配置，未产出更新包；
      不以更新包作为本仓门。
- [x] 2.8 `openspec validate keel-nsh-010 --strict` 通过；`openspec validate --specs` 105/105。

## 3. T1 — 共享过渡、拖放、辅助功能、UI 缩放（后续 change）

- [ ] 3.1 共享页面过渡（批次 A）：在 Board 队列→任务页、设置入口→子页用
      `sharedElement`/`sharedBounds` + `sharedTransition`，不引入 `NavStack`；
      验证列表回收/裁剪/减少动态效果，TUI/web 回归。
- [ ] 3.2 共享页面过渡（批次 B）：评估 `createNavStack` + `NavStack`/`NavPage` +
      `animation="shared"`；先冻结返回栈、深链、会话选择、草稿恢复契约；
      若收益不足，明确不做并记录理由。
- [ ] 3.3 附件拖放：Composer `onFileDrop`（web `files`；native `uris` + `fs.read` 根）、
      拖放态、2 MiB/100 文件上限、`tooLarge`/权限拒绝文案；应用内 `dragValue`/`onDrop`
      排序；键盘上移/下移等价路径；关联 #39。
- [ ] 3.4 辅助功能：`app.accessibility()` 基线；导航/标签 `current`；流式/断线/审批
      `role="status"` + live region；图标按钮 label；焦点顺序；macOS/Windows/TalkBack
      真机抽检；未跑目标标 UNCOVERED。
- [ ] 3.5 UI 缩放设置面：50/75/100/125/150/200 持久化；Web 降级（`player.setUiScale`/根
      `zoom`）；原生端等待上游 TSX API 或最小 Rust host bridge；不支持平台显示明确说明，
      不造假开关。

## 4. T2 — 桌面集成与扩展性（后续 change）

- [ ] 4.1 `Menu.setDockMenu`：macOS Dock 固定项（新建会话/Board/设置/显示主窗口）；
      插件通过 `keel.ui.dock-menu` data 贡献声明 label/action，宿主合并并限 N 项；
      插件禁用即移除；动作走 `callTool`/权限门。
- [ ] 4.2 `titleBar.controls: "app"`（#6111）：macOS/Windows/Linux 自绘窗口按钮；
      验证关闭/最小化/最大化/全屏/拖拽区/双击/a11y label；三平台真机/CI。
- [ ] 4.3 nsh extensions 评估：只在「确有第三方 UI 生态」时做隔离原型；
      `extensions.api` 只暴露导航/只读状态；签名/更新/试用回滚；安全评审通过前不发布。
- [ ] 4.4 插件 DI：先落 `pluginapi` 窄接口 + `Deps` 构造器 + 依赖图 fail-closed；
      分 builtins 迁移；process 协议不变；最后删除 `PluginEnv` 宽接口。
      设计见 `design.md` 第 6 节；单独 change `keel-plugin-di`。

## 5. T3 — Android（只收口）

- [x] 5.1 创建 tracking issue（https://github.com/jixoai/keel/issues/427）：nsh-embed-android 宿主（NshView、生命周期、返回、存储、
      capabilities、host.call/post/on、滚动句柄、原生组件、`setUiScale`）+ Android host
      特性（predictive back、headerBackgroundOnScroll、glassEffect 13+、shared text、
      `android.minSdk/screenOrientation/extractNativeLibs`、edge-to-edge/键盘 inset、
      TalkBack、通知、深链、拖放）+ 发布/签名/设备矩阵；链接 #423。
- [ ] 5.2 本 change 不实现任何 Android 代码；T3 的验收证据由后续 Android change 提供。

## 6. T4 — 长尾/新特性（按批）

- [ ] 6.1 Reactivity/async UI：`linkedSignal`、async `computed`、`<Loading>` 边界；
      选 1–2 个屏幕试点，断言请求次数/竞态/取消。
- [ ] 6.2 桌面/文件：`openPath`/`revealPath`/`pickSavePath`/`moveToTrash`、
      `Picker.pickFolder`、`Application.launch`、haptics/SF Symbols；确认对话框/撤销策略。
- [ ] 6.3 排版/主题：`verticalAlign`、padded spans、`min()/max()/clamp()` 令牌、
      `accentColor()`、`setFontScale`、选区色；before/after 截图与对比度。
- [ ] 6.4 组件/测试：`fadingEdgeLength`、`onAuxClick`、`imageRendering: "pixelated"`、
      `SplitView` 宽度、`List onPrefetch`、`Resizable` 键盘、`Toast` role、`Dock` 拖出；
      `app.layoutTree`/`wheel`/中键/`compose`/软键盘/`nativeProps`/`viewStyle`。
- [ ] 6.5 打包/CLI：`nsh check --format json`、增量检查、`--auto-reload`、SVG 图标、
      应用名本地化、MSIX URL scheme/file type、extension 更新。
- [ ] 6.6 复核 0.9 时代 workaround：`ResizableGroupWidth` 冻结、残留 splitter 带、`ResizablePanel` 材质、generic group 间距、`workCounts` headless-only；能删的删，不能删的留 0.10 证据。

## 7. Workflow follow-up

- 合并后归档 T0 到 `openspec/specs/nsh-toolchain/spec.md`；`keel-nsh-0.9` 必须先处理：
  它归档会创建 0.9 pin requirement，本 change 的 0.10 pin 必须作为 MODIFIED 覆盖/删除它，
  不能留下两份互相矛盾的 pin。
- T1–T4 各自新开 change；T1.4/T2.3/T2.4/T3.1 先设计后实现。
- 本 PR 不打 tag、不发版、不合并。

# Proposal: keel-nsh-010

> 立项：2026-12-17，对应 issue #423。
> 基线：`origin/main` @ `f2409a57`。消费方：keel 自身的 web / native / TUI 客户端、发布流水线与插件体系。
>
> **状态更新（2026-12-23，sg-v2.3.0 bump）：** 下方 T0 记录的是 0.10.0 升级基线；当前 pin
> 已由 PR `chore/sg-v2.3.0-bump` 升到 **0.11.0**（`web/nsh.json` / `web/kit/nsh.json`
> `^0.11.0`、两份 `nsh.lock`、CI/release 的 `setup-nsh` `v0.11.0` 与缓存键、
> `web/README.md` / `docs/WEBUI.md`；0.10.1 为 PR #527 的中间 pin）。下文 0.10.0 数值保留
> 作 T0 历史基线；T1–T4 计划不变。

## Why

nsh v0.10.0 于 2026-12-16 发布（854 个 PR，含 breaking changes）。本仓仍固定在 0.9.0，并且带着
一个只为 0.9.0 的 `nsh-testing` wasm32 缺陷存在的临时补丁（`scripts/patch-nsh-testing-wasm.mjs`）。
0.10.0 已修复该缺陷；继续留在 0.9.0 会让每次 web 测试都要先改 cargo registry，也会错过
共享页面过渡、drag-and-drop、`Menu.setDockMenu`、`set_ui_scale`、扩展包与辅助功能改进。
Alpha 阶段零兼容，升级造成的破坏性改动可以按产品真需要重做，不需要兼容层。

本 change 同时承担两件事：**可独立合并的 T0 机械升级**，以及 **T1–T4 的完整工作计划**。
T1 及以上不在本 PR 实现——它们各自需要产品决策、设计或原生平台验证，混在工具链升级里
会把「升级是否绿」和「新功能是否对」变成同一个失败面。

## What Changes

### T0（本 PR 实现，无用户可见功能）

- **工具链 pin 升到 0.10.0**：`.github/workflows/ci.yml`（2 个 web-tests job）与
  `.github/workflows/release.yml`（native-macos / native-windows / web-client）的
  `native-shell/setup-nsh@v1` 都改为 `with: version: v0.10.0`，安装后断言解析版本为 `0.10.0`；
  CI 与 release 的 NSH 缓存键换代，Rust 仍固定 1.100.1。
- **nshm 依赖升到 0.10.0**：`web/nsh.json` 的 `nsh-extra` 改为 `^0.10.0`，`web/nsh.lock`
  由 `nsh update` 重生成（checksum `sha256-0f6cbbe9…f835d`，`dir: nsh-extra/0.10.0`）。
- **删除 0.9.0 wasm32 临时补丁**：删除 `scripts/patch-nsh-testing-wasm.mjs`、CI shard a 的
  patch step、`scripts/board-phase2-gates.sh` 的 local 调用，以及 `web/README.md`、
  `web/src/screens/board/board.web.test.tsx`、`keel-board-evidence` OpenSpec 里的 workaround
  文字；统一记为「fixed in nsh 0.10.0」。
- **0.10 breaking change 适配**：`nsh package --target macos` 现在只在 `--sign` 时签名并写
  更新包，`scripts/package-native.sh` 加 `--sign -` 保留原 ad-hoc 签名（本仓无 `updater`
  配置，更新包不是本仓验收项）；打包脚本与
  `scripts/native-client-package` 的版本门从 0.9.x 改为 0.10.x；0.10 typings 新增
  `verticalAlign`，重新生成 `scripts/kit-size-vocabulary.generated.mjs`；`Combobox`/`Slider` 组件
  ref、wgpu/updater Rust API、主题步骤令牌等不适用于本仓（本仓没有 Rust crate，也没有用
  这些 ref），在 `web/README.md` 记录理由。
- **验证**：`nsh --version` = 0.10.0、`nsh check` 0 诊断、board TUI 44/44、board web 11/11
  （无补丁）、完整 TUI 套件与 `nsh package --target web` 见 tasks/PR。

### T1–T4（只立计划，不实现）

- **T1**：共享页面过渡（`animation="shared"` + `sharedElement`/`sharedBounds`）、附件拖放
  （外部文件 `onFileDrop` + 应用内 `dragValue`/`onDrop`）、辅助功能审计与补齐、
  `set_ui_scale` 50%–200% 设置面（含「TSX 无 API」的前置结论）。
- **T2**：`Menu.setDockMenu` macOS Dock 菜单并开放给插件、`titleBar.controls: "app"`
  （#6111）、nsh extensions 评估、插件依赖注入（DI）设计建议。
- **T3**：Android 体验 TODO 统一收口到 [#427](https://github.com/jixoai/keel/issues/427)
  （nsh-embed-android、Android host 特性、#5594/#6059 等），本 change 不实现 Android 宿主。
- **T4**：长尾/新特性分批（reactivity、桌面文件能力、排版/主题、组件与测试 API、复核 0.9 时代 workaround）。

### 非目标

- 不在本 PR 实现任何 T1+ 功能，不改前端行为、不改插件运行时、不引入 nsh extension。
- 不重写现有插件体系；T2 只给设计建议，破坏性迁移另立 change。
- 不创建 Android 工程、不发版、不打 tag、不合并。

## Capabilities

### New Capabilities

- `nsh-toolchain`: NSH 工具链 pin、nshm 锁定、0.9→0.10 breaking-change 适配、
  `nsh-testing` wasm32 补丁的删除，以及「T1–T4 计划不等于已交付」的边界要求。

### Modified Capabilities

（无。0.10 升级不改变客户端功能契约；T1–T4 的目标行为由后续 change 各自新增/修改 spec。）

## Impact

- `.github/workflows/ci.yml`、`.github/workflows/release.yml`
- `web/nsh.json`、`web/nsh.lock`、`web/README.md`
- `scripts/package-web.sh`、`scripts/package-native.sh`、`scripts/native-client-package/*`
- `scripts/board-phase2-gates.sh`、`scripts/board-actions-evidence.mjs`
- `scripts/patch-nsh-testing-wasm.mjs`（删除）
- `web/src/screens/board/board.web.test.tsx`、若干测试注释与 `settings-about` fixture
- `docs/WEBUI.md`、`NEEDS.md`、`design/UI-DIRECTION.md`
- `openspec/changes/archive/2026-12-16-keel-board-evidence/*` 的 workaround 文字
- 不改：任何 Go 生产代码路径、`web/src` 的功能行为、插件运行时、nsh.json capabilities。

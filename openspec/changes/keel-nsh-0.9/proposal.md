# Proposal: keel-nsh-0.9

> 立项：2026-12-09。基线：`origin/main` @ `386eae2a`。
> 消费方：keel 自身的 web/native/TUI 客户端与发布流水线。

## Why

keel 的 NSH 客户端（`web/` 的同一份 TSX 打包成 web 静态站点、macOS/Windows 原生 .app 与 TUI 宿主）
在 0.8.1 上运行；0.9.0（2026-12-09 发布）是带 breaking change 的 minor。上游把 Rust 与 TSX 的
API 统一（旧别名直接删除）、移除 `nsh.json` 的 `window.defaultVisible`、把 RichEditor 的
`listMarker` 拆成 `bulletMarker`/`orderedMarker`、并收紧了打包/类名/测试检查。发布流水线把
NSH 固定到具体 release（不用 nightly），所以升级必须同时改 CI pin、`nsh.json` 依赖与 `nsh.lock`，
并在同一处处理这些 breaking change，否则下一条 tag 会用 0.9 工具链构建出与 0.8.1 验证过的
行为不一致的产物。

## What Changes

- **工具链 pin 升到 0.9.0**：`.github/workflows/release.yml` 的 `native-macos` 与 `web-client`
  两个 job 通过官方 `native-shell/setup-nsh@v1` 安装 NSH（`with: version: v0.9.0`；2026-12-11
  的 #181 替换了原来的 `NSH_VERSION=v0.9.0` + curl 安装，pin 语义不变）；native 缓存键随工具链
  换代（`nsh-native-<arch>-0.9.0-rust-1.100.1-v1`，Rust 仍固定 1.100.1）。
  `scripts/package-native.sh`、`scripts/package-native-windows.sh` 与 `scripts/package-web.sh`
  的版本门从 0.8.x 改为 0.9.x（web 脚本此前没有门，现补上）。
- **`nsh-extra` 升到 0.9.0**：`web/nsh.json` 的 `^0.9.0`，`web/nsh.lock` 记录 0.9.0 的
  checksum 与 `dir: nsh-extra/0.9.0`（`nsh update` 生成）。Speech API 形状不变。
- **0.9 breaking change 适配**：RichEditor 样式键 `listMarker` → `bulletMarker` + `orderedMarker`
  （`web/src/screens/composer.tsx`），无别名。其余 0.9 变更对本仓不适用：无 Rust crate
  （Rust 重命名不涉及）、`nsh.json` 未用 `window.defaultVisible`、无 `ios:` 类。
- **文档与 TUI 打包口径**：`web/README.md`、`docs/WEBUI.md` 记录 0.9 适配与 web-target 测试的
  上游阻塞；TUI 说明改为「`nsh package --target tui` 已存在，keel 流水线不构建它——本仓缺口，
  不是 NSH 限制」（英/中两份站点文档与引用锁同步）。
- **已知缺口必须显式记录，不得默认为已验证**：
  - `nsh test --target web` 在 0.9.0 上无法运行：`nsh-testing` 0.9.0 的 `Screen::chain` 被
    `#[cfg(not(target_arch = "wasm32"))]` 关闭、却在未加 cfg 的 `hit_pointer_for` 中调用，
    wasm 编译失败（`error[E0599]: &screen::Screen is not an iterator`）。`nsh package --target web`
    不编译 `nsh-testing`，故 web 打包不受影响。
  - 本地 0.9.0 只跑了 macOS arm64 原生包、macOS x86_64 原生包与 web 包；Windows 交叉构建与
    Linux web job 只在 `release.yml` 内运行。该 workflow 只由 `v*` tag 或手动
    `workflow_dispatch` 触发，而 dispatch 也要求 `tag` 并跑同一个 `release` job（构建成功后
    直接 `gh release create/upload`，`release.yml:457-491`），**不是**不发布的 dry run；本分支
    因此不存在「tag 前」的 CI 运行。「发布前」指 `release.yml` 的构建 job（不是本机打包）：
    两个目标 MUST 在发布 run 的构建阶段为绿，任一未绿即不发布、也不按已验证处理。

## Capabilities

### New Capabilities

- `nsh-toolchain`: NSH 工具链的 pin、版本门、0.9 破坏性变更适配与已知上游缺口。

### Modified Capabilities

（无。`client-shell` 的 0.5.0 基线要求「或兼容的更高 minor」，0.9.0 满足该条；本 change 只记录
升级与已知缺口，不改变客户端行为契约。）

## Impact

- `.github/workflows/release.yml`（两个 job 的 NSH pin 与 native 缓存键）
- `web/nsh.json`、`web/nsh.lock`
- `web/src/screens/composer.tsx`（RichEditor 标记样式）
- `scripts/package-web.sh`、`scripts/package-native.sh`、`scripts/package-native-windows.sh`（版本门）
- `web/README.md`、`docs/WEBUI.md`、`site/docs/{,zh/}harness/{release,operations}.md`、
  `site/docs/{,zh/}harness/plugins/ui.md`、`site/citations.lock.json`
- 不改：任何 Rust crate（本仓没有）、`nsh.json` capabilities、web/native/TUI 的功能范围。

# Tasks: keel-nsh-0.9

> 只做工具链升级与 breaking-change 适配；不改 web/native/TUI 的功能范围。
> 每一项的验证命令都可在没有 CI 的机器上复现。

## 1. 工具链 pin

- [x] 1.1 `.github/workflows/release.yml`：`native-macos` 与 `web-client` 两个 job 通过官方
      `native-shell/setup-nsh@v1` 的 `with: version: v0.9.0` 安装 NSH，并断言 action 输出
      `version` 等于 `0.9.0`（#181 起替换原先的 `NSH_VERSION=v0.9.0` + curl 安装；该变量
      已不存在）。
      验证：`rg -n 'version: v0\.9\.0' .github/workflows` 三处（`ci.yml` 一处、`release.yml`
      两处）都位于 `setup-nsh` 的 `with:` 下；`rg 'nsh\.dev/install\.sh' .github` 无输出。
- [x] 1.2 native 缓存键换代：`nsh-native-${{ runner.arch }}-0.9.0-rust-1.100.1-v1`；Rust 仍由
      `install Rust 1.100.1 and targets` 步骤固定。
      验证：`grep -n "nsh-native-" .github/workflows/release.yml` 只余 0.9.0 键。
- [x] 1.3 脚本版本门：`scripts/package-native.sh`、`scripts/package-native-windows.sh` 从 0.8.x
      改为 0.9.x；`scripts/package-web.sh` 新增 0.9.x 门（此前没有门）。
      验证：`bash -n scripts/package-web.sh scripts/package-native.sh scripts/package-native-windows.sh`；
      在 nsh 0.9.0 下 `./scripts/package-web.sh <tmp>` 能进入打包而不是被门拒绝。

## 2. nshm 依赖

- [x] 2.1 `web/nsh.json`：`nsh-extra` `^0.9.0`。
- [x] 2.2 `web/nsh.lock`：`nsh update` 重生成，记录 0.9.0 的 checksum
      （`sha256-8654c7f68c88179f5388ebea67bf52087a52ae310c8b8a8c5947f005e8de0a35`）与
      `dir: nsh-extra/0.9.0`。
      验证：`cat web/nsh.lock` 的 version/checksum/dir 三项；checksum 与 crates.io 的
      `nsh-extra 0.9.0` 一致（生成的 `Cargo.lock` 可交叉核对）。

## 3. 0.9 breaking change 适配

- [x] 3.1 RichEditor `listMarker` 拆分：`web/src/screens/composer.tsx` 改为
      `bulletMarker` + `orderedMarker`（0.9 无别名）。
      验证：`nsh check` 0 诊断；`rg listMarker web/src/ui web/src/screens` 只剩本地 Markdown
      解析辅助函数 `listMarkerAt()`（与 RichEditor 无关）。
- [x] 3.2 确认其余 0.9 变更不适用：无 Rust crate（Rust 重命名不涉及）、`web/nsh.json` 无
      `window.defaultVisible`、无 `ios:` 类、`app.dropFiles` 只传 `file:` URL。
      验证：上述 `rg` 与 `nsh check`。

## 4. 文档

- [x] 4.1 `web/README.md`、`docs/WEBUI.md`：pin 0.9.0，记录 0.9 适配与 web-target 测试的上游阻塞。
- [x] 4.2 站点文档（英/中）的 TUI 打包口径：`nsh package --target tui` 已存在，keel 流水线不
      构建它（本仓缺口，不是 NSH 限制）；`web/README.md` 的引用行号同步，`site/citations.lock.json`
      用 `--update` 刷新。
      验证：`node site/scripts/check-citations.mjs` 输出 `CITATIONS OK (1490)`。

## 5. 验证门

- [x] 5.1 `cd web && nsh check`：退出码 0，无诊断。
- [x] 5.2 TUI 套件（0.9.0，本机 macOS arm64）：
      `App.tui.test.tsx` 16 passed / 0 failed；
      `src/screens/settings-about.tui.test.tsx` 3 passed / 0 failed；
      `src/embed/chat-view.tui.test.tsx` 11 passed / 0 failed；
      `src/screens/message-markdown.test.tsx` 10 passed / 0 failed。
- [x] 5.3 `./scripts/package-web.sh <tmp>`：产出 14.5 MB 静态站点；用 headless Chrome 在
      `?fixture=1` 下加载根页与一个会话页，`pageerror`/`requestfailed`/`console.error` 均为 0，
      截图与 console 日志留档（见 PR 正文的证据路径）。
- [x] 5.4 macOS 原生包（arm64，本机）：`./scripts/package-native.sh` 产出 `Keel.app` 与
      20 MB `client.tar.gz`（构建产物 gitignore，打包后删除）。
- [x] 5.5 macOS 原生包（x86_64，本机）：`NSH_NATIVE_ARCH=x86_64 ./scripts/package-native.sh`
      产出 `Keel.app`（`file` 报 `Mach-O 64-bit executable x86_64`）与 19 MB `client.tar.gz`。
- [x] 5.6 浏览器证据留档：`openspec/changes/keel-nsh-0.9/evidence/`（`web-root-1280.png`、
      `web-conversation-1280.png`、两份空的 console 日志与 `README.md`）。
- [x] 5.7 `openspec validate --strict keel-nsh-0.9` 通过。

## 6. 已知缺口（未验证即未验证）

- [ ] 6.1 `nsh test --target web` 被上游 0.9.0 阻塞：`nsh-testing` 0.9.0 的 `Screen::chain`
      被 `#[cfg(not(target_arch = "wasm32"))]` 关闭、却在未加 cfg 的 `hit_pointer_for`
      （`screen.rs:2789`）中调用，wasm 编译失败
      （`error[E0599]: &screen::Screen is not an iterator`）。`nsh package --target web`
      不编译 `nsh-testing`，web 打包与浏览器加载不受影响。解除条件：nsh 修复后重跑该套件。
- [ ] 6.2 Windows 原生交叉构建只在 `release.yml` 的 `native-macos` job（CI）内运行；本机未跑。
      release workflow 只由 `v*` tag 或手动 `workflow_dispatch` 触发，而 dispatch 也要求
      `tag` 且跑同一个 `release` job（`release.yml:269-271` 在 native/web 构建成功后进入，
      `:457-491` 直接 `gh release create/upload` 发布）——dispatch **不是**不发布的 dry run。
      因此「发布前」指 `release.yml` 的构建 job（不是本机打包），该目标 MUST 在发布 run 的
      构建阶段为绿；未绿即不发布。
- [ ] 6.3 Linux web job 只在 `release.yml` 的 `web-client` job（CI）内运行；本机未跑。
      解除条件：发布 run 的 `web-client` 构建阶段为绿（同样是 tag 或 dispatch 触发）。
- [ ] 6.4 macOS 原生包只在本机 arm64 与 x86_64 各跑一次，未在干净 runner 上复跑；两者都是
      开发机产物，不构成发布验收。解除条件：发布 run 的 `native-macos` 构建阶段为绿。

## Workflow follow-up

- 合并后归档到 `openspec/specs/nsh-toolchain/spec.md`。
- 6.1 待上游修复后另开 change 恢复 `--target web` 套件（含 `board.web.test.tsx` 的裁切断言）；
  6.2/6.3 由发布 run 的 `release.yml` 构建 job（tag 或要求 `tag` 的 dispatch）覆盖，未绿不发布。

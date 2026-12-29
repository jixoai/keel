# Proposal: keel-app-icon-vitro

> 立项：2026-12-29。Issue：jixoai/keel#702。基线：`origin/main` @ `4db48e77f`。
> 分支：`feat/icon-vitro-redesign`。

## Why

Owner 要求用 [Vitro](https://github.com/jhao941/Vitro) 重做 Keel 应用图标，并把新图标
应用到所有操作系统，**Windows 也用 macOS 风格的 squircle 图标**（透明圆角，不是
Windows 11 全出血方形）。

现有 `web/icon.png` 由 `scripts/keel-brand.mjs` 程序化栅格化：青色 `rx=7` 圆角方块 +
深色直折线「Joined Keel」，没有系统材质、无 alpha 圆角外阴影、无 Dark/Clear/Tinted
变体；它是 NSH 打包（macOS `AppIcon.icns`、Windows `Keel.exe`、Linux、web favicon）和
Windows 外层 `keel.exe` `.syso` 的唯一来源。另外 macOS 外层 `~/Applications/Keel.app`
此前只有 `icon.png`，`Info.plist` 没有 `CFBundleIconFile`，释放链路也未 stage
`icon.icns`，实际上是 Gro 壳用默认图标。

## What Changes

- 新增 Vitro 图标源 `design/app-icon/keel.icon`（Icon Composer 文档；图层源在
  `design/app-icon/src/`；`design/app-icon/build.sh` 可复现）：两个可见组
  **Spine**（连续主脊，Default `system-light`、Dark `#EFFFF8`）与 **Ribs**（两对弯曲
  船肋 `#54d2a4`），背景 `linear:#1B6A56,#07241E`；iOS/macOS 共享；六种外观齐全。
- 新 `web/icon.png` = Vitro Default 1024（squircle + 透明角，8-bit sRGB RGBA）——仍是
  NSH `icon` 和 `gen-win-icon` 的唯一输入；`web/assets/brand/keel-app-{16,24,32,512,1024}.png`、
  `web/assets/brand/keel.icns`、`site/docs/public/{favicon-32.png,apple-touch-icon.png}` 从同一
  Vitro 渲染导出；`site/docs/public/favicon.svg` 与 `web/assets/brand/keel-*.svg`
  （`KeelMark` / tray / 扁平 tile 插画）更新为新字形曲线。
- `scripts/keel-brand.mjs` 不再生成 `web/icon.png` / `keel-app-*.png`（避免覆盖 Vitro
  产物），只生成扁平矢量标记与 `manifest.json`（含新几何、Vitro 源与全部哈希）。
- Windows：`cmd/keel/rsrc_windows_amd64.syso` 用新 `web/icon.png` 重新生成——7 个
  RT_ICON（≤64 为 32-bit DIB、128/256 为 PNG）保留 alpha，四角 alpha=0，Explorer /
  任务栏 / 快捷方式显示 macOS 风格 squircle；NSH Windows `Keel.exe` 也读取同一个 PNG。
- macOS 外层 `Keel.app`：嵌入并 stage `icon.icns`（release 从
  `web/assets/brand/keel.icns` 拷到 `cmd/keel/assets/icon.icns`；`ensureRuntime` 解压；
  `stageMacApp` 复制到 `Contents/Resources/icon.icns`），`Info.plist` 声明
  `CFBundleIconFile=icon`。
- 证据：`design/app-icon-vitro/`（`scripts/app-icon-vitro-evidence.mjs` 生成 before/after
  1024/128/32/16、六外观、真实 16/32 px 渲染、OS 26、青色 tint（`--tint 0.6,0.9`）、Windows 128/256 payload、`keel.icns` 往返、
  4 项可证伪 checks）。

## 不在本次范围

- 不改 NSH 上游对 icon 的推导规则（`nsh package` 继续从 `web/icon.png` 生成各平台）。
- 不提交 `vitro verify` / `export car`（需要完整 Xcode，本机只有 CommandLineTools）。
- 不做真实 macOS Dock / Windows Explorer 截图（需真机/发布构建；记入 `NEEDS.md`）。
- 不改 UI 图标目录（`openspec/specs/icon-source` 是产品 UI 图标，不是应用图标）。

## Impact

- 产品：所有平台应用图标更新为 Liquid Glass 重做版；Windows 保留 macOS squircle 形状。
- 资产源：`design/app-icon/keel.icon` 是图标源，`web/icon.png` 是唯一平台派生母版。
- 测试：`cmd/keel` 图标资源测试、PE `verify-pe-icon`、`keel-brand --self-test/--check`、
  site citations/parity 保持绿；新增 `TestEnsureRuntimeStagesMacIcon` 与
  `CFBundleIconFile` 断言。

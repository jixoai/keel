# Tasks: keel-app-icon-vitro

## 1. Vitro 图标源

- [x] 1.1 通读 Vitro skill（SKILL.md + cli/principles/composition/materials/
  appearances/artwork/review-and-delivery），`vitro doctor` 全过（有 IconRendering/
  GPU，无 Xcode：verify/export car 不可用）。
- [x] 1.2 多方向草图（直折线玻璃化 A、2/3 对肋 B/D/E/F/H、许愿骨 C、连续弧 G、
  上翘肋 I/J）并看 1024/32/16 渲染；选定 J 曲线 + 深海背景 + 白色主脊。
- [x] 1.3 落 `design/app-icon/src/{keel-spine,keel-ribs}.svg` 与
  `design/app-icon/keel.icon`：两组（Spine/Ribs ≤ Xcode 四组上限），Spine
  `translucency=0.15 shadow=neutral:0.45`、Ribs `translucency=0.2 shadow=neutral:0.55`，
  Dark 下 Spine fill `#EFFFF8`；`vitro fix strokes` 把 4 条描边转轮廓（iOS 26 不填充）。
- [x] 1.4 `vitro check --strict design/app-icon/keel.icon` 无问题；六外观、真实
  16/32 px、OS 26、tinted extremes 渲染逐一看过。

## 2. 全平台资产

- [x] 2.1 `design/app-icon/build.sh` 可复现生成 `web/icon.png`（1024 squircle +
  透明角，8-bit sRGB RGBA）、`web/assets/brand/keel-app-{16,24,32,512,1024}.png`、
  `keel.icns`、`site/docs/public/{favicon-32.png,apple-touch-icon.png}`、manifest；重跑
  字节一致。
- [x] 2.2 `scripts/keel-brand.mjs` 改为只生成扁平矢量标记/托盘模板/favicon.svg/
  16-24-32 标记 PNG/manifest（不再写 `web/icon.png`）；`--self-test` 与 `--check` 通过。
- [x] 2.3 `go run ./scripts/gen-win-icon` 从新 `web/icon.png` 重生成
  `cmd/keel/rsrc_windows_amd64.syso`；`TestWindowsIconResourceObject` 通过；
  `GOOS=windows go build` + `go run ./scripts/verify-pe-icon` 通过（7 大小）；
  每个 DIB 四角 alpha=0、256 PNG payload 保留透明角。
- [x] 2.4 macOS 外层 `.app`：嵌入/解压 `icon.icns`（`cmd/keel/bundle.go`）、
  `Info.plist` 加 `CFBundleIconFile=icon`、release 从 `web/assets/brand/keel.icns`
  stage；`cmd/keel` 相关测试通过。
- [x] 2.5 site `config.mts` 增加 PNG favicon 与 apple-touch-icon 链接；citations/
  parity 保持绿。

## 3. 文档与证据

- [x] 3.1 `design/app-icon/README.md`（概念、文件、重生成命令、各平台消费表）、
  `design/UI-DIRECTION.md`、`docs/RELEASE.md`、`web/README.md`、`NEEDS.md` 更新。
- [x] 3.2 `scripts/app-icon-vitro-evidence.mjs` 生成 `design/app-icon-vitro/`
  （before/after 1024/128/32/16、六外观、真实 16/32 px、OS 26、青色 tint、Windows 128/256
  payload、`keel.icns` 往返、`report.json` 4/4 checks、`codeCommit`）。

## 4. 门禁

- [x] 4.1 `node scripts/keel-brand.mjs --self-test` / `--check`。
- [x] 4.2 `go test ./cmd/keel -run 'TestWindowsIconResourceObject|TestEnsureRuntime|TestInstallMacAppStagesLayout|TestInstallInfoPlist' -count=1`。
- [x] 4.3 `go run ./scripts/verify-pe-icon` 对 `GOOS=windows` 构建产物。
- [x] 4.4 `node site/scripts/check-citations.mjs`、`node site/scripts/parity.mjs`、`git diff --check`。
- [x] 4.5 CI 防回退：`cmd/keel/windows_icon_test.go` 的 `TestWindowsIconAlpha` 在 `go test ./...` 的 gates/race job 中默认执行；`scripts/verify-pe-icon` 增加角/中心 alpha 检查；`ci.yml` gates 增加 `node scripts/keel-brand.mjs --self-test` + `--check` 与 `node scripts/app-icon-vitro-evidence.mjs --check`（纯 Node）。

## 5. 遗留（需真机/发布构建，记入 NEEDS.md）

- [ ] 5.1 真实 macOS Dock/Finder 与 Windows Explorer/任务栏截图（本机仅有 CLI 渲染与
  PE/syso 资源检查）。`vitro verify`/`export car` 需完整 Xcode，本机不可用。
- [ ] 5.2 发布后抽检 `Keel.app/Contents/Resources/icon.icns` 与 `Keel.exe` 资源。

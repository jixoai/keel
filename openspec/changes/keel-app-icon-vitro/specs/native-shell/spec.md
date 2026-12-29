# native-shell delta (keel-app-icon-vitro)

## ADDED Requirements

### Requirement: The macOS app bundle carries the Vitro app icon

`design/app-icon/keel.icon` MUST be the app icon source and `web/icon.png` MUST be
its Vitro Default 1024 render (squircle with transparent corners, alpha). The
release MUST stage `web/icon.png` and `web/assets/brand/keel.icns` as
`cmd/keel/assets/icon.png` and `cmd/keel/assets/icon.icns`. `ensureRuntime` MUST
extract both into the runtime directory; `keel install` MUST stage
`Contents/Resources/icon.icns` (and `icon.png`).

#### Scenario: fresh macOS install stages the icon

- **WHEN** `keel install` stages `Keel.app` from a runtime that carries `icon.icns`
- **THEN** `Contents/Resources/icon.icns` and `Contents/Resources/icon.png` are
  present and `Contents/Info.plist` declares
  `<key>CFBundleIconFile</key><string>icon</string>`

#### Scenario: source build without embedded icons

- **WHEN** a source checkout with no embedded `icon.png`/`icon.icns` runs
  `ensureRuntime`
- **THEN** the runtime still extracts the web client and the missing icon copies
  are skipped without an error

### Requirement: Windows keeps the macOS-style squircle icon

The committed Windows resource object `cmd/keel/rsrc_windows_amd64.syso` MUST be
regenerated from the new `web/icon.png` by `go run ./scripts/gen-win-icon`. Its
seven RT_ICON payloads (16–64 px 32-bit DIBs, 128/256 px PNGs) MUST preserve the
transparent corners, so Explorer, the taskbar and the Start Menu shortcut show
the macOS-style squircle, not a full-bleed square. The Windows NSH client
`Keel.exe` reads the same `web/icon.png` through `nsh.json` `"icon"`.

#### Scenario: Windows icon corners stay transparent

- **WHEN** CI runs `go test ./cmd/keel` (`TestWindowsIconAlpha`) on the committed `.syso`
- **THEN** it parses all seven RT_ICON payloads: every DIB size (16, 24, 32, 48, 64) and
  PNG size (128, 256) has alpha 0 at all four corners and alpha 255 at its center
- **AND** `go run ./scripts/verify-pe-icon` on the built windows/amd64 PE applies the
  same alpha check and requires all seven sizes
- **AND** `node scripts/app-icon-vitro-evidence.mjs --check` re-verifies the same
  contract in pure Node, plus the `keel.icns` roundtrip (10 reps, corners alpha 0,
  1024 rep pixel-identical to `web/icon.png`)

#### Scenario: brand marks keep one glyph geometry

- **WHEN** CI runs `node scripts/keel-brand.mjs --self-test` and `--check`
- **THEN** the flat vector marks, tray template, favicon and manifest match the
  committed files and the manifest records the Vitro app-icon source and the
  sha256 of every brand asset
- **AND** `node scripts/app-icon-vitro-evidence.mjs --check` confirms `report.json`
  records a full `codeCommit` equal to the product commit, its asset hashes still
  match, and no absolute machine path appears in the report or board

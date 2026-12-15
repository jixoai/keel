# Tasks: keel-settings-ia

- [x] 1.1 Add the one group/section table (`settings-nav.ts`) and the pure tests.
- [x] 1.2 Add `/settings/<section>` to the route model, store and deep-link tests; `/settings` is the home.
- [x] 1.3 Build `settings-frame.tsx`: #147 ResizablePane ≥1280, group rail + tabs 768–1279, one column 390.
- [x] 1.4 Split 通用 into 当前账号 / 团队与权限 / 阅读偏好; move 能力 under 部署与诊断 with `model.read`.
- [x] 1.5 Split 技能 into 已安装 / 可添加; keep the same write paths and test ids.
- [x] 2.1 Provider logo upload through the identity-image pipeline; document shape + preview + fallback.
- [x] 2.2 Provider card and editor show the custom mark; a failed load falls back to the vendor mark.
- [x] 2.3 Server refuses foreign/incomplete/unknown/SVG logo blobs with a 400 issue and no write; mutation-checked.
- [x] 3.1 Make the splitter's idle hairline discoverable and its hover/press line high-contrast; keep the ew-resize cursor.
- [x] 3.2 TUI acceptance for restore, keyboard step and persistence; browser evidence for drag and reload.
- [x] 4.1 Locale keys for every new string; no hardcoded new Chinese.
- [x] 4.2 Five-state coverage table in the evidence report; permission/empty screenshots.
- [x] 5.1 `nsh check`, focused TUI/web tests, shard manifest `--check`, kit lints.
- [x] 5.2 Scripted evidence at 1280/390 × dark/light; package sha + source head.
- [x] 6.1 团队与权限: key the read guard on the principal (`botAccess.sessionGeneration`) so a logout/login re-reads instead of drawing a false empty (issue #368).
- [x] 6.2 团队与权限: `failure()` reads only the held doors' errors; a non-held key's store error is not this page's failure (issue #368).
- [x] 6.3 Page-level gate is a real gate: no section read while the answer is pending or the section's key is not held; `settings-team-switch` + `settings-page-gate` regression cases; mutation-checked.

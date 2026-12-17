# Tasks

- [x] Rebase `task/kit-overlay-spacing-followup` onto `origin/main` (`f72f4caa`); the diff contains only the five overlay files (`dialog`, `popover`, `context-menu`, `dropdown-menu`, `tooltip`).
- [x] Align the five overlay spacing values to the 4px token ladder (`space.sm` 4 / `space.md` 8 / `space.lg` 12 / `space.xl` 16):
  - [x] `dialog.tsx` — card section gap 16 → 12 (`space.lg`).
  - [x] `popover.tsx` — offset 6 → 4, margin 8 → 4, outer padding 12 → 16, inner gap 8 → 12.
  - [x] `dropdown-menu.tsx` — offset 6 → 4, margin 8 → 4.
  - [x] `context-menu.tsx` — offset 6 → 4, margin 8 → 4.
  - [x] `tooltip.tsx` — offset 6 → 4, inline padding 8 → 12.
- [x] Build fresh canonical canvas bundles from the baseline (`f72f4caa`) and the final branch head with `scripts/preview-canvas-build.mjs`; record source/package hashes (preview `ae24c553…` → `f7b5fa01…` in `report.json`).
- [x] Capture real open-state before/after screenshots for Dialog, Popover, ContextMenu, DropdownMenu and Tooltip at 1280×800 and 390×844 × dark/light from the packaged canvas (ContextMenu from the packaged production workspace session row, a real secondary click): 48 open-state shots (40 canonical + 8 margin probes).
- [x] Assert measured geometry per file: Dialog section gap 16 → 12 with padding 17 (16 + border) and header stack 4; Popover offset 6 → 4, padding 13 → 17, margin 8 → 4, inner gap 8 → 12 (generated two-child web harness); DropdownMenu offset 6 → 4, margin 8 → 4, start alignment 0; ContextMenu pointer offset 6 → 4, margin 8 → 4; Tooltip offset 6 → 4, inline padding 9 → 13 (8 → 12 + border), block padding 5 (4 + border). Every file has its own screenshot set and assertion list (`fileAudit`, 5/5 COVERED).
- [x] Build fresh production web packages from the same two commits and run the `/kit?fixture=1` and `/kit` regression at 1280×800 and 390×844 × dark/light: storage keys unchanged (`keel:appearance` only), console/page/HTTP errors 0, no horizontal overflow; 16 production screenshots.
- [x] Generate `evidence/20261217-overlay-spacing/report.json` + `report.html` from `evidence/capture.mjs`: 198/198 checks, UNCOVERED=0, baseline `f72f4caa`, code head `60222a0c`, repository/package/script SHA-256 bound.
- [x] Run deterministic gates: `cd web && nsh check` (exit 0); `cd web/kit && nsh check` (exit 0) and `nsh test` (48/48); `node web/kit/gen-registry.mjs --check` (PASS); `node scripts/preview-boundary.mjs --web web --kit web/kit` (SOURCE-PASS) and with `--package /tmp/keel-overlay-prod-after/Keel` (PASS); `node scripts/kit-imports.mjs --web web` (clean); `node scripts/kit-size-lint.mjs --web web` (clean); `git diff --check` (exit 0); `openspec validate feat-overlay-spacing-open-evidence --strict` (exit 0).
- [x] Commit with `🤖 warbler1` marker, push the branch, update/create the PR (`Refs #446`, `Refs #433`), and hand it to independent review; not merged by the author.

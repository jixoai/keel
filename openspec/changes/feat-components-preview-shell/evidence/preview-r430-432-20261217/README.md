# ComponentsPreview #430 / #431 / #432 evidence (2026-12-17)

Packaged canonical preview built from branch `task/feat-components-preview-shell` (base `origin/main` `3de8f831`, nsh 0.10.0, shadcn-nsh pinned v0.20.0) with:

`HTTPS_PROXY=http://127.0.0.1:17890 HTTP_PROXY=http://127.0.0.1:17890 ALL_PROXY=http://127.0.0.1:17890 node scripts/preview-canvas-build.mjs /tmp/keel-preview-dual`

Served from the packaged output at `127.0.0.1:13798`; captured at 1280×800 and 390×844 in dark/light. Raw measurements are in `report.json`; screenshots are under `screenshots/`.

## #430 Modal playground

- Canvas has `展示` on every entry: 47 regular cards (`canvas-card-present-*`) + 9 layer specimen cards (`canvas-present-*`) = 56 entries.
- Modal panel measured: 1280×800 → 1202×754 at (39,23); 390×844 → 374×830 at (8,7). Root fills the panel; location/query unchanged on open/close.
- Header shows title, meta/tags, shared `ThemeToggle` and unified `关闭` (`presentation-close`, aria-label `关闭展示`); no `返回画布` / `隔离展示` text.
- ThemeToggle inside Modal broadcasts: document theme + Chrome label + Modal label all change (`dark`→`light` measured).
- Close restores focus to the invoking card button (`active` = `canvas-card-present-Button`). Escape closes and restores focus.
- Single-variant entry (`TooltipText`): 0 variant selectors/cards; state selectors remain because it has 2 supported states.
- Screenshots: `a-canvas-*.png` (entry), `b-modal-*.png` (Modal dark/light × 1280/390).

## #431 pan clamp + drag from anywhere

- `clampCamera` rule: scaled world × 0.25, capped at viewport × 0.5.
- Extreme pan after zoom measured overlap:
  - 1280: viewport 1072×759, overlap 1048×759 ≥ expected minimum 484.8×379.5.
  - 390: viewport 390×730, overlap 390×730 ≥ expected minimum 195×365.
- Drag from card content moved camera: true; drag from canvas-world-surface background moved camera: true (hit `canvas-world-surface` at 1280 (268,792), 390 (60,716)); drag on interactive control did not move camera: true.
- Screenshots: `c-canvas-*.png`, `c-clamp-*.png`.

## #432 InputGroup + ContainerProof

- InputGroup renders two provider-owned compositions: API field (inline `https://` + input + `检查` button) and notes field (block `备注` + textarea + `0 / 200` counter), with 2 `role=group` groups, 1 input, 1 textarea, 1 button. Clicking `检查` shows `已检查`; typing `abc` updates counter to `3 / 200`. Empty state has 0 input/textarea/button (covered by TUI test `InputGroupPreview.test.tsx`).
- ContainerProof is wide; default variant `720` renders `720px 容器 · 2 列` (`Primary`/`Context`), variant `320` switches reactively to `320px 容器 · 1 列`. Presentation has variants `720`/`320`; single default state hides state selectors.
- Screenshots: `d-inputgroup-*.png`, `e-containerproof-720-*.png`, `f-containerproof-320-*.png`.

## Checks run on branch head before evidence commit

- `cd web/kit && nsh check` — pass (only existing preview class warnings)
- `cd web/kit && nsh test` — 48/48 pass
- canonical four-player package — pass (nsh 0.10.0)
- browser smoke on packaged output — 0 page/console errors in capture.

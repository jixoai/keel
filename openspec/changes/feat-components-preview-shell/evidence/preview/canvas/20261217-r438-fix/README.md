# ComponentsPreview canonical evidence — 2026-12-17 review fixes (#438)

Source commit: `bf9debf39a7f04c3161bea454e33d4f201d8cb16` (clean; baseline `3de8f831`).
This directory is the review-blocker evidence package for #430/#431/#432/#433 (Refs #433).
It replaces the earlier `evidence/preview-r430-432-20261217/` and
`evidence/preview-r433-20261217/` paths, which are removed from the branch.

## Reproduce

```bash
# Preview package (nsh 0.10.0; shadcn-nsh is pinned only in the Apple player's
# web/kit/preview/canvas/apple/nsh.json and lockfile; web/kit/nsh.json has no
# dependencies so CI web tests never need shadcn-nsh installed):
HTTPS_PROXY=... HTTP_PROXY=... ALL_PROXY=... node scripts/preview-canvas-build.mjs /tmp/keel-preview-dual
PLAYWRIGHT_CORE=<playwright-core> node scripts/preview-canvas-evidence.mjs \
  --dist /tmp/keel-preview-dual --run-id 20261217-r438-fix

# Production before/after packages (Rust toolchain + wasm-bindgen on PATH):
git worktree add --detach /tmp/keel438-baseline 3de8f831
(cd /tmp/keel438-baseline/web && nsh package --target web -o /tmp/keel438-prod-before)
(cd web && nsh package --target web -o /tmp/keel438-prod-after)
PLAYWRIGHT_CORE=<playwright-core> node scripts/preview-production-regression.mjs \
  --before /tmp/keel438-prod-before/Keel --after /tmp/keel438-prod-after/Keel \
  --run-id 20261217-r438-fix
```

`scripts/preview-canvas-evidence.mjs` and `scripts/preview-production-regression.mjs`
start an internal ephemeral loopback server and close it before exit; no listener
is left behind. Both reports are bound to the source commit, source hashes,
package hashes and script hashes.

## Preview capture — `report.json` / `report.html` (script-generated)

- **208/208 checks passed**, 44 screenshots at 1280×800 and 390×844 × dark/light,
  every flow collected console/page/HTTP errors and all are empty (error matrix in
  `report.json` `results[*].errors`). Source commit `bf9debf3`, 73 source file hashes,
  package hash `3e2f1070a2513718ad7d49d28ecc571a401b0f618bea6414d2302c0b98775417`.
- **#430 Modal**: Button Modal panel fits viewport (`1202×754 @ (39,23)` desktop,
  `374×830`/mobile variant), title `Button`, unified `关闭` + `ThemeToggle`, no
  `隔离展示`/`返回画布` copy, URL unchanged, ThemeToggle broadcasts to document +
  Chrome, close button / Escape / backdrop each close and restore focus to a present
  trigger (`canvas-card-present-Button`), single-variant `TooltipText` has 0 variant
  selectors/cards, single-state ContainerProof has 0 state selectors.
- **#431 clamp + drag**: card content and background surface drags move the camera;
  interactive control drag does not. Four clamp edges per scenario hit the exact
  `min(scaledWorld × 0.25, viewport × 0.5)` overlap:
  - 1280: panX edges 300.00/300.00 (expected 300.00), panY edges 379.50/379.50 (expected 379.50)
  - 390: panX edges 195.00/195.00 (expected 195.00), panY edges 365.00/365.00 (expected 365.00)
  - screenshots `c-clamp-*`.
- **#432 InputGroup + ContainerProof**:
  - InputGroup card has 2 provider-owned `role=group` compositions, `检查` → `已检查`,
    textarea typing → `3 / 200`, variant switch changes live input height, empty state
    has 0 inputs/textareas/buttons, restoring default restores controls.
  - ContainerProof card 720: `720px 容器 · 2 列`, children 356px same row; 320:
    `320px 容器 · 1 列`, children 320px stacked. Modal hero 720 children 356px same row
    (state selectors 0, variant selectors 2); Modal 320 children 320px stacked.
    Screenshots `e`, `f`, `g-containerproof-modal-720-*`.
- **#433 Apple Theme + Shell**: 16 cards / 21 real shadcn-nsh modules, all reachable
  via internal scroll, theme toggle + return preserves theme, Slider TS2740 note
  visible; Shell 52px bar, 208px desktop sidebar, 280px parallel context, mobile
  4-tab 65px bottom nav, focused context overlay y=52/390×792 with focus restore,
  five-layer model, gradient material token match.
- Residuals in report: NSH semantic-class transport BLOCKED/UNCOVERED; Slider
  upstream TS2740 UNCOVERED; legacy non-canonical `ComponentsCanvas` optional P2.
  ContainerProof 720 inside a 390 Modal keeps its fixed 720px width (measured child
  x=-165..527, `g-containerproof-modal-720-390-*.png`), recorded as measured child
  rects for review.

## Production regression — `production-regression.json` / `.html`

- **209/209 checks passed**, 96 before/after screenshots: 6 routes
  (`workspace`, `kit-fixture` `/kit?fixture=1`, `kit-prod` `/kit` without fixture,
  `settings`, `plugins`, `board`) × 4 viewports (1440×900, 1280×800, 768×1024,
  390×844) × dark/light × before (`3de8f831`) / after (`bf9debf3`).
- Checks: route markers true both phases, 0 console/page/HTTP errors after, no
  horizontal-overflow regression, storage key set parity (`keel:appearance` only;
  no preview or pane keys written), workspace shell/sidebar geometry unchanged on
  desktop and bounded within the intentional 4px token shift on compact frames
  (390 frame height +4px; 768 delta 0).
- `/kit` without fixture does not render KitGallery (production route resolves away
  from kit; `web/src/data/route.test.ts:23` asserts `resolveRoute("/kit", false)` is
  workspace; browser capture reaches the auth gate because no backend is served).
- **Per-file audit**: 17/17 production files classified — 16 shared kit/theme files
  (`web/src/ui/kit/**`, `web/theme.json`) plus the 390 state sub-chip explicit
  `touchTargetStyle` 44×44 floor in `web/src/screens/board/queue.tsx` (the `sm 6→4`
  padding alone measured 42px under Linux font metrics) — 11 `visual-source` with
  before/after product screenshot references, 6 `behavior-api` opt-in defaults
  (`select`/`combobox` controlled-open pass-through and
  `resizable-pane`/`settings-shell`/`sidebar`/`workspace-shell` preview-only props)
  with explicit exemption rationale + product matrix/TUI coverage. SHA-256 before/
  after recorded per file in `production-regression.json`.
  Before/after product package indexes: `dfd53b31…` → `9af5dab6…`.

## Verification commands for this head

- `cd web && nsh check` — exit 0 (P0-1 fix: `web/tsconfig.json` excludes `kit/**`;
  production `web/nsh.json` untouched, no shadcn-nsh dependency)
- `cd web/kit && nsh check` — exit 0 (`preview/canvas/apple/**` excluded there)
- `cd web/kit/preview/canvas/apple && nsh check` — exit 0 (Apple app has its own
  `nsh.json` + lockfile pinning shadcn-nsh v0.20.0)
- `cd web/kit && nsh test` — exit 0 / 48 tests pass (no shadcn-nsh required for
  kit TUI harnesses)
- `cd web && nsh test --target tui src/screens/share.tui.test.tsx` — 3/3 pass;
  `src/screens/work-navigation.test.tsx` — 12/12 pass (spacing `sm` maps to 4px,
  session-row title layout remains intact)
- `cd web && nsh test --target web src/screens/board/board.web.test.tsx` — 11/11 pass
  (task-page share 0.67 floor, 390 claimed copy-link scroll gate and 390 chip 44px
  touch floor)
- `node web/kit/gen-registry.mjs --check` — exit 0 (fresh kit + preview registry;
  EOF blank line removed from generated preview registry and generator)
- `node scripts/preview-boundary.mjs --web web --kit web/kit --package /tmp/keel438-prod-after/Keel` — PASS
- canonical five-player package — exit 0 (package `3e2f1070…`)
- `git diff --check` — exit 0
- `bash scripts/kit-gate.sh` — deterministic + browser-phase result recorded in
  PR #438 verification (see final log; `tui-web` is a bounded 1500s full-suite run).

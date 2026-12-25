# ComponentsPreview canonical evidence — 2026-12-17 review fixes (#438)

Source commit: `ba493714674969dc469d5f51984ab470a3225dc8` (clean; baseline `3de8f831`).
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
  `report.json` `results[*].errors`). Source commit `ba493714`, 68 source file hashes,
  package hash `4e482c3f3278ad6b7b76d12cce69abda19fe997fc84ede1ad1fb142c6fc07f20`.
- **#430 Modal**: Button Modal panel fits viewport (`1202×754 @ (39,23)` desktop,
  `374×830`/mobile variant), title `Button`, unified `关闭` + `ThemeToggle`, no
  `隔离展示`/`返回画布` copy, URL unchanged, ThemeToggle broadcasts to document +
  Chrome, close button / Escape / backdrop each close and restore focus to a present
  trigger (`canvas-card-present-Button`), single-variant `TooltipText` has 0 variant
  selectors/cards, single-state ContainerProof has 0 state selectors.
- **#431 clamp + drag**: card content and background surface drags move the camera;
  interactive control drag does not. Four clamp edges per scenario hit the exact
  `min(scaledWorld × 0.25, viewport × 0.5)` overlap:
  - 1280: panX edges 300.00/300.00 (expected 300.00), panY edges 383.50/383.50 (expected 383.50)
  - 390: panX edges 195.00/195.00 (expected 195.00), panY edges 369.00/369.00 (expected 369.00)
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
  390×844) × dark/light × before (`3de8f831`) / after (`ba493714`).
- Checks: route markers true both phases, 0 console/page/HTTP errors after, no
  horizontal-overflow regression, storage key set parity (`keel:appearance` only;
  no preview or pane keys written), workspace shell/sidebar geometry unchanged on
  desktop and bounded within the intentional 4px token shift on compact frames
  (390 frame height +4px; 768 delta 0).
- `/kit` without fixture does not render KitGallery (production route resolves away
  from kit; `web/src/data/route.test.ts:23` asserts `resolveRoute("/kit", false)` is
  workspace; browser capture reaches the auth gate because no backend is served).
- **Per-file audit**: **12/12 production files** classified — 11 shared kit/theme
  files (`web/src/ui/kit/**`, `web/theme.json`) plus the 390 board state-chip
  `touchTargetStyle` 44×44 floor in `web/src/screens/board/queue.tsx` — **6
  `visual-source`** with before/after product screenshot references (tokens, theme,
  kbd, separator, spinner, queue) and **6 `behavior-api`** opt-in defaults
  (`select`/`combobox` controlled-open pass-through and
  `resizable-pane`/`settings-shell`/`sidebar`/`workspace-shell` preview-only props)
  with explicit exemption rationale + product matrix/TUI coverage. SHA-256 before/
  after recorded per file in `production-regression.json`.
  Before/after product package indexes: `dfd53b31…` → `fbf8a733…`.
- **Overlay split-out**: the five overlay-spacing files
  (`dialog`/`popover`/`context-menu`/`dropdown-menu`/`tooltip` in
  `web/src/ui/kit/components/`) are removed from this PR and preserved on branch
  `task/kit-overlay-spacing-followup` (commit `f974af53`); their open-state evidence
  belongs to a separate change/PR and is not claimed here. The capability spec now
  carries the explicit 12-file carve-out and excludes these five files.

## Verification commands for this head

- `cd web && nsh check` — exit 0 (P0-1 fix: `web/tsconfig.json` excludes `kit/**`;
  production `web/nsh.json` untouched, no shadcn-nsh dependency)
- `cd web/kit && nsh check` — exit 0 (`preview/canvas/apple/**` excluded there)
- `cd web/kit/preview/canvas/apple && nsh check` — exit 0 (Apple app has its own
  `nsh.json` + lockfile pinning shadcn-nsh v0.20.0)
- `cd web/kit && nsh test` — exit 0 / 48 tests pass (no shadcn-nsh required for
  kit TUI harnesses)
- `cd web && nsh test --target tui src/screens/share.tui.test.tsx` — 3/3 pass;
  `src/screens/work-navigation.test.tsx` — 12/12 pass (spacing `sm` maps to 4px)
- `cd web && nsh test --target web src/screens/board/board.web.test.tsx` — 11/11 pass
  (task-page share 0.67 floor, 390 claimed copy-link scroll gate, 390 state-chip
  44px touch floor)
- `node web/kit/gen-registry.mjs --check` — exit 0 (fresh kit + preview registry)
- `node scripts/preview-boundary.mjs --web web --kit web/kit` — SOURCE-PASS;
  against `/tmp/keel438-prod-after/Keel` the package boundary is PASS (not a CI step yet)
- `openspec validate feat-components-preview-shell --strict` — exit 0
- canonical five-player package — exit 0 (package `4e482c3f…`)
- `git diff --check` — exit 0
- `bash scripts/kit-gate.sh` — deterministic phase PASS (incl. check-apple;
  `tui-web` bounded 1500s TIMEOUT with 0 failed; browser phase BLOCKED locally without
  `agent-browser`). Full web suite is covered green by CI `web-tests` + `web-extras`.

## Recorded non-blocking follow-ups

- CI does not yet run `check-kit`, `check-apple`, or `preview-boundary --package`
  (the `web` check excludes `kit/**` and web-tests only include KitGallery); tracked
  as a separate CI issue by the reviewer/owner, non-blocking here.
- Production capture packages built with wasm-bindgen 0.2.129; `kit-prod` capture is
  at the auth gate (no backend served); select/combobox controlled-open unit tests
  and #430–#432 issue-level acceptance scope are recorded follow-ups, non-blocking.

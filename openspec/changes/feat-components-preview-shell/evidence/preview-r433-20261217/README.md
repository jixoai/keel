# ComponentsPreview #433 evidence — Apple Theme + coverage + Shell baseline (2026-12-17)

Packaged canonical preview built from `task/feat-components-preview-shell` (base `origin/main`
`3de8f831`, nsh 0.10.0, shadcn-nsh pinned **v0.20.0** / commit
`ef7fe7f539921526021e375c8c0bc68a792679de`) with:

`HTTPS_PROXY=http://127.0.0.1:17890 HTTP_PROXY=http://127.0.0.1:17890 ALL_PROXY=http://127.0.0.1:17890 node scripts/preview-canvas-build.mjs /tmp/keel-preview-dual`

Served from the packaged output at `127.0.0.1:13798`; captured at 1280×800 and 390×844 in
dark/light. `report.json` holds 68 checks (0 failed), 16 screenshots, per-scenario measurements,
source hashes and packaged `index.html`/`boot.js`/`apple`/`shell` hashes. Screenshots are under
`screenshots/`.

## #433 Apple Theme — fifth player (`?mode=apple`)

- `web/kit/preview/canvas/apple/App.tsx` uses **real shadcn-nsh v0.20.0 components** with
  `selectTheme(apple)`: 16 cards covering 21 modules — Toggle/ToggleGroup, NumberInput,
  Toolbar, HoverCard, Carousel, Calendar, DatePicker, OtpInput, PasswordInput, Rating, Tree,
  FileInput, CodeBlock, Stat, Status, Link, Item, Listbox, Message/Bubble, Attachment.
- Reachable from the Chrome toolbar `Apple` button (`canvas-open-apple`) and directly via
  `?mode=apple&theme=dark|light`; the toolbar entry is visible at both viewports (present
  controls: 56; canvas entry opens `?mode=apple&theme=dark`). Returning via `返回画布` lands on
  `?mode=canvas&theme=<current>` with the active theme preserved.
- `ThemeToggle` in the Apple player switches `dark ↔ light` and updates the toggle label
  (measured both directions: `主题 深色` ↔ `主题 浅色`). Both themes captured.
- All 16 cards are in the packed DOM with non-zero geometry and every card is reachable via the
  internal scroll; top/mid/bottom screenshots capture the catalog at each viewport/theme.
- Locale fix: the Apple app vendors shadcn-nsh v0.20.0 `locales/ui.yml` at
  `web/kit/preview/canvas/apple/locales/ui.yml` (with `"locales": ["en-US"]` in its `nsh.json`)
  so component-owned labels resolve — Calendar shows `December 2026` / `Su Mo Tu We Th Fr Sa`
  and FileInput shows `Choose files` / `Drop files here` (previously `en-US.ui.*` keys).
- Layout fixes verified in screenshots: Carousel slides fill the content width (Harbor/Dunes/
  Glacier) with arrows in a row; OtpInput cells lay out in a single horizontal row via
  `groupStyle`; Calendar/DatePicker labels resolve in both themes.
- **Coverage inventory**: `web/kit/preview/shadcn-nsh-coverage.md` maps all 87 shadcn-nsh
  v0.20.0 docs component slugs → Keel kit / page-fitted / missing:
  **40 covered, 13 page-fitted, 34 missing** (each slug listed once). The Apple catalog
  demonstrates 21 real modules (14 of the missing slugs + 7 page-fitted slugs). Missing P0:
  `toggle`, `link`, `nav-stack`; P1: 16 (including the blocked Slider); P2: 15. Page-fitted extraction
  targets are listed with file:line evidence.
- **UNCOVERED — Slider**: shadcn-nsh v0.20.0 `packages/ui/slider.tsx:152` fails `nsh check`
  under nsh 0.10.0 with `TS2740: Type 'SliderRef' is missing the following properties from type
  'ViewRef'`. The pin stays v0.20.0 and the catalog shows a note instead of handwriting an
  imitation; it is blocked on upstream shadcn-nsh/NSH type alignment.
- Screenshots: `apple-{1280,390}-{dark,light}-{top,mid,bottom}.png` (12).

## #433 Shell baseline alignment (main #381/#388/#396)

- Preview-only shell (`web/kit/preview/shell-preview.tsx`) now reads the production material
  plan (`resolveShellMaterial` / `shellSurfaceStyle` / `currentShellHost`) for the system bar,
  sidebar, mobile bottom nav and action bar. On the web capture the fallback gradient spans the
  theme tokens: dark `rgb(32, 38, 31) → rgb(22, 27, 23)`, light `rgb(245, 249, 242) → rgb(234,
  242, 231)` (computed `backgroundImage` recorded for both surfaces).
- System bar is **52px** (`workshop.systemBarHeight`) with the `KEEL` wordmark (`tracking.brand`)
  + current section breadcrumb; primary title uses the section hierarchy (20px token), context
  title uses `typeScale.lg` (18px) inside a 52px header band.
- Desktop primary nav is the **208px** macOS-style list: section kicker `导航`, icon + label
  rows, selected glass pill (`glassState()`), right border/edge highlight; clicking a row
  updates both primary title and breadcrumb (`工作台 → 会话`).
- Desktop context layer is the parallel **280px** right surface; focusing it while open targets
  `shell-context-layer`. On mobile the 208px sidebar is absent and a **65px** bottom nav with
  four tabs + icons replaces it; opening context overlays below the 52px system bar
  (`y=52`, 390×792, bottom 844), and closing restores focus to `shell-open-context`.
- Desktop and mobile layer-model toggle still lists `system / primary / context / action /
  overlay`; document scroll/overflow remains zero at both viewports (`scrollWidth=1280/390`,
  `scrollHeight=800/844`). The semantic marker gate remains BLOCKED/UNCOVERED as declared.
- Baseline comparison (same repo, archived #381 evidence):
  - dark 1280: [baseline](../../../archive/2026-12-16-keel-shell-nav-material/evidence/screens/after/dark-1280-expanded.png) vs [preview](screenshots/shell-1280-dark.png)
  - light 1280: [baseline](../../../archive/2026-12-16-keel-shell-nav-material/evidence/screens/after/light-1280-expanded.png) vs [preview](screenshots/shell-1280-light.png)
  - dark 390: [baseline](../../../archive/2026-12-16-keel-shell-nav-material/evidence/screens/after/dark-390-bar.png) vs [preview](screenshots/shell-390-dark.png)
  - light 390: [baseline](../../../archive/2026-12-16-keel-shell-nav-material/evidence/screens/after/light-390-bar.png) vs [preview](screenshots/shell-390-light.png)
- Screenshots: `shell-{1280,390}-{dark,light}.png` (4).

## Checks run on source + packaged preview

- `cd web/kit && nsh check` — exit 0 (only pre-existing preview class warnings + shadcn-nsh
  calendar class warning)
- `cd web/kit && nsh test` — 48/48 passed
- `node --check scripts/preview-canvas-build.mjs` — pass
- canonical five-player package (`nsh package --target web` for chrome/world/presentation/shell/
  apple) — exit 0 with nsh 0.10.0; role package sizes: chrome 6.6 MB, world 7.5 MB,
  presentation 7.4 MB, shell 6.4 MB, apple 9.5 MB
- browser capture `report.json` — 68/68 checks pass, 0 app/console/HTTP errors across 8
  scenario pages + 2 toolbar-entry pages; 16 screenshots
- `node web/kit/gen-registry.mjs --check` — exit 0; registry freshness PASS (kit +
  preview byte-identical; kit manifest 53 entries, preview 3; classification 52 entries / 1
  alias / 55 children / 145 exclusions)
- `node web/kit/gen-registry.mjs --self-test-classification` — PASS
- `node scripts/preview-boundary.mjs --web web --kit web/kit` — exit 0, SOURCE-PASS
  (graph PASS, manifest PASS; package NOT-REQUESTED); `--self-test` PASS
- `git diff --check` — exit 0
- source/packaged hashes are in `report.json` (`sourceHashes`, `packageHashes`). Registry-only
  follow-up edits (`gen-registry.mjs` zero-arg compose factories, `preview-manifest.tsx`
  exclusion entries for material types/helpers, regenerated `kit-registry.generated.tsx`) came
  after the capture and do not change the rendered preview UI.

## Residual BLOCKED / UNCOVERED (explicit)

1. **Slider (shadcn-nsh v0.20.0)**: upstream TS2740 at `packages/ui/slider.tsx:152` under nsh
   0.10.0; not hand-imitated; pinned dependency kept. Owner: upstream shadcn-nsh/NSH type fix.
2. **Coverage entries outside the Apple catalog**: the inventory has 40 covered / 13 page-fitted
   / 34 missing; the catalog demos 21 modules. The remaining 19 missing slugs + Slider are
   prioritized in `web/kit/preview/shadcn-nsh-coverage.md` (P0/P1/P2) and are **not** claimed as
   previewed. Extracting the 13 page-fitted components is the next kit slice.
3. **NSH packaged semantic-class transport**: existing contract blocker; the Shell layer model
   only declares intended classes and remains BLOCKED/UNCOVERED (not a #433 regression).

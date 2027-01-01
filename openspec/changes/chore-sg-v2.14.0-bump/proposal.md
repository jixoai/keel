# Proposal: chore-sg-v2.14.0-bump

## Why

Upstream `jixoai/nsh-solid-glass` released **`sg-v2.14.0`** (tag object
`04fd313025e90ffc7631ab1e7cc8eb865ad93631` → commit
`b28e1663d7bff7edcadee96025259c80652b3b0a`, published 2026-12-31T15:17:53Z;
35 commits / 118 files +11524/−645 after `sg-v2.13.1`, including the patch
`sg-v2.13.2`: 12 commits / 37 files +1380/−79). It is an additive minor on top
of the pinned `sg-v2.13.1` (`989bed52…`):

1. **PR #207 `feat-sg-shell-header-brand` (issue #206)** — all three shells
   render one unified header block: left = navigation toggle + brand block,
   middle = page `title`/`subtitle` centered on wide desktops (left-aligned on
   narrow/drawer/compact bars), right = `headerMeta`/`headerActions`/captions.
   The brand leaves the sidebar body (AppShell rail overlay keeps
   `sidebarSearch` only; NativeShell sidebar `TitleBar` pane
   `native-sidebar-brand` in `full` / `native-toolbar-brand` otherwise;
   UnifiedShell `unified-sidebar-brand` / `unified-main-brand`, sidebar body
   `brandRow` removed). Additive prop `brandMode?: "none" | "logo" | "full"`
   (default `"full"`; `DEFAULT_BRAND_MODE`, `shellBrandMode()` barrel-exported)
   on `AppShell`/`NativeShell`/`UnifiedShell`; narrow bars shrink `"full"` to
   the mark only. `shellSidebarBrandForm` (pure, exported) shrinks the full
   block to the mark only when the pane room after the runtime
   `titleBar().left` inset (≈77 pt macOS traffic lights), toggle, padding and
   any `sidebarHeader` slot cannot hold it. `nativeToolbarBrandShown` now
   answers `mode !== "full"` (legacy `compactToolbar`/`drawerOpen` flags stay
   in the signature and no longer change the answer).
2. **PR #210 `feat-sg-edge-fade` (issue #206)** — additive `edgeFade?: boolean`
   (default `false`) on `AppShellProps`/`NativeShellProps`/`UnifiedShellProps`
   and `PreviewPanelProps`; pure `edgeFadeMask`, `edgeFadeMaskFor` (8–48 pt
   depth, capped at 50 % per edge), `edgeFadeViewStyle` and the `EdgeFade`
   wrapper (existing wildcard exports).
3. **PR #211 `feat-sg-liquid-glass-9376` (issue #206; upstream
   longbridge/nsh#9376)** — tint-only native Liquid Glass: `LIQUID_TINT_TABLE`,
   `LIQUID_GLASS_TINT_MAX` 0.8, `LIQUID_GLASS_TINT_MAIN_MAX` 0.9,
   `liquidTintFor`, `liquidEdgeShadow`, `liquidButtonControl`, `LiquidTintSurface`;
   **helper semantic change:** `liquidTint` returns the calibrated native tint
   instead of `token("glass-control")`.
4. **PR #208 `docs-agent-and-library-docs`** (consumer skill, `llms.txt`/
   `llms-full.txt`, docs staging) and **PR #209 `docs-vitro-icon-standard`**
   (`docs/ICONS.md`, `assets/icon.icon` template); `sg-v2.13.2` PR #204 makes
   `check-test-practice.mjs` follow simple test/describe aliases (#203).

`SG_VERSION` `"2.13.1"` → `"2.14.0"`; `src/sg/index.ts` adds `DEFAULT_BRAND_MODE`
and `shellBrandMode`; `theme/` and `scripts/lint-solid-glass.mjs` diffs empty;
upstream counts at the tag: 1070 tests / 81 files, contract gate 950
self-checks, contrast gate 97, 140 Preview entries / 281 components / 39
modules, state matrix 61/99/160. No breaking public API change.

Keel's pinned gitlink was still `sg-v2.13.1`, so the product shell still drew
the brand in the sidebar body and the Owner 2027-01-01 feedback on Windows
(jixoai/nsh-solid-glass#214: "顶部放 LOGO，而不是放左侧栏") was unsatisfied.

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink `989bed52…` (`sg-v2.13.1`) →
  `b28e1663d7bff7edcadee96025259c80652b3b0a` (`sg-v2.14.0`).
- **Brand decision (Owner 2027-01-01):** `web/App.tsx` `ProductShell` and
  `web/src/screens/board/harness.tsx` pass `brandMode="logo"` beside the
  existing `brand={{ name: "Keel", logo: <KeelMark size={24} /> }}`: the brand
  draws in the top bar (sidebar `TitleBar` pane in `full` mode, toolbar pane in
  collapsed/drawer/phone) as the mark only — no `Keel` name text. `full` would
  show the name but shrinks to the mark under the macOS 77 pt inset and on
  compact bars (and could ellipsis), so `logo` is deterministic across
  platforms. `KitGallery.tsx`/`ComponentsPreview.tsx` keep the default (`full`)
  because those are internal tooling surfaces where the "Keel UI Kit" name
  helps and it proves the full block still has a consumer.
- **Smoke test** (`web/src/ui/solid-glass.smoke.test.tsx`): `SG_VERSION`/
  `sgVersion` `2.14.0`; `nativeToolbarBrandShown` per v2.14 (`full` false,
  `collapsed` true, `drawer` open and closed true, `mobile` true); new pure
  assertions for `DEFAULT_BRAND_MODE`/`shellBrandMode`, `shellSidebarBrandForm`,
  `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle`, `LIQUID_TINT_TABLE`/
  `liquidTintFor`/`liquidTint` semantic change/`liquidEdgeShadow`/
  `liquidButtonControl`.
- **Header/nav tests:** `web/src/screens/header-layout.test.tsx` adds the
  centered wide title in `native-title-region`, the sidebar-bar brand
  (`native-sidebar-bar >> native-sidebar-brand`, never in the sidebar body) and
  no `Keel` name text at 1280/768/390; `web/src/screens/windows-nav.tui.test.tsx`
  asserts the full-mode sidebar-bar brand (no toolbar brand), the collapse →
  toolbar brand handoff (mark only), and the drawer/phone toolbar brand.
- **Pin text:** `NOTICE` (tag `sg-v2.14.0`, commit `b28e1663…`),
  `design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`,
  kit comment current-pin wording, `web/src/ui/kit/test/s3-b0-form-contract.ts`,
  `openspec/specs/app-shell/spec.md` (1 line),
  `openspec/changes/keel-sg-component-migration/*` current-pin text +
  `design.md` §9.9.22, `tasks.md` X.32,
  `openspec/changes/keel-native-header-actions/design.md` (current pin).
- **Known boundaries:** #760 header evidence (title x/width, sidebar brand
  coordinates) was captured on `sg-v2.13.1` and is invalid on `sg-v2.14.0`
  (1280 long-title title `x/w` `202/864` → `407/455`, the evidence's
  `capture.mjs` `titleSpan.w >= 550` assertion no longer holds) — not
  recaptured in this bump; the evidence README is annotated, and the
  staleness is recorded in jixoai/keel#770 (待重采; #760 has no comment
  posted yet at this writing — it is posted with the follow-up commit).
  No real macOS/Windows host run or screenshot in
  this bump (headless macOS/Windows-sim only). The Owner's remaining sg#214
  items (brand in the main toolbar, Windows left gap, capsule radius) are
  SG-side and wait for a later tag (sg-v2.14.1); Keel does not work around them
  locally. No `web/nsh.lock`/`web/kit/nsh.lock` change (nsh pin untouched).

## Impact

- Affected specs: `ui-kit` (unified shell header brand-in-top-bar contract at
  the pin), `app-shell` (current pin line).
- Affected code: `third_party/nsh-solid-glass` gitlink, `web/App.tsx`,
  `web/src/screens/board/harness.tsx`, `web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/screens/header-layout.test.tsx`,
  `web/src/screens/windows-nav.tui.test.tsx`, pin text files above.
- No backend/API/CLI change; no theme/nsh pin/version bump.

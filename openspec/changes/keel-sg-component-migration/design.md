# Design — keel-sg-component-migration (S3 planning)

> **Current state (2027-01-01, kept current by B0 + the `sg-v1.11.1` pin
> bump + the `sg-v2.1.0` pin bump + the `sg-v2.1.1` patch bump + the
> `sg-v2.2.0` minor bump + the `sg-v2.3.0` minor bump + the `sg-v2.4.0` minor
> bump + the `sg-v2.4.1` patch bump + the `sg-v2.4.2` patch bump + the
> `sg-v2.9.1` pin bump + the `sg-v2.9.3` patch bump + the `sg-v2.9.5` patch
> bump + the `sg-v2.9.6` patch bump + the `sg-v2.9.7` additive minor bump +
> the `sg-v2.9.8` additive minor bump + the `sg-v2.9.9` test/docs-only patch
> bump + the `sg-v2.9.10` fix patch bump + the `sg-v2.9.11` docs/CI/chips-only
> patch bump + the `sg-v2.9.12` SearchField + progressive-blur ramps patch
> bump + the `sg-v2.9.13` SearchField accessible-name fallback patch bump +
> the `sg-v2.10.0` progressive-blur removal, SmallWindow material + drag,
> Android blur-less + onBack, demo GitHub link minor bump + the `sg-v2.11.0`
> Collapsible framed/bare faces minor bump + the `sg-v2.12.0` PreviewPanel bay
> scroll + container-layer modals + ChartStatCard minor bump + the `sg-v2.13.0`
> Windows left-sidebar nav + NavPage back-contract minor bump + the `sg-v2.13.1`
> consumer test-practice gate patch + the `sg-v2.14.0` unified shell header
> (brandMode, top-bar brand, centered page title) + edgeFade + Liquid Glass
> nsh#9376 tuning minor bump + the `sg-v2.14.1` top-bar brand in the main
> toolbar, Windows adaptive sidebar band, capsule all-pill radius + PreviewPanel
> `syncStateToVariant` patch bump):**
> the `chore/sg-v2.14.1-bump` PR pins **`sg-v2.14.1`** (`443d92c46…`, published
> 2027-01-01T11:23:03Z; patch on `sg-v2.14.0`, 12 commits / 54 files
> +1859/−419: PR #217 `feat(sg): NativeShell top-bar brand, Windows adaptive
> sidebar band, capsule ...` (issue #214; Owner 2027-01-01) — NativeShell
> renders the brand block (`native-toolbar-brand`) in the MAIN toolbar row on
> every mode (expanded `full` included, collapsed, drawer, phone; the sidebar
> `TitleBar` pane keeps only the collapse toggle + `sidebarHeader` slot;
> `native-sidebar-brand` / `sidebarBrandMode` removed; `nativeToolbarBrandShown`
> returns `true` for every mode, signature unchanged; `brandMode`
> `none`/`logo`/`full` and the narrow shrink still drive the toolbar brand;
> `shellSidebarBrandForm` stays exported for `UnifiedShell`; toolbar brand
> wrapper `minWidth: 24` + title region 72 pt floor), Windows sidebar top band
> reserves no macOS traffic-lights room (`native-sidebar-header`
> `paddingLeft: nativePanelPadding(true)` = 8; NativeShell no longer reads
> `titleBar().left`; runtime `TitleBar` owns `title_bar_insets`), new internal
> `src/sg/capsule.tsx` (`CapsuleGroupProvider` / `inCapsule()` /
> `capsuleSelectedRadius()` = `concentric(R.pill, 3)` = 996) makes every
> `Btn`/`Button`/`IconButton` inside the `toolbarActions`/`toolbarLeading`
> capsule pill-radius (outside stays `R.control` 11; no public export change);
> PR #216 `fix(sg): PreviewPanel syncStateToVariant` (issue #215) — new pure
> `previewVariantState(variant)` (barrel-exported) returns
> `variant.props.previewState` only when it is a string in `PREVIEW_STATES`,
> additive `syncStateToVariant?: boolean` (default `false`) sets `variantId` and
> `stateId` in one batch when the mapped state is declared by the entry;
> `SG_VERSION` `"2.14.0"` → `"2.14.1"`; `src/sg/index.ts` adds
> `previewVariantState`; theme/ and `scripts/lint-solid-glass.mjs` diffs empty;
> upstream counts: 1098 tests / 82 files, contract gate 985 self-checks (rule
> (ad) 70 self-test cases; new rule (ag) 16 probes + 19 self-test cases),
> contrast gate 97, i18n 4001 keys, 281 components / 39 modules. Keel impact:
> product NativeShell keeps `brandMode="logo"` (Owner 2027-01-01: top-bar LOGO
> only; `web/App.tsx` + `web/src/screens/board/harness.tsx` comments updated);
> `ComponentsPreview` passes `syncStateToVariant` to the public `PreviewPanel`
> (#215); `weight-catalog` keeps its pair-diff fallback; smoke test updates
> `SG_VERSION` `"2.14.1"`, `nativeToolbarBrandShown` all true,
> `previewVariantState` pure assertions; `header-layout` asserts
> `native-toolbar >> native-toolbar-brand` at 1280/768 (no sidebar pane/body
> brand, no `Keel` text); `windows-nav` asserts full-mode toolbar brand and
> the Windows sidebar band toggle x = bar.x + 8; `WeightPreview` asserts the
> synced State tab on Variant picks; `#760` header evidence remains stale
> pending recapture; Keel's own nsh pin untouched; §9.9.23).
> The prior current state was the `chore/sg-v2.14.0-bump` PR pinning
> **`sg-v2.14.0`** (`b28e1663…`, published
> 2026-12-31T15:17:53Z; additive minor on `sg-v2.13.2` — 12 commits / 37 files
> +1380/−79: PR #204 test-practice gate follows simple test/describe aliases
> (#203) + README screenshot recapture — and 35 commits / 118 files
> +11524/−645 after `sg-v2.13.1`: PR #207 `feat-sg-shell-header-brand`
> (issue #206) — one header block per shell: brand in the top bar
> (`native-sidebar-brand` full / `native-toolbar-brand` otherwise;
> `sg-bar-brand`; `unified-sidebar-brand` / `unified-main-brand`; sidebar body
> brandRow removed), additive `brandMode?: "none" | "logo" | "full"` (default
> `full`; `DEFAULT_BRAND_MODE` + `shellBrandMode()` barrel-exported),
> `shellSidebarBrandForm` (window.ts pure helper: shrinks to the mark when the
> pane room after the runtime `titleBar().left` inset ≈77 pt, toggle, padding
> and slot cannot hold the full block), centered page title on wide desktops,
> `nativeToolbarBrandShown` now answers `mode !== "full"` (legacy flags stay in
> the signature, no longer change the answer); PR #210 `feat-sg-edge-fade`
> additive `edgeFade?: boolean` (default false) on the three shells +
> `PreviewPanel`, pure `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle` +
> `EdgeFade` wrapper (existing wildcard exports); PR #211
> `feat-sg-liquid-glass-9376` (upstream longbridge/nsh#9376) tint-only liquid
> glass — `LIQUID_TINT_TABLE`, `LIQUID_GLASS_TINT_MAX` 0.8,
> `LIQUID_GLASS_TINT_MAIN_MAX` 0.9, `liquidTintFor`, `liquidEdgeShadow`,
> `liquidButtonControl`, `LiquidTintSurface`; helper semantic change:
> `liquidTint` returns the calibrated native tint instead of
> `token("glass-control")`; PR #208 consumer agent skill/llms.txt/docs
> distribution; PR #209 `docs/ICONS.md` + `assets/icon.icon` template;
> `SG_VERSION` `"2.13.1"` → `"2.14.0"`; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; upstream counts: 1070 tests / 81
> files, contract gate 950 self-checks (rule (ac) 808→855; rule (ad) 855→923;
> rule (ae) 923→950), contrast gate 97 self-tests, 140 Preview entries / 281
> components / 39 modules, state matrix 61/99/160, ai-parity 114 unchanged.
> Keel impact: the product NativeShell passes `brandMode="logo"` (Owner
> 2027-01-01: brand in the top bar as the LOGO only; `web/App.tsx` +
> `web/src/screens/board/harness.tsx`), so the brand leaves the sidebar body
> and draws the mark only; no `edgeFade` opt-in (default false) and no
> `liquid*` call site; smoke test updates `SG_VERSION` `"2.14.0"`,
> `nativeToolbarBrandShown` (drawer open / collapsed → true),
> `shellSidebarBrandForm`/edgeFade/liquid pure assertions; `header-layout`
> test adds the centered title, sidebar-bar brand and no `Keel` name text;
> `windows-nav` asserts the collapse → `native-toolbar-brand` handoff and the
> drawer/phone toolbar brand; the `#760` header evidence (captured on
> `sg-v2.13.1`) is invalid pending recapture; sg#214 residuals (brand in the
> main toolbar, Windows left gap, capsule radius) wait for a later sg tag
> (sg-v2.14.1); Keel's own nsh pin untouched; §9.9.22).
> The prior current state was the `chore/sg-v2.13.1-bump` PR pinning
> **`sg-v2.13.1`** (`989bed52…`, published
> 2026-12-30T22:48:34Z; 1 upstream tag after `sg-v2.13.0`: PR #197
> `feat-sg-testing-best-practice` (issue #196 / longbridge/nsh#9240) —
> `scripts/check-test-practice.mjs` + `--self-test` 31 checks + consumer
> `--root <consumer-root>` mode skipping pinned sg copies, one-app-per-test
> rule, upstream suite refactor to 1001 tests / 79 files, no assertion removed;
> patch on `sg-v2.13.0`, no `src/sg/**` product change except
> `src/sg/version.ts` + tests; `SG_VERSION` `"2.13.0"` → `"2.13.1"`;
> `src/sg/index.ts` diff empty; theme/ and lint script diffs empty; cumulative
> delta `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558) — and on top
> of `sg-v2.12.0` PR #199 `fix-native-windows-left-rail` (issue #198 /
> jixoai/keel#746) — NativeShell's Windows desktop windows keep first-level nav
> in the LEFT sidebar (`full` / `collapsed` / `drawer`), `ShellMode` drops
> `"horizontal"`, the `native-nav-strip` strip/testID and
> `stripButton`/`navStrip` are removed, and `nativeToolbarBrandShown` narrows
> its public mode union 5→4 (`"full" | "collapsed" | "drawer" | "mobile"`);
> Windows chrome (frameless caption buttons 138 pt reserve, Mica wash,
> `chromeWindowsBlur(mica())`) is unchanged — plus PR #195
> `refactor-navpage-back` (issue #194): the three shells register their
> `nsh/mobile` `BackHandler` listener only while their drawer is open OR `onBack`
> is passed, and the kit `NavPage` passes the official back contract
> (`popOnBack` / `onBackPress` / `onDismiss` / `popOnSwipe`) straight through to
> `nsh/base`. Counts at the tag: 1001 tests / 79 files; contract gate 804
> self-checks (rule (x) 782→800; rule (ab) 800→804); catalog 140 Preview entries
> / 280 components / 39 modules; state matrix 61/99/160; ai-parity 114
> unchanged; contrast gate 85 unchanged. Keel call sites: no Keel code
> annotates/switches on the narrowed `nativeToolbarBrandShown` mode union; Keel
> passes no shell `onBack` and renders no product `NavPage`; new headless
> `web-extras` test `web/src/screens/windows-nav.tui.test.tsx` proves Windows
> `platform: "windows"` → left sidebar (`native-sidebar` x 0/192, no
> `native-nav-strip`, collapse/expand; narrow drawer at 700 via
> `chat-view.harness` `shell: true`, `Open menu`; phone 390 bottom bar) — it
> skips honestly under `--target tui` (where `platform.os` is `"macos"`);
> smoke test asserts `SG_VERSION` `"2.13.1"` and the NavPage back contract;
> the consumer test-practice gate (`--root .`) is clean after fixing its 25
> initial findings and is wired into the CI `gates` job; Keel's own nsh pin is
> untouched; §9.9.21).
> The prior current state was the `chore/sg-v2.13.0-bump` draft (pinned
> `sg-v2.13.0` `379cf1c6…`, superseded by this PR). Before that the
> `chore/sg-v2.12.0-bump` PR pinned
> **`sg-v2.12.0`** (`fd32d9d7…`, published
> 2026-12-30T12:08:33Z; 1 upstream tag after `sg-v2.11.0`: PR #191
> `fix-sg-preview-bay-scroll-and-scoped-dialog` (jixoai/keel#737 /
> nsh-solid-glass#189) — PreviewPanel bounded bay scroll (`BAY_MIN_HEIGHT` 170 /
> `BAY_MAX_HEIGHT` 420, `${prefix}-bay-scroll`, bounded root/mid-row/right-column
> flex chain, wide rail natural height up to 540) and additive
> `layer?: DialogLayer` (`"window" | "container"`, default unchanged;
> `"container"` renders in-tree `ScopedDialog`/`ScopedSheet` over the nearest
> positioned ancestor — focus Close/Cancel, Escape keymap, backdrop press, no
> desktop title-bar band, `animation` ignored; nsh 0.11.1 has no scoped modal
> host — Tab trap/focus restore/aria-modal inerting stay upstream) — and PR
> #192 `feat-sg-chart-stat-card` (issue #190: 39th public module
> `src/sg/kit/stats.tsx` `ChartStatCard` + `buildUsageSeriesWindow`/
> `usagePointsFromSeries`/`utcDayKey`/`utcDayStartMs` + types
> `ChartStatCardProps`/`ChartStatCardLabels`/`UsageSeriesBucket`/
> `UsageSeriesPoint`); `SG_VERSION` `"2.11.0"` → `"2.12.0"`; `src/sg/index.ts`
> adds the `stats` exports (the existing `export * from "./kit/overlays"`
> already carried the `DialogLayer` type); delta 9 commits / 47 files
> +3166/−214; 731 tests / 78 files; contract gate 782 self-checks (rule (z) 32
> probes + 25 self-test cases → 749; rule (aa) 46 probes + 33 cases → 782);
> catalog 140 Preview entries / 280 components / 39 modules; state matrix
> 61/99/160; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; Keel wiring: kit
> `Dialog`/`AlertDialog`/`Sheet` adapters forward `layer`; ComponentsPreview
> canvas Dialog/AlertDialog/Sheet cards render `layer="container"` inside their
> positioned card stage (`canvas-overlay-stage-*`, first-paint forced open
> focuses the owning card), main-canvas layer specimens use the real adapters
> (`layer-specimen-*-stage`), canvas card bodies are bounded scrolls; the
> PreviewPanel bay scroll needs no call-site change; smoke test asserts
> `ChartStatCard` + pure helpers; Keel's own nsh pin is untouched; §9.9.20).
> The prior current state is the `chore/sg-v2.11.0-bump` PR, which pins
> **`sg-v2.11.0`** (`84603cc7…`, published
> 2026-12-29T15:06:30Z; 1 upstream tag after `sg-v2.10.0`: `sg-v2.11.0` — PR
> #186 `fix-sg-collapsible-bare` (jixoai/keel#713 Q7): `Collapsible` gains
> optional `variant?: "framed" | "bare"` (type `CollapsibleVariant`,
> barrel-exported via the existing `export * from "./kit/navigation"` —
> `src/sg/index.ts` diff empty): `framed` (default) = one `panel()` face + row
> inset 6 pt (`COLLAPSIBLE_FRAME_INSET`) + concentric row radius
> `concentric(R.card, 6)` = 8, icon tile 7; `bare` = no root panel/padding/
> ring, row `R.control` = 11 for embedding in a caller `Card`/dialog;
> props/a11y/content mount/motion unchanged; preview variants `framed`/`bare`;
> rule (y) 11 probes + 11 self-test cases → 724 self-checks; 717 tests / 77
> files; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; upstream delta
> 11 commits / 53 files +884/−154; Keel call-site migration: `settings.tsx` 4
> Card-hosted disclosures pass `variant="bare"` (`settings-advanced`,
> `settings-models-diagnostics`, `settings-plugin-diagnostics`,
> `settings-update-advanced`), `ModelMetadataDialog` model-advanced (FieldGroup,
> no outer Card) keeps the default `framed`; smoke test renders both faces
> through the barrel + a dedicated harness; §9.9.19). The prior current state
> below is the separate `chore/sg-v2.10.0-bump` PR, which pins **`sg-v2.10.0`**
> (`f751dba6…` →
> `33a7d74c…`, published 2026-12-28T20:42:18Z; 1 upstream tag after
> `sg-v2.9.13`: `sg-v2.10.0` — progressive-blur regression fix (removes
> injected band-base Views + breaking rampBaseStyle removal), SmallWindow
> floating-canvas material + drag, Android always blur-less + shell onBack,
> demo GitHub link; 4 PRs merged since — #181, #180, #179, #178, plus #177
> docs — **breaking removal of public `rampBaseStyle`** (public in
> sg-v2.9.12–v2.9.13) and `SidebarBlurBase`, host grounding via internal
> `src/sg/ground.tsx`, **public type change: `SmallWindowTier` narrows and
> drops `"android"`**, additive shell `onBack?: () => boolean` on
> AppShell/NativeShell/UnifiedShell, additive `IconName` `github`, additive
> `windowDrag?: boolean` default true; `src/sg/index.ts` diff empty (no new
> export); `SG_VERSION` `"2.9.13"` → `"2.10.0"`; upstream delta 22 commits /
> 113 files +3563/−993; counts 715 tests / 77 files · 139 Preview entries /
> 279 components / 38 modules · contract gate **705** self-checks · ai-parity
> 114 · contrast gate 85 · theme/ and `scripts/lint-solid-glass.mjs` diffs
> empty; sg tree nsh 0.11.1 (Keel's own nsh pin untouched: `nsh-extra
> ^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock` files resolve
> `0.11.0`, CI/release setup-nsh `v0.11.0`); Keel has no product call site for
> `rampBaseStyle`/`SidebarBlurBase`/`railBlurBase`/`sidebarBlurBase`
> (`web/src` product grep = 0; only the smoke test asserted the removed export
> and is updated), no `SmallWindowTier`/`SmallWindow` product call site, no
> `onBack` shell prop passed, no `github` `IconName` added; §9.9.18). No
> component migrated in the bump and no product call-site change; disposition
> partition unchanged (consumed=46/migrating=1/retained=0/waiting=0). The
> prior current state below is the separate `chore/sg-v2.9.13-bump` PR, which
> pins **`sg-v2.9.13`** (`e5c99ee1…` → `9de0132c…`, published
> 2026-12-27T23:20:00Z; 1 upstream tag after
> `sg-v2.9.12`: `sg-v2.9.13` — SearchField accessible-name fallback for empty
> label/placeholder (PR #174), patch — `src/sg/kit/consumer.tsx` (+6/−2)
> computes `SearchField`'s accessible name with a new `fieldLabel()` helper
> (`props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
> "Search"`), so an empty-string or whitespace-only `accessibilityLabel` /
> `placeholder` counts as absent and falls through to `"Search"` instead of
> producing an empty accessible name; no new prop, no label-fallback change
> beyond the documented chain, no public API/theme/motion/runtime change;
> `src/sg/version.ts` `SG_VERSION` `"2.9.12"` → `"2.9.13"`; `src/sg/index.ts`
> diff empty (no new export); delta 5 commits / 23 files +138/−56; archived
> upstream OpenSpec `2026-12-28-fix-sg-search-label-fallback` (proposal +
> specs + tasks); contract gate rule (v) probe tightened to require
> `fieldLabel()` + the trim chain and self-test negative extended with an
> `??` chain (rule (v) stays 12 probes + 12 self-test cases → **640**
> self-checks); new SearchField fixture cases (`search-empty-placeholder` /
> `search-blank-placeholder`) and live assertions in
> `src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77 files
> · 139 Preview entries / 279 components / 38 modules · state matrix 60/98/158
> · ai-parity 114 unchanged · contrast gate 85 unchanged · theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; sg's dev tree still requires nsh
> 0.11.1+ (Keel's own nsh pin untouched: `nsh-extra ^0.11.0` in
> `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock` files resolve `0.11.0`,
> CI/release setup-nsh `v0.11.0`); Keel has no new export call site and no
> product source change — `SearchField` is exported but unused in Keel product
> code, so the accessible-name fallback changes nothing at existing Keel call
> sites; §9.9.17). No component migrated in the bump and no product call-site
> change; disposition partition unchanged (consumed=46/migrating=1/retained=0/
> waiting=0). The prior current state below is the separate
> `chore/sg-v2.9.12-bump` PR, which pins **`sg-v2.9.12`** (`093b77a6…` →
> `b3fcc6c1…`, published 2026-12-27T19:36:04Z; 1 upstream tag after
> `sg-v2.9.11`: `sg-v2.9.12` — SearchField + progressive-blur ramps (band
> masks, scroll-driven reveal, opaque bases), patch — two upstream changes:
> (a) new public consumer component `SearchField` (`src/sg/kit/consumer.tsx`,
> barrel `SearchField` + `SearchFieldProps` + `SearchFieldLabels`: glass
> search field on the kit `Input` with leading search mark, `role="search"`
> (opt-out `textbox`), conditional clear `IconButton` (Escape clears a focused
> non-empty query and restores focus), `Spinner` + `accessibilityState.busy`
> while `loading`, `onSubmit`, controlled/uncontrolled, sm/md); (b) the
> progressive-blur ramp rework — MagicUI four-stop band masks in `buildRows`
> (last layer `transparent (N-1)/N%, black 100%`), scroll-driven translate
> reveal on `ProgressiveBlur` via new optional `reveal?: () => number` /
> `dir?` (root opacity stays 1 so nested masked backdrops keep sampling), new
> pure exports `rampMounted` / `rampProgress` / `rampBaseStyle` (opaque band
> underlay on token-fill + in-app blur hosts only; skipped on floating / Mica
> / native material / blur-less fallback), and host adaptation in
> `shell-core.tsx` (`SidebarBlurBase`, `SidebarBlurRamps`, `useSidebarBlur`
> `mounted`/`progress`), `layout.tsx`, `native-shell.tsx`,
> `unified-shell.tsx`, `preview/panel.tsx` — fixes the Owner-reported
> dark-mode ramp white haze; `SG_VERSION` `"2.9.11"` → `"2.9.12"`;
> `src/sg/index.ts` diff adds SearchField + its two type exports; delta 11
> commits / 68 files +2197/−284; archived upstream OpenSpec
> `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`; counts 715 tests /
> 77 files · 139 Preview entries / 279 components / 38 modules · state matrix
> 60/98/158 · contract gate 640 (rule (v) SearchField 598; rule (w) ramps
> 640) · ai-parity 114 unchanged · contrast gate 85 unchanged · theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; sg's dev tree still requires nsh
> 0.11.1+ (Keel's own nsh pin untouched: `nsh-extra ^0.11.0` in
> `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock` files resolve `0.11.0`,
> CI/release setup-nsh `v0.11.0`; the local nsh now reports 0.11.1); Keel has
> no new export call site and no product source change — existing
> `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur` call sites receive
> the reworked ramp masks/reveal/underlay from pinned shell source; §9.9.16). No
> component migrated in the bump and no product call-site change; disposition
> partition unchanged (consumed=46/migrating=1/retained=0/waiting=0). The prior
> current state below is the separate `chore/sg-v2.9.11-bump` PR, which pins
> **`sg-v2.9.11`** (`8a8f6d24…` →
> `62da1213…`, published 2026-12-26T23:21:42Z; 1 upstream tag after
> `sg-v2.9.10`: `sg-v2.9.11` — nsh 0.11.1 runtime pin bump
> (docs/CI/chips-only), patch — no production code, no public API, no
> theme/motion change, no test-count change; the sg tree's runtime pin moves to
> nsh 0.11.1 (`9b9260c`) across CI, README×12, AGENTS, INTEGRATION, runtime
> chips, locales, research notes and `src/sg/**` comments only; `SG_VERSION`
> `"2.9.10"` → `"2.9.11"` is the only runtime-visible export change;
> `src/sg/index.ts` diff empty; no new export (`src/sg/window.ts` diff is a
> comment-only nsh 0.11.0 → 0.11.1 line); delta 5 commits / 51 files
> +295/−133; archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`;
> counts 701 tests / 76 files · 138 Preview entries / 278 components / 38
> modules · contract gate 586 unchanged · ai-parity 114 unchanged · contrast
> gate 85 unchanged · theme sha unchanged · `scripts/lint-solid-glass.mjs`
> unchanged; Keel has no call-site change and Keel's own nsh pin is untouched
> (`nsh-extra ^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock`
> files resolve `0.11.0`, CI/release setup-nsh `v0.11.0`, local `nsh 0.11.0
> (02c8f4f)`); §9.9.15). No
> component migrated in the bump and no product call-site change; disposition
> partition unchanged (consumed=46/migrating=1/retained=0/waiting=0). The prior
> current state below is the separate `chore/sg-v2.9.10-bump` PR, which pins
> **`sg-v2.9.10`** (`5964a959…` →
> `f4893915…`, published 2026-12-26T19:37:00Z; 1 upstream tag after
> `sg-v2.9.9`: `sg-v2.9.10` — BubbleReactions in-flow pill row + Sheet on the
> native Dialog layer (two Owner-reported fixes, #167/#657), release patch —
> no breaking change, no `SheetProps` change; new named export
> `sheetWindowInset` in `src/sg/window.ts` (+29, re-exported through the
> existing `export * from "./window"` in `src/sg/index.ts`; barrel module
> already exported, one new named export), `SG_VERSION` `"2.9.9"` →
> `"2.9.10"`; Sheet renders on `nsh/base` `Dialog` (`BaseDialog`) with the
> desktop title-bar band inset (`max(44, titleBar().height)` + safe top) for
> top-edge panels (fullscreen/top/left/right; bottom none); BubbleReactions
> becomes an in-flow flat glass pill row (no absolute overlay) and
> `BubbleContent` alignment defaults from `Bubble` (`BubbleAlignContext`);
> delta 8 commits / 39 files +1519/−181; new tests
> `src/sg/kit/sheet-native.test.tsx` (11) + fixture, `window.test.ts` +1;
> counts 701 tests / 76 files · 138 Preview entries / 278 components / 38
> modules · contract gate 586 self-checks (rule (t) Sheet 42 probes + 28
> self-test negatives → 567; rule (u) BubbleReactions → 586) · ai-parity 114 ·
> contrast gate 85 · nsh 0.11.0 unchanged · theme sha unchanged · lint script
> unchanged; Keel has no call-site change (`<Sheet>` API unchanged, no
> `sheetWindowInset` call site, `BubbleReactions` unused); §9.9.14). No
> component migrated in the bump and no product call-site change; disposition
> partition unchanged (consumed=46/migrating=1/retained=0/waiting=0). The prior
> current state below is the separate `chore/sg-v2.9.9-bump` PR, which pins
> **`sg-v2.9.9`** (`5fd1eec9…` →
> `b12d4e02…`, published 2026-12-26T15:19:26Z; 1 upstream tag after
> `sg-v2.9.8`: `sg-v2.9.9` NativeShell Windows-strip and phone-bottom-bar
> intent tests, test/docs-only patch — no production code, no public API, no
> new barrel export (`src/sg/index.ts` diff empty), no theme/motion/runtime
> change; `SG_VERSION` `"2.9.8"` → `"2.9.9"` is the only runtime-visible
> export change; 3 new live headless `onItemIntent` tests in
> `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with an
> `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows nav
> strip hover + Tab focus + press (first Tab stop is the appearance toggle),
> phone bottom bar hover + Tab focus + press with the phone layout forced via
> `forceMobile` on a desktop engine, and phone-idiom press-only navigation;
> mutation-checked; counts 688 tests / 75 files, contract gate 539 self-checks
> unchanged, contrast gate 85 unchanged, nsh 0.11.0 unchanged, theme sha
> unchanged, lint script unchanged; did NOT contain the #167 Sheet/drawer fix
> — landed in sg-v2.9.10; §9.9.13). No component migrated
> in that bump and no product call-site change; disposition partition
> unchanged (consumed=46/migrating=1/retained=0/waiting=0). The prior current
> state below is the separate `chore/sg-v2.9.8-bump` PR, which pins **`sg-v2.9.8`**
> (`aef0aa87…` →
> `05583e6f…`, published 2026-12-26T12:36:20Z; 1 upstream tag after
> `sg-v2.9.7`: `sg-v2.9.8` lazy page/specimen loading, preload-on-intent and
> Solid Glass boot spinner, additive minor — new optional props (`onItemIntent`
> on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on `PreviewPanel`,
> `onMouseEnter`/`onFocusIn`/`testID` on `Btn`), demo lazy page/specimen
> loading + web bundle split (main wasm 12.23 MB → 4.76 MB, app JS 1.70 MB →
> 0.75 MB / 60 chunks), contract gate rule (s) adds 6 probes + 6 self-test
> cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539
> self-checks); no new barrel
> export (`src/sg/index.ts` diff empty), no breaking change, nsh 0.11.0
> unchanged, theme sha unchanged, lint script unchanged; §9.9.12). No
> component migrated in that bump and no product
> call-site change; disposition partition unchanged
> (consumed=46/migrating=1/retained=0/waiting=0). The prior current state
> below is the separate `chore/sg-v2.9.7-bump` PR, which pins **`sg-v2.9.7`**
> (`ffff65da…` →
> `94b693a3…`, published 2026-12-26T09:47:06Z; 1 upstream tag after
> `sg-v2.9.6`: `sg-v2.9.7` public PreviewPanel over host-owned private catalog,
> additive minor — new 38th public module `src/sg/preview/` exporting
> `PreviewPanel` + catalog helpers/types (15 new value exports, 11 new type
> exports), demo adaptation, contract gate rule (s) 533 self-checks; no
> breaking change, nsh 0.11.0 unchanged, theme sha unchanged, lint script
> unchanged; §9.9.11). No component migrated in the bump and no product
> call-site change; disposition partition unchanged
> (consumed=46/migrating=1/retained=0/waiting=0). The prior current state
> below is the separate `chore/sg-v2.9.6-bump` PR, which pins **`sg-v2.9.6`**
> (`d5a15211…` → `b5a73e6f…`, published 2026-12-25T23:45:29Z; 1 upstream tag
> after `sg-v2.9.5`: `sg-v2.9.6` consumer lint edges, lint/docs-only —
> `scripts/lint-solid-glass.mjs` `standard-select` hardening (type-only
> imports/re-exports skipped; namespace imports/uses, named/aliased/multiline
> and wildcard re-exports flagged; ignore comment still opts out the file;
> self-tests 7 → 28) plus docs; no new barrel export, no `src/sg` source
> change beyond `src/sg/version.ts` (`SG_VERSION` `"2.9.5"` → `"2.9.6"`);
> nsh 0.11.0 unchanged, theme sha unchanged, no breaking API; §9.9.10). No
> component migrated in that bump and no product call-site change; disposition
> partition unchanged (consumed=46/migrating=1/retained=0/waiting=0). Before
> that, the separate `chore/sg-v2.9.5-bump` PR, which
> pins **`sg-v2.9.5`** (`47d201a3…` → `0fcff310…`, published
> 2026-12-25T21:09:10Z; 2 upstream tags after `sg-v2.9.3`: `sg-v2.9.4`
> Segmented radio semantics (behaviour-only inside `Segmented`: `nsh/base`
> `RadioGroup`/`Radio`, no look/API change) and `sg-v2.9.5` recorded sg-v1.7.0
> P3 test gaps closed (test/contract/docs-only + SpotlightCard inner light
> derived `-light` testID); nsh 0.11.0 unchanged, theme sha unchanged, no new
> barrel export, no breaking API; §9.9.9). No component migrated in that bump;
> Keel adapted only its Segmented test assertions to the radio role/`checked`
> vocabulary. Before that, the separate `chore/sg-v2.9.3-bump` PR, which pins
> **`sg-v2.9.3`** (`25e6ec98…` → `4ae05404…`,
> published 2026-12-25T16:56:17Z; 2 upstream patch tags after `sg-v2.9.1`:
> `sg-v2.9.2` field/OTP cell contrast gate (script/docs-only) and `sg-v2.9.3`
> Submenu keyboard verification (test/docs-only); nsh 0.11.0 unchanged,
> theme sha unchanged, no new barrel export, no breaking API; §9.9.8). No
> component migrated in the bump; disposition partition unchanged
> (consumed=46/migrating=1/retained=0/waiting=0). Before that, the separate
> `chore/sg-v2.9.1-bump` PR, which pins **`sg-v2.9.1`**
> (`d5b0e4d8…` → `0f81a895…`, published 2026-12-25T08:25:18Z; 7 upstream tags
> at once from `sg-v2.4.2`, nsh 0.11.0 unchanged, theme sha unchanged:
> `sg-v2.4.3` preview state honesty round 2; `sg-v2.5.0` `GlassShortcutInput`;
> `sg-v2.6.0` `ModelSelector` slots/`renderOption`/controlled open;
> `sg-v2.7.0` `AIChatCommandView` + `aiChatCommandSlice`; `sg-v2.8.0`
> `MessageScroller` virtualized `List` body; `sg-v2.9.0` `DecisionCard`
> protocol (37th public module `src/sg/kit/decision.tsx`); `sg-v2.9.1`
> `ConfirmDialog`/`AlertDialog` open with keyboard focus on the footer Cancel +
> optional `OverlayButton` `ref`; §9.9.7). No component migrated in the bump;
> disposition partition unchanged (consumed=46/migrating=1/retained=0/
> waiting=0). Before that, the separate
> `chore/sg-v2.4.2-bump` PR, which pins **`sg-v2.4.2`** (`51996799…` →
> `8a4b6b5f…`, published 2026-12-24T08:36:12Z; additive patch on v2.4.1, nsh
> 0.11.0 unchanged: IME/CJK composition gating — internal `compositionGate()`
> (`src/sg/kit/composition.ts`, not barrel-exported); `Composer`/`PromptInput`
> refuse submit while composing or in the turn a composition ends; additive
> `onCompositionChange?: (composing: boolean) => void` on `Composer`,
> `PromptInput`, `InputGroupInput`/`InputGroupTextarea`; `AIChatView` default
> composer inherits the gate; theme sha unchanged; §9.9.6). Before that, the
> separate `chore/sg-v2.4.1-bump` PR pins **`sg-v2.4.1`** (`c7b50fd3…` →
> `aa85fcdb0…`, published 2026-12-24T02:28:22Z; additive patch on v2.4.0, nsh
> 0.11.0 unchanged: AI Chat View default attachment thumbnails —
> `attachmentThumbnailSource` (module-only) + `AIChatAttachmentCard` rendering
> `thumbnailUri`/image `uri` through kit `AttachmentMedia variant="image"` + nsh
> `Image` (`objectFit: "cover"`), spinner precedence, icon/onError fallback,
> `renderAttachment` still overrides; Preview default variant thumbnail; theme
> sha unchanged; §9.9.5). The prior current state below is the separate
> `chore/sg-v2.4.0-bump` PR, which pins **`sg-v2.4.0`** (`772aa15d…` →
> `ea1dc514…`, published 2026-12-23T23:25:37Z; additive minor on v2.3.2, nsh
> 0.11.0 unchanged: AI Chat View 36th public module `src/sg/views/ai-chat/`
> barrel-exported `AIChatView`/`AIChatProvider`/`useAIChat`/`createAIChat`/
> `DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` + public types, Preview entry
> `ai`/`AIChatView`, AI-elements consumer asks (`Suggestion` rows,
> `AttachmentMedia` image children, `MessageHeader`/`MessageFooter` testID),
> UnifiedShell + NativeShell lazy bar-frame styles (#141 follow-ups), AI a11y
> follow-up (#33); theme sha unchanged; §9.9.4). Before that, the separate
> `chore/sg-v2.3.0-bump` PR pins **`sg-v2.3.0`** (`053c2298…` →
> `eaa9a674…`, published 2026-12-23T13:29:33Z; additive minor on v2.2.0 with
> runtime pin nsh 0.11.0: `GradientText` + `gradientTextStyle`,
> `TurnStatus`/`Reasoning` shimmer, native TitleBar height snapshot
> (issue #141 / PR #144), Batch 3 a11y/state-matrix tests; theme sha
> unchanged; §9.9.3). Before that, the separate `chore/sg-v2.2.0-bump` PR
> pinned **`sg-v2.2.0`** (`8aab89aa…` → `731782b0…`, published
> 2026-12-23T00:00:31Z; additive minor on v2.1.1: `SmallWindow` layout #133 +
> consumer components issue #135/PR #136: `Item`/`ItemGroup`/`ItemSeparator`,
> `Listbox`, `Status`, `PasswordInput`, `PageHeader`, `InputGroup` inline
> orientation, `MenuSectionHeading`; theme sha unchanged; nsh 0.10.1
> unchanged; no breaking API; §9.9.2); its retained modules are **available
> upstream** and were migrated in the separate `keel-sg-retained-migration`
> PR (#611). Earlier current state was the separate `chore/sg-v2.1.1-bump`
> PR, which pinned
> **`sg-v2.1.1`** (`fe25713b…` → `44deada9…`, published 2026-12-22T14:07:25Z;
> patch on v2.1.0: RingMeter HUD primitive #109/#128 + Windows framed Mica
> window demo fix #129/#130; theme unchanged; no breaking API; §9.9.1). Earlier
> current state was the separate `chore/sg-v2.1.0-bump` PR, which pinned
> **`sg-v2.1.0`** (`0bf89120…` → `a5e55c8d…`, published 2026-12-22T08:23:53Z;
> §9.9): on top of the **breaking shell unification** v2.0.0 it adds Windows
> frameless caption buttons (#126), HUD primitives (#104–#108, #123),
> overlay single-construction children (#111/#114), visible disabled states
> (#118/#120/#124), Combobox parity (#119) and SmallWindow design docs
> (#121). Keel call sites adjusted for v2.0.0: AppShell `contentMode
> fullBleed→fill` + `sg-shell-fullbleed→sg-shell-fill` (KitGallery,
> ComponentsPreview, gen-registry, tests), `ShellLabels` caption keys
> (app-chrome/locales + KIT_SHELL_LABELS), and `web/theme.solid-glass.json`
> refreshed to stock v2.1.0 (adds `signal*`/`hud-fill`/`hud-edge`; confirmed by
> `theme-stock-equivalence`). `combobox` upstream #115 is now shipped → migration
> candidate but NOT migrated in the bump; 5 retained unchanged. §9.8 (v1.11.1)
> is historical; prior wording retained for the record. Earlier current-state
> text below (v1.11.1):
> S2-A merged as `f41775ca`; the post-S2-A `sg-v1.8.1` bump landed as
> `82616bbc` (`312ad02`) with its NativeShell/AppShell visual baseline in
> `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`; the
> separate pin bump `feat/sg-v1.10.0-bump` pinned **`sg-v1.10.1`**
> (`a2c4f8e8…` → `825d6e92…`, patch on v1.10.0, published 2026-12-20; §9.7),
> and the separate `feat/sg-v1.11.0-bump` PR pins **`sg-v1.11.1`**
> (`f204efcb…` → `fa024ff6…`, published 2026-12-21T05:30:39Z, patch on
> v1.11.0; latest released upstream too; §9.8): v1.11.0 additive — i18n
> scanner hardening (#32), `PageStack`
> outgoing-clone scroll anchor (`PageStackProps.scrollY` fed by all three
> shells; exported `cloneTop`/`settleSelection`, #33), `Command` props
> `onCancel`/`autoFocus`/`loading`/`searchPrefix`/`searchSuffix` (#100,
> upstream issue accepted/closed), Preview `Command` dialog variant,
> Overview/Kit/zh polish (#24/#32/#33); v1.11.1 patch — i18n scanner edge
> hardening (`scripts/check-i18n.mjs` only), demo `IconButton` replacements,
> Kit evidence/docs, `src/sg/**` touches only `version.ts` (no public API
> change); 345 tests; nsh 0.10.1 and theme
> unchanged (v1.10.0/v1.10.1 changes are carried on the pinned surface:
> `Editor`/`RichEditor`/`TextView`, `SplitView`/`DockArea`/`NavStack`/
> `NavPage`/`createNavStack`/`TitleBar`, Accordion parts, `Menu`, Input/
> Textarea host-prop fixes, v1.9.0 Windows 11 Mica NativeShell path, v1.10.1
> contrast + platform/layout follow-ups). On the
> pinned surface **5 retained** (`input-group`, `item`, `listbox`,
> `password-input`, `status`) + **`toolbar` published and consumable**
> (wait/consume-later: B4 migrates only its overflow-menu dependency);
> `nav-stack` left the retained list with the `sg-v1.10.1` bump (`NavStack`/`NavPage`/
> `createNavStack` exported; `PageHeader` still absent; still exported on
> `sg-v1.11.1`) and is a migration candidate (still frozen, not migrated by
> B1–B4). B4 PR #561 is rebased onto `sg-v2.1.0` (main `6544183a`), consumes
> the `Command` props (`onCancel`/`autoFocus`/`loading`/`searchSuffix`) and
> the upstream `#111` single-construction fix (`Dialog`/`Sheet` children),
> migrated the harness Breadcrumb to the B3 `items` API and re-captured
> evidence on the new base; the earlier residuals on `sg-v1.10.1` are resolved.
> The B0 snapshot (written on
> pinned `sg-v1.8.1` with 6 retained) is historical. B0
> landed the shared prerequisites: `scripts/kit-disposition.mjs`,
> `scripts/sg-no-style-override.mjs`, `scripts/s3-evidence-template.mjs`, the
> selector/a11y/touch contract (`s3-b0-selector-a11y-touch.md`), form contract
> matrix (`s3-b0-form-contract.ts` + shared fixture), ownership/lock list
> (`s3-b0-ownership.md`), evidence runbook (`s3-b0-evidence-runbook.md`), lint
> baseline (`s3-b0-lint-baseline.md`) and retained/upstream register
> (`s3-b0-retained-upstream-register.md`). Planning-time snapshots below
> (v1.7.0/v1.7.2/PR #81 OPEN wording) are kept as the historical decision
> record unless a sentence says "current".

## 1. Baseline and verified inventory (2026-12-20)

- Keel base: `origin/main` `e8ee0d1d` (v0.28.0), which already pins
  `third_party/nsh-solid-glass` at `66ab97244fd94f1df0b4664a00fb00663d4b9771`
  (`sg-v1.7.0`, annotated tag `54a343db…`); NSH is `0.10.1`. S1
  (`keel-ui-sg-as-is`, PR #533) and S2 planning (`keel-s2-sg-shell`, PR #544)
  are complete. S2-A is in progress in PR #547 (`feat/s2a-native-shell`);
  S2-B/C/D are not yet merged. This change does not duplicate shell work.
- **Upstream release update (recorded at planning; consumed post-S2-A):**
  the planning snapshot recorded **`sg-v1.7.2`** as the latest published tag
  (PR #82, merged; tag `sg-v1.7.2`, annotated object `77eeaa8`, peeled commit
  `90f4233`): NativeShell/AppShell left-navigation scroll reaches the panel top
  under an overlaid brand/search header, and the sidebarBlur ramp anchors at
  the panel top; PR #82 also changes UnifiedShell layout; Keel checked it and
  S2 does not select UnifiedShell, so it has no S2 baseline impact (not a
  "UnifiedShell unchanged" claim). It includes `sg-v1.7.1` (PR #80, tag
  `d1f1645`): #79 reactive Badge/Dot/Button appearance props, #78 Badge `info`
  tone + `NativeShell` collapseSidebar label + Tabs/CardTitle/CardDescription
  `testID`s, #76 monitor/arrow-up-right/log-out icons. **Post-S2-A bump
  (`chore/sg-v1.8.1`) consumed more than that plan:** PR #81 merged as
  `sg-v1.8.0` (`3d9a8ee0`, Batch 1 families) and `sg-v1.8.1`
  (`312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`, annotated tag `5ff83383…`,
  demo-only; `src/sg/**` changes only `version.ts`) is now pinned on the bump
  branch; it supersedes the v1.7.2 target in §9.4/§9.5. The historical
  planning text below is kept as the decision record.
  Post-bump NativeShell/AppShell visual baseline review is recorded in
  `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/` before B0
  captures shell-based evidence. Benefits/acceptance in §9.4.
- The planning snapshot recorded `sg-v1.8.0` Batch 1 **component families** in
  upstream **PR #81** (then OPEN, head `adf750cf`, based on `90f4233`);
  **post-planning it merged and was tagged** as `sg-v1.8.0` (`3d9a8ee0`) and
  is included in the pinned surface (`sg-v2.2.0`; previously `sg-v2.1.1`/`sg-v2.1.0`/`sg-v1.11.1`/`sg-v1.10.1`/`sg-v1.8.1`). The
  released surface adds
  `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/
  `Submenu` (`src/sg/kit/toolbar.tsx`); `DataTable`/`Tree`/`Scrollbar`;
  `Drawer` (a Sheet composition); plus date/time/color/emoji/carousel/layout
  helpers. These are **consumable on the pinned pin** (no duplicate local
  work, no untagged pin); `DataTable`/`Scrollbar`/`Drawer` remain recorded as
  intersections with B3 `table`/`scroll-area` and B4 `sheet`, evaluated against
  the released API. Any component family still under active upstream work
  stays a wait item until its tag (`§9.5`/`§9.6`).
- Upstream source inspected read-only at `/private/tmp/keel-s2a/third_party/
  nsh-solid-glass` (`66ab972`, `SG_VERSION = "1.7.0"`). The public entry is
  `src/sg/index.ts`; the exported component surface is:
  - `src/sg/kit/base.tsx`: `Button`, `IconButton`, `Link`, `Toggle`,
    `ToggleGroup`, `Badge`, `Card` + `CardHeader`/`CardTitle`/
    `CardDescription`/`CardContent`/`CardFooter`, `Separator`, `Kbd`, `Avatar`,
    `AvatarGroup`, `Skeleton`, `Spinner`, `Alert`, `Empty`, `Table` +
    `TableHeader`/`TableBody`/`TableFooter`/`TableRow`/`TableHead`/`TableCell`/
    `TableCaption`, `Label`, `FormField`, `Input`, `Textarea`, `Select`,
    `Combobox`, and aliases `Switch`/`Checkbox`/`Radio`/`RadioGroup`/
    `NumberInput`/`OtpInput`/`Slider`/`Progress` (drawn by `src/sg/controls.tsx`).
  - `src/sg/kit/navigation.tsx`: `Tabs`, `Tab`, `NavIcon`, `Segmented`,
    `PanelTabs`, `Accordion`, `Collapsible`, `Breadcrumb`, `Pagination`,
    `pageSlots`, `ScrollArea`, `ResizablePanelGroup`, `ResizablePanel`.
  - `src/sg/kit/overlays.tsx`: `Popover`, `Dialog`, `ConfirmDialog`,
    `AlertDialog` (= `ConfirmDialog`), `DropdownMenu`, `ContextMenu`, `Sheet`,
    `HoverCard`, `Tooltip`, `Command`, `ToastCard`/`Toast`, `ToastViewport`/
    `ToastStack`, `MenuItem`, `MenuSeparator`.
  - `src/sg/kit/ai.tsx` / `solid-ai.tsx`: AI/chat kit, including an **AI
    InputGroup** (`InputGroup`, `InputGroupInput`, `InputGroupTextarea`,
    `InputGroupAddon`, `InputGroupButton`, `InputGroupText`) with composer
    semantics, not the single-line form InputGroup Keel has.
  - `src/sg/kit/effects.tsx`, `grid.tsx`, `liquid.tsx`, `motion-extras.tsx`:
    other exports not used by this migration.
  - Naming traps: `src/sg/ui.tsx` exports `Field` as a **text input** (same
    role as `GlassField`); `src/sg/kit/base.tsx` exports `FormField` (the
    label/hint/error stack that maps from Keel `Field`). `sg.Field` is NOT
    Keel `Field`. `src/sg/ui.tsx` also has demo components `Pane`, `Panel`,
    `Btn`, `Chip`, `Row`, `Section`, `Demo`, `Divider`, `Dot`, `Swatch`.
- **Count check:** `web/src/ui/kit/components/index.ts` exports 48 modules
  including `styles.tsx`; excluding `styles.tsx`, test/fixture/harness files
  there are **47 component modules**. The Owner-provided inventory is verified:
  - **8 already consume sg:** `accordion` (direct re-export), `badge` (thin
    adapter), `button` (thin adapter), `link` (direct re-export), `pagination`
    (direct re-export), `popover` (direct re-export), `toast` (`Toast` direct;
    `ToastViewport` thin adapter), `toggle` (thin adapter).
    None of these are in this change except as regression gates.
  - **32 still self-maintain a second visual implementation while sg-v1.7.0
    exports a counterpart:** `alert`, `alert-dialog`, `avatar`, `breadcrumb`,
    `card`, `checkbox`, `collapsible`, `combobox`, `command`, `context-menu`,
    `dialog`, `dropdown-menu`, `empty`, `field`, `input`, `kbd`, `label`,
    `number-input`, `progress`, `radio-group`, `scroll-area`, `segmented`,
    `select`, `separator`, `sheet`, `skeleton`, `spinner`, `switch`, `table`,
    `tabs`, `textarea`, `tooltip`.
  - **7 non-migrated on the pinned `sg-v1.7.0` (historical planning
    snapshot):** **6 retained** (`input-group`,
    `item`, `listbox`, `nav-stack`, `password-input`, `status`) plus
    **`toolbar` wait/consume**. Upstream PR #81 (`sg-v1.8.0` Batch 1, OPEN)
    adds `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` in
    `src/sg/kit/toolbar.tsx`; Keel MUST NOT draft a duplicate Toolbar family.
    Wait for the tag; only a priority/folding/overflow extension may be
    proposed if the released family lacks it.
    Clarifications from source inspection:
    - `input-group`: sg has an **AI InputGroup** in `kit/ai.tsx`; its frame is
      the composer multi-row layout (`padding: 8, gap: 7`), its
      `InputGroupInput` has no `defaultValue`/`invalid`/`size` (it does have
      `disabled`), and its `InputGroupButton` requires `icon`+`label` with no
      `size` variants. It is not a drop-in for Keel's single-line form
      InputGroup; treat it as an evaluation item, not a replacement.
    - `item`, `listbox`, `nav-stack`, `password-input`, `status`: no matching
      exports exist in `src/sg/index.ts` (`src/sg/ui.tsx`'s `Dot` is a demo
      atom, not the label+dot `Status`; `PasswordInput` can be built from
      masked `Input` + trailing addon but is not an upstream component).
      `toolbar` is no longer in this list: upstream PR #81 adds it, so it is
      wait/consume, not a retained/upstream-draft item.
  - `checkbox.tsx`, `item.tsx`, `listbox.tsx`, `number-input.tsx` mention
    "solid-glass" only in comments, not imports; they are still Keel-rendered.
    `number-input` was retained in the 2A pilot because sg's earlier
    `GlassNumberInput` lacked props; this plan records it in the 32 and finds
    **0 product kit call sites** (only gallery/harness use it), so B2 can
    direct-re-export sg's `NumberInput` and migrate gallery/harness.
- **`web/src/open-intelligent/**` is not the old kit.** `web/src/open-intelligent/
  ui` has 13 component `.tsx` files (`cropper`, `data`, `files`, `forms`,
  `icons`, `layout`, `media`, `menus`, `navigation`, `overlays`, `preferences`,
  `primitives`, `selection`) plus 4 helper files (`index.ts`, `file-size.ts`,
  `styles.ts`, `tokens.ts`). It is the separately vendored
  `open-intelligent-nsh` UI described by `openspec/specs/open-intelligent-
  components/spec.md`, not Keel kit components. It is **not** included in this
  change and is a follow-up (decide separately whether/when to re-vendor
  against sg or replace with sg; do not fold it into S3's 32/6+1 accounting).
- **Product call-site snapshot (kit imports in `web/src`, excluding
  `web/src/ui/kit` and the separately vendored `open-intelligent` layer;
  batch 0 re-audits exact lists; B1 delivered):** high density includes Card 16
  product/kit files (B1 measured: 14 `web/src` screens/surfaces + 2 `web/kit`
  generated/preview files, plus the adapter; planning snapshot said 25;
  `size="sm"` 14 tags / 10 files removed), Input 22,
  ScrollArea 22, Empty 20, Skeleton 19, Select 17, AlertDialog/Dialog 15,
  Field 15, Sheet 15, CardContent 14, Spinner 14, Textarea 11, Separator 10,
  Segmented 9, Tabs 8 files / 133 symbols, Checkbox 7, Switch 7, Table/table
  parts 7, Avatar 6, Collapsible/DropdownMenu 5, Alert 4, Tooltip 5,
  RadioGroup 3, Breadcrumb 2, ContextMenu 2, Kbd 2, Progress 2, Command 1,
  Combobox 1, Label 1. `Card size="sm"` has **≥12 product opening tags
  across 9 files** (plus 1 open-intelligent Card, outside this change);
  `Collapsible` has 26 product trigger refs / 37 total including kit/gallery (**planning snapshot; B3 audit on `9f830f78`: 15 `CollapsibleTrigger` tags across 6 product files + the kit container harness**).
  `NumberInput` and some retained components have 0 product kit call sites or
  only gallery/harness coverage. These are planning inputs; each batch owns its
  exact call-site diff.

## 2. Disposition rules and as-is boundary

Owner's 2026-12-19 rule applies to every transferred component:

> 直接用它们提供的 AppShell 去实现项目就好……不建议在组件样式上去做任何改动

### Four dispositions

1. **Direct re-export** — Keel file becomes explicit named re-exports of sg
   exports from `../../solid-glass` (never `export *` from a private path, never
   a direct `third_party` import). The old Keel implementation and its style
   helpers are deleted in the same batch. Call sites migrate to sg's native
   API. Use when the component's API is compatible or its compound API
   diverges structurally and call-site migration is the honest path.
2. **Thin adapter** — Keel file keeps the public Keel names/props needed by
   existing call sites but renders the sg component directly; it may only
   translate variants/tones/sizes, convert values/events, map icons through
   `glassIconName`, forward labels/a11y/testID and translate data lists. It
   MUST NOT paint Keel surfaces/ink/borders/radii/shadows/typography/motion or
   inject geometry overrides into sg components. Old rendering code is deleted;
   the adapter's props/types are documented in the file header. Use only when
   the old API can be expressed without paint; if not, migrate call sites and
   use direct re-export.
3. **Business layout wrapper** — Keel retains a non-visual layout/data/behaviour
   contract that sg does not express (candidate: Table's column-template
   layout contract), implemented by composing sg primitives and keeping
   Keel-only layout logic. It MUST NOT restyle sg components; any Keel surface
   helpers are removed. If no such contract remains, it collapses to direct
   re-export + call-site migration.
4. **Retained / wait-consume** — the **5 retained** components (`input-group`,
   `item`, `listbox`, `password-input`, `status`) keep their current
   implementation frozen (no new styling, no new variants) and document their
   interfaces. On the pinned `sg-v2.1.1` they had no direct counterpart; on the
   pinned **`sg-v2.2.0`** all 5 counterparts are **available upstream**
   (`kit/consumer.tsx`: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`,
   `Status`, `PasswordInput`, `PageHeader`; `kit/ai.tsx` `InputGroup`
   `orientation: "inline"` form mode), so they leave this registry in the
   separate migration PR (not in the pin bump). `toolbar` is a
   separate **wait/consume-later** item: the family is **published in
   `sg-v1.8.0` onward and pinned in `sg-v2.2.0`** (no duplicate draft; B4
   migrates only its overflow-menu dependency, a separate Toolbar-family
   migration may follow). With the `sg-v1.10.1` pin (still exported on `sg-v2.2.0`),
   `nav-stack` moved out of
   the retained list (`NavStack`/`NavPage`/`createNavStack` exported;
   `PageHeader` remains Keel-owned or residual — **5 retained**); it is a
   migration candidate, still frozen, not migrated by B1–B4. See
   `s3-b0-retained-upstream-register.md`.

### Hard rules

- **No Keel style override** on sg components or their internal parts. This
  includes passing Keel token/surface/style helpers to sg `style`/`popupStyle`
  props to imitate the old look; `style` is only forwarded when the caller
  owns layout (e.g., a screen's placement) and must not carry Keel paint.
- **No dual exports:** after a batch, every migrated component/symbol has one
  export path through `web/src/ui/kit/components/index.ts` (and `web/src/ui/kit/
  index.ts`). Old implementations and compound exports not kept by the sg API
  are deleted in the same PR; no compatibility branch that renders the old
  visual layer.
- **Adapters/wrappers are data/behaviour only.** Where sg lacks a prop needed
  for visual fidelity and only a style override could reproduce it:
  - move the call site to sg's native API and accept the sg visual baseline;
    or
  - record an explicit residual/delta for Owner (do not add a Keel restyle,
    do not create a new local component, and do not open an upstream PR for
    the 32 without Owner approval).
- **Theme and icons:** `web/theme.solid-glass.json` stays stock; no palette
  override to pass contrast. Icons use sg `IconName`; adapters map Keel names
  through `glassIconName` (56/56 direct). New sg icons are not backfilled by
  Keel glyphs.
- **A11y/testID preservation is mandatory.** Accessible names/roles/state and
  call-site testIDs may not silently disappear just because sg lacks a prop.
  Where the pinned sg has no matching prop, use a **no-paint wrapper**
  (layout/testID attributes only, no colour/surface/geometry), or migrate the
  selector to localized label/text/role, or record an explicit Owner residual.
  B2's delivered Checkbox/Switch contract is the testID-only wrapper with **no
  wrapper a11y**: the visible label is the accessible name (custom
  `accessibilityLabel` names dropped to it; sg-v1.11.1 had no such prop; the
  pinned `sg-v2.1.1` `GlassSwitch` now has an optional `accessibilityLabel`
  that wins over `label`, but the Keel `Switch` adapter does not pass one —
  a follow-up candidate, not claimed here). B0-re-audited pressure points (see
  `s3-b0-selector-a11y-touch.md` §3; planning snapshot 46/57/3/5/2/5/2/157
  superseded): `Empty` (48 product `accessibilityLabel` sites across 20 files;
  sg v1.7.0 `EmptyProps` has no label prop → **thin adapter/no-paint wrapper**,
  not direct re-export), `Skeleton` (59), `Checkbox` (9 sites / 8 custom),
  `Switch` (9 sites / 8 custom; 10 tags / 7 files), `Dialog` (3),
  `DropdownMenu` (5), `ContextMenu` (6), plus `EmptyMedia/Title/Description/
  Content` 172 refs across 22 files and menu item testIDs. B0 records the exact
  per-batch list and each batch proves no a11y regression in A/B/C + vision
  review (B1/B2/B3/B4 recorded reviews were non-vision fallback — vision model
  unavailable, fde2e #130).
- **Single door:** all sg imports go through `web/src/ui/solid-glass.ts`;
  `scripts/solid-glass-imports.mjs` and `scripts/kit-imports.mjs` stay green.
- **Touch/a11y:** preserve accessible names/roles, keyboard/TUI behavior and
  usable press targets. Do not scale/paint sg controls to fake a 44px target;
  if sg's own touch behavior needs a wrapper, it must be layout-only and
  recorded; otherwise record an accepted delta and verify phone reachability.
  Keep test IDs where the sg API has them; where it does not, use layout-only
  wrapper testID only if it adds no paint, or migrate selectors to
  localized label/text/role as S2 did for shell rows.

## 3. Component mapping (32 self-maintained components)

Legend: **DR** = direct re-export after call-site migration; **TA** = thin
adapter; **BW** = business layout wrapper; mapping shows Keel legacy API →
`sg-v1.7.0` API. Every row deletes the old implementation in the same batch
and updates `kit-manifest`/`preview-manifest`/registry/pages coverage/tests.

**Pin/dependency note (current):** the mapping rows below were written against
`sg-v1.7.0`; **the pinned surface is `sg-v2.10.0`** (§9.9/§9.9.1/§9.9.2/§9.9.3/§9.9.4/§9.9.5/§9.9.6/§9.9.7/§9.9.8/§9.9.9/§9.9.10/§9.9.11/§9.9.12/§9.9.13/§9.9.14/§9.9.15/§9.9.16/§9.9.17/§9.9.18; includes
v1.7.1/v1.7.2/v1.8.0/v1.8.1/v1.9.0/v1.10.0/v1.10.1/v1.11.0/v1.11.1/v2.0.0/v2.1.0/v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.4.3/v2.5.0/v2.6.0/v2.7.0/v2.8.0/v2.9.0/v2.9.1/v2.9.2/v2.9.3/v2.9.4/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0/v2.11.0): `Tabs`/`CardTitle`/`CardDescription`
`testID`s, Badge `info`, the `NativeShell` collapseSidebar label + v1.7.2
left-nav scroll/brand-search/sidebarBlur changes, and the v1.8.0 Batch 1
families (`Toolbar*`/`MenuBar`/`MenuButton`/`Submenu`, `DataTable`/`Tree`,
`Scrollbar`, `Drawer`, date/color/emoji/carousel/layout) plus the v1.10.0
Batch 2 families (`Editor`/`RichEditor`/`TextView`, `SplitView`/`DockArea`/
`NavStack`/`NavPage`/`createNavStack`/`TitleBar`, Accordion parts, `Menu`) are
**available on the pinned surface**. It is additive and none of the B1–B4
component files is renamed (the Input/Textarea host-prop typing fixes are the
only signature tightening). S3 batches reuse the pinned testIDs and families
without wrapper workarounds; each batch still checks the §9.5 gate for any
*newer* upstream work (do not migrate against an older API or duplicate
upstream work).

### B1 — display/static (10)

| Component | Keel legacy API (summary) | sg-v1.7.0 target | Disposition, mapping and gaps |
|---|---|---|---|
| `alert` | `variant: default\|destructive`; `title/description/children/action/icon`; `AlertTitle`, `AlertDescription` | `Alert({tone?: default\|info\|success\|warning\|destructive, title: string, description?, icon?, action?, children?, accessibilityLabel?, style?, testID?})` | **TA**. Map `variant`→`tone`; `title ?? ""` (sg renders the title row unconditionally; never promote `accessibilityLabel` into it — forward sg's own label prop); forward events/content/a11y/testID. Delete `AlertTitle`/`AlertDescription` and migrate callers to props/children (or document if any kept as plain content). sg adds info/success/warning tones; destructive uses toneInk. No paint. |
| `avatar` | `size: sm\|default\|lg\|number`; `src/name/fallback/children/a11y/testID`; `initialsOf` | `Avatar({name?, src?, size?: sm\|md\|lg\|xl, ring?, accessibilityLabel?, fallback?, children?, style?, testID?})` | **TA**. `default`→`md`; numeric sizes map to nearest token (24→`sm`, 32→`md`, 40→`lg`, other→`md`) or call sites migrate to named sizes; forward `ring`; delete `initialsOf` if its only caller is gone. Numeric-size visual delta recorded. |
| `card` | `size: default\|sm`; `onPress`, hover/active/focus/focusable, selected; `CardHeader` `leading/title/description/action/headingTestID/titleTestID`; `CardContent/CardFooter` | `Card({children?, selected?, onPress?, accessibilityLabel?, style?, testID?})`; `CardHeader({children?, action?, style?})`; `CardTitle`/`CardDescription`/`CardContent`/`CardFooter` | **TA**. Map `CardHeader` title/description/leading into sg `CardHeader` + `CardTitle`/`CardDescription` (`leading` is content); drop `size="sm"` (no sg size; **≥12 product opening tags across 9 files** remove it; padding delta accepted), unsupported hover/active/focus/focusable props migrate or record. No glassCard paint. |
| `empty` | Compound `Empty` + `EmptyMedia({icon,tone})` + `EmptyTitle` + `EmptyDescription` + `EmptyContent` | `Empty({icon?, title: string, description?, action?, children?, style?, testID?})` | **TA**, not DR: sg v1.7.0 `EmptyProps` has no `accessibilityLabel`, while 48 product `<Empty accessibilityLabel>` sites (20 files) exist. Keep Keel `Empty` as a thin adapter with a **no-paint a11y/testID wrapper** around sg `Empty`, map compound children to `icon`/`title`/`description`/`action`/`children`, and migrate the 172 compound refs across 22 files (including `EmptyMedia/Title/Description/Content` testIDs) to data props or record per-part residuals. `tone="brand"\|"danger"` has no sg Empty prop → accepted sg muted disc or caller content, recorded; no Keel disc paint. If a11y review finds double announcement, fall back to an explicit Owner residual rather than a styled local copy. High-density (20 a11y files / 22 compound-ref files) — part of B1. |
| `separator` | `orientation`, `label`, `decorative`, `accessibilityLabel`, `testID`, `children`, `style` | `Separator({orientation?, label?, style?})` | **DR**. Migrate `orientation`/`label`; drop `decorative`/`accessibilityLabel`/`children` (no current product uses; record a11y delta); sg has no testID on Separator → selector migration/layout-only wrapper if needed; no hairline paint. |
| `skeleton` | `width`, `height`, `radius`, `lines`, `accessibilityLabel`, `testID`, `style` | `Skeleton({width?, height?, radius?, style?, testID?})` | **TA** for `lines` (compose N sg `Skeleton` in a gap-only layout wrapper when `lines > 1`) and for a11y: 57 product call sites pass `accessibilityLabel`; sg has no such prop and hides skeletons from AT. Use a no-paint wrapper carrying the label/testID, or migrate to label/role selectors; if wrapper semantics are wrong, record an explicit Owner residual. Delete old pulse paint. |
| `spinner` | `size?: number`, `tint`, `accessibilityLabel`, `testID` | `Spinner({size?: sm\|md\|lg, tint?, accessibilityLabel?, decorative?, style?, testID?})` | **TA**. Map numeric size to token buckets (≤13 `sm`, ≤17 `md`, else `lg`; default 16→`md`/17); preserve tint/a11y/testID; note product uses 14/16/iconSize (visual delta accepted). No old ring paint. |
| `progress` | `value?: number` (0–1), `tone: default\|danger`, `label`, `height`, `testID` | `Progress({value?: number, indeterminate?, label: string, height?, trackStyle?, indicatorStyle?, testID?})` | **TA**. Scale `value * 100`; preserve label/height/testID; `tone="danger"` has no sg counterpart → drop/record residual (no product tone usage found; product 2 files use value/label). Never pass Keel track/indicator styles. |
| `kbd` | `keys?: string[]`, `label?`, `children`, `accessibilityLabel`, `testID`, `style`; `KbdCap` | `Kbd({label: string, style?})` | **TA**/call-site migration. Single label → sg `Kbd`; multi-key `keys` compose individual sg `Kbd`s with a plain `+` text separator (layout/text only) or migrate callers to joined label; delete `KbdCap` after call-site migration (no product KbdCap callers expected; confirm); testID/a11y wrapper or selector migration; record visual delta. |
| `label` | `label?`, `required`, `disabled`, `invalid`, `children`, `testID`, `style` | `Label({text?, children?, required?, disabled?, error?, style?})` | **TA**. Map `label`→`text`, `invalid`→`error`; sg Label lacks `testID` → layout-only wrapper or selector migration; keep required/disabled; delete old text paint. |

### B2 — forms (9) plus input-group evaluation

| Component | Keel legacy API (summary) | sg-v1.7.0 target | Disposition, mapping and gaps |
|---|---|---|---|
| `field` | `Field({label,hint,error,required,disabled,children,orientation,a11y,testID,style})` + `FieldGroup` | `FormField({label?, required?, hint?, error?, disabled?, children?, style?, testID?})` (NOT `sg.Field`/`GlassField`) | **TA**. Map Keel `Field`→sg `FormField`; `orientation="horizontal"` has no sg support → migrate callers or record; `FieldGroup` has no sg counterpart → keep only as a layout-only gap wrapper or migrate to caller `View` gap (no paint). Delete old label/error styling. |
| `input` | `size: sm\|default\|lg\|field`, `height`, `value/defaultValue`, `masked`, `invalid`, `disabled`, `multiline`, `maxLength`, `readonly`, `autoFocus`, `submitBehavior`, `onChange/onSubmit/onBlur`, `a11y`, `testID`, `focusStyle`, `style` | `Input({value?, defaultValue?, onChange?, onFocus?, onBlur?, placeholder?, icon?, trailing?, error?, invalid?, disabled?, size?: sm\|md, masked?, maxLength?, accessibilityLabel?, onSubmit?, testID?, style?})` | **TA**. Map `default`/`field`/`lg`→`md`, `sm`→`sm`; forward supported props/testID. `icon`/`trailing` are sg additions, not gaps. Unsupported `height` (44px touch floor), `multiline` (use Textarea), `readonly`, `autoFocus`, `submitBehavior`, `focusStyle` → call-site migration and/or documented residual; do not pass Keel height/style override. Record sg 30/36 heights replacing Keel 24/28/32/34/44 touch delta; verify phone reachability. |
| `textarea` | `value/defaultValue`, `placeholder`, `rows`, `autoGrow`, `maxLength`, `invalid`, `disabled`, `onChange`, `a11y`, `testID`, `style` | `Textarea({value?, defaultValue?, onChange?, onFocus?, onBlur?, placeholder?, rows?, height?, autoGrow?, maxHeight?, error?, invalid?, disabled?, maxLength?, accessibilityLabel?, testID?, style?})` | **DR**. Props are compatible; forward the sg props. Delete old kit field frame; migrate tests/harness. |
| `checkbox` | `checked?`, `indeterminate?`, `onChange?`, `disabled?`, `label?`, `children?`, `a11y`, `testID`, `style` | `Checkbox = GlassCheckbox({label: string, detail?, checked: boolean, indeterminate?, onChange(bool), disabled?, first?})` | **TA (delivered B2).** `checked??false`; map label/detail; a testID-only no-paint wrapper carries testID/caller layout style and **no wrapper a11y** (no duplicate announcement); the visible label is the accessible name — the 9 `accessibilityLabel` sites (8 custom; B0-re-audited, planning snapshot said 3) migrated to it, custom names dropped; interactive testIDs stay on the wrapper (`role:checkbox` / `id:<testID> >> role:checkbox`). Accepted sg row layout/34px/divider behavior; no old checkbox box paint. |
| `switch` | `checked?`, `onChange?`, `disabled?`, `size: sm\|default`, `label?`, `children?`, `a11y`, `testID`, `style` | `Switch = GlassSwitch({label: string, detail?, checked: boolean, onChange(bool), disabled?, first?})` | **TA (delivered B2).** Same wrapper/a11y contract as Checkbox: testID-only no-paint wrapper (no wrapper a11y), visible label is the accessible name — the 9 `accessibilityLabel` sites (8 custom; B0-re-audited; planning snapshot said 5) migrated to it; label-less board automation watcher/schedule + sync rows gained visible labels from existing i18n and pass `first` (no 46px divider stub). The pinned `sg-v2.1.1` `GlassSwitch` has an optional `accessibilityLabel` that wins over `label`; Keel `Switch` does not pass one yet (follow-up candidate, no claim). `size`/`children` dropped; accepted sg 34×20 row; no old track/thumb paint. |
| `radio-group` | `value`, `options[{value,label,disabled}]`, `onChange`, `disabled`, `orientation`, `optionStyle`, `a11y`, `testID`, `style` | `RadioGroup({accessibilityLabel?, axis?: horizontal\|vertical, children?})` + `Radio = GlassRadio({label, detail?, checked, onChange, disabled?, current?})` | **TA** (compose sg `RadioGroup` + sg `Radio` per option). Map orientation→axis; optionStyle unsupported → migrate; testID wrapper; delete old nsh/base radio render; no paint. |
| `select` | `items`, `value`, `defaultValue`, `open/defaultOpen/onOpenChange(event)`, `onChange`, `placeholder`, `size: sm\|default\|lg\|field`, `variant: default\|ghost`, `height`, `searchable/searchPlaceholder`, `disabled`, `invalid`, `placement/align`, `triggerLeading`, `renderItemLeading`, `a11y`, `testID`, `style` | `Select({items, value, onChange, placeholder?, accessibilityLabel: string, error?, disabled?, size?: sm\|md, width?, open?, onOpenChange(bool), testID?, style?, empty?})` | **TA**. Map `items` (`value/title/detail/icon/disabled`), value/onChange/placeholder/disabled/size/width/open/onOpenChange event→bool; `invalid`-only maps to the edge-only single-space sentinel (`error=" "`, sg renders no error row; no hardcoded English text); unsupported `defaultValue/defaultOpen/searchable/ghost/height/triggerLeading/renderItemLeading/placement/align` → call-site migration and explicit residual if needed; sg requires `accessibilityLabel`. No trigger/popup paint. |
| `combobox` | `items`, `value[]`, `onChange`, `open/defaultOpen/onOpenChange(event)`, `multiple`, `query/onQueryChange`, `placeholder`, `size`, `height`, `disabled`, `invalid`, `cleanable`, `prefix/suffix`, `a11y`, `testID`, `inputTestID`, `empty` | `Combobox({items, value: string[], onChange, placeholder?, accessibilityLabel: string, multiple?, cleanable?, error?, disabled?, size?: sm\|md, width?, emptyLabel?, testID?, inputTestID?, style?})` | **TA**. Forward supported fields and IDs; drop controlled `query/onQueryChange` (sg owns filtering), `defaultOpen`, `height`, `invalid`, `prefix/suffix`, JSX `empty`, and event-shaped `onOpenChange` via call-site migration; record gap. No old field/popup paint. |
| `number-input` | `value/defaultValue`, `min/max/step`, `steps: pair\|split`, `size`, `height`, `placeholder`, `invalid`, `disabled`, `readOnly`, `prefix/suffix`, `onValueChange/onSubmit/onFocus/onBlur`, `a11y`, `testID`, `style` | `NumberInput = GlassNumberInput({value: number\|null, onChange(number\|null), label: string, decrementLabel?, incrementLabel?, min?, max?, step?, disabled?, width?, style?})` | **DR**. Audit finds **0 product kit call sites** (only gallery/harness); update gallery/harness to sg's API and delete the old implementation. This supersedes the 2A "retained" status; dropped legacy props are accepted for product (none used), recorded in the batch/PR. |
| `input-group` | Form group: `size: sm\|default\|lg\|field`, `height`, `invalid`, `disabled`, `children`, `a11y`, `testID`, `style`; `InputGroupInput/Textarea/Addon/Text/Button` | sg has only **AI InputGroup** in `kit/ai.tsx` (composer padding/gap; limited inputs/buttons); no single-line form parity | **Evaluation (not migrated in B2).** Do not substitute AI InputGroup. Compare contracts; record decision and draft upstream issue/PR + session brief. Keep current form InputGroup frozen until Owner decision/upstream tag; never pin an unreleased commit or invent a new local replacement. `password-input` stays blocked on this decision. |

### B3 — navigation/layout (6) plus retained interface check

| Component | Keel legacy API (summary) | sg-v1.7.0 target | Disposition, mapping and gaps |
|---|---|---|---|
| `breadcrumb` | Compound `Breadcrumb` + `BreadcrumbList/Item/Link/Page/Separator/Ellipsis` | `Breadcrumb({items: {label, icon?, onPress?}[], separatorIcon?, accessibilityLabel?, testID?, style?})` | **DR**. Migrate call sites to `items`; last item is current (non-pressable); delete the 6 compound exports; `materialInk`/size/disabled props on old parts are recorded/migrated; no crumb paint. |
| `collapsible` | Compound `Collapsible({open,reveal,content,children,a11y,testID,style})` + `CollapsibleTrigger` | `Collapsible({open, onOpenChange(bool), title: string, description?, icon?, disabled?, reveal?, children?, accessibilityLabel?, testID?, style?})` | **DR**. Migrate call sites from child trigger to title/description/icon/children; delete `CollapsibleTrigger` and its 26 product trigger refs (37 total; **planning snapshot — the actual B3 audit is 15 tags / 6 product files + kit harness**); content stays mounted per sg; no header/panel paint. |
| `scroll-area` | `children`, `horizontal`, `scrollbar`, `maxHeight`, `fade`, `contentStyle`, `a11y`, `testID`, `style` | `ScrollArea({children?, height?, maxHeight?, contentStyle?, accessibilityLabel?, testID?, style?})` (vertical; own thumb; fill parent if neither height nor maxHeight) | **DR** after call-site cleanup; the standalone `Scrollbar` is **available on the pinned `sg-v1.11.1`** (`src/sg/kit/layout-parts.tsx`), so B3.3 evaluates the released `Scrollbar`/`ScrollArea` surface (no pre-tag wait). The B3 audit found **one** product `horizontal` call site (the books/bots mobile segment strip, migrated to `nsh` `Scroll`); `scrollbar` had no product site and `fade` had one (model picker) — both recorded; preserve maxHeight/contentStyle/testID; verify parent-height/fill behavior; no Keel scrollbar paint. |
| `segmented` | `items{id,label,count?:string,icon?,disabled?,accessibilityLabel?}`, `value`, `disabled`, `onSelect`, `size`, `height`, `fullWidth`, `itemAccessibilityPrefix`, `a11y`, `testID`, `style` | `Segmented({items: NavItem[], value, onChange, accessibilityLabel?, testID?, style?})` | **DR** with call-site migration (`onSelect`→`onChange`, `count` string→number or drop, drop size/height/fullWidth/prefix). Delete old tray/indicator paint. If migration shows many unchanged call sites, a TA may only map names—no paint. |
| `tabs` | Compound `Tabs` (`variant default\|line`, `wrap`, children), `Tab` (`selected`, `onPress`, `underline`, ...), `TabsContent` | `Tabs({items: NavItem[], value, onChange, variant?: pill\|underline, orientation?, scrollable?, accessibilityLabel?, testID?, style?})` + low-level `Tab` | **DR**. Migrate call sites to data API (`default`→`pill`, `line`→`underline`); delete `TabsContent`; caller renders the active panel conditionally (sg owns no content); keep low-level `Tab` only where sg's contract requires it inside native tabs; delete old indicator/tab paint; update the **8 product files** (**133 Tabs/Tab symbols is the planning snapshot**; B3 migrated the 8 files' actual `Tabs`/`Tab` call sites) and TUI selectors (Tabs item/testID is available on the pinned `sg-v1.11.1`, which includes v1.10.0/v1.10.1/v1.7.2/v1.7.1). |
| `table` | `Table({bare?, columns?, accessibilityLabel?, testID?, style?})` + `TableColumns` context + `TableHeaderRow`, `TableBodyRow`, `Th`, `Td`; `table-layout.ts` template/geometry guards | `Table({children?, accessibilityLabel?, scrollable?, minWidth?, style?, testID?})` + `TableHeader/Body/Footer/Row/Head/Cell/Caption` (panel surface; flex/width cells; no `columns` template/`bare`); the released `DataTable`/`Tree` (`src/sg/kit/data.tsx`) is **available on the pinned `sg-v1.11.1`** | **Spike first, then DR or BW.** Evaluate whether Keel's `columns` grid-template and `bare` can be expressed with sg `Table`/`TableHead`/`TableCell` widths/flex without Keel override styles; also evaluate whether the released `DataTable` is the intended future family (do not migrate to `Table` if `DataTable` is the direction). Prefer migrating call sites to sg's native table API and accepting sg's panel baseline; if the template contract must remain, keep only a documented **business layout wrapper** (`table-layout.ts` guards/translate tracks to sg cell widths, no paint). Update `table-columns`, `table-geometry` and TUI tests; record any unresolvable gap for Owner. |

### B4 — overlays (7)

| Component | Keel legacy API (summary) | sg-v1.7.0 target | Disposition, mapping and gaps |
|---|---|---|---|
| `dialog` | `open?`, `onOpenChange(event {open,reason})`, `onClose?`, `title?`, `description?`, `children`, `footer`, `nav/navWidth`, `size: sm\|default\|lg`, `showClose`, `closeOnEscape`, `closeOnBackdropPress`, `fill`, `maxHeight`, `a11y`, `testID`, `style` | `Dialog({open, onOpenChange(bool)?, title: string, description?, icon?, children?, footer?, size?: sm\|md\|lg, width?, maxWidth?, maxHeight?, closeLabel?, animation?, role?, popupStyle?, backdropStyle?, testID?})` | **TA**. Map `size default`→`md`, event→boolean; forward title/description/footer/maxHeight/testID. sg has no `accessibilityLabel` prop (it uses `title`): **2 custom a11y call sites** must migrate to title/description, use a no-paint wrapper if safe, or record an Owner residual; no silent label loss. `nav/navWidth`, `fill`, `showClose`, close flags lack sg props → no product `nav`/`fill` usage found; migrate/record. **Spike:** `command-palette` uses a titleless, no-close, zero-padding Dialog; sg Dialog always renders a title header/close. Evaluate using sg Dialog's native look vs recording residual; do not add a Keel modal paint layer. |
| `alert-dialog` | `open?`, `title?`, `description?`, `children`, `confirmLabel/cancelLabel`, `destructive?`, `size?` (ButtonSize), `onConfirm/onCancel`, `closeOnEscape/closeOnBackdropPress`, `a11y`, `testID`, `style` | `AlertDialog = ConfirmDialog({open, onOpenChange(bool)?, title: string, description?, icon?, tone?: default\|destructive, confirmLabel?, cancelLabel?, closeLabel?, onConfirm, onCancel?, children?, size?: DialogSize, width?, maxWidth?, maxHeight?, testID?})` | **TA**. `destructive`→`tone="destructive"`; map size to sg DialogSize; preserve confirm/cancel semantics (`onCancel` on dismissal) and `testID-*` parts; close flags unsupported record; delete old dialog/card paint. |
| `sheet` | `open?`, `side?`, `onOpenChange(event)`, `onClose?`, `title?`, `description?`, `children`, `footer`, `showClose`, `closeOnEscape/closeOnBackdropPress/closeOnSwipe`, `a11y`, `testID`, `style`, `width?`, `fullscreen?` | `Sheet({open?, onOpenChange(bool)?, defaultOpen?, side?, title?, description?, icon?, children?, footer?, grabber?, fullscreen?, width?, closeLabel?, accessibilityLabel?, popupStyle?, backdropStyle?, testID?})`; the released `Drawer` (Sheet composition) is **available on the pinned `sg-v1.11.1`** | **TA**. Map side/title/description/footer/width/fullscreen/testID; event→bool; unsupported close flags (sg uses its defaults) migrated/recorded; accepted sg grabber/insets; no old sheet/backdrop paint. **`Drawer` intersection:** `Drawer` composes Sheet with right-edge defaults; do not migrate Sheet to Drawer or duplicate it — B4 keeps the Sheet migration and reuses Drawer only if it replaces a Keel use case. |
| `dropdown-menu` | `trigger?`, `children?`, `open?`, `onOpenChange(event)`, `placement/align/offset/margin`, `a11y`, `testID`, `style`; `DropdownMenuItem`, `DropdownMenuLabel` | `DropdownMenu({trigger, items?: MenuAction[], children?, open?, onOpenChange(bool)?, defaultOpen?, placement?, align?, offset?, popupStyle?, testID?})` + exported `MenuItem`/`MenuSeparator` | **TA plus B4 migrates toolbar's overflow dependency in the same PR; no legacy export remains.** `toolbar.tsx` currently imports `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator` and uses event-shaped `onOpenChange`, `margin` and `accessibilityLabel`; B4 edits only that overflow-menu block to the new sg-based API, preserving open/close, placement, folding and labels. Delete the old `DropdownMenuLabel` visual implementation and the legacy parts/exports (sg has no label export); map `items: MenuAction[]`/children, `DropdownMenuItem`→`MenuItem` (`danger`→`destructive`, checked/shortcut/disabled), forward item `testID`/a11y (5 menu a11y call sites audit), event→bool; update/keep `toolbar-followup` green. No dual export or compatibility exception; heading/margin/menu-a11y/`onOpenChange.reason` replacements are fixed in §3.1. |
| `context-menu` | `trigger?`, `menu?: JSX.Element`, `disabled?`, `open?`, `onOpenChange(event)`, `a11y`, `testID`, `style` | `ContextMenu({trigger, items?: MenuAction[], children?, open?, onOpenChange(bool)?, offset?, popupStyle?, testID?})` | **TA**. sg v1.7.0 `ContextMenu` has **no `disabled` and no `accessibilityLabel`**: handle `disabled` in the Keel adapter (suppress opening) or migrate callers; preserve the **2 custom a11y/testID call sites** via wrapper/selector or record an Owner residual; `menu`→children/`items`, event→bool, `ContextMenuItem` testID/a11y forwarded; delete old popup paint; update 2 call-site files. |
| `command` | `items?: CommandItem[]`, `query/defaultQuery`, `onQueryChange`, `onSelect(id)`, `onHighlightChange`, `onCancel`, `placeholder`, `searchable/filterable`, `loading`, `autoFocus`, `maxHeight`, `header/footer/empty`, `a11y/searchA11y`, `searchSuffix`, `testID`, `style` | `Command({items: CommandAction[], placeholder?, emptyText?, query?, onQueryChange?, onSelect(item)?, onCancel?, autoFocus?, loading?, searchPrefix?, searchSuffix?, accessibilityLabel?, searchAccessibilityLabel?, footer?, width?, style?, testID?})` (sg-v1.11.1) | **TA**: map Keel items→`CommandAction` (`id/label/group/icon/hint/keywords/shortcut/disabled/checked/onSelect`), `onSelect(id)` derive from action, query/onQueryChange/placeholder/a11y/footer/testID, and forward the sg-v1.11.1 `onCancel`/`autoFocus`/`loading`/`searchSuffix` props consumed by `command-palette` (Escape with empty query closes, field focused on open, busy list + spinner). Still dropped: `maxHeight` (fixed 320), JSX `empty` (localized `emptyText`), `header`, `searchable/filterable`, `onHighlightChange`. Do not inject styles or fork a local palette visual layer. |
| `tooltip` | `label?`, `children?`, `placement/align/delay/offset`, `open/defaultOpen`, `disabled`, `a11y`, `testID`, `style`; `TooltipText` | `Tooltip({content: string\|JSX.Element, children?, open?, onOpenChange(bool)?, placement?, align?, offset?, delay?, disabled?, accessibilityLabel?, style?, testID?})` | **TA**. Map `label`→`content`; event→bool; `defaultOpen` unsupported → migrate/record; `TooltipText`→sg `Tooltip` content usage; delete old bubble paint; keep `accessibilityLabel`/testID. |

### 3.1 B4 toolbar overflow target contract (authoritative)

B4's bounded `toolbar.tsx` edit uses one sg-based `DropdownMenu`; there is no
second menu or legacy export. The old toolbar usage maps as follows:

- **Heading / group label:** do **not** render heading as `MenuItem` (it would
  become a fake action). Render a **non-interactive `Text` heading as a child
  of sg `DropdownMenu`**, using sg `text.muted()` / `text.faint()` text roles
  from `src/sg/materials.ts` plus **explicit literal `fontSize`/`fontWeight`**
  (e.g. 11/600) written in that Text; do **not** reference Keel
  `typeScale`/`weight`, and do not copy the old `DropdownMenuLabel` visual API.
  Every folded section heading uses the same rule. This is an explicit
  **"sg text role + literal type values" no-paint composition exception**:
  owner = B4 toolbar overflow; lifecycle = until/unless upstream exports a
  `MenuSectionHeading` primitive (recorded as an upstream request; sg has no
  such primitive today); deletion condition = replace the `Text` composition
  when upstream exports that primitive and Keel pins the tag. It is not a dual
  export and not a new component.
- **`margin`:** **removed** from the Keel API — no `margin` prop/export
  survives. The old toolbar `margin` is mapped per call site to sg
  `DropdownMenu.offset` / `popupStyle` (safe-area spacing) or trigger-wrapper
  spacing: `ToolbarOverflow` keeps `offset={sideOffset ?? 6}` and the old
  `margin ?? space.sm` is not passed as a popup prop; if spacing is truly
  needed, express it on the trigger wrapper or `popupStyle` at that call site.
- **Menu-level `accessibilityLabel`:** sg `DropdownMenu` has no such prop.
  Keep the name on the trigger/IconButton and item labels; if a product call
  site truly needs a menu-level label, record it as an **accepted residual /
  upstream request** (non-blocking B4). Do not claim "preserve all".
- **`onOpenChange.reason`:** recorded as an **accepted residual**, not
  preserved: sg exposes a boolean, which can only approximate
  `"trigger"`/`"dismiss"` and cannot recover escape/outside/selection reasons.
  B4's bounded toolbar block maps `false`→`"cancel"`, `true`→`"triggerPress"`
  for its one existing caller (`ToolbarOverflow`); every other call site drops
  `reason`. That mapping lives only in B4's toolbar block and is deleted when callers use the
  boolean API or toolbar consumes the published `Toolbar` family (pinned `sg-v1.11.1`).
- **Item IDs/a11y:** forward `testID`/`accessibilityLabel` where sg
  `MenuItem` supports them; otherwise migrate selectors or record a residual.
  No legacy `DropdownMenuItem`/`DropdownMenuLabel`/`DropdownMenuSeparator`
  exports remain.

### 3.2 B4 accepted deltas and residuals (executed 2026-12-21; re-captured on sg-v2.1.0 2026-12-22)

B4 consumes the pinned `sg-v2.1.1`/`sg-v2.2.0` overlays as-is; these are the gaps the
adapter records instead of painting or forking. `Dialog`/`AlertDialog`/`Sheet`
keep their Keel names and map `onOpenChange` to sg's boolean;
`DropdownMenu`/`ContextMenu` use sg `MenuAction[]` rows (or custom sg
`MenuItem` children) and `Command`/`Tooltip` use sg's data/anchor contracts.
The sg-v2.1.0 overlay API is unchanged from `sg-v1.11.1` for all seven
components (`Dialog`/`ConfirmDialog` `size`/`width`/`maxWidth`/`maxHeight`/
`closeLabel`; `Sheet` side/title/description/footer/width/fullscreen/
accessibilityLabel/closeLabel; `DropdownMenu`/`ContextMenu` trigger/items/
children/open/onOpenChange/offset; `Command` items + `onCancel`/`autoFocus`/
`loading`/`searchSuffix`; `Tooltip` content/children/open), so the adapters
are unchanged.

- **Dialog.** `size="default"` → `md`; `nav`/`navWidth` (no product use),
  `fill` (the MCP fullscreen surface uses sg `width`/`maxWidth`/`maxHeight`),
  `showClose` (sg always shows its own control) and `style` are dropped. The
  base `closeOnEscape`/`closeOnBackdropPress` close-policy flags have no sg
  prop: sg keeps nsh's native defaults. The one caller that refused close
  while a flow is busy (provider-add: base passed
  `closeOnEscape={!providerAddFlowBusy()}` / `closeOnBackdropPress={!busy}`)
  now passes the adapter's optional `closeGuard={() => busy}`: a refused user
  close (Escape, backdrop, sg close control) pulses the adapter's controlled
  `open` (false→true on the next tick) so the same sg `Dialog` stays/re-opens
  while the flow's state and draft remain in sync (no sg fork, no paint).
  Accepted delta: the false→true pulse remounts the sg `Dialog` on each refused
  close (entry fade and local child state such as the credential field query
  reset), accepted to avoid an sg fork or painted surface. Pinned by
  `settings-provider-add.test.tsx`: busy native Escape keeps the dialog open
  and the flow completes (removing the guard fails this test), busy-end Escape
  and free close dismiss normally, and the busy close control keeps the dialog
  (that control's path is `closeProviderAdd`'s early return, not the guard).
  sg names a dialog from `title` and has no `accessibilityLabel`: the three custom-label
  sites (`command-palette.tsx`, `model-picker.tsx`, `surfaces/mcp-app/view.tsx`)
  are Owner residuals (their visible titles remain the accessible name). The
  titleless palette spike takes sg's native header/close (no Keel modal paint).
- **AlertDialog.** `destructive`→`tone`, `size` maps ButtonSize→DialogSize
  (`default`/`field`→`md`), close flags are sg defaults; a confirm also passes
  through the dialog close notification, so `onCancel` handlers stay
  idempotent.
- **Sheet.** `showClose`/`onClose`/close flags/`style` are dropped; the
  product's sheet `height`/`maxHeight` styles are gone (sg's own panel sizing).
  The released `Drawer` was evaluated and not used (every Keel sheet names its
  side; no use case is replaced, no duplicate). An inner `flex: 1` Scroll
  cannot resolve against sg's body on the TUI, so sheet bodies bound it with a
  window-based `maxHeight` (layout-only, on the Keel ScrollArea).
- **DropdownMenu / ContextMenu.** Menu-level `accessibilityLabel` stays on a
  no-paint wrapper (sg has no such prop: accepted residual / upstream request);
  `onOpenChange.reason` is not recoverable from sg's boolean (accepted
  residual; toolbar maps close→`"cancel"`, open→`"triggerPress"`); `margin` is
  removed (toolbar keeps `offset={sideOffset ?? 6}`); `DropdownMenuItem`/
  `DropdownMenuLabel`/`DropdownMenuSeparator` and the context-menu re-exports
  are deleted. Per-item `testID`s that the product asserted (4 DropdownMenu /
  9 ContextMenu items) migrate to `role:menuitem[<localized label>]`
  selectors, because sg data rows carry no per-item id; custom `MenuItem`
  children still support `testID`/`accessibilityLabel`.
- **Command.** sg-v1.11.1 provides `onCancel`, `autoFocus`, `loading` and
  `searchSuffix`; B4 forwards all four (Escape with an empty query closes the
  palette; the field takes the keys on open; the catalog read shows sg's busy
  state and the spinner suffix). Still dropped: the JSX `empty` slot (sg takes
  localized `emptyText`), `header`, `searchable`/`filterable`,
  `onHighlightChange` and the window-sized `maxHeight` (sg's list is a fixed
  320). No local fork or style injection.
- **Overlay surface deltas (sg-native, accepted).** sg's dialog/alert/sheet
  backdrop is its own tint (no CSS `blur(4px)` shade as the old Keel backdrop
  had); a `checked` menu row shows sg's check glyph instead of the muted row
  icon and tint; the popup anchors to the trigger's edge, so the sound menu uses
  `align="end"` to stay inside the window after `margin` was removed.
- **Upstream #111 (child double construction) — resolved on the pinned sg-v2.1.0/sg-v2.1.1/sg-v2.2.0.**
  On the earlier pin (`sg-v1.11.1`) sg `Dialog`/`Sheet` read `props.children`
  twice (a Boolean guard then the render), so with nsh lazy children the
  subtree was constructed twice per open and child mount effects ran twice.
  Upstream shipped the single-construction patch (`DialogBody`/`DialogFooter`/
  `SheetBody`/`SheetFooter` memoized with `computed()`) in **`sg-v2.1.0`
  (#114)**, now pinned by main `6544183a`. B4 rebased onto that pin and pins
  the behaviour: kit `harness-overlay` Dialog/Sheet mount counters construct
  once per open (1, then 2 on reopen; never 4) in `overlay.test.tsx`, and the
  real `SandboxGrantSheets` Bot sheet's `BotSandboxesPanel` reads
  `/v1/bots/bot-1/sandboxes` and `/v1/device-sandboxes` once per open
  (`sandbox-grants.tui.test.tsx` `bot-sheet` scenario: `bot=1 device=1`, then
  `bot=2 device=2` on reopen). The A2 Filters Escape binding stays outside the
  Sheet children (one binding), and the previously listed call sites
  (`sandbox-grants`, `work-navigation` logo tickets, persona `rich.on`) no
  longer double-run. B4 therefore claims **P1 = 0 on the pinned sg**.
- **Tooltip.** `label`→`content`, the anchor form replaces the
  `tooltip={<Tooltip/>}` slot, `defaultOpen`/`style` are dropped,
  `TooltipText` is deleted (no product caller).
- **Toolbar overflow (bounded).** `margin` removed; headings are non-interactive
  `Text` in sg's muted role with literal 11/600 (design §3.1) and are never
  `MenuItem`s; rows come from the folded tools' own `menu` JSX; module
  disposition becomes `consumed` (the Toolbar family migration still follows the
  pin), with the family's pre-existing `glassTabsTray` recorded as its one
  allowed helper.

## 4. Retained / wait-consume components (6 on `sg-v1.8.1`; 5 on pinned sg-v2.2.0) — interface contracts and upstream judgment

**Historical (pinned `sg-v2.2.0`; the 5 were migrated in `keel-sg-retained-migration` #611 on the pinned `sg-v2.3.0`):** five components keep their implementation
(frozen: no new styling/variants) — `input-group`, `item`, `listbox`,
`password-input`, `status` — **their sg counterparts are now AVAILABLE
upstream** (`sg-v2.2.0`, issue #135: `Item`/`ItemGroup`/`ItemSeparator`,
`Listbox`, `Status`, `PasswordInput`, `PageHeader` in `kit/consumer.tsx`;
`InputGroup` `orientation: "inline"` form mode in `kit/ai.tsx`) and they remain
retained/frozen until the separate migration PR; on `sg-v2.1.0`/`sg-v2.1.1`
none of the 5 had an export. **`toolbar` is
published and consumable**, and B4 consumed its bounded overflow-menu
dependency (toolbar's disposition is now `consumed`; the Toolbar-family
migration still follows the pin; no duplicate local family). **With the `sg-v1.10.1`/`sg-v1.11.1` pin**
(`NavStack`/`NavPage`/`createNavStack` exported; no `PageHeader`; unchanged on
`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`) `nav-stack` moved out of
the retained list (a migration candidate, still frozen, not migrated by
B1–B4); on `sg-v2.1.0`/`sg-v2.1.1` no other retained item had a counterpart,
and on **`sg-v2.2.0` all 5 counterparts ship (issue #135)** — available
upstream, still frozen until the separate migration PR. The live register is
`s3-b0-retained-upstream-register.md`. The table below is the historical
planning snapshot plus the pin-bump judgment column and the input for §9
upstream requests; batch B3 verifies the interfaces and adds/keeps contract
tests without migrating them.

| Component | Current Keel interface / real usage | sg-v1.7.0 status | Judgment | Minimal contract / acceptance if upstreamed |
|---|---|---|---|---|
| `input-group` | Form frame with `size`/`height`/`invalid`/`disabled`, `InputGroupInput/Textarea`, `Addon`, `Text`, `Button`; used in settings/accounts/bots forms | Only AI/composer `InputGroup` in `kit/ai.tsx`; different padding/structure/props: its input lacks `defaultValue`/`invalid`/`size` (frame/input do have `disabled`) | **Generic; upstream candidate (P1)**, but evaluate first in B2. Do not reuse AI variant as a forced substitute; keep frozen until decision/tag. | Title proposal: `feat(kit): form InputGroup parity (field frame, addons, buttons)`. Contract: one-line frame with size sm/md, invalid/disabled, focus-within frame, addon align, input/textarea with controlled/uncontrolled values (`defaultValue`), per-control invalid; button size/icon. Acceptance: unit/TUI tests for focus/invalid/disabled/addons; Keel form call sites migrate by pinned tag only. |
| `password-input` | Masked `InputGroup` + eye toggle state/a11y; used in login/credential flows | No direct component (only masked `Input` + trailing slot) | **Generic; upstream candidate (P1)**, blocked by InputGroup decision; keep frozen, no local restyle. | `feat(kit): add PasswordInput (masked input + reveal toggle)`. Contract: controlled/uncontrolled visibility, `onVisibleChange`, `autoComplete` default current-password, invalid/disabled, accessible toggle label switching show/hide, works with InputGroup/frame. Acceptance: masked/shown typing + focus + AT state tests; TUI label. |
| `item` | Layout family `ItemGroup/Item/ItemMedia/ItemContent/ItemTitle/ItemDescription/ItemActions/ItemHeader/ItemFooter/ItemSeparator` with variants/sizes | No matching export | **Generic; upstream candidate (P1, highest reuse)**; keep frozen until upstream tag. | `feat(kit): add shadcn Item family`. Contract: layout-only rows, `variant default/outline/muted`, `size default/sm`, media icon/image via `IconName`, list semantics/roles, TUI text output; no selection/press state of its own. Acceptance: role/list/TUI tests + gallery coverage. |
| `listbox` | Keyboard listbox/selection (`value/multiple/readOnly/activation/typeahead/Shift/Cmd+A`, groups/items/indicator) | No matching export (Select/Combobox are forms, not standalone list) | **Generic; upstream candidate (P1)**; keep frozen. | `feat(kit): add Listbox family`. Contract: single/multiple values, controlled/uncontrolled, arrow/Home/End/Page/typeahead/Shift/Cmd+A, orientation, disabled/readOnly, option roles/selected state, item indicator. Acceptance: keyboard + TUI tests, single/multiple/focus scenarios. |
| `nav-stack` | `NavStack`/`NavPage`/`PageHeader` over `nsh/base` NavStack; route stack, back handling | **Pinned `sg-v1.10.1` exports `NavStack`/`NavPage`/`createNavStack`, not `PageHeader`** (B0 snapshot on `sg-v1.8.1` had no matching wrapper) | **No longer retained with the `sg-v1.10.1` pin (left the retained list); migration candidate (P2, lower usage), still frozen and not migrated by B1–B4.** Follow-up: migrate `NavStack`/`NavPage` to sg; `PageHeader` stays Keel-owned no-paint wrapper or residual. | Historical proposal: `feat(kit): add NavStack/NavPage/PageHeader wrapper`. Contract: state/initialRoutes/onChange/render pages, title/headerRight/backLabel/onBackPress/popOnBack, desktop/web header, TUI back. Acceptance: push/pop/back/header tests on native/TUI. |
| `status` | Quiet dot + label with tones neutral/primary/success/warning/destructive/info; `StatusFact`/status rows use it | No matching export (`ui.Dot` is a demo atom; Badge is louder) | **Generic; upstream candidate (P1, high reuse)**; keep frozen. | `feat(kit): add Status (dot + label tone mark)`. Contract: label required, tone set, dot/label style slots only if no paint override, role/status + accessible label, empty-label a11y behavior, TUI text row. Acceptance: tone/contrast + TUI tests. |
| `toolbar` | `Toolbar/ToolbarGroup/ToolbarSeparator/ToolbarItem/ToolbarOverflow` over `nsh/base`, priority folding/overflow; its overflow menu uses the DropdownMenu API (B4 migrated that bounded usage: the module now imports the sg barrel for the overflow DropdownMenu and its section headings) | **Published from `sg-v1.8.0` onward; pinned in `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` (and v1.10.1/v1.11.1): `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/`Submenu` (`src/sg/kit/toolbar.tsx`)** | **B4 consumed the bounded overflow-menu dependency** (`consumed` on the registry; the family itself stays frozen and a separate Toolbar-family migration may follow the pin). **Do not propose a duplicate Toolbar family**; only if the released implementation lacks Keel's priority/folding/overflow semantics may such an extension be proposed. | Verify the released family: axis/disabled/a11y, groups priority/fold unit/none, items foldable/menu, separator, overflow trigger/menu, touch floor on phone, TUI roles. Historical planning text said "PR #81 OPEN, no tag" — that is no longer current. |

Keel keeps the 5 retained items frozen (no new variants/styles, no migration
claim, no parallel local component) on the pinned `sg-v2.2.0` — their
counterparts are now available upstream (issue #135) but the migration is a
separate PR, not this bump; `toolbar`'s
bounded overflow-menu dependency is consumed by B4 (the family itself stays
frozen, not a Toolbar-family migration). **`combobox` moved to
WAITING in B2 (2026-12-21, Owner decision Option 1 upstream waiting; upstream
`jixoai/nsh-solid-glass#115` shipped in pinned `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` — controlled
query/filterable, free-text commit, prefix/suffix slots, item group/detail/icon
and renderItem/renderGroup):** it is now a registry `migrating` candidate
(`WAITING` is empty, waiting=0 on the pinned `sg-v2.1.1`), but **NOT migrated**
— `combobox.tsx` stays frozen unchanged with its S2-A lint opt-out as the one
unmigrated-candidate exception (registry rationale: “available on sg-v2.1.0;
frozen until a separate B2 follow-up”); no migration claimed, no dual export, no
paint; see `s3-b0-retained-upstream-register.md` §2. The B2 upstream
residuals have also moved on the pinned surface: `#115` shipped and `#118`
(disabled visuals) is fixed in `sg-v2.1.0`/`sg-v2.1.1` (the B2 row in §5 is the
historical delivery record; current state is recorded here and in §9.9). With
the `sg-v1.10.1` pin (still exported on `sg-v2.1.0`), `nav-stack` left the
retained list and became a migration candidate (see
`s3-b0-retained-upstream-register.md` §2). If the Owner decides
an item is Keel business rather than generic, record that decision in this
change's follow-up (and keep the existing Business composite contract) before
changing code.

## 5. Batch plan and independence

Each batch is an independent PR/OpenSpec update with its own evidence and
independent A/B/C axes plus fresh-context vision review; no batch merges from
this planning change. Batch assignments for subagents are in `tasks.md`
(only batch files, read the plan first, tick tasks and commit with marker +
trailer after completion).

| Batch | Components | Independent PR scope / key files | Exit criteria (in addition to §7 gates) |
|---|---|---|---|
| **B0 prerequisites** (landed: PR `feat/s3-b0-prereq`) | none (shared) | **Delivered:** `scripts/kit-disposition.mjs` + `--self-test` (evolvable 47-module/disposition/dual-export/barrel guard); `scripts/sg-no-style-override.mjs` + `--self-test`; `scripts/s3-evidence-template.mjs` + `--self-test` (changed-file `UNCOVERED=0` report template); selector/a11y/touch helpers `web/src/ui/kit/test/sg-test-helpers.ts` + `s3-b0-prereq.test.tsx`/`harness-s3-b0-prereq.tsx`; form contract matrix `web/src/ui/kit/test/s3-b0-form-contract.ts` + `s3-b0-forms.test.tsx` + `harness-s3-b0-forms.tsx`; both guards wired into `scripts/kit-gate.sh` + the CI `kit hygiene lint` step; B0 docs under this change (`s3-b0-lint-baseline.md`, `s3-b0-selector-a11y-touch.md`, `s3-b0-ownership.md` lock lists + intra-kit edges + merge protocol, `s3-b0-evidence-runbook.md`, `s3-b0-retained-upstream-register.md`). | Docs/guards/contract tests land; every one of the 47 modules has an evolvable disposition (consumed / migrating / retained / waiting) and no dual export; B1–B4 can work without re-deciding; no product component migrated; no S2/S4 files touched. |
| **B1 display** (10) | `alert`, `avatar`, `card`, `empty`, `separator`, `skeleton`, `spinner`, `progress`, `kbd`, `label` | Those 10 files + their tests/harnesses + their call-site screens + B1 manifest/preview/registry/pages entries (`web/kit/kit-manifest.tsx`, `preview/preview-manifest.tsx`, generated registries); call-site lock list `s3-b0-ownership.md` §2 | 10 components consume sg/no old paint; Empty is TA with a no-paint a11y/testID wrapper (compound parts migrated; **48** product `<Empty accessibilityLabel>` sites preserved — B0 re-audit, see `s3-b0-selector-a11y-touch.md` §3; planning snapshot said 46); Card size/header mapping recorded; Skeleton a11y handled (**59** sites / 16 files, 85 tags in 19 files); tests including TUI `basic`/`container`/`p1-*` updated; manifest/registry/pages clean; evidence `UNCOVERED=0`; A/B/C + non-vision fallback PASS (vision model unavailable, fde2e #130), P0/P1 zero. |
| **B2 forms** (9 + eval) | `checkbox`, `combobox`, `field`, `input`, `number-input`, `radio-group`, `select`, `switch`, `textarea`; `input-group` evaluation | Those 9 files + tests/harnesses + form call-site screens + B2 manifest/preview/registry/pages entries; evaluation note for input-group/password-input (no implementation change) | **Delivered (2026-12-21; post-merge follow-up #569 recorded below):** 8 components consume sg/no old paint (`field`, `input`, `textarea`, `checkbox`, `switch`, `radio-group`, `select`, `number-input` DR); **at B2 delivery `combobox` was moved to `waiting`** on upstream `jixoai/nsh-solid-glass#115` (frozen unchanged; the S2-A lint opt-out was the single waiting exception at delivery); searchable Select sites migrated to the frozen Keel `Combobox`; NumberInput direct re-export via gallery/harness migration; form contract/prop gaps recorded at the B2 pin (Input/Select height/touch, Field orientation → standalone Switch rows, Checkbox/Switch rows: testID-only no-paint wrapper, visible label is the accessible name — custom a11y labels dropped to the visible label; at the B2 pin sg had no `accessibilityLabel` prop (upstream request noted; pinned `sg-v2.1.1` GlassSwitch now has optional `accessibilityLabel`, Keel Switch does not pass one yet — follow-up candidate), label-less Switch sites gained visible labels + `first` so no 46px divider stub; Textarea `work-navigation.tsx` project description now passes explicit `rows={3}` while `surfaces/speech/index.tsx` keeps the accepted 3→4 rows height delta; Select invalid-only maps to an edge-only space sentinel, no English text; provider-logo residual); **upstream `jixoai/nsh-solid-glass#118` (OPEN P1 at delivery; CLOSED/fixed on the pinned `sg-v2.1.0`/`sg-v2.1.1`) recorded as blocking residual for disabled visuals at B2 delivery** (Checkbox/Radio/RadioGroup/NumberInput disabled identical to default; Switch disabled label full brightness; label-less Switch divider; Keel fixed label-less rows, no paint override/fork, disabled visuals not claimed as changed); `#115` accepted upstream at B2 delivery (shipped on the pinned `sg-v2.1.0`/`sg-v2.1.1`; `combobox` is a registry `migrating` candidate, still frozen/unmigrated, waiting=0); input-group evaluation + unchanged frozen retained items; **exit gate (adjusted):** `--root web/src/ui/kit` clean 83 consumer files after select migrates with combobox's opt-out masked as the one waiting exception; `--root web` clean 431 consumer files / only the 2 recorded open-intelligent hits; tests `form`/`p1-coverage`/`alignment`/TUI/web updated; evidence recaptured on the final code head (login required-stage form, provider-add credential reference mode, settings-general, devices/skills/storage harness, board sync/automation switch rows + sheets, kit-select pair; every visual row has a differing pair or truthful exemption); review PASS (recorded review was non-vision fallback — vision model unavailable, fde2e #130). **Post-merge P2 follow-up (#569, 2026-12-23):** composer boolean Switch named `启用 <field>`; Switch a11y count unified to 9 sites / 8 custom (B0 table 10 tags / 7 files); §3/§4/§5 synced (testID-only wrapper, no wrapper a11y; `#115`/`#118` current state); 4 dead locale keys removed; 7 unused height-helper imports removed (5 `fieldHeightProp` + 2 `fieldHeight`); committed tests pin `first`/`rows`/Select `" "` sentinel; evidence residuals record the dark on-Switch thumb contrast (upstream), matrix identical-cell exemptions (board-sync fixture route, workspace 768 welcome state), harness light coverage/dark-only exemption (7 states re-captured in light from the historical B2 worktrees with `colorScheme:"light"` + stored `keel:appearance`, 8 states stay dark-only because their harnesses omit `restoreAppearance`), skills-addable centering Separator seam (sg Separator unconditional 10pt group gap; before/after identical), unselected radio affordance (upstream), and the devices-add zh English copy root cause (harness forced `setLocale("en")`; fixed; historical shot noted); evidence report/coverage/html regenerated with `--reuse` (matrix/kit/harness shots historical; 7 light harness states re-captured from historical worktrees). #593 review P1/P2/P3 fixes recorded in the evidence residuals (`shots/<phase>/light/` historical light re-captures; contrast 1.09:1; workspace 390 has roster; item-5 split 5+2). |
| **B3 navigation/layout** (6) | `breadcrumb`, `collapsible`, `scroll-area`, `segmented`, `tabs`, `table` | Those 6 files + tests/harnesses + call-site screens (work-navigation/settings/board/books) + B3 manifest/preview/registry/pages entries; retained/waiting interface verification | **Delivered (2026-12-22):** `breadcrumb`/`collapsible`/`scroll-area`/`segmented`/`tabs` are direct re-exports of the pinned `sg-v1.11.1` data APIs (compound parts deleted: `BreadcrumbList/Item/Link/Page/Separator/Ellipsis`, `CollapsibleTrigger`, `TabsContent`, `TabsVariant`); `table` is the documented **business layout wrapper** (column-template contract kept, `glassCard` paint deleted, non-bare frame is sg `Table`, `bare` removes only that outer panel, header band is sg `TableHeader` in both forms); the released `DataTable` is recorded as the future family for sorting/selection/virtualization but is not adopted (no Keel call site needs it). Call-site migration: breadcrumb (image surface + kit overlay harness, `items`; per-crumb testID/ellipsis dropped), collapsible (6 product files / 14 product folds, 15 tags incl. kit; custom trigger decorations — running spinner, tone chip, args preview, duration, family count Badge — collapse to sg `title`/`description`/`icon`; trigger row 42pt vs old 32/44, accepted), scroll-area (22 product files; the one horizontal books/bots strip moved to `nsh` `Scroll`; model-picker `fade` dropped with `contentStyle.paddingRight`; no product `scrollbar` usage — design's "no horizontal usage" line corrected), segmented (9 product sites; `onSelect`→`onChange`, string counts→numbers, explicit per-item testIDs preserve the old `${testID}-${id}` selectors, dropped size/height/fullWidth/prefix/per-item a11y; sg tray 36pt vs old 34/44, accepted), tabs (8 product files; default→pill, line→underline, `wrap`→`scrollable`, `TabsContent`→conditional `<If>`, board deep-link programmatic reveal + per-tab underline/selectedStyle/ref/onLayout dropped, composer icon-only mode now shows the label, tab touch 44/38→30 high and 44→36 wide, sg Tab accessible name is the visible label (task-panel counts are separate text — AT residual), low-level `Tab` not re-exported because no Keel site needs it). Retained/waiting verification: the **5 retained** (`input-group`, `item`, `listbox`, `password-input`, `status`) and **`toolbar`** stay frozen/consume-later; `p1-batch2`/`input-group`/`toolbar-followup` green; no new styling or duplicate family. Gates: `nsh check` (web + kit), `ui-alignment` rules updated (Segmented no longer has a size/field-shell contract), `gen-registry --check`, `pages-coverage`, `kit-disposition` (consumed=32/migrating=8/retained=5/waiting=2), `sg-no-style-override`, `solid-glass-imports`, `kit-imports`, `table-columns`, `preview-boundary`, size/icon/alignment, solid-glass lint (`--root web/src/ui/kit` and `--root web` clean) and `openspec validate --strict` PASS. Review: **non-vision fallback PASS (vision model disabled, fde2e #130)** with 0 P0/P1 and P2 residuals recorded. Baseline comparison: CI (`nsh test --target tui/web`) on base `9f830f78` is 10/10 green; the `board.web` 3, `App.tui` 2 and `books/task-panel` 1 failures were **introduced by this PR** and are fixed in this round. Only the default headless-mode failures confirmed identical on base (`settings-models` 2, `chat-view` 1, `books` 2, `settings-provider-add` 5; `board` 2 and `conversation` 5 not verified as baseline) are baseline residuals. Collapsible `testID` contract change: it now lands on the disclosure panel (not the trigger), so external automation must press the trigger by its accessible label (`label:高级`, `label:详情`); recorded as an accepted automation residual. Conversation header-bleed gate corrected to measure the painted region (CI run `50950232102` actual failing output at the approval row: header `0..44`, `viewport.y=44`, leaf `y=38,bottom=62`, `clipped=true` — painted `44..62`, so `visibleTop=44` = header bottom with no painted overlap; a local re-measure printed the same row shape at `y=34,bottom=58`; an unclipped 1px overlap still fails). Follow-up (fixed in the post-merge P2 cleanup #575): `scripts/s3-evidence-template.mjs --check --report` now never writes the reduced report. |
| **B4 overlays** (7) | `alert-dialog`, `command`, `context-menu`, `dialog`, `dropdown-menu`, `sheet`, `tooltip` | Those 7 files + tests/harnesses + overlay call-site screens (command-palette/settings/board/books/dialogs) + B4 manifest/preview/registry/pages entries; **bounded `toolbar.tsx` overflow-menu block** for the DropdownMenu dependency migration | 7 components consume sg/no old paint; event/controlled semantics preserved; **B4 migrates toolbar's overflow dependency and deletes the legacy DropdownMenu/Label/Separator exports** (no dual export; `toolbar-followup` green); Dialog/menu a11y handled; Command/Dialog gaps spike + residual recorded; tooltip/menu data migration; tests `overlay`/TUI/web updated; evidence/review PASS. |

**Coverage check:** 10 + 9 + 6 + 7 = **32**; the 5 retained components and
`toolbar` (published/consumable, consume-later) are not forced into migration; `input-group` is an
evaluation item inside B2, not a 33rd migration.

**Parallelism and order:** all four batches may be developed in parallel after
B0's guards/contracts are available, but merge is serialized for
registry-touching PRs (see §6). B0 lands before B1–B4 merge. **B4 may merge
before B3** (B4's component files and command-palette work do not depend on
B3; B3 waits for S2-C because Tabs/Collapsible/ScrollArea/Breadcrumb live in
work-navigation/settings). Recommended merge order: **B0 → B1 → B4 → B2 → B3**
(after S2-B/C readiness); B1/B4 settings **blocks** land before B2, then B2
rebases and preserves them—B2 is the block-level owner for form blocks, not a
gate that forces B1/B4 to land after it. Each PR rebases on latest main,
regenerates its aggregator outputs, and re-runs its gates before review.

**Per-batch upstream wait gate (current):** before implementing and before
merging each batch, the assigned subagent checks the current upstream
release/tags and the `#NSH-Solid-Glass` status for its component families
(commands + register in `s3-b0-retained-upstream-register.md` §4). **Current
facts:** pinned **`sg-v1.11.1`** (`fa024ff6…`; latest released too, pinned by
`feat/sg-v1.11.0-bump`); `Toolbar`/`DataTable`/`Scrollbar`/`Drawer` (v1.8.0)
and `NavStack`/`NavPage`/`Editor`/`RichEditor`/`TextView`/`SplitView`/`DockArea`/
`TitleBar`/Accordion parts/`Menu` (v1.10.0) are published and consumable on the
pinned surface, so `toolbar` is wait/consume-later (B4 only migrates its
overflow dependency) and B3/B4 evaluate the released `DataTable`/`Scrollbar`/
`Drawer`. If a batch's component family is under active upstream development,
that component is moved to **waiting** — do not start or merge a local
migration for it against the pinned surface, do not duplicate upstream work,
and do not pin an unreleased branch/commit. The remaining components in the
batch may proceed; the waiting item's task says “等上游版本/标签后再接，不 pin 未发布
commit”. After a tagged release, a separate dependency-bump PR + the waiting
batch task consume it. No other overlap is assumed before confirmation.
*Historical planning text (superseded): the planning snapshot had
`sg-v1.7.2` as latest published and PR #81 OPEN at head `adf750cf`; it merged
as `sg-v1.8.0` and is included in pinned `sg-v1.8.1` (historical snapshot; now `sg-v2.1.0`).*

## 6. Conflict matrix, ownership and migration order

Shared/hot files and protocol:

- **Generated/aggregator files** (`web/kit/kit-manifest.tsx`,
  `web/kit/preview/preview-manifest.tsx`, `web/kit/kit-registry.generated.tsx`,
  `web/kit/preview/pages-coverage.generated.ts`/`.md`,
  `web/kit/preview/preview-registry.generated.tsx`): every batch updates only
  its own component entries, then regenerates. Because generated files are
  whole-file outputs, **only one registry-touching PR merges at a time**:
  recommended merge order **B0 → B1 → B4 → B2 → B3** (B4 may precede B3; B3
  waits for S2-C and B4's settings edits wait for S2-B); the next PR rebases
  and re-runs `node web/kit/gen-registry.mjs` and `pages-coverage --check`.
- **Kit barrel/type surfaces**: `web/src/ui/kit/components/index.ts` may be
  edited by each batch only for its component exports; no cross-batch export
  renames. `styles.tsx`/`tokens.ts` are S4: a batch may remove a helper only if
  its own batch deleted the last caller and records it; shared helpers used by
  other batches stay. Guard: `scripts/kit-disposition.mjs` (47 modules, one
  disposition each, single export path).
- **Shared kit tests/harnesses**: `web/src/ui/kit/components/harness-*.tsx` and
  `*.test.tsx` are mostly per-domain (`basic`, `container`, `form`, `overlay`,
  `p0`, `p1-batch2`, `p1-batch3`, `p1-coverage`, `toolbar-followup`,
  `alignment`, `input-group`). **Ownership is block-level plus one B0 merge
  coordinator**, not a single writer per shared screen: `command-palette.tsx`
  → B4; `settings.tsx` → B2 for form blocks, B1 for display blocks and B4 for
  dialog/sheet blocks; `work-navigation.tsx` → B3; `session-status-pane.tsx` →
  B1; `system-bar.tsx`/root overlay hosts → B4. The B0 coordinator serializes
  registry-touching merges; a batch edits only its assigned blocks and never
  another batch's component.
- **Intra-kit dependency audit (B0 recorded and protects; full table in
  `s3-b0-ownership.md` §3):**
  `toolbar → dropdown-menu` (`DropdownMenu`, `DropdownMenuLabel`,
  `DropdownMenuSeparator`, event-shaped `onOpenChange`, `margin`,
  `accessibilityLabel`), `toolbar → button` (IconButton only; no Toggle),
  `field → label`, `password-input → input-group`, `listbox → item`,
  `table → table-layout`, `empty parts → empty`, `menus → menu item parts`
  (`ContextMenuItem`/`ContextMenuSeparator` re-export `DropdownMenuItem`/
  `DropdownMenuSeparator` today).
  A batch may not break a frozen/retained consumer. **B4 owns the bounded
  `toolbar.tsx` overflow-menu migration** (only that block) and deletes the
  legacy DropdownMenu exports; the Toolbar family itself stays consume-later
  (no family migration in B4).
  There is no compatibility branch or dual export.
- **Product screens**: high-density call sites overlap S2-B/C/D
  (`settings.tsx`, `settings-frame.tsx`, `work-navigation.tsx`,
  `session-status-pane.tsx`, `App.tsx`, `books/*`, board overlays). B0 records
  a per-batch file lock list from the actual call-site audit. Component files
  and kit tests can be developed independently; screens owned by S2 slices wait
  for that slice or rebase after it.
- **S2 coordination (current):** S2-A merged (`f41775ca`) and the post-S2-A
  bump pinned **`sg-v1.8.1`** (`82616bbc`, includes v1.7.2 left-nav scroll,
  brand/search overlay header and sidebarBlur top ramp); the post-bump
  NativeShell/AppShell visual baseline review is
  `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`, then the
  `sg-v1.10.1` pin bump (`feat/sg-v1.10.0-bump`) landed with its visual smoke
  under `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.10.1/`,
  then the `sg-v1.11.1` pin bump (`feat/sg-v1.11.0-bump`) with its visual smoke
  under `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`,
  so B0/B1–B4 shell-based evidence uses that current baseline (never the
  pre-v1.7.2 shell). B0's own PR does not change shell chrome. S2-B merged
  (11877e72); S2-C/D are not yet merged: B1/B3
  workspace/work-navigation edits with S2-C; all preview/gallery manifest
  edits coordinate with S2-D (S2-D changes `KitGallery`/`ComponentsPreview`;
  S3 re-generates after S2-D or S2-D merges first). Do not edit S2's shell
  files or `resizable*` in any S3 batch. (`sg-v1.7.2` was the original
  post-S2-A bump target; the executed bumps went to `sg-v1.8.1`, then
  `sg-v1.10.1`, then `sg-v1.11.1`, then `sg-v2.1.0` — see `s3-b0-retained-upstream-register.md`.)
- **No cross-batch fixes:** if a batch discovers a problem in another batch's
  component, it records a note in its PR/tasks and does not edit that
  component; the owning batch handles it.

## 7. Verification, tests, evidence and review contract (every batch)

1. **Three-axis independent review** (implementer is not any axis):
   - **A security/red team:** no permission/route/tenant/auth behavior change;
     no new host/window/network/secret/dependency surface; event/controlled
     semantics and a11y state preserved; temporary files/processes cleaned.
   - **B functional/link red team:** real journeys for every migrated
     component in its product screens (states: default/loading/empty/error/
     permission-denied/disabled/success/press where applicable); no dead
     control; call-site migrations preserve data/events/selection/dismissal;
     TUI text/behavior checks; gallery links/registries intact.
   - **C visual/device red team:** 390/768/1024/1440 × light/dark captures;
     no overflow/clipping; touch targets/keyboard focus/accessible names;
     no Keel style override on sg; contrast ≥4.5:1 on sg palette; TUI/web
     parity as applicable; scroll owners and overlays correct.
2. **Vision:** independent fresh-context vision reviewer compares generated
   before/after images and reports PASS or P1/P2; P0/P1 must be zero before
   "done" wording.
3. **Evidence:** script-generated HTML/JSON report (`capture.mjs` style, not
   hand-written), one row per changed file with before/after images or an
   explicit allowed exemption; `UNCOVERED=0` by the project's changed-file
   definition (not capture-row count); real packaged builds before/after on the
   same fixtures/data/state; `sourceDirtyAtCapture` recorded; no `/tmp` paths
   or production writes; evidence path recorded in the batch PR.
4. **Commands/gates (copyable; full recipe in `s3-b0-evidence-runbook.md`
   §6):** `cd web && nsh check`; `cd web/kit && nsh check`; affected kit/TUI/web
   suites (including `basic`, `container`, `form`, `overlay`, `p0`, `p1-*`,
   `toolbar-followup`, `alignment`, `input-group`, `table-layout`,
   `table-geometry`, settings/books/board/surfaces suites as applicable).
   Consumer lint is scoped because `--root` takes one root:
   `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --self-test`;
   `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root
   web/src/ui/kit` (**B0 advisory**: the 2 expected raw hits at
   `select.tsx:32` / `combobox.tsx:33` were masked by S2-A's whole-file opt-out
   comments — see `s3-b0-lint-baseline.md`; **B2 exit gate (adjusted per Owner
   decision):** `select.tsx` migrated so its opt-out comment is removed and the
   kit root is clean; `combobox.tsx` moved to `waiting` on
   `jixoai/nsh-solid-glass#115`, so its S2-A opt-out remains masked as the
   single waiting exception); `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs
   --root web` (B0 baseline: the 2 kit hits + 2 open-intelligent `menus.tsx`
   hits, all masked by opt-outs today; after B2 it must show only the 2 recorded
   open-intelligent hits until the follow-up; never claim full clean). Other
   gates: `node scripts/solid-glass-imports.mjs --self-test --web web`; `node
   scripts/kit-imports.mjs --web web`; `node scripts/kit-disposition.mjs
   --self-test`; `node scripts/kit-disposition.mjs --web web`; `node
   scripts/sg-no-style-override.mjs --self-test`; `node
   scripts/sg-no-style-override.mjs --web web`; `node
   scripts/s3-evidence-template.mjs --self-test`; `node
   web/kit/gen-registry.mjs --check`; `node scripts/pages-coverage.mjs
   --check`; `node scripts/kit-size-vocabulary.mjs --check`; `node
   scripts/kit-size-lint.mjs --web web`; `node scripts/kit-icon-lint.mjs --web
   web`; `node scripts/ui-alignment.mjs --web web`; `node
   scripts/theme-stock-equivalence.test.mjs`; `node scripts/table-columns.mjs
   --web web`; `node scripts/preview-boundary.mjs --web web --kit web/kit`;
   `node scripts/web-tests-shards.mjs --check`; `git diff --check`.
5. **No style override check:** **landed in B0** —
   `scripts/sg-no-style-override.mjs` (`--self-test` + `--web web`) scans every
   Solid Glass-consuming kit module (named and namespace imports; recursive
   component files, with a fail-loud check that all 8 baseline consumers are
   still discovered) for Keel paint helpers (`glassCard`, `glassPanel`,
   `glassPrimary`, `glassGroove`, `glassField`, `glassControl`,
   `glassPopover`, ...) and, for every module migrated after the S1/S2-A
   baseline, for Keel token/style helpers or raw paint keys (including
   `height`/`minHeight`/`maxHeight`) passed to an sg component's
   `style`/`popupStyle`/`trackStyle`/`indicatorStyle`/state styles or
   `class`/`classList`; layout-only wrapper style is allowed. The 8 S1/S2-A
   modules keep their recorded exceptions (only `button`'s `invalidRing`).
   The guard runs in `scripts/kit-gate.sh` and the CI `kit hygiene lint` step.
   Review diff still confirms no `glassCard`/`glassPanel`/Keel token styling
   around sg components.
6. **Commit/PR:** each batch branch commits with title marker
   `🤖jixoai/keel@wedge1⌨️` and trailer `🤖 wedge1`; PR body starts with the
   marker, includes `Refs #528 #485 #519`, states as-is rule, batch component
   list/deletions/gaps, evidence path, gate results and open review items. No
   merge by the implementer.

## 8. Theme, icons, touch, a11y, testing and evidence specifics

- **Theme:** `web/theme.solid-glass.json` stays stock; no token/theme edits in
  S3 (S4 owns cleanup); contrast measured on sg palette and failing pairs
  reported, not coloured in Keel.
- **Icons:** sg `IconName` is the target; adapters use `glassIconName` for
  Keel names (56/56 direct); `kit-icon-lint` stays green; no local glyph
  fallback paths.
- **Touch:** do not wrap/resize/paint sg controls to force 44px if that
  changes sg visual geometry; evaluate sg's own touch behavior and record
  accepted deltas/phone verification. Layout-only wrappers may carry testID or
  spacing only if they add no paint.
- **A11y/selectors:** preserve roles, accessible names, expanded/selected/
  disabled/invalid states, keyboard/TUI navigation. When sg lacks testID
  (e.g., Label/Checkbox/Switch/Separator/parts), either wrap with a no-paint
  View testID or migrate tests to localized label/text/role selectors; update
  affected TUI/web tests in the same batch. Never add Keel visual styling for a
  stable selector. **B0 re-audited the pressure points on `origin/main`
  `82616bbc`** (see `s3-b0-selector-a11y-touch.md` §3): `Empty` **48**
  `accessibilityLabel` sites (20 files; all 48 custom), `Skeleton` **59**
  (16 files; 85 tags in 19 files), `Checkbox` **9** custom **8** (4 files),
  `Switch` **9** custom **8** (6 files), `Dialog` **3** (3 files),
  `DropdownMenu` **5** (5 files), `ContextMenu` **6** (2 files), plus
  `EmptyMedia/Title/Description/Content` **172 refs / 22 files** and 3 child
  part testIDs. (The earlier planning snapshot recorded 46/57/3/5/2/5/2/157; it
  was an earlier review count. B0's measured re-audit is the count the batches
  own, and each batch re-checks its exact active sites in its PR.) Each batch
  must either keep a no-paint wrapper, migrate selectors, or record an explicit
  Owner residual. `Empty` is TA specifically because sg has no
  `accessibilityLabel`.
- **Testing rule:** each migrated component must have a TUI/web test for its
  default/error/disabled/press states and call-site journey coverage in its
  product screen; gallery entries reflect the new API; deleted compound
  symbols are absent from manifests/registries/types/tests.
- **Evidence size:** per batch, include the component matrix (all states ×
  390/768/1024/1440 × light/dark as applicable), affected screen journeys, and
  before/after per changed file; `UNCOVERED=0`.

## 9. 上游贡献/沟通（Owner 追加方向，planning only）

**Rules recorded (not executed in this change):**

- The **32 upstream-existing components** are Keel consumption migrations only;
  Keel does not open upstream PRs for them. If a legacy gap cannot be consumed
  as-is, migrate the call site to sg's native contract and record an accepted
  delta/residual for Owner; do not add a local restyle and do not open an
  upstream PR without Owner confirmation. On the pinned `sg-v2.2.0` the
  `sg-v1.8.0` Batch 1 families and the `sg-v1.10.0`/`sg-v1.10.1` Batch 2 families are
  released and consumable; only a component family under *newer* active
  upstream work is a **wait item** (see §9.5): do not migrate it against the
  pinned surface or duplicate upstream work; wait for the tagged release.
  (Historical planning text said the Batch 1 families were "in development";
  PR #81 merged and shipped in `sg-v1.8.0`, and `sg-v1.10.0` shipped Batch 2 (v1.10.1 is its patch).)
- For the **5 retained components** (on pinned `sg-v2.2.0`, available upstream since issue #135), **`toolbar`
  published/consumable**, and **S2 NativeShell gaps**, each item is judged
  below. Generic components should be offered upstream first; Keel-side tasks
  wait for an upstream release/tag before integrating and **must not pin an
  unreleased commit** or hard-build a new local replacement meanwhile.
  `toolbar` is already published (originally in upstream PR #81), so no
  duplicate family proposal is allowed; only a priority/folding/overflow
  extension may be proposed if the released family lacks it. `nav-stack` left
  the retained list with the `sg-v1.10.1` pin (current pin: `sg-v2.14.1`)
  (`NavStack`/`NavPage`/`createNavStack` exported; `PageHeader` shipped in
  `sg-v2.2.0`, not yet adopted) — register in
  `s3-b0-retained-upstream-register.md`.
- **Do not modify the upstream repository, open issues/PRs, or send session
  messages now.** After Owner confirms, a subagent may open issues/PRs against
  `jixoai/nsh-solid-glass` or send the briefing below to the `#NSH-Solid-Glass`
  session. Each contribution must include Keel's real usage, proposed API,
  tests and acceptance.

### 9.1 Recommended upstream contribution list

**Current coverage status (pinned `sg-v2.14.1`, also latest released at verification; `sg-v2.14.1` — patch on `sg-v2.14.0` (12 commits / 54 files +1859/−419): PR #217 NativeShell top-bar brand in the main toolbar on every mode (sidebar `TitleBar` pane keeps only the toggle + `sidebarHeader` slot; `native-sidebar-brand`/`sidebarBrandMode` removed; `nativeToolbarBrandShown` all true; brand wrapper `minWidth: 24` + title region 72 pt floor), Windows adaptive sidebar band (`native-sidebar-header` `paddingLeft: nativePanelPadding(true)` = 8, no `titleBar().left` read), internal `src/sg/capsule.tsx` all-pill radius (996) for capsule `Btn`/`Button`/`IconButton`, PR #216 `previewVariantState` + additive `syncStateToVariant` (default false); `SG_VERSION` `"2.14.0"` → `"2.14.1"`; 1098 tests / 82 files; contract gate 985 self-checks; 281 components / 39 modules; theme/ and lint diffs empty; Keel impact: product NativeShell keeps `brandMode="logo"`, `ComponentsPreview` passes `syncStateToVariant`, smoke/header/windows-nav/WeightPreview updated; `#760` header evidence stale pending recapture; §9.9.23); before that `sg-v2.14.0` — additive minor on `sg-v2.13.2` (12 commits / 37 files +1380/−79: PR #204 test-practice gate follows simple test/describe aliases #203 + README screenshots) and 35 commits / 118 files +11524/−645 after `sg-v2.13.1`: PR #207 `feat-sg-shell-header-brand` (one unified header block per shell — brand in the top bar: `native-sidebar-brand` full / `native-toolbar-brand` otherwise, `sg-bar-brand`, `unified-sidebar-brand`/`unified-main-brand`, sidebar body brandRow removed; additive `brandMode?: "none" | "logo" | "full"` default `full`, `DEFAULT_BRAND_MODE` + `shellBrandMode()` barrel-exported; `shellSidebarBrandForm` pure helper; centered page title on wide desktops; `nativeToolbarBrandShown` = `mode !== "full"`, legacy flags no longer change the answer), PR #210 `feat-sg-edge-fade` (additive `edgeFade` default false on the three shells + `PreviewPanel`; pure `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle` + `EdgeFade`), PR #211 `feat-sg-liquid-glass-9376` (nsh#9376 tint-only Liquid Glass: `LIQUID_TINT_TABLE`, `LIQUID_GLASS_TINT_MAX` 0.8, `LIQUID_GLASS_TINT_MAIN_MAX` 0.9, `liquidTintFor`, `liquidEdgeShadow`, `liquidButtonControl`, `LiquidTintSurface`, `liquidTint` semantic change to the calibrated tint), PR #208 consumer skill/llms.txt/docs distribution, PR #209 `docs/ICONS.md` + `assets/icon.icon`; `SG_VERSION` `"2.13.1"` → `"2.14.0"`; `src/sg/index.ts` adds `DEFAULT_BRAND_MODE`, `shellBrandMode` (edgeFade/liquid via existing wildcards); theme/ and `scripts/lint-solid-glass.mjs` diffs empty; 1070 tests / 81 files · 140 Preview entries / 281 components / 39 modules · state matrix 61/99/160 · contract gate 950 self-checks (rule (ac) 808→855; rule (ad) 855→923; rule (ae) 923→950) · ai-parity 114 · contrast gate 97 self-tests; Keel impact: product NativeShell `brandMode="logo"` (Owner 2027-01-01: top-bar LOGO only; `web/App.tsx` + `web/src/screens/board/harness.tsx`), brand leaves the sidebar body and draws the mark only; no `edgeFade`/`liquid*` call site; smoke test updates `SG_VERSION` `"2.14.0"`, `nativeToolbarBrandShown` (drawer open / collapsed true), brandMode/edgeFade/liquid pure assertions; `header-layout` adds centered title + top-bar brand + no `Keel` text; `windows-nav` adds collapse/drawer/phone brand handoff; #760 header evidence invalid pending recapture; sg#214 residuals wait for a later sg tag; Keel's own nsh pin untouched; §9.9.22; before that `sg-v2.13.1` — PR #197 consumer test-practice gate (one app per test, `check-test-practice.mjs` + `--root`) patch on `sg-v2.13.0` — PR #199 NativeShell Windows left sidebar (no top strip; #198 / keel#746) + PR #195 NavPage official back contract + conditional shell BackHandler (#194); cumulative delta `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558; `SG_VERSION` `"2.12.0"` → `"2.13.1"`; `src/sg/index.ts` diff empty; 1001 tests / 79 files · 140 Preview entries / 280 components / 39 modules · state matrix 61/99/160 · contract gate 804 self-checks · ai-parity 114 · contrast gate 85 · theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel impact: `nativeToolbarBrandShown` mode union 5→4 (no Keel call site); Windows first-level nav now left sidebar verified by the headless `windows-nav` test; the consumer test-practice gate scans clean after fixing 25 findings; smoke test asserts NavPage back contract; Keel wiring for jixoai/keel#737: kit Dialog/AlertDialog/Sheet forward `layer`, ComponentsPreview canvas cards contain modal layers via `layer="container"`, main-canvas layer specimens use real adapters, canvas card bodies scroll; Keel own nsh pin untouched (§9.9.20); before that `sg-v2.11.0` — `Collapsible` framed/bare faces (`fix-sg-collapsible-bare` PR #186, jixoai/keel#713 Q7): optional `variant?: "framed" | "bare"` (default `framed`: one `panel()` face + row inset 6 pt at `concentric(R.card, 6)` = 8; `bare`: no root panel/padding/ring, row `R.control` = 11 for embedding in a caller `Card`/dialog); `SG_VERSION` `"2.10.0"` → `"2.11.0"`; `src/sg/index.ts` diff empty (no new export; `CollapsibleVariant` via existing kit/navigation barrel); delta 11 commits / 53 files +884/−154; 717 tests / 77 files · 139 Preview entries / 279 components / 38 modules · state matrix 60/98/158 · contract gate 724 self-checks (rule (y)) · ai-parity 114 · contrast gate 85 · theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel migrates settings.tsx 4 Card-hosted disclosures to `variant="bare"` and keeps ModelMetadataDialog model-advanced framed; smoke test renders both faces (§9.9.19); before that `sg-v2.10.0` — progressive-blur regression fix (removes injected band-base Views + breaking `rampBaseStyle` removal; host grounding via internal `src/sg/ground.tsx`), SmallWindow floating-canvas material + whole-surface `windowDrag`, Android always blur-less in nsh 0.11.1 (longbridge/nsh#8715) + opaque non-native drawer/overlay fallback + `onBack` on all three shells, public type change `SmallWindowTier` drops `"android"`, demo GitHub link + additive `IconName` `github`; `SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts` diff empty (no new export); delta 22 commits / 113 files +3563/−993; 715 tests / 77 files · 139 Preview entries / 279 components / 38 modules · state matrix 60/98/158 · contract gate 705 self-checks · ai-parity 114 · contrast gate 85 · theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel has no product call site for removed/changed symbols (grep 0; smoke test updated) and Keel's own nsh pin untouched (§9.9.18); before that `sg-v2.9.13` — SearchField accessible-name fallback for empty label/placeholder (PR #174), patch: `src/sg/kit/consumer.tsx` (+6/−2) computes `SearchField`'s accessible name with a new `fieldLabel()` helper (`props.accessibilityLabel?.trim() || props.placeholder?.trim() || "Search"`), so an empty-string or whitespace-only `accessibilityLabel`/`placeholder` counts as absent and falls through to `"Search"` instead of producing an empty accessible name; no new prop, no public API/theme/motion/runtime change; `SG_VERSION` `"2.9.12"` → `"2.9.13"`; `src/sg/index.ts` diff empty (no new export); release delta 5 commits / 23 files +138/−56; archived upstream OpenSpec `2026-12-28-fix-sg-search-label-fallback`; contract gate rule (v) probe tightened to require `fieldLabel()` + the trim chain and self-test negative extended with an `??` chain (rule (v) stays 12 probes + 12 self-test cases → 640 self-checks); new fixture cases `search-empty-placeholder` / `search-blank-placeholder` and live assertions in `src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77 files · 139 Preview entries / 279 components / 38 modules · state matrix 60/98/158 · ai-parity 114 unchanged · contrast gate 85 unchanged · theme/ and `scripts/lint-solid-glass.mjs` diffs empty; sg dev tree still requires nsh 0.11.1+ (Keel's own nsh pin untouched); Keel has no new call-site and `SearchField` is unused in Keel product code; before that `sg-v2.9.12` — SearchField + progressive-blur ramps (band masks, scroll-driven reveal, opaque bases), patch: new public consumer `SearchField` (`src/sg/kit/consumer.tsx`, barrel `SearchField` + `SearchFieldProps` + `SearchFieldLabels`, glass search field with clear/Escape/submit/loading on kit `Input`, `role="search"`/`textbox`, `accessibilityState.busy`); progressive-blur rework — `buildRows` MagicUI four-stop band masks (last layer `transparent (N-1)/N%, black 100%`), `ProgressiveBlur` gains optional `reveal?: () => number` + `dir?` (translate reveal driven by scroll, root opacity 1), new pure exports `rampMounted` / `rampProgress` / `rampBaseStyle` (opaque band underlay on token-fill + in-app blur hosts only; skipped on floating/Mica/native/blur-less fallback), host adaptation in `shell-core.tsx` (`SidebarBlurBase`/`SidebarBlurRamps`/`useSidebarBlur` mounted+progress), `layout.tsx`, `native-shell.tsx`, `unified-shell.tsx`, `preview/panel.tsx`; `SG_VERSION` `"2.9.11"` → `"2.9.12"`; release delta 11 commits / 68 files +2197/−284; archived upstream OpenSpec `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`; catalog 139 Preview entries / 279 components / 38 modules; 715 tests / 77 files; state matrix 60/98/158; contract gate 640 (rule (v) SearchField 598; rule (w) ramps 640); ai-parity 114; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; sg dev tree still requires nsh 0.11.1+ (Keel's own nsh pin untouched); Keel has no new call-site; existing `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur` call sites receive the reworked ramp from pinned source; before that `sg-v2.9.11` — nsh 0.11.1 runtime pin bump (docs/CI/chips-only), patch: no production code, no public API, no theme/motion change, no test-count change; the sg tree's runtime pin moves to nsh 0.11.1 (`9b9260c`) across `.github/workflows/ci.yml`, `scripts/check-nsh-release.mjs`, README×12, AGENTS, INTEGRATION, runtime chips, current-runtime locales, research notes and `src/sg/**` comments only; `SG_VERSION` `"2.9.10"` → `"2.9.11"` is the only runtime-visible export change; `src/sg/index.ts` diff empty; no new export (`src/sg/window.ts` diff is a comment-only nsh 0.11.0 → 0.11.1 line); release delta 5 commits / 51 files +295/−133; archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`; catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76 files unchanged; contract gate 586 unchanged; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel has no call-site change and Keel's own nsh pin is untouched; before that `sg-v2.9.10` — BubbleReactions in-flow pill row + Sheet on the native Dialog layer (two Owner-reported fixes, #167/#657), patch: new named export `sheetWindowInset` in `src/sg/window.ts` (+29, re-exported through the existing `export * from "./window"` in `src/sg/index.ts`; barrel module already exported, one new named export); `SG_VERSION` `"2.9.9"` → `"2.9.10"`; Sheet renders on `nsh/base` Dialog (`BaseDialog`) with a desktop title-bar band inset for every top-edge panel (fullscreen/top/left/right; bottom none) and `SheetProps` unchanged (Drawer inherits); BubbleReactions is an in-flow flat glass pill row (no absolute overlay; 13pt labels, min 28px, px 8/py 4, active selected pane inside 2pt inset, pills wrap) and `BubbleContent` alignment defaults from `Bubble` (`BubbleAlignContext`); release delta 8 commits / 39 files +1519/−181; new tests `src/sg/kit/sheet-native.test.tsx` (11) + `sheet-native.fixture.tsx`, `window.test.ts` +1; catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76 files; contract gate 586 self-checks (rule (t) Sheet 42 probes + 28 self-test negatives → 567; rule (u) BubbleReactions → 586); ai-parity 114; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no breaking change, no public API prop removal; Keel has no call-site change; before that `sg-v2.9.9` — NativeShell Windows-strip and phone-bottom-bar intent tests, test/docs-only patch: no production code, no public API, no new barrel export, no theme/motion/runtime change; `SG_VERSION` `"2.9.8"` → `"2.9.9"` is the only runtime-visible export change; 3 new live headless `onItemIntent` tests in `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with an `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows nav strip hover + Tab focus + press (first Tab stop is the appearance toggle), phone bottom bar hover + Tab focus + press with the phone layout forced via `forceMobile` on a desktop engine, and phone-idiom press-only navigation; mutation-checked; catalog 138 Preview entries / 278 components / 38 modules; 688 tests / 75 files; contract gate 539 self-checks unchanged; contrast gate 85 unchanged; does NOT contain the #167 Sheet/drawer fix — a later upstream fix release will follow; before that `sg-v2.9.8` — lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner, additive minor: new optional props (`onItemIntent` on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on `Btn`), demo lazy page/specimen loading + web bundle split (main wasm 12.23 MB → 4.76 MB, app JS 1.70 MB → 0.75 MB / 60 chunks), Solid Glass web boot spinner, contract gate rule (s) adds 6 probes + 6 self-test cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks); 685 tests / 75 files; version metadata 2.9.7→2.9.8; no new barrel export, no breaking change, theme sha unchanged, lint script unchanged, nsh runtime unchanged; before that `sg-v2.9.7` — public PreviewPanel over host-owned private catalog, additive minor: new 38th public module `src/sg/preview/` exporting `PreviewPanel` + catalog helpers/types (15 new value exports, 11 new type exports), demo adaptation, contract gate rule (s) 59 probes + 41 self-test cases → 533 self-checks; catalog 138 Preview entries / 278 components / 38 modules; 669 tests / 72 files; version metadata 2.9.6→2.9.7; no breaking change, no public API prop change, theme sha unchanged, lint script unchanged, motion/runtime unchanged; before that `sg-v2.9.6` — consumer lint edges, lint/docs-only: `scripts/lint-solid-glass.mjs` `standard-select` hardening + docs; version metadata 2.9.5→2.9.6, no new barrel export, no `src/sg` source change beyond `src/sg/version.ts`; before that `sg-v2.9.4` — Segmented radio semantics, behaviour-only inside `Segmented` — and `sg-v2.9.5` — recorded sg-v1.7.0 P3 test gaps closed, test/contract/docs-only + SpotlightCard `-light` derived testID; version metadata 2.9.3→2.9.5; before that the 2 patch tags after `sg-v2.9.1`: `sg-v2.9.2` — field/OTP contrast gate script/docs only — and `sg-v2.9.3` — Submenu keyboard verification test/docs-only):**
`sg-v1.8.0` released `Toolbar`/`DataTable`/`Scrollbar`/`Drawer` (so
`toolbar` is consumable, no duplicate); `sg-v1.10.0`/`sg-v1.10.1` added
`NavStack`/`NavPage`/`createNavStack` (so `nav-stack` left the retained list
with the `sg-v1.10.1` pin, not part of B1–B4); `sg-v2.1.0`/`sg-v2.1.1` added
no retained export; **`sg-v2.2.0` ships all 5 retained counterparts (issue
#135): `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`, `Status`,
`PasswordInput`, `PageHeader` in `kit/consumer.tsx` plus `InputGroup`
`orientation: "inline"` form mode in `kit/ai.tsx`.** They are not migrated in
the pin bump — the separate migration PR consumes them. The column “v1.8.0
coverage” below is the historical planning snapshot; see §9.5, §9.9.2 and the
briefing.

| Priority | Item (Keel / sg) | Proposed issue/PR title | Minimal contract | Acceptance / evidence | v1.8.0 coverage |
|---|---|---|---|---|---|---|
| P0 | S2 NativeShell: collapse write-through | `feat(NativeShell): add onCollapsedChange and controlled collapsed` | `collapsed?: boolean`, `onCollapsedChange?: (collapsed: boolean) => void`; controlled/uncontrolled parity with `defaultCollapsed`; mount hydration must not fire a spurious change; keep existing behavior when props absent. | Test toggling persists via callback, controlled prop updates sidebar, initial restore no callback; S2-C can replace its residual. Keel usage: `web/App.tsx`/`nav-state.ts` (S2 plan §8 item 1). | 待确认，不假设 |
| P0 | S2 NativeShell: TUI built-in controls | `feat(NativeShell): terminal-accessible/replaceable/hide built-in collapse & appearance controls` | On terminal, built-in collapse/appearance controls expose readable labels/roles and are focusable/pressable via tests; allow labels override, replaceable slots (or `hideBuiltInControls`/explicit terminal variant) without breaking desktop. | TUI test can address controls by label/role and activate; default labels localized; desktop/web visual unchanged. Keel usage: TUI shell tests (S2 plan §8 item 6). | 待确认，不假设 |
| P1 | `item` family (retained) | `feat(kit): add shadcn Item family` | `ItemGroup/Item/ItemMedia/ItemContent/ItemTitle/ItemDescription/ItemActions/ItemHeader/ItemFooter/ItemSeparator`; layout-only, variants default/outline/muted, sizes default/sm, roles/list semantics, `IconName` media, no selection/press state. | sg tests for roles/TUI text/gallery coverage; Keel `p1-batch2` Item tests migrate by tag. Usage: `web/src/ui/kit/components/item.tsx` and product rows. | 待确认，不假设 |
| P1 | `listbox` family (retained) | `feat(kit): add Listbox family` | `Listbox/ListboxItem/ListboxItemIndicator/ListboxGroup/ListboxGroupLabel/ListboxSeparator`; controlled/uncontrolled single/multiple, readOnly/disabled, orientation, activation, typeahead, Shift range, Cmd/Ctrl+A, roles/selected/indicator. | Keyboard + TUI tests for all interactions; Keel listbox usage/tests by tag. | 待确认，不假设 |
| P1 | `status` (retained) | `feat(kit): add Status dot+label mark` | `Status({label, tone?: neutral\|primary\|success\|warning\|destructive\|info, accessibilityLabel?, testID?})`; role status, dot+word tint, no label empty a11y behavior, TUI text row. | Contrast + TUI tests; Keel `StatusFact`/status usages migrate by tag. | 待确认，不假设 |
| P1 | `input-group` form parity (retained; evaluate in B2) | `feat(kit): add form InputGroup parity (field frame/addons/buttons)` | Single-line form frame (size sm/md/touch, invalid/disabled, focus-within), `InputGroupInput/Textarea` with controlled/uncontrolled, addons inline/block, text, button sizes/icons; separate from or a form mode of AI InputGroup with no breaking composer change. | Tests for focus/invalid/disabled/addons/keyboard/TUI; Keel form call sites migrate by tag. Do not break AI InputGroup consumers. | 待确认，不假设 |
| P1 | `password-input` (retained; after InputGroup) | `feat(kit): add PasswordInput masked field with reveal toggle` | Builds on masked Input/form frame; controlled/uncontrolled visibility, `onVisibleChange`, `autoComplete` default current-password, invalid/disabled, accessible toggle label show/hide, optional custom trailing child. | Typing/masking/focus/toggle AT tests + TUI label; Keel login/credential call sites migrate by tag. | 待确认，不假设 |
| P2 | `nav-stack` (left the retained list with the `sg-v1.10.1` pin; `NavStack`/`NavPage`/`createNavStack` exported, `PageHeader` still absent) | `feat(kit): add NavStack/NavPage/PageHeader wrapper` (PageHeader part still open; NavStack/NavPage now upstream) | `NavStack` state/initialRoutes/onChange/render pages; `NavPage` title/headerRight/header/backLabel/onBackPress/popOnBack; `PageHeader` desktop/web header; native/TUI back semantics. | Push/pop/back/header tests on native/TUI; Keel nav-stack usage/tests migrate by tag; with `sg-v2.1.0` pinned, migrate NavStack/NavPage to sg, PageHeader wrapper/residual. | NavStack/NavPage: sg-v1.10.1/v1.11.1/v2.1.0 (pinned); PageHeader: 待确认，不假设 |
| P2 | S2 NativeShell: draft bottom bar (optional) | `feat(NativeShell): allow hiding the mobile bottom bar per route` | A prop/slot to keep mobile mode/drawer while suppressing the bottom bar (or a documented `mobileNav` shape) so draft pages do not show it; no regression to 3+More. | Test at 390 with hidden bar + drawer intact; Keel draft route uses it after tag. | 待确认，不假设 |

**Why these are upstream vs Keel:** the 5 retained items (after the
`sg-v1.10.1` pin (now `sg-v2.1.0`), `nav-stack` moved to upstream exports) are generic,
reusable component/interface contracts with no Keel domain data; keeping them
long-term in Keel would recreate a second UI library.
`input-group`/`password-input`/`item`/`listbox`/`status` have substantial design
contracts and tests, so propose them as kit additions; `nav-stack` is a thinner
wrapper over `nsh/base` so it is P2 and its `NavStack`/`NavPage` half is pinned
in `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`. `toolbar` is not in this proposal table because upstream
already published it (`sg-v1.8.0` onward, pinned in `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`); Keel only
consumes it and may propose a folding/overflow extension if needed. S2 NativeShell gaps are P0
because S2 already has recorded residuals. If upstream declines an item after
evaluation, the fallback is an explicit Keel business-composite retention
decision by Owner, not a silent fork.

### 9.2 Scheduling and process (after Owner confirmation only)

1. Owner confirms which items to prioritize and where to communicate
   (GitHub issues/PRs vs `#NSH-Solid-Glass` session).
2. A subagent opens the issues/PRs using the titles above (one issue per
   item; PRs only where a small, well-scoped implementation is ready) and
   includes the minimal contract, Keel usage/file references, tests and
   acceptance. For P0, attach the S2 residual context from
   `keel-s2-sg-shell`.
3. For each item, the upstream PR must pass sg checks/tests and add TUI/web
   evidence on the sg side; no Keel-specific styling or domain logic is sent
   upstream.
4. After an upstream **version/tag** ships, a Keel follow-up task (outside
   this planning change) bumps the pin in a separate dependency PR and then
   migrates/replaces the retained component or clears the S2 residual. Never
   pin an unreleased commit; never hard-build a parallel local replacement
   while waiting.
5. Keel-side task wording for waiting items: “等上游版本/标签后再接，不 pin 未发布
   commit” — recorded in `tasks.md` for each retained/S2 item.

### 9.3 Ready-to-send `#NSH-Solid-Glass` session briefing (historical planning snapshot — superseded)

> **Historical:** this was the planning-time briefing (when PR #81 was OPEN and
> `sg-v1.7.2` was latest). **Use the current briefing in
> `s3-b0-retained-upstream-register.md` §3**, which reflects `sg-v2.2.0`
> pinned, `nav-stack` moved after the `sg-v1.10.1` bump and the 5 remaining
> retained items.

> 我们是 Keel（jixoai/keel），S1 已完成 Button/IconButton/Badge 原样消费，
> S2 已确认 NativeShell/AppShell 路线，S2-A 在做 shell。现在准备 S3 组件迁移，
> 想和上游确认这几类通用组件的去向（Keel 暂不自行造新实现，先等你反馈/版本）：
>
> 1) NativeShell：希望补 `onCollapsedChange`/controlled collapsed（P0，解
>    S2 折叠持久化）；以及终端可读/可替换/隐藏 collapse-appearance 内置控件
>    （P0，解 TUI icon-only 缺口）。
> 2) 通用组件：`Item` 家族、`Listbox` 键盘选择、`Status`（dot+label）、表单
>    `InputGroup`（单行字段 + addon/button + `defaultValue`/`invalid`/`size`，
>    注意现有 AI InputGroup 语义不同，请不要破坏 composer 消费者）、
>    `PasswordInput`（masked + reveal），以及较低优先的 `NavStack`/
>    `NavPage`/`PageHeader`。`Toolbar` 已看到 PR #81 在做，我们不再另提
>    重复草案；只确认发布版是否覆盖 priority/fold/overflow 语义即可。
> 3) 每个项的 Keel 真实用法、最小契约、测试与验收已在 Keel 的
>    `openspec/changes/keel-sg-component-migration/design.md` §9 列出；
>    需要的话我们可以按项开 issue 或 PR，也可以按你们节奏排期。
> 4) 已看到 **`sg-v1.7.2`**（PR #82, merged; tag `sg-v1.7.2`, annotated object `77eeaa8`, commit `90f4233`）的 NativeShell/
>    AppShell 左导航滚动、brand/search overlay header、sidebarBlur ramp 变化，
>    也包含 v1.7.1 的 #79/#78/#76 修复。我们会在 S2-A 之后 bump **v1.7.2**
>    并做 post-bump NativeShell/AppShell 视觉复核。也看到 **PR #81**
>    （`sg-v1.8.0` Batch 1, OPEN, still re-review, head `adf750cf`, now based on v1.7.2）：
>    Toolbar family、DataTable/Tree/Scrollbar、Drawer（Sheet composition）等。
>    想确认：预计哪个 tag 发布？是否会 rebase 到 v1.7.2？
>    DataTable/Scrollbar 与现有 Table/ScrollArea 的关系（替代/补充），以及
>    Drawer 与 Sheet 的推荐分工？在 tag 前 Keel 不会 pin 未发布 commit，也不
>    会重复造本地实现；Toolbar 我们会标 wait/consume。
> 5) 其余 6 个缺项（Item/Listbox/Status/InputGroup/PasswordInput/NavStack）
>    是否在 v1.8.0 Batch 1 或后续计划里？无实据我们只列为待确认，不假设覆盖。
> 6) Keel 侧原则：等上游版本/标签后再接，不 pin 未发布 commit；不过度在
>    Keel 本地重画样式。32 个 sg 已有组件只做消费迁移，不麻烦上游开 PR。

### 9.4 `sg-v1.7.2` bump (includes `sg-v1.7.1`) — historical planning record; executed as `sg-v1.8.1`, then `sg-v1.10.1`

**Status: superseded by the pinned post-S2-A bump `sg-v1.8.1`** (branch
`chore/sg-v1.8.1`, annotated tag `5ff83383…` → commit
`312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; then pinned `sg-v1.10.0`
`5b017d8d…` and its patch `sg-v1.10.1` `825d6e92…`, see §9.7). That release contains everything
listed below **plus** `sg-v1.8.0` Batch 1 (PR #81 merged, tag `3d9a8ee0`:
`Toolbar`/`ToolbarGroup`/`ToolbarSeparator`/`MenuBar`/`MenuButton`/`Submenu`,
`DataTable`/`Tree`/`Scrollbar`, `Drawer`, date/time/color/emoji/carousel/
layout helpers). The bump updated NOTICE/smoke `SG_VERSION=1.8.1` + family
assertions, ran gates/theme equivalence, and captured post-bump NativeShell
evidence in `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`.
**Executed pin bump (`feat/sg-v1.10.0-bump`, separate PR): pinned `sg-v1.10.0`
(`c22f7d11…` → `5b017d8d…`) and retargeted to its patch `sg-v1.10.1`
(`a2c4f8e8…` → `825d6e92…`, published 2026-12-20T20:32:55Z; additive: `Editor`/
`RichEditor`/`TextView`, `SplitView`/`DockArea`/`NavStack`/`NavPage`/
`createNavStack`/`TitleBar`, Accordion parts, `Menu`, Input/Textarea host-prop
fixes, `DataTable` sort opacity fix, `sg-v1.9.0` Windows 11 Mica NativeShell
path, plus v1.10.1 contrast/platform follow-ups). Its inventory/acceptance
lives in §9.7 and
`s3-b0-retained-upstream-register.md`.
The table is kept as the planning acceptance record:

`sg-v1.7.2` (PR #82, merged; tag `sg-v1.7.2`, annotated object `77eeaa8`, peeled commit `90f4233`) was the latest published pin at planning time and
**not** pinned by this change. After S2-A (#547) merged, the separate
dependency-bump PR pinned **`sg-v1.8.1`** (which includes v1.7.2 + v1.7.1 +
v1.8.0) and verified its changes plus the included fixes as acceptance items
(this also feeds S3):

| Upstream change | Benefit for Keel / S3 | Bump acceptance |
|---|---|---|
| v1.7.2 NativeShell/AppShell left-nav scroll + brand/search overlay header + sidebarBlur top ramp | Shell nav scroll reaches panel top, brand/search overlays content, progressive blur anchors correctly; **changes the NativeShell/AppShell visual baseline** | Post-bump packaged capture at 390/768/1024/1440 × light/dark: nav scroll top = panel top, first row clears header at offset 0, scrolled rows pass under header, top ramp = panel top, bottom ramp above footer, drawer/collapsed/mobile/safe-area preserved; PR #82 also changed UnifiedShell layout; S2 does not select UnifiedShell, so it is outside the S2 baseline |
| #79 reactive Badge/Dot/Button appearance props | Theme/appearance switches re-render those props without remount; S1/S2 visual baseline stays stable | Light/dark + runtime appearance toggle capture for Badge/Button/Dot; no stale prop snapshot; existing S1 contrast checks stay >=4.5 |
| #78 Badge `info` tone | Keel can map/consume `info` directly in S1 adapters/gallery | Badge `info` tone renders/contrast in light/dark; no Keel tone override |
| #78 NativeShell `collapseSidebar` label | TUI/a11y control label available; narrows S2's built-in-control gap | NativeShell sidebar collapse control has localized label in TUI/a11y tests; record what remains of the two P0 gaps |
| #78 Tabs/CardTitle/CardDescription `testID`s | Reduces S3 selector gaps for B1 Card and B3 Tabs (can keep testIDs instead of wrapper/selector migration) | CardTitle/CardDescription/Tabs testIDs resolve in web/TUI tests after bump; S3 batches may rely on them once pinned |
| #76 monitor / arrow-up-right / log-out icons | More sg `IconName`s for product/gallery without Keel glyph fallback | `kit-icon-lint`/icon alias tests pass; product uses direct sg names; no fallback |

Bump PR also updates `NOTICE`/smoke `SG_VERSION`, re-runs web/kit gates and
theme-stock-equivalence; the executed bump pins the released commit
**`312ad02`** (tag `sg-v1.8.1`, annotated object `5ff83383…`; never an
untagged main/branch). **Sequencing (executed):** after S2-A (`f41775ca`),
bump `sg-v1.8.1` → post-bump NativeShell/AppShell visual baseline review
(`evidence/2026-12-20-sg-v1.8.1/`) → only then B0 captures shell-based
evidence. This planning PR does not touch the pin.

### 9.5 `sg-v1.8.0` Batch 1 / PR #81 — waiting policy (verified facts only)

**Status: released and included in the pinned `sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`.** PR #81 merged
and was tagged `sg-v1.8.0` (`3d9a8ee0`); the pinned `sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` includes it.
The Toolbar/DataTable/Scrollbar/Drawer families are consumable now (no
duplicate local family, no untagged pin). The waiting-policy facts below are
the historical planning record (written while PR #81 was open); per-batch
checks still apply to any *newer* active upstream family. **Pinned and latest
released upstream is `sg-v2.2.0`** (additive minor on `sg-v2.1.1`, which was
previously `sg-v2.1.0`/`sg-v1.11.1`; see `s3-b0-retained-upstream-register.md`
and §9.9.2).

- **[Historical planning snapshot — PR #81 was OPEN at that time]**
  Upstream **PR #81** is OPEN and still in re-review (`createdAt
  2026-12-20T05:08Z`, head `feat/sg-kit-batch1` at `adf750cf`, now based on
  commit `90f4233`; the latest published pin is `sg-v1.7.2`, and PR #81 is not
  assumed tagged). Its body/files add:
  `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/
  `Submenu` (`src/sg/kit/toolbar.tsx`); `DataTable`/`Tree`/`Scrollbar`
  (`src/sg/kit/data.tsx`/`layout-parts.tsx`); `Drawer` as a Sheet composition;
  plus date/time/color/emoji/carousel/layout families. There is **no
  `sg-v1.8.0` tag yet**; version bump to 1.8.0 exists only in the PR branch.
  Do not assume which of the other 6 retained items or the 32 components it
  covers beyond the named exports.
- **Per-batch gate (B0 established the check + register;
  `s3-b0-retained-upstream-register.md` §4):** before starting or merging any
  B1–B4 component, check upstream tags/releases (`git ls-remote`, `gh release
  list`) and ask the `#NSH-Solid-Glass` session whether its family is under
  active upstream work. If so, move that component to the **waiting register**:
  do not migrate it against the pinned surface, do not duplicate upstream work,
  and do not pin an unreleased branch/commit. Its Keel task reads “等上游版本/
  标签后再接，不 pin 未发布 commit”. On pinned `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` none of B1–B4's 32
  is waiting for a tag; `toolbar` is consumable (B4 only migrates its overflow
  dependency).
- For the retained items, the question to upstream is: which of `input-group`
  (form parity), `item`, `listbox`, `password-input`, `status` are
  planned next? **Current status:** `nav-stack`'s `NavStack`/`NavPage`/
  `createNavStack` arrived in `sg-v1.10.0`/`sg-v1.10.1` (PageHeader still absent; unchanged on `sg-v1.11.1`/`sg-v2.1.0`), and the
  pin bump landed, so it left the retained list; the remaining **5** stayed
  drafts through `sg-v2.1.0`/`sg-v2.1.1` and **were shipped in `sg-v2.2.0`
  (issue #135)** — they are now available upstream, still retained/frozen until
  the separate migration PR. `toolbar` is published/consumable,
  not a draft. The §9.1 proposals remained drafts through `sg-v2.1.1`; the 5
  retained counterparts shipped in `sg-v2.2.0` (issue #135) and `PageHeader`
  + `MenuSectionHeading` are available upstream too — adoption is the separate
  migration PR, not this bump.
- **Provisional wait-candidate register (not a coverage claim):** from the
  structural gaps recorded in §3, the components most likely to be affected if
  upstream reworks their families are `empty` (compound→data), `tabs`,
  `breadcrumb`, `collapsible`, `dropdown-menu`, `context-menu` (compound→data),
  `command`, `dialog`, `card` (header/testIDs), `table` (columns/bare vs
  `DataTable`), `input`, `select`, `combobox`, `number-input`, `checkbox`,
  `switch`, `progress`, `skeleton`, `scroll-area` (vs `Scrollbar`), `label`,
  `separator`, `sheet` (vs `Drawer`), and `toolbar` (confirmed). B0 records
  this as a check list, not as proof; only upstream confirmation + a released
  tag moves an item to waiting/consume. No component is skipped merely because
  it appears here, and no component is assumed covered without evidence.
- After a tagged release, a separate dependency-bump PR pins it (with
  NOTICE/SG_VERSION/gates) and the waiting task consumes it; no untagged pin,
  no parallel local implementation while waiting.

### 9.6 PR #81 wait list, intersections and earliest tag (historical table + current resolution)

**Current resolution:** everything below is released and included in the
pinned `sg-v2.2.0` (PR #81 merged as `sg-v1.8.0`; carried through
`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`); see the last paragraph.
The table keeps the planning facts and decisions; the pinned-surface column
texts were written against the then-pinned `sg-v1.8.1`.

| Intersection | PR #81 fact | Keel decision | Earliest integration |
|---|---|---|---|
| `toolbar` (retained → wait/consume) | Adds `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/`Submenu` in `src/sg/kit/toolbar.tsx` | **Published/consumable (pinned since `sg-v1.8.1`, also in `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`)** (wait/consume-later: B4 migrates only the bounded overflow dependency); delete the “add Toolbar family” draft. Only propose priority/folding/overflow extension if the released family lacks Keel's semantics. Do not duplicate. | Available now on pinned `sg-v2.2.0`; a Toolbar-family migration follows the pin. |
| `table` vs `DataTable` | Adds `DataTable` (virtualized rows/columns, sort/selection/resize) + `Tree` in `src/sg/kit/data.tsx` | B3.6 evaluates the released `DataTable` (available on pinned `sg-v2.2.0`) before choosing `Table` + columns/bare migration; may wait if DataTable is the intended future family. | B3 checks before starting the Table spike. |
| `scroll-area` vs `Scrollbar` | Adds standalone `Scrollbar` over native Scroll/list ref in `src/sg/kit/layout-parts.tsx` | B3.3 checks whether `Scrollbar` (available on pinned `sg-v2.2.0`) supersedes/augments vertical `ScrollArea`; do not lock into the old API first. | B3.3 pre-check. |
| `sheet` vs `Drawer` | Adds `Drawer` as a right-edge default composition of the existing `Sheet` | B4.3 keeps `Sheet` migration; do not rewrite it as Drawer or duplicate Drawer. Reuse Drawer only if the pinned `sg-v2.2.0` API replaces a Keel use case. | B4.3 pre-check. |
| remaining retained | Not mentioned in PR #81 body/files for `item`, `listbox`, `status`, `input-group`, `password-input`, `nav-stack`; **`nav-stack` `NavStack`/`NavPage`/`createNavStack` shipped in `sg-v1.10.0`/`sg-v1.10.1`; `PageHeader` was absent on `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1` and is now available on `sg-v2.2.0` (`kit/consumer.tsx`, local consumption migration pending)**; the other 5 shipped later in **`sg-v2.2.0` (issue #135, `kit/consumer.tsx` + InputGroup inline orientation)** — available upstream, kept retained/frozen until the separate migration PR | Keep as §9.1 drafts for the 5; `nav-stack` is a migration candidate with `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` pinned (not migrated by B1–B4); ask `#NSH-Solid-Glass`; do not assume coverage. | Only after confirmed + tagged (`sg-v2.2.0` for the consumer components and `PageHeader`). |

**Earliest tag policy (resolved):** at planning time PR #81 was open and no
`sg-v1.8.0` tag existed; **post-planning it merged and was tagged `sg-v1.8.0`
(`3d9a8ee0`), `sg-v1.8.1` (`312ad02`), `sg-v1.10.0` (`5b017d8d…`), `sg-v1.10.1` (`825d6e92…`), `sg-v1.11.1` (`fa024ff6…`), `sg-v2.1.0` (`a5e55c8d…`), `sg-v2.1.1` (`44deada9…`) and `sg-v2.2.0` (`731782b0…`) are
pinned** by the separate dependency-bump PRs (NOTICE/SG_VERSION/gates). Keel
never pinned `feat/sg-kit-batch1` or any untagged commit; waiting items are
re-evaluated against the tagged surface, not a draft branch. Any future
upstream family still waits for its own tag.

### 9.7 `sg-v1.10.1` pin bump — compatibility/visual-risk inventory (executed by `feat/sg-v1.10.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`312ad02599cc486fdbc4d2ead32b1a26c0c2de0b` (`sg-v1.8.1`, annotated tag
`5ff83383…`) → **`825d6e928934f9496af0bc0b786034c8a40939cf`** (`sg-v1.10.1`,
annotated tag `a2c4f8e80418768fa76cd0f2387fb857e20a3c8e`). Release published
2026-12-20T20:32:55Z with 3 assets (`nsh-solid-glass-web.zip`,
`nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`). `sg-v1.10.1` is a patch
on `sg-v1.10.0` (`c22f7d11…` → `5b017d8d…`, published 2026-12-20T16:26:42Z);
`git ls-remote --tags` confirms `sg-v1.10.1` is the latest tag; `sg-v1.9.0`
(`fb2e2dad…` → `f5f47d0c…`) is tag-only (no GitHub release) and is included.
No unreleased branch commit is pinned.

**Verified unchanged across `sg-v1.8.1` → `sg-v1.10.1`:**

- **Theme:** `git diff sg-v1.8.1 sg-v1.10.1 -- theme` is empty;
  `theme/solid-glass.json` sha256 `3b0eb72b13fe12c088d91a27d76f70f923c9637f4a550af3f3d0e5daee240de0`
  at both tags; `theme-stock-equivalence` passes.
- **Runtime pins:** `nsh.json` changes only `version` (`1.8.1` → `1.10.1`);
  `INTEGRATION.md`/`README` state nsh **0.10.1 (`b799cb0`)** unchanged.
  `web/nsh.lock` unchanged (nsh-extra 0.10.1).
- **No breaking or renamed public API:** `src/sg/index.ts` removes no export
  and adds Batch 2 exports only (v1.10.0); v1.10.1 adds optional props
  (`AppShell` `defaultCollapsed`/`onCollapsedChange`) and class/style/contrast
  fixes only. Existing-module source changes across v1.8.1 → v1.10.1:
  `kit/base.tsx` (Input/Textarea host-prop forwarding + type narrowing;
  `Link` hover/active opacity), `kit/data.tsx` (DataTable sort-indicator class
  swap, selection outline `focus-line`, `moveIndicator`/Tree focus-visible
  contrast), `kit/editors.tsx` + `kit/date.tsx` + `kit/layout.tsx` + `controls.tsx`
  (contrast-only class/token swaps), `layout.tsx`/`native-shell.tsx` (v1.10.1
  `defaultCollapsed`/`onCollapsedChange`, ramp mode, safe-area drawers, demo
  readout), `overlays.tsx` adds `Menu`, `navigation.tsx` extracts the accordion
  trigger recipe and adds Accordion parts. `check-kit-coverage.mjs` allowlists
  `createNavStack`/`floatingWindowChrome`; upstream reports 257 components /
  32 modules / 122 Preview entries / 333 tests / 46 files (v1.10.0: 326/45).

**Additive (new exports, v1.10.0):** editors `Editor`, `RichEditor`, `TextView`
(`kit/editors.tsx`); layout/nav `SplitView`, `DockArea`, `NavStack`,
`NavPage`, `createNavStack`, `TitleBar` (+ `nativeGlass`) (`kit/layout.tsx`);
Accordion parts `AccordionHeader`, `AccordionItem`, `AccordionTrigger`,
`AccordionPanel`; `Menu` (`kit/overlays.tsx`); `floatingWindowChrome()`
(`materials.ts`) and `NativeShell` prop `windowBackdrop?: "blur" | "window"`.
**v1.10.1 additive prop:** `AppShell` `defaultCollapsed?: boolean` and
`onCollapsedChange?: (collapsed: boolean) => void` (pinned rail toggle only;
`NativeShell` still has no `onCollapsedChange`).

**Visual-impacting changes (v1.10.1):**

- **Contrast follow-ups (#69, PR #97):** `Link` hover/active opacity 0.94/0.92
  (was 0.72/0.55); selected/checked class accents use the shared
  `selected:bg-glass-state selected:text-foreground` pane (Collections
  Pagination/Tree, Kit Calendar/DatePicker cells, Forms calendar), focus edges
  use `focus-line` (Kit calendar focus border, DataTable selection outline,
  Tree/DockArea focus-visible, OTP cell ring); `RichEditor` task checkbox and
  `TextView` checked task marker use `primary` + `primary-foreground`;
  `DataTable` `moveIndicator` and `Editor` drop/resize marks use
  `toneInk("brand")`. **Keel product path:** none of these sg components is
  rendered by Keel's product screens today (`Link` has 0 product call sites —
  gallery only; `Tabs`/`DataTable`/`Calendar`/`Editor`/`TextView`/`RichEditor`
  are not mounted in product screens; `Accordion` is a direct re-export but
  its trigger recipe is unchanged by v1.10.1). The captured app shell is
  unaffected.
- **Platform/layout follow-ups (#14, #75, PR #96):** `AppShell` optional
  `defaultCollapsed`/`onCollapsedChange` (Keel uses neither; `App.tsx` passes
  `defaultCollapsed` to `NativeShell`, whose prop is unchanged); **Layout demo**
  narrow threshold `LAYOUT_NARROW_BREAKPOINT = 840` — this is the sg demo
  `src/pages/Layout.tsx` page only, not a public shell breakpoint
  (`NativeShell` keeps 760 drawer/compact; `AppShell` keeps
  `RAIL_COMPACT_BREAKPOINT` 960 / `RAIL_DRAWER_BREAKPOINT` 600). **Keel's own
  767px singleColumn rule** (`WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX = 767`,
  `tokens.mobileMaxWidth = 767`, `forceMobile` at ≤767, `PHONE_MAX_WIDTH = 768`
  in toolbar, `compact` `< 768` in command) is unchanged and untouched; the
  app-shell 768 capture in the visual smoke exercises it. AppShell drawer and
  NativeShell drawer/More sheet widen/pad by `insets().left/right` (0 on
  desktop/web; native landscape notch only); `sidebarBlurMode` now also drives
  the AppShell dock ramp and NativeShell phone ramp (`native-mobile-ramp`),
  default still `nativeMode()` (web `blur`, Linux `fallback`), and Keel passes
  no `sidebarBlurMode`. Android facts updated to Android 8+ / blur API 31;
  INTEGRATION.md states the NSH-only boundary.
- **v1.10.0 visual-impacting changes (still present):** v1.9.0 Windows 11 Mica
  NativeShell path (`floatingCanvas` + `nativeGlass` true +
  `windowBackdrop="window"` on windows only; Keel passes `nativeGlass={false}`
  and no `floatingCanvas`/`windowBackdrop`, so not reached); Input/Textarea
  type tightening (`InputProps` omits `multiline`/`onContentSizeChange`;
  `TextareaProps` omits `onSubmit`; remaining host props via `split()`; caller
  `accessibilityState` merges under `invalid: true`; `class`/`classList` on the
  frame) — compiles against Keel's B0 harnesses, host-prop forwarding fix
  exercised upstream in sg `base.test.tsx`, not by Keel fixtures; DataTable
  sort chevron opacity; Accordion shared trigger recipe (no visual delta).
- **No API renames in the pinned public surface.**

**S3 effect:** `NavStack`/`NavPage`/`createNavStack` are upstream-exported
(no `PageHeader`), so **5 retained** (`input-group`, `item`, `listbox`,
`password-input`, `status`); `nav-stack` left `scripts/kit-disposition.mjs`
`RETAINED` (now `migrating`, not migrated by this bump or B1–B4). No product
component is migrated in the bump PR.

**Visual smoke:** before/after packaged web builds on the same fixtures
(`origin/main` `59b290fd` on `sg-v1.8.1` vs the bump head on `sg-v1.10.1`) at
390/768/1024/1440 × light/dark, script-generated report under
`openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.10.1/`.
Parity is asserted per viewport/theme pair (8 assertions; both images present
and byte-identical; a mismatch fails the run). Windows Mica and native
macOS/Windows hosts remain unverified (documented residual).

### 9.8 `sg-v1.11.1` pin bump — compatibility/visual-risk inventory (historical; executed by `feat/sg-v1.11.0-bump`; retargeted from `sg-v1.11.0`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`825d6e928934f9496af0bc0b786034c8a40939cf` (`sg-v1.10.1`, annotated tag
`a2c4f8e8…`) → **`fa024ff69518d48e874895f877ec5c42d827245e`** (`sg-v1.11.1`,
annotated tag `f204efcb2dd65f9705570d3525b16a93c3ffa257`; patch on
`sg-v1.11.0` `a12dd900…`, annotated tag `c6fd2ed5…`, which was this branch's
first target and was never merged). GitHub release published
2026-12-21T05:30:39Z with 3 assets (`nsh-solid-glass-web.zip`,
`nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`). `git ls-remote --tags`
confirms `sg-v1.11.1` is the latest tag; no unreleased branch commit is pinned.
Upstream issue #100 (Keel palette request) is closed as accepted and shipped
in `sg-v1.11.0`.

**Verified unchanged across `sg-v1.10.1` → `sg-v1.11.1`:**

- **Theme:** `git diff sg-v1.10.1 sg-v1.11.1 -- theme` is empty;
  `theme/solid-glass.json` sha256 `3b0eb72b13fe12c088d91a27d76f70f923c9637f4a550af3f3d0e5daee240de0`
  at both tags; `theme-stock-equivalence` passes; `web/theme.solid-glass.json`
  unchanged.
- **Runtime pins:** `nsh.json` changes only `version` (`1.10.1` → `1.11.1`);
  `INTEGRATION.md`/`README` state nsh **0.10.1 (`b799cb0`)** unchanged.
  `web/nsh.lock` unchanged (nsh-extra 0.10.1); `web/nsh.json` (Keel v0.29.0)
  unchanged.
- **No breaking or renamed public API:** `git diff --name-status
  sg-v1.10.1..sg-v1.11.1` (66 files) has no `D` rows; `src/sg/index.ts` is
  unchanged and `git diff sg-v1.11.0..sg-v1.11.1 -- src/sg` touches only
  `src/sg/version.ts` (`SG_VERSION` `1.11.0` → `1.11.1`). `page-transition.tsx`
  and `kit/overlays.tsx` are identical v1.11.0 → v1.11.1 (barrel
  `export * from "./page-transition"` forwards the new helpers;
  `export * from "./kit/overlays"` forwards the widened `CommandProps`).
  Upstream reports 345 tests / 48 files (v1.11.0: 341/47; v1.10.1: 333/46);
  257 components / 32 modules / 122 Preview entries.

**Additive public surface (v1.11.0, carried unchanged in v1.11.1):**

- **`page-transition` exports:** `cloneTop(scrollY: number): number` (0 for 0,
  negative offset for a positive scroll offset, 0 for negatives/NaN) and
  `settleSelection(id, last, direction): { last, direction, changed }`
  (pure reduced-motion settle rule); `PageStackProps.scrollY?: number`
  (optional outer-scroll offset latched once at navigation start via
  `untracked()`; changes after navigation start are ignored). All three
  shells (`AppShell`, `NativeShell`, `UnifiedShell`) feed their outer content
  `Scroll` offset to `PageStack`.
- **`CommandProps` (sg `kit/overlays.tsx`):** optional `onCancel?: () =>
  void` (Escape with an empty query; a non-empty query clears first and the
  next Escape cancels), `autoFocus?: boolean` (default `false`), `loading?:
  boolean` (default `false`; hides the empty state), `searchPrefix?:
  JSX.Element`, `searchSuffix?: JSX.Element` (replace the default search icon
  / `esc` hint pill; defaults unchanged).
- **Preview/kit demo only:** `Command` Preview entry gains a `dialog`
  variant (`Dialog` wrapping `Command`, closes on `onCancel`); Preview copy,
  Forms/Overlays/AI specimen localization, demo-only `Forms`/`Kit`/`Overview`
  polish (`heroCompact` 990pt, `overview-hero-rig` pill, `alignItems:
  "stretch"`, `toneInk("brand")` spinner), and `native-more-grabber` testID
  on the NativeShell More-sheet grabber. None of `src/pages/**`,
  `src/preview/**` or the `dialog` variant is imported by the public barrel
  (`src/sg/index.ts`); Keel does not render sg pages/preview.

**Visual-impacting changes (v1.11.1):**

- **`PageStack` outgoing-clone scroll anchor:** in classic scroll mode the
  outgoing clone's `top` becomes `cloneTop(scrollY)` (the leaving page's outer
  scroll offset) instead of `top: 0`, so the leaving page stays visually
  anchored while the shell resets its outer `Scroll` to the top; fill mode
  keeps the clone at the page top (shells pass no `scrollY` in fill mode).
  The reduced-motion branch now uses `settleSelection()`. `PageStack` renders
  the same components; the clone is a fresh `renderPage(previous)` instance
  (fresh state, mount effects re-run once for the ~280 ms exit).
- **`Command` defaults:** unchanged when the new optional props are omitted
  (`autoFocus={false}`, `loading={false}`, a no-op `onCancel` wrapper, the
  same search icon and `esc` pill; `searchPrefix`/`searchSuffix` replace only
  when passed). `Command` surface styles are byte-identical.
- **Demo/Preview changes are Preview-only:** Overview/Kit/Forms/Overlays/preview
  specimen copy and the Node script `check-i18n.mjs` are upstream demo/gate
  code, not exported through `src/sg/index.ts`.
- **v1.11.1 patch (visual):** demo-only — Showcase Store/Downloads and
  Overlays toast dismiss replace hand-drawn `View role="button"` icon actions
  with kit `IconButton` (same labels/handlers, 20–30pt sizes); demo gate
  `check-i18n.mjs` edge hardening; docs/README/AGENTS/INTEGRATION pins; no
  `src/sg/**` change except `version.ts`. Not imported by Keel's app.
- **No API renames in the pinned public surface.**

**Keel impact:** Keel's `NativeShell` wraps every product route with
`contentMode="fill"` (`web/App.tsx`), so `NativeShell` renders
`<PageStack fill>` and passes no `scrollY`; the clone-anchor change is not
reached on Keel's product shell path (`AppShell`/`UnifiedShell` are not used by
Keel). `web/src/ui/kit/components/command.tsx` adapts the pinned sg `Command`
and forwards `onCancel`/`autoFocus`/`loading`/`searchSuffix`, which
`command-palette` consumes (Escape with an empty query closes, the field is
focused on open, the busy list and catalog spinner show). No product component
is migrated in the pin-bump PRs; the B4 overlay PR carries the consumption.

**S3 effect:** `sg-v1.11.1` adds no export for any retained item; **5 retained**
remain (`input-group`, `item`, `listbox`, `password-input`, `status`),
`toolbar` stays published/consumable, `nav-stack` stays a migration candidate.
`scripts/kit-disposition.mjs` `RETAINED`/`WAITING` text is updated to
`sg-v1.11.1`; the disposition partition is unchanged.

**Visual smoke:** before/after packaged web builds on the same fixtures
(`origin/main` `11877e72` on `sg-v1.10.1` vs the bump head on `sg-v1.11.1`) at
390/768/1024/1440 × light/dark, script-generated report under
`openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`.
The captured path is `NativeShell contentMode="fill"` (no `scrollY` passed and
no sg `Command` rendered), theme/runtime unchanged and no product source
changed, so the before/after parity assertions are expected to hold
byte-identically; the report also scans the packaged bundles for the
`native-more-grabber` string marker (new in `sg-v1.11.0`, still present on
`sg-v1.11.1`; present in the after bundle, absent in the before `sg-v1.10.1`
bundle) and the v1.10.1 markers
(`native-mobile-ramp`, `windowBackdrop`, `40%, transparent`) present in both.
Minifier-renamed identifiers (`cloneTop`, `settleSelection`) are not string
markers; they are verified by the solid-glass smoke test (exports + behaviour)
and the new `Command` props upstream (`src/sg/kit/command.test.tsx` + barrel
typing, not smoke-tested). Windows Mica and native macOS/Windows hosts remain
unverified (documented residual).

### 9.9 `sg-v2.1.0` pin bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.1.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`fa024ff69518d48e874895f877ec5c42d827245e` (`sg-v1.11.1`, annotated tag
`f204efcb…`) → **`a5e55c8de29d9b78e6f7f03eb5c353fa698156ce`** (`sg-v2.1.0`,
annotated tag object `0bf89120460c623131703974059213f8b465a3c7`, tagger date
2026-12-22T08:22:44Z; commit `a5e55c8d`, 2026-12-22T16:22:23+08:00). GitHub
release `sg-v2.1.0` published 2026-12-22T08:23:53Z with 3 assets
(`nsh-solid-glass-web.zip`, `nsh-solid-glass-macos-arm64.zip`,
`SHA256SUMS.txt`). `git ls-remote --tags` confirms `sg-v2.1.0` is the latest
tag and upstream `main` is the same commit; no unreleased branch commit is
pinned. `sg-v2.1.0` is an **additive release on top of the breaking
`sg-v2.0.0`** shell unification (annotated tag `377e407b…` → commit
`20c26768…`) plus the edge-ramp/scroll-gutter fixes.

**Upstream delta `sg-v1.11.1..sg-v2.1.0`:** 27 commits, 137 files changed
(+14013/−1452), **no `D` rows**; 55 `src/sg/**` files changed (+7163/−1116);
`src/sg/index.ts` adds HUD exports (`Waveform`/`AudioLevel`/`LiveTranscript`/
`InlineConfirm`/`WAVEFORM_BAR_ALPHA`/`isForbiddenConfirmKey` + types) and
`ShellContentMode`; upstream README counts 260 components / 33 modules / 125
Preview entries (v1.11.1: 257/32/122) and 424 tests / 53 files (v1.11.1:
345/48). Runtime pin unchanged: nsh **0.10.1 (`b799cb0`)**, `web/nsh.lock`
unchanged; `nsh.json` changes only `version` (`1.11.1` → `2.1.0`).

**Theme (changed since v1.11.1):** `git diff sg-v1.11.1..sg-v2.1.0 -- theme`
adds 10 lines — `signal`, `signal-soft`, `signal-line`, `hud-fill`,
`hud-edge` in `light` and `dark`; `theme/solid-glass.json` sha256
`3b0eb72b…` → `75ee5453…`. The HUD materials/components read these tokens
through the barrel, so Keel refreshed `web/theme.solid-glass.json` to the
stock v2.1.0 `cssVars` (same 4 technical tokens `radius-card`/`radius-pill`/
`font-sans`/`font-mono`; sha256 `9ded4e10…` → `e288bd5b…`); the tokens are
unused by Keel's own kit until a HUD feature consumes them.
`theme-stock-equivalence.test.mjs` passes.

**Breaking change — `sg-v2.0.0` shell unification (shared `shell-core.tsx`):**
- `AppShell.contentMode="fullBleed"` → **`"fill"`**; `NativeShell.contentMode="scroll"`
  → `"padded"` (default; union `"padded" | "fill"`). `AppShell` fill testID
  `sg-shell-fullbleed` → **`sg-shell-fill`**.
- `AppShell.showStatusDock` → `showStatusBar`; `NativeShell.statusBar` (one
  slot) → `statusLeft`/`statusRight` + `showStatusBar`; UnifiedShell gains
  `statusLeft`/`statusRight`/`showStatusBar`, `contentMode`, `sidebarBlur*`,
  `floatingCanvas`, `floatingPanels`, `windowBackdrop`.
- Added across shells: `sidebarSearch` and `toolbarLeading` on `AppShell`;
  `ShellItem.count` in the AppShell rail; `onCollapsedChange` on
  `NativeShell`; `windowBackdrop` on `AppShell`; new type
  `ShellContentMode`.
- Skin-specific slots unchanged (`topBar`/`topBarPlacement` AppShell;
  `toolbarActions`/`toolbarSearch`/`secondaryNav`/`mobileNav`/`mobileNavMax`/
  `forceMobile` NativeShell; `sidebarHeader` NativeShell+UnifiedShell).
- Edge-ramp clipping (#112) and scroll-gutter (#113): `ScrollArea` lays its
  viewport and a `SCROLLBAR_GUTTER` (12 pt) track side by side (`testID`
  wrapper gains `${testID}-viewport`/`-bar`); `Scrollbar` default track fits
  the same gutter; `Table`/`TileGrid`/`AI` content reserve the gutter;
  shell sidebar/drawer padding moved into scroll content so ramps span the
  panel; `Panel` gains an optional `testID`.

**Additive — `sg-v2.1.0` on top of v2.0.0 (per `INTEGRATION.md` migration
notes; no breaking changes):**
- **Windows frameless caption buttons (#126):** all three shells draw
  minimize/maximize-restore/close as `desktop={{ windowControl }}` views when
  a Windows frameless (transparent) window has no system caption room and
  reserve `WINDOW_CAPTION_WIDTH` 138 pt (`WINDOW_CAPTION_BUTTON` 46); helper
  `appWindowControls()` in `window.ts`. `ShellLabels` gains
  `minimizeWindow`/`maximizeWindow`/`restoreWindow`/`closeWindow` (defaults in
  `DEFAULT_SHELL_LABELS`). Framed hidden-title-bar windows (opaque Mica path),
  full screen, macOS, Linux, iOS, Android, web and terminals draw nothing new.
- **HUD primitives (#104–#108, #123):** `Waveform`, `AudioLevel`,
  `LiveTranscript`, `InlineConfirm`, `isForbiddenConfirmKey`,
  `WAVEFORM_BAR_ALPHA`; materials `HUD_BLUR` (30 pt), `HUD_SHADOW_MARGIN`,
  `HUD_SHADOW_EXTENT`, `hudSurface()`, `hudBackdrop()`, `HUD_SHADOW_LAYERS`,
  `shadowLayerReach()`, `hudShadowExtent()`; `hudWindow()` in `window.ts`;
  `MOTION.hud`/`hudMorph`/`hudPanel`/`breath`; theme tokens `signal*`/
  `hud-fill`/`hud-edge`.
- **Overlay children single construction (#111/#114):** `Dialog`/`Sheet`
  children (and lazy `Reasoning`/`TurnStatus` bodies) are built once and stay
  reactive; B4 PR #561's recorded upstream blocker is resolved on this tag and
  closed in the rebased B4 (pinned by `overlay.test.tsx` mount counters and the
  `sandbox-grants.tui.test.tsx` `bot-sheet` read counters: one read per open).
- **Visible disabled states (#118/#120/#124):** normalized controls
  (`GlassCheckbox`/`GlassRadio`/`RadioGroup`/`GlassNumberInput`/`GlassField`/
  `GlassOtpInput`/`GlassSlider`) dim at 55% when disabled; `GlassSwitch` dims
  label/detail/track together (and a label-less switch paints no divider);
  `GlassSwitch` gains optional `accessibilityLabel` (wins over `label`).
  Upstream #118 is fixed on the pinned surface.
- **Combobox parity (#119):** `ComboboxProps` gains controlled
  `query`/`defaultQuery`/`onQueryChange`/`filterable`/`loading`/`open`/
  `onOpenChange`/`autoFocus`, free-text `commitQuery`/`onEnter`, `prefix`/
  `suffix`, `renderItem`/`renderGroup`/`groupStyle`; `SelectItem` gains
  `group`, `Select` forwards it; `SelectGroup` type exported. Upstream #115
  shipped.
- **SmallWindow design (#121):** docs/prototype only; no runtime surface.
- `src/sg/motion.ts` adds `hud`/`hudMorph`/`hudPanel`/`breath`; `ui.tsx`
  `Panel` accepts `testID`; `Button` accepts `ref` for programmatic
  focus/blur; `Alert`/`Empty`/`TableHead`/`TableCell`/`MarkerRowContent` etc.
  use a single `computed()` child construction (same visual output, one
  construction / reactive children).

**Keel compatibility assessment (every shell consumer inspected):**
- `web/App.tsx` `ProductShell` (`NativeShell`): `contentMode="fill"` stays
  valid; `secondaryNav` (settings route), `toolbarLeading`, `headerMeta`,
  `headerActions`, `brand`, `title`, `subtitle`, `labels`, `nativeGlass={false}`,
  `mobileNav`, `mobileNavMax`, `forceMobile`, `defaultCollapsed`,
  `appearanceToggle`, `onAppearanceChange` are all still in `NativeShellProps`
  at sg-v2.1.0. It never passed `statusBar`, so the `statusLeft`/`statusRight`
  rename is a no-op (the slim status row renders only when a slot is set).
  `onCollapsedChange` exists now but is not wired in this bump (the existing
  `defaultCollapsed` restore path is unchanged; write-through is a follow-up).
- `web/kit/KitGallery.tsx` and `web/kit/ComponentsPreview.tsx` (`AppShell`):
  both passed `contentMode="fullBleed"` — **breaking in v2.0.0**; changed to
  `contentMode="fill"`. `componentsPreview`/KitGallery `statusLeft`/`statusRight`
  unchanged; `headerActions`/`appearanceToggle`/`onAppearanceChange` unchanged.
  `web/kit/KitGallery.test.tsx`, `web/kit/ComponentsPreviewShell.test.tsx` and
  `web/kit/gen-registry.mjs` `scrollScript` asserted `sg-shell-fullbleed`;
  updated to `sg-shell-fill` (the fill wrapper's new testID).
- `web/src/screens/app-chrome.tsx` `shellLabels()` and
  `web/kit/KitGallery.tsx` `KIT_SHELL_LABELS` are typed `ShellLabels`; v2.1.0
  requires the four Windows caption keys, so both gained
  `minimizeWindow`/`maximizeWindow`/`restoreWindow`/`closeWindow`, backed by
  new `web/locales/zh-CN.json`/`en.json` keys (`shell.native.*`). (They are
  never drawn on web/macOS; the shape is required by the type and would be
  used on a Windows frameless window.)
- Other shell consumers: `web/src/embed/chat-view.harness.tsx` and
  `web/src/screens/board/harness.tsx` use `NativeShell` `contentMode="fill"`
  (valid, no change); `web/src/ui/solid-glass.smoke.harness.tsx` exercises
  `AppShell`/`NativeShell`/`UnifiedShell` type exports. No Keel code uses
  `PanelTabs`/`PanelStack`/`UnifiedShell` in product screens.
- Form adapters (B2, frozen in this bump): `Select`/`Checkbox`/`Switch`
  adapters consume sg as-is; the v2.1.0 disabled visuals (55% dim, label-less
  switch divider) and `GlassSwitch.accessibilityLabel` arrive through the pin.
  `Checkbox`/`Switch` adapters do not pass `accessibilityLabel` yet — a
  follow-up, not a bump requirement; their existing visible-label a11y
  contract is unchanged. `Select`'s adapter still drops `group` (single
  `filterable` sites went to the frozen Keel `Combobox`); `SelectItem.group`
  is now forwarded by sg `Select` when passed, so no Keel call site changes.
- `web/src/ui/kit/components/scroll-area.tsx` is a direct re-export; the
  v2.0.0 scroll gutter adds a 12 pt trailing track beside the viewport for all
  21 product files (+ the kit harness, 22 total). One product call site
  (`web/src/screens/books/groups.tsx`, LedgerSheet diff) passed a root
  `style={{ flexDirection: "column" }}` — harmless on v1.11.1 (the bar was
  absolutely positioned) but on v2.1.0 it overrides sg ScrollArea's root row
  layout and squashes the `-bar` gutter beneath the viewport. Fixed in fix
  round 1 by dropping the override (the inner content View is already a
  column); pinned by `books.tui.test.tsx` and the browser geometry case
  `web/src/screens/books/groups-ledger.web.test.tsx` (root row: viewport +
  gutter bar beside it, diff inside sg Sheet `group-ledger-sheet-body`; sg
  `Sheet` renders the root `testID` and `${testID}-body` only — the old Keel
  kit `-panel` is gone after B4 migrated `sheet.tsx`, and the browser test was
  updated from `group-ledger-sheet-panel` to `group-ledger-sheet-body`).
  Grep of all
  product sg-component opening tags found no other ScrollArea/Tabs/Segmented
  root layout override; remaining `style` props are caller placement
  (`flex: 1`, `minHeight: 0`, width) only. Recorded as a visual/geometry
  delta (captured in the bump evidence).
- `web/src/ui/kit/components/combobox.tsx` remains frozen on `nsh/base` + its
  `solid-glass-lint-ignore standard-select` opt-out. Upstream #115 is shipped
  on sg-v2.1.0, so `combobox` moved from `WAITING` to `migrating` in
  `scripts/kit-disposition.mjs` (a migration candidate) — **NOT migrated in
  this bump**; a separate B2 follow-up PR owns the adapter/call-site/test
  migration.
- Version refs: `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
  `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.1.0` + v2.1.0-only
  assertions: HUD exports `Waveform`/`InlineConfirm`/`hudSurface`, HUD
  material `HUD_BLUR`, `appWindowControls`/`WINDOW_CAPTION_*` constants,
  `DEFAULT_SHELL_LABELS` caption keys, `GlassSwitch accessibilityLabel`
  behaviour); `scripts/kit-disposition.mjs` pin wording; B3 component headers
  (breadcrumb/collapsible/scroll-area/segmented/tabs), B0 prereq/form-contract
  comments, and the Select adapter header comment updated to `sg-v2.1.0`
  current state (Combobox upstream #115 shipped but Keel Combobox still
  frozen/not migrated; SelectItem.group exists upstream while Keel's Select
  adapter still drops group).

**S3 effect:** `sg-v2.1.0` adds no export for any retained item; **5 retained
unchanged** (`input-group`, `item`, `listbox`, `password-input`, `status`).
`toolbar` stays published/consume-later. `combobox` is now a migration
candidate (`migrating`, not migrated in this bump). Disposition partition
after this pin: consumed=32, migrating=9, retained=5, waiting=1.

**Visual smoke:** before/after packaged web builds on the same fixtures
(`origin/main` `77778952` on `sg-v1.11.1` vs the bump head on `sg-v2.1.0`) at
390/768/1024/1440 × light/dark × zh-CN over the workspace `NativeShell` and
the `/kit` gallery + `/kit` preview `AppShell` surfaces; script-generated
report under
`openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/`.
Visual deltas expected (and recorded, not hidden): edge-ramp clipping (#112),
scroll gutter (#113), disabled-state dims (#118), and shell padding/ramp geometry
(v2.0.0 unification); assertions check no
crash/overflow/geometry regression (fill/page bounded), and report honest
before/after diff counts per configuration. Windows Mica, native
macOS/Windows hosts and the Windows frameless-caption path remain unverified
(documented residual).

### 9.9.1 `sg-v2.1.1` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.1.1-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`a5e55c8de29d9b78e6f7f03eb5c353fa698156ce` (`sg-v2.1.0`, annotated tag
`0bf89120460c623131703974059213f8b465a3c7`) →
**`44deada93e88096a3183708f6f9c1eef051b2448`** (`sg-v2.1.1`, annotated tag
object `fe25713bd8d9ec61f18f18fa7051282521f6d361`, tagger date
2026-12-22T22:02:08+08:00; commit `44deada9`, 2026-12-22T22:01:54+08:00).
GitHub release `sg-v2.1.1` (`Solid Glass v2.1.1`) published
2026-12-22T14:07:25Z with 3 assets (`nsh-solid-glass-web.zip`,
`nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`). `git ls-remote --tags`
confirms `sg-v2.1.1` is the latest tag; upstream `main` has 3 unreleased
post-tag commits (`f18a565`/`b591c7b`/`5500a70` Mica follow-ups) and
`feat/sg-small-window` is at `105d3ee` — none of those is pinned; the pin is
the released commit `44deada9` only.

**Upstream delta `sg-v2.1.0..sg-v2.1.1`:** 6 commits, 56 files changed
(+1912/−265), **no `D` rows**; `src/sg/**` touches `index.ts`, `version.ts`,
`kit/hud.tsx` (+330), `shell-core.tsx`, `layout.tsx`, `native-shell.tsx`,
`unified-shell.tsx` plus tests/fixtures; the included PRs are the RingMeter
HUD instrument (#109, PR #128: `RingMeter`, `ringMeterTicks`,
`RING_METER_TICKS` 60, `RING_METER_SIZES` [96,196], `RING_METER_MARK_ALPHA`
1, `RING_METER_*`/type exports, Preview `hud` entry; 126 catalog entries /
261 public components) and the Windows framed Mica window demo fix (#129,
PR #130: demo App root mounts `<Window id="main" transparent={false}
backdrop="window">` on Windows desktop, all three demo wrappers pass
`windowBackdrop="window"` on Windows; `nsh.json` adds
`capabilities.windows`/`capabilities.application` + `application.quitMode:
"lastWindowClosed"`; internal `micaWindow()`/`chromeWindowsBlur()` in
`shell-core.tsx` wash all navigation/chrome surfaces over Mica with no
per-view blur). Upstream README at the tag reports 261 components / 33 modules
/ 126 interactive Preview entries and 438 tests in 53 files (release notes:
`nsh test .` 439/439); runtime pin unchanged: nsh **0.10.1 (`b799cb0`)**,
`web/nsh.lock` unchanged.

**Theme / runtime unchanged:** `git diff sg-v2.1.0 sg-v2.1.1 -- theme` is
empty; `theme/solid-glass.json` blob `ec6f7d3a…` / sha256 `75ee5453…` at both
tags; `web/theme.solid-glass.json` unchanged (sha256 `e288bd5b…`, stock
v2.1.0 cssVars with the 4 Keel technical tokens). `nsh.json` changes only
`version` (`2.1.0` → `2.1.1`), demo capabilities and `application.quitMode`
(demo-only; Keel `web/nsh.json` unchanged).

**No breaking or renamed public API:** additive-only over `sg-v2.1.0`;
`src/sg/index.ts` adds RingMeter exports; the `windowBackdrop` prop on
`AppShell`/`NativeShell`/`UnifiedShell` already existed on v2.1.0 (optional,
default `"blur"`; Keel does not pass it) and its behaviour is refined only on
the Windows Mica path (`windowBackdrop="window"`), which Keel never passes.
Keel `web/nsh.json` window config (hidden titleBar 44 + `controls: "system"`)
is untouched by the upstream Windows Mica demo fix (the demo's `<Window>`
override lives in upstream `App.tsx`, not in the shipped shell API).

**Keel impact:** none on the product path — no Keel call site uses
`RingMeter` or `windowBackdrop`; `NativeShell` stays `contentMode="fill"`;
5 retained unchanged (RingMeter is a new HUD primitive, not a retained-item
counterpart); disposition partition unchanged (consumed=40, migrating=2,
retained=5, waiting=0 on current main). Version refs updated to `sg-v2.1.1`:
`NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
`web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.1.1` +
v2.1.1-only RingMeter assertions), `scripts/kit-disposition.mjs` pin
wording and current-pin comments. `web/kit/KitGallery.tsx` caption comment
(`sg-v2.1.0`) is a shipped-on version marker, not a pin claim.

**Visual risk:** none expected on Keel's captured web/product path (theme
identical, `windowBackdrop` not passed, no product source changed except
comments and smoke test); no new evidence dir is attached for this patch
bump — before/after visual smoke remains the v2.1.0 evidence
(`openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/`),
and the smoke assertions cover the new exports. Windows Mica, native
macOS/Windows hosts and the Windows framed-Mica demo path remain unverified
(documented residual).

### 9.9.2 `sg-v2.2.0` minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.2.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`44deada93e88096a3183708f6f9c1eef051b2448` (`sg-v2.1.1`, annotated tag
`fe25713bd8d9ec61f18f18fa7051282521f6d361`) →
**`731782b05e6abdec38ca6fd8d95dec727470655e`** (`sg-v2.2.0`, annotated tag
object `8aab89aa137ffd1789b74cc0176bdafb0c1d79e6` — `git cat-file -t` = `tag`,
tagger date 2026-12-22T23:59:22Z; peeled commit `731782b0`, 2026-12-22T23:59:11Z).
GitHub release `sg-v2.2.0` (`Solid Glass v2.2.0`) published
2026-12-23T00:00:31Z with 3 assets (`nsh-solid-glass-web.zip`,
`nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`). `git ls-remote --tags`
confirms `sg-v2.2.0` is the latest tag; upstream `main` is at the same commit
`731782b0` (0 post-tag commits at verification) — the pin is the released tag
commit either way, never an untagged commit.

**Upstream delta `sg-v2.1.1..sg-v2.2.0`:** 8 commits, 74 files changed
(+5309/−285), **no `D` rows** (3 OpenSpec archive renames under
`openspec/changes/archive/2026-12-23-*`); `src/sg/**` 24 files (+3258/−50):
new `small-window.tsx` (+996 + 8 fixtures + 650-line test), new
`kit/consumer.tsx` (+597 + fixture/test), `kit/ai.tsx` (InputGroup inline
orientation), `kit/overlays.tsx` (`MenuSectionHeading`), `materials.ts`
(SmallWindow surface recipes), `native-shell.tsx`/`shell-core.tsx`
(Windows Mica wash moved onto the `native-toolbar-bar`/`native-sidebar-bar`
`TitleBar` frame; `id:native-toolbar` inner View unchanged), `kit/hud.tsx`
(comment-only doc fixes), `index.ts` (new exports), `version.ts` (`2.1.1` →
`2.2.0`). Commits include the 3 post-`sg-v2.1.1` Mica follow-ups
(`f18a565`/`b591c7b`/`5500a70`), `1db1d24` PR #132 follow-ups, `11e2a2e`
consumer components (#135, PR #136), `13a6f02` PR #136 review, `7881629`
SmallWindow (PR #133, `feat-sg-small-window`), `731782b` release. Upstream
README at the tag reports **270 public components in 35 modules · 132
interactive Preview entries** and **475 tests in 55 files**; `check-kit-contracts`
168 self-checks. Runtime pin unchanged: nsh **0.10.1 (`b799cb0`)**.

**Public export delta (additive only; no removed or renamed exports):**

- **SmallWindow layout** (`src/sg/small-window.tsx`, PR #133): value exports
  `SmallWindow`, `DEFAULT_SMALL_WINDOW_LABELS`, `SMALL_WINDOW_TOP_BAND` (44),
  `SMALL_WINDOW_BOTTOM_BAND` (64), `SMALL_WINDOW_FACE_INSET` (4),
  `smallWindowTier`, `smallWindowMaterial`, `smallWindowWash`,
  `smallWindowTint`, `smallWindowWindow`, `smallWindowBand`, `smallWindowLabel`;
  types `SmallWindowProps`, `SmallWindowVariant`, `SmallWindowTier`,
  `SmallWindowTierOptions`, `SmallWindowWebGlass`, `SmallWindowMaterial`,
  `SmallWindowWindowAttributes`, `SmallWindowBand`, `SmallWindowBandOptions`,
  `SmallWindowLabels`; `materials.ts` surface recipes
  `smallWindowFrameSurface`/`smallWindowFaceSurface` (reachable through the
  barrel `export *`).
- **Consumer module** (`src/sg/kit/consumer.tsx`, issue #135 / PR #136, 35th
  module): value exports `Item`, `ItemGroup`, `ItemSeparator`, `Listbox`,
  `Status`, `PasswordInput`, `PageHeader`; types `ItemProps`, `ItemGroupProps`,
  `ItemSeparatorProps`, `ListboxItem`, `ListboxProps`, `StatusTone`,
  `StatusProps`, `PasswordInputLabels`, `PasswordInputProps`, `PageHeaderProps`.
  These are the counterparts of Keel's 5 retained components (+ `PageHeader`).
- **InputGroup inline orientation** (`src/sg/kit/ai.tsx`): `InputGroupProps`
  gains `orientation?: "stacked" | "inline"` (default `"stacked"`, composer
  unchanged) + `InputGroupOrientation`; `InputGroupAddon` inline slots.
- **MenuSectionHeading** (`src/sg/kit/overlays.tsx`): `MenuSectionHeading` +
  `MenuSectionHeadingProps` (exported through `export * from "./kit/overlays"`;
  answers the §9.1 `DropdownMenu` heading question).
- **`version.ts`:** `SG_VERSION` `"2.1.1"` → `"2.2.0"` (the only removed export
  line across `src/sg`).

**Theme / runtime unchanged:** `git diff sg-v2.1.1 sg-v2.2.0 -- theme` is
empty; `theme/solid-glass.json` blob `ec6f7d3a…` / sha256 `75ee5453…` at both
tags; `theme/solid-glass.lock.json` unchanged. `web/theme.solid-glass.json`
unchanged (sha256 `e288bd5b…`, stock v2.1.0 cssVars with the 4 Keel technical
tokens; `theme-stock-equivalence` passes). Upstream has no `web/nsh.lock`;
Keel's `web/nsh.lock` (nsh 0.10.1) is unchanged. Upstream `nsh.json` changes
only `version` (`2.1.1` → `2.2.0`).

**No breaking or renamed public API, no Keel-used export removed:** searched
every symbol Keel imports through `web/src/ui/solid-glass` against the
`sg-v2.2.0` barrel — all 88 names resolve; the only removed declaration is
`SG_VERSION`'s old value. Keel passes no `windowBackdrop` to any shell, so the
v2.2.0 Mica wash/testID refinement (Windows `windowBackdrop="window"` path
only) does not touch Keel; Keel selectors `id:native-toolbar` still resolve
(the inner `View` testID is unchanged; `native-toolbar-bar`/`native-sidebar-bar`
are additive testIDs on the `TitleBar` frame). Keel `web/nsh.json` window
config untouched. `Dialog`/`ConfirmDialog`/`AlertDialog` remain in-window
modals.

**Keel impact:** no product call site changes and **no component migration in
this bump**. The 5 retained modules (`input-group`, `item`, `listbox`,
`password-input`, `status`) are now **available upstream** on `sg-v2.2.0`
(issue #135) — recorded in `scripts/kit-disposition.mjs` `RETAINED` rationale
and `s3-b0-retained-upstream-register.md` §2/§2.1 — but Keel still consumes
its local implementations until the separate migration PR; disposition
partition unchanged (consumed=40, migrating=2, retained=5, waiting=0).
`toolbar` stays published/consumable. Version refs updated to `sg-v2.2.0`:
`NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
`web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.2.0` + v2.2.0-only
exports/constants/`smallWindowTier` assertions), `scripts/kit-disposition.mjs`
pin wording, kit comment current-pin wording, OpenSpec current-pin text.
`web/kit/KitGallery.tsx` caption comment (`sg-v2.1.0`) is a shipped-on version
marker, not a pin claim.

**Visual risk:** none expected on Keel's captured web/product path (theme
identical, no product source changed except comments and smoke test,
`windowBackdrop` not passed, Mica path not used); no new evidence dir is
attached for this bump — before/after visual smoke remains the v2.1.0 evidence
(`openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/`),
and the smoke assertions cover the new exports. Windows Mica, native
macOS/Windows hosts, the Windows framed-Mica demo path and the SmallWindow
native-material visuals remain unverified (documented residual; upstream
documents SmallWindow visuals as headless-verified).


### 9.9.3 `sg-v2.3.0` minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.3.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`731782b05e6abdec38ca6fd8d95dec727470655e` (`sg-v2.2.0`, annotated tag
`8aab89aa137ffd1789b74cc0176bdafb0c1d79e6`) →
**`eaa9a6746e241d6dd32e055e3b82da3f87d625b0`** (`sg-v2.3.0`, annotated tag
object `053c229876fcda17df902060a3dae86a2f458d42` — `git cat-file -t` = `tag`,
tagger date 2026-12-23T21:22:05+08:00; peeled commit `eaa9a674`, 2026-12-23
21:21:55 +08:00). GitHub release `sg-v2.3.0` (`Solid Glass v2.3.0 — nsh 0.11.0
+ gradient text + TitleBar snapshot + a11y coverage`) published
2026-12-23T13:29:33Z with 3 assets (`nsh-solid-glass-web.zip`,
`nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`). `git ls-remote --tags`
confirms `sg-v2.3.0` is the latest tag; upstream `main` is at the same commit
`eaa9a674` (0 post-tag commits at verification) — the pin is the released tag
commit either way, never an untagged commit.

**Upstream delta `sg-v2.2.0..sg-v2.3.0`:** 17 commits, 116 files changed
(+4577/−331), **no `D` rows**; `src/sg/**` 37 files (+2755/−30). New public
surface: `GradientText` + `gradientTextStyle` (`src/sg/kit/base.tsx` barrel
wildcard; tones `brand`/`signal`/`foreground`/`shimmer`, `backgroundClip:
"text"` + transparent ink; upstream `.status-shimmer` 35/50/65% stops);
`signal` added to `TONE_TOKEN`; `TurnStatus` label and streaming `Reasoning`
summary render the shimmer gradient (`src/sg/kit/solid-ai.tsx`,
`src/sg/kit/ai.tsx`); **fixes #141 / PR #144**: all three shells and the kit
`TitleBar` snapshot the native title-bar height once at mount (`barHeightInitial`)
so no `titleBar().height` read remains in a `TitleBar` host style function;
Batch 3 a11y/state-matrix tests; `version.ts` `SG_VERSION` `"2.2.0"` → `"2.3.0"`.
Upstream README at the tag reports **271 public components in 35 modules · 133
Preview entries · 523 tests in 58 files**; contract gate 181 self-checks.
Runtime pin moves nsh **0.10.1 (`b799cb0`) → 0.11.0 (`02c8f4f`)** in upstream
`nsh.json`/INTEGRATION/toolchain; Keel's own `web/nsh.json`/`web/nsh.lock` and
CI/release move to 0.11.0 in the same PR (see `keel-nsh-010` current-pin note).

**No breaking or renamed Keel-used export:** searched every symbol Keel imports
through `web/src/ui/solid-glass` against the `sg-v2.3.0` barrel — all resolve;
the only removed declaration is `SG_VERSION`'s old value. Keel passes no
`windowBackdrop`; `id:native-toolbar` still resolves. Keel call sites unchanged.

**Theme / runtime:** `git diff sg-v2.2.0 sg-v2.3.0 -- theme` is empty;
`theme/solid-glass.json` sha256 `75ee5453…` at both tags; `web/theme.solid-glass.json`
unchanged (sha256 `e288bd5b…`); `theme-stock-equivalence` passes. Upstream
`nsh.json` version only `2.2.0` → `2.3.0` plus runtime pin; Keel
`web/nsh.lock` moves to nsh-extra 0.11.0 (checksum `sha256-be71f8d9…`).
Recorded upstream limitations: the 2.4 s shimmer sweep is static on nsh 0.11
(no `backgroundPosition`/`backgroundSize`/custom keyframes; `transitionProperty`
does not animate `backgroundImage`); Windows fills glyphs with the top gradient
layer only; GPUI draws the first visible stop; TUI per-character; the
appearance-toggle quirk is an open upstream follow-up.

**Keel impact / #603:** no product call site changes and no component migration
in this bump; disposition partition unchanged (consumed=46, migrating=1,
retained=0, waiting=0). `web/src/screens/native-header.test.tsx` (PR #610) was
red on `sg-v2.2.0` + nsh 0.10.1; on `sg-v2.3.0` + nsh 0.11.0 it passes
(`nsh test --target macos`, 1/1, 13.2 s test / 15.7 s log) — #603's upstream
blocker is resolved at this pin (issue stays open for MainAgent record). Version
refs updated to `sg-v2.3.0`: `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
`web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.3.0` + `GradientText`/
`gradientTextStyle` + shimmer assertions), `scripts/kit-disposition.mjs` pin
wording, kit comment current-pin wording, OpenSpec current-pin text. **Visual
risk:** theme identical and no product visual source changed; no new evidence
dir (smoke renders GradientText; no screenshot diff claimed). The 5 retained
modules were migrated in the separate `keel-sg-retained-migration` (#611).

### 9.9.4 `sg-v2.4.0` minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.4.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`eaa9a6746e241d6dd32e055e3b82da3f87d625b0` (`sg-v2.3.0`, annotated tag
`053c229876fcda17df902060a3dae86a2f458d42`) →
**`ea1dc514e63bfaac99f35026b5d2cea13dcdcd72`** (`sg-v2.4.0`, annotated tag
object `772aa15de71cadc842c08b94f61c7decb0d02ea8` — `git cat-file -t` = `tag`,
tagger date 2026-12-24T07:24:09+08:00; peeled commit `ea1dc514`, 2026-12-24).
GitHub release `sg-v2.4.0` (`Solid Glass v2.4.0 — AI Chat View public module +
Preview entry`) published 2026-12-23T23:25:37Z with 3 assets
(`nsh-solid-glass-web.zip` 18374806 B sha256 `96702188…`,
`nsh-solid-glass-macos-arm64.zip` 20417578 B sha256 `21274f96…`,
`SHA256SUMS.txt` 188 B sha256 `b0509e67…`). `git ls-remote --tags` confirms `sg-v2.4.0` is the latest tag;
upstream `main` is at the same commit `ea1dc514` (0 post-tag commits at
verification) — the pin is the released tag commit either way, never an
untagged commit. Releases between the pins: `sg-v2.3.1` (2026-12-23T17:13:03Z;
annotated tag `92916e4e…` → commit `afd4639d…`; AI a11y follow-up #33/PR #145
+ NativeShell lazy bar-frame appearance-toggle fix #141/PR #146; 525 tests /
58 files, 133 Preview / 271 components / 35 modules, contract gate 202
self-checks) and `sg-v2.3.2` (2026-12-23T18:18:55Z; annotated tag `5f9b1e5c…`
→ commit `39cadaa9…`; AI-elements consumer asks `Suggestion` `layout:
"pills"|"rows"`/`rowMinHeight`/`description`/`testID`, `AttachmentMedia` image
`children`, `MessageHeader`/`MessageFooter` `testID` + UnifiedShell lazy
bar-frame style #141/PR #148; 571 tests / 61 files, contract gate 208
self-checks).

**Upstream delta `sg-v2.3.0..sg-v2.4.0`:** 22 commits, 65 files changed
(+9845/−333), **no `D` rows** (28 `A` + 37 `M`); `src/sg/**` 21 files
(+6894/−191). New public surface: the 36th public module
`src/sg/views/ai-chat/` barrel-exported (`src/sg/index.ts`): `AIChatView`,
`AIChatProvider`, `useAIChat`, `createAIChat`, `DEFAULT_AI_CHAT_LABELS`,
`resolveAIChatLabels` plus public types (`AIChatController`, `AIChatOptions`,
`AIChatTransport`, `AIChatRequest`, `AIChatRun`, `AIChatEvent`,
`AIChatMessage`, `AIChatMessagePart`, `AIChatMessagePage`, `AIChatPageRequest`,
`AIChatApprovalRequest`, `AIChatApprovalPart`, `AIChatModel`,
`AIChatAttachment`, `AIChatCapabilities`, `AIChatLabels`, `AIChatError`,
`AIChatCacheStats`, `AIChatCoalesceOptions`, `AIChatTelemetryEvent`,
`AIChatStatus`, `AIChatViewProps`, `AIChatViewSlots`, `AIChatRenderers`,
`AIChatTranscriptApi`, `AIChatModelPickerApi`); Preview entry `ai`/`AIChatView`
(covers `AIChatView`, `AIChatProvider`; variants
default/empty/streaming/tools/approval/paged/compact; states default/empty/
error); AI-elements consumer asks (`Suggestion` rows layout + per-item
`description`/`testID`, `AttachmentMedia` image `children`,
`MessageHeader`/`MessageFooter` `testID`); AI a11y follow-up (#33:
`StepGroup`/`QuestionnaireChoice` labels, `ModelSelector`/`ComposerPick`
roving); NativeShell + UnifiedShell `barFrame` lazy style accessors; contract
gate 248 self-checks (40 AI Chat View probes on top of 208); `version.ts`
`SG_VERSION` `"2.3.0"` → `"2.4.0"`. Upstream README at the tag reports **273
public components in 36 modules · 134 Preview entries · 583 tests in 62
files**; contract gate 248 self-checks. Runtime pin nsh **0.11.0 (`02c8f4f`)
unchanged** in upstream `nsh.json`; Keel's `web/nsh.json`, `web/kit/nsh.json`,
both `nsh.lock` files, CI/release `setup-nsh` and app version 0.33.0 are
untouched by this bump.

**No breaking or renamed Keel-used export:** searched every symbol Keel imports
through `web/src/ui/solid-glass` against the `sg-v2.4.0` barrel — all resolve;
the only removed declaration is `SG_VERSION`'s old value. `floatingCanvas`
unchanged across the delta (no `floatingCanvas` diff in `native-shell.tsx`/
`unified-shell.tsx`); `id:native-toolbar` still resolves. Keel product call
sites unchanged.

**Theme / runtime:** `git diff sg-v2.3.0 sg-v2.4.0 -- theme` is empty;
`theme/solid-glass.json` blob `ec6f7d3a…`, sha256 `75ee5453…` at both tags;
`web/theme.solid-glass.json` unchanged (sha256 `e288bd5b…`);
`theme-stock-equivalence` passes. Upstream `nsh.json` version only `2.3.0` →
`2.4.0` plus runtime pin unchanged. `git diff sg-v2.3.0 sg-v2.4.0 --
scripts/lint-solid-glass.mjs` is empty.

**Keel impact:** no product call site changes and no component migration in
this bump; disposition partition unchanged (consumed=46, migrating=1,
retained=0, waiting=0). Version refs updated to `sg-v2.4.0`: `NOTICE`,
`design/PRODUCT-DESIGN.md`, `web/README.md`,
`web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.4.0` + `AIChatView`/
`AIChatProvider`/`useAIChat`/`createAIChat`/`DEFAULT_AI_CHAT_LABELS`/
`resolveAIChatLabels` assertions), `web/src/ui/solid-glass.smoke.harness.tsx`
(renders `aiChatView=`), `scripts/kit-disposition.mjs` pin wording, kit comment
current-pin wording, OpenSpec current-pin text. **Visual risk:** theme
identical and no product visual source changed; no new evidence dir (smoke
renders the module presence only; no screenshot diff claimed). **Hold for
v0.33.0:** this PR's base is `origin/main` `8d1056988`; it is held until the
v0.33.0 release PR completes (merge after PR #620 is tagged/released), and is
rebased onto main after that if needed. Not merged; independent review
follows.

### 9.9.5 `sg-v2.4.1` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.4.1-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`ea1dc514e63bfaac99f35026b5d2cea13dcdcd72` (`sg-v2.4.0`, annotated tag
`772aa15de71cadc842c08b94f61c7decb0d02ea8`) →
**`aa85fcdb0c7fccd965fd637b6813daf62c6aa3d8`** (`sg-v2.4.1`, annotated tag
object `c7b50fd3501798681fab14849ac1f180a8ae9bb8` — `git cat-file -t` = `tag`,
tagger date 2026-12-24T10:27:27+08:00; peeled commit `aa85fcdb`, 2026-12-24).
GitHub release `sg-v2.4.1` (`Solid Glass v2.4.1 — AI Chat View default
attachment thumbnails`) published 2026-12-24T02:28:22Z with 3 assets
(`nsh-solid-glass-web.zip` 18376723 B sha256 `1cf5a6d9…`,
`nsh-solid-glass-macos-arm64.zip` 20418391 B sha256 `0110ce9b…`,
`SHA256SUMS.txt` 188 B sha256 `bfbabec5…`). `git ls-remote --tags` confirms
`sg-v2.4.1` is the latest tag; upstream `main` is at the same commit `aa85fcdb`
(0 post-tag commits at verification) — the pin is the released tag commit
either way, never an untagged commit.

**Upstream delta `sg-v2.4.0..sg-v2.4.1`:** 4 commits, 27 files changed
(+619/−87), **no `D` rows** (4 `A` + 23 `M`): commits `ca944c3` (docs AGENTS
current-version), `43fef23` (feat default attachment thumbnails),
`1d594e9` (review P3 fixes), `aa85fcd` (release sg-v2.4.1). Changed:
`AGENTS.md`, `INTEGRATION.md`, README×12, `locales/preview-catalog.en.yml`/
`.zh-CN.yml`, `nsh.json` (upstream version `2.4.0` → `2.4.1`),
`src/sg/version.ts` (`SG_VERSION` `"2.4.0"` → `"2.4.1"`), `src/sg/views/ai-chat/*`
(view, test, new fixture), `src/preview/specimens/ai.tsx`, `src/preview/README.md`,
`scripts/check-kit-contracts.mjs`, and the archived upstream change
`openspec/changes/archive/2026-12-24-feat-sg-ai-chat-attachment-thumbnails/*`.
`src/sg/index.ts` is unchanged (no new barrel export): the new
`attachmentThumbnailSource` helper is module-only (imported by
`view.tsx`/`view.test.tsx`); `AIChatView` stays barrel-exported. `SG_VERSION`
is the only public value change. Upstream README at the tag reports **273
public components in 36 modules · 22 live pages · 134 Preview entries · 585
tests in 62 files**; INTEGRATION reports contract gate **262 self-checks**
(248 → 262, 14 attachment-thumbnail probes). Runtime pin nsh **0.11.0
(`02c8f4f`) unchanged** in upstream `nsh.json`; Keel's `web/nsh.json`,
`web/kit/nsh.json`, both `nsh.lock` files, CI/release `setup-nsh` and app
version 0.33.0 are untouched by this bump.

**What `sg-v2.4.1` adds (additive patch on `sg-v2.4.0`):** AI Chat View
default attachment thumbnails — `AIChatAttachmentCard` renders `thumbnailUri`
(any MIME) or `uri` only when `mimeType` is `image/*` (trimmed, case-insensitive)
through kit `AttachmentMedia variant="image"` + nsh `Image` (`objectFit:
"cover"`, 28 pt square, `<prefix>-attachment-<id>-thumb`,
`accessible={false}`); uploading/processing keeps kit spinner precedence;
missing URI / `Image.onError` falls back to the type icon (failed URI is
recorded, changed URI retries); `attachmentThumbnailSource(attachment)` returns
`{ kind: "thumb", src }` / `{ kind: "icon" }` / `{ kind: "spinner" }` (module
only); no timers/cache/bytes in controller; `renderAttachment` override still
wins. Preview `AIChatView` default variant now shows a data-URI thumbnail + a
document icon attachment (`catalog.spec.aiChat.thumbnailName` en/zh-CN), and
`compact` no longer inherits attachment parts. Upstream OpenSpec archived
`feat-sg-ai-chat-attachment-thumbnails` (PR #150).

**No breaking or renamed Keel-used export:** searched every symbol Keel imports
through `web/src/ui/solid-glass` against the `sg-v2.4.1` barrel — all resolve;
the only removed declaration is `SG_VERSION`'s old value. `floatingCanvas`
unchanged across the delta; `id:native-toolbar` still resolves. **Keel impact:**
the AIChatView default-thumbnail change is upstream-only; Keel has no
`AIChatView` call site yet (`renderAttachment` override wins for Keel's
`AttachmentRow` if/when adopted) — no product call-site changes and no
component migration in this bump. Disposition partition unchanged (consumed=46,
migrating=1, retained=0, waiting=0).

**Theme / runtime:** `git diff sg-v2.4.0 sg-v2.4.1 -- theme` is empty;
`theme/solid-glass.json` sha256 `75ee5453…` at both tags;
`web/theme.solid-glass.json` unchanged (sha256 `e288bd5b…`);
`theme-stock-equivalence` passes. Upstream `nsh.json` version only `2.4.0` →
`2.4.1` plus runtime pin unchanged. `git diff sg-v2.4.0 sg-v2.4.1 --
scripts/lint-solid-glass.mjs` is empty; `git diff sg-v2.4.0 sg-v2.4.1 --
src/sg/index.ts` is empty.

**Version refs updated to `sg-v2.4.1`:** `NOTICE`, `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.4.1` +
`sgVersion=2.4.1`; existing `AIChatView`/`AIChatProvider`/`useAIChat`/
`createAIChat`/`DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` assertions kept;
no barrel assertion for module-only `attachmentThumbnailSource`),
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
OpenSpec current-pin text. **Visual risk:** theme identical and no product
visual source changed; no new evidence dir (no screenshot diff claimed). Not
merged; independent review follows.

### 9.9.6 `sg-v2.4.2` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.4.2-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`aa85fcdb0c7fccd965fd637b6813daf62c6aa3d8` (`sg-v2.4.1`, annotated tag
`c7b50fd3501798681fab14849ac1f180a8ae9bb8`) →
**`8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`** (`sg-v2.4.2`, annotated tag
object `51996799218d59f204d7c6aa2a4de21b91c6a5c2` — `git cat-file -t` = `tag`,
tagger date 2026-12-24T16:30:55+08:00; peeled commit `8a4b6b5f`, 2026-12-24).
GitHub release `sg-v2.4.2` (`Solid Glass v2.4.2 — IME composition gating for
composers`) published 2026-12-24T08:36:12Z with 3 assets
(`nsh-solid-glass-web.zip` 18377224 B sha256 `278778b1…`,
`nsh-solid-glass-macos-arm64.zip` 20418207 B sha256 `51f5d511…`,
`SHA256SUMS.txt` 188 B sha256 `d4a98327…`). `git ls-remote --tags` confirms
`sg-v2.4.2` is the latest tag; upstream `main` is at the same commit `8a4b6b5f`
(0 post-tag commits at verification) — the pin is the released tag commit
either way, never an untagged commit.

**Upstream delta `sg-v2.4.1..sg-v2.4.2`:** 7 commits, 33 files changed
(+795/−96), **1 `D` row** (9 `A` + 22 `M` + 1 `R100` + 1 `D`): commits
`5418455` (openspec native-gap HTML report task tick), `fde3261` (archive
`nsh-native-gap-research`), `5fa7853` (fix IME composition gate), `6eba8a6`
(docs tighten IME probes/wording), `17f8d88` (release sg-v2.4.2 IME
composition gating), `8b1f2e7` (docs current-version claim), `8a4b6b5`
(release version pins, counts, migration notes). Changed (A/M/D/R map):
`AGENTS.md`, `INTEGRATION.md`, README×12 (version/count lines), `nsh.json`
(upstream version `2.4.1` → `2.4.2`), `src/sg/version.ts` (`SG_VERSION`
`"2.4.1"` → `"2.4.2"`), `src/sg/kit/ai.tsx` (`PromptInput` gate +
`InputGroupInput`/`InputGroupTextarea` `onCompositionChange`),
`src/sg/kit/solid-ai.tsx` (`Composer` gate + `onCompositionChange`),
`src/sg/kit/composition.ts` (A; internal `compositionGate()`),
`src/sg/kit/composer-ime.fixture.tsx`/`.test.tsx` (A, 3 live tests),
`src/sg/views/ai-chat/ime.fixture.tsx`/`.test.tsx` (A, 1 live test),
`src/preview/README.md`, `scripts/check-kit-contracts.mjs` (rule (k);
20 IME self-test cases; 262 → 282 self-checks), and upstream OpenSpec
archive `fix-sg-composer-ime-composition/*` (A) plus
`nsh-native-gap-research` moved to archive (R100 proposal + A tasks + D
old tasks); `openspec/changes/feat-sg-ai-chat-view/{proposal,tasks}.md`
modified. `src/sg/index.ts` is unchanged (no new barrel export):
`compositionGate` is module-only, and `Composer`/`PromptInput` were already
public kit components. `SG_VERSION` is the only public value change; the
additive `onCompositionChange` prop is the only public signature addition.
Upstream README at the tag reports **273 public components in 36 modules ·
22 live pages · 134 Preview entries · 589 tests in 64 files**; INTEGRATION
reports contract gate **282 self-checks** (262 → 282; +20 new IME
composition rows, rule (k) — the archived `fix-sg-composer-ime-composition`
change and release notes cite 20 self-test cases while INTEGRATION.md itself
says 17; the measured self-test delta across the tags is 20). Runtime pin
nsh **0.11.0 (`02c8f4f`) unchanged** (upstream `.github/workflows/ci.yml`
`version: "0.11.0"`; upstream `nsh.json` carries only the sg version); Keel's `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files,
CI/release `setup-nsh` and app version 0.33.0 are untouched by this bump.

**What `sg-v2.4.2` adds (additive patch on `sg-v2.4.1`):** IME/CJK
composition gating for composers — internal `compositionGate()`
(`src/sg/kit/composition.ts`, not barrel-exported) tracks nsh's
`onCompositionChange` events: `composing()` is true while an IME composition
is active and `blocked()` is true while composing **or** in the turn a
composition ends (one-macrotask hold; timers cleaned on cleanup). `Composer`
(`src/sg/kit/solid-ai.tsx`) and `PromptInput` (`src/sg/kit/ai.tsx`) build the
gate, wire it to the `nsh/base` Input's `onCompositionChange`, and refuse
`onSubmit` while `blocked()` (a keyboard Enter during an active composition is
consumed natively by nsh and never reaches submit; the gate blocks
programmatic submit and the Send press); additive `onCompositionChange?: (composing: boolean) => void` on
`ComposerProps` and `PromptInputProps` (plus forwarding on
`InputGroupInput`/`InputGroupTextarea`). `AIChatView`'s default composer
inherits the gate through kit `Composer`. Tests: `composer-ime.test.tsx` (3)
and `src/sg/views/ai-chat/ime.test.tsx` (1) → 589 tests / 64 files; contract
gate rule (k) 20 self-test cases → 282 self-checks. Limits: real-host IME
confirm (macOS Pinyin / Windows IME) unverified on a physical host (headless
engine + `onCompositionChange` contract); a Send press while composing is
refused, not commit-and-send; the one-macrotask hold assumes composition-end
and its submit share a turn. Upstream OpenSpec archived
`fix-sg-composer-ime-composition`; stage-1 `feat-sg-ai-chat-view` stays open.

**No breaking or renamed Keel-used export:** searched every symbol Keel imports
through `web/src/ui/solid-glass` against the `sg-v2.4.2` barrel — all resolve;
the only removed declaration is `SG_VERSION`'s old value; `floatingCanvas`
unchanged across the delta; `id:native-toolbar` still resolves. **Keel impact:**
the IME composition gate is upstream-only for Keel consumers; Keel has no
`Composer`/`PromptInput` call site yet (and no `AIChatView` call site yet —
`renderAttachment` override wins for Keel's `AttachmentRow` if/when adopted) —
no product call-site changes and no component migration in this bump.
Disposition partition unchanged (consumed=46, migrating=1, retained=0,
waiting=0).

**Theme / runtime:** `git diff sg-v2.4.1 sg-v2.4.2 -- theme` is empty;
`theme/solid-glass.json` sha256 `75ee5453…` at both tags;
`web/theme.solid-glass.json` unchanged (sha256 `e288bd5b…`);
`theme-stock-equivalence` passes. Upstream `nsh.json` version only `2.4.1` →
`2.4.2` plus runtime pin unchanged. `git diff sg-v2.4.1 sg-v2.4.2 --
scripts/lint-solid-glass.mjs` is empty; `git diff sg-v2.4.1 sg-v2.4.2 --
src/sg/index.ts` is empty.

**Version refs updated to `sg-v2.4.2`:** `NOTICE`, `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.4.2` +
`sgVersion=2.4.2`; existing `AIChatView`/`AIChatProvider`/`useAIChat`/
`createAIChat`/`DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` assertions kept;
no barrel assertion for module-only `compositionGate`),
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
OpenSpec current-pin text. **Visual risk:** theme identical and no product
visual source changed; no new evidence dir (no screenshot diff claimed). Not
merged; independent review follows.

### 9.9.7 `sg-v2.9.1` 7-tag pin bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.1-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d` (`sg-v2.4.2`, annotated tag
`51996799218d59f204d7c6aa2a4de21b91c6a5c2`) →
**`0f81a895f291e80035dde23b0dcf1e4405307335`** (`sg-v2.9.1`, annotated tag
object `d5b0e4d8290a2b9f1551db2ac864ede1b5cf2e2f` — `git cat-file -t` = `tag`,
tagger 2026-12-25T16:24:02+08:00 = 2026-12-25T08:24:02Z; peeled commit
`0f81a895`, 2026-12-25). One bump lands **7 upstream tags at once**:
`sg-v2.4.3`, `sg-v2.5.0`, `sg-v2.6.0`, `sg-v2.7.0`, `sg-v2.8.0`, `sg-v2.9.0`,
`sg-v2.9.1`. GitHub release `sg-v2.9.1` (`Solid Glass v2.9.1 — ConfirmDialog
initial focus on Cancel`) published 2026-12-25T08:25:18Z with 3 assets
(`nsh-solid-glass-web.zip` 18510727 B sha256 `333cb671…`,
`nsh-solid-glass-macos-arm64.zip` 20202532 B sha256 `815692ff…`,
`SHA256SUMS.txt` 188 B sha256 `637cac4e…`). `gh release list` confirms
`sg-v2.9.1` was the latest release at verification time. Note: upstream
released **`sg-v2.9.2`** (commit `53ce9a73…`, annotated tag `e9818f4f…`,
published 2026-12-25T13:41:57Z — field/OTP contrast gate script/docs only, no
public API or theme change; version metadata `2.9.1` → `2.9.2`
(`src/sg/version.ts` `SG_VERSION`, `nsh.json`); upstream `main` = `53ce9a73…`,
5 commits ahead) AFTER this bump lane was briefed; this PR pins the briefed
released tag `sg-v2.9.1` (`sg-v2.9.1` ≠ untagged commit) and leaves
`sg-v2.9.2` to a follow-up bump.

**Upstream delta `sg-v2.4.2..sg-v2.9.1`:** 28 commits, 72 files changed
(+9178/−260), **35 `A` + 37 `M`** (no `D`, no `R`). Upstream README at the tag
reports **277 public components in 37 modules · 22 live pages · 137 Preview
entries · 643 tests in 70 files**; INTEGRATION reports contract gate **474
self-checks** and `src/sg/version.ts` `SG_VERSION = "2.9.1"`. Runtime pin nsh
**0.11.0 (`02c8f4f`) unchanged** (upstream `.github/workflows/ci.yml`
`version: "0.11.0"`); upstream `nsh.json` carries only the sg version `2.9.1`.
Keel's `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release
`setup-nsh` and app version 0.33.0 are untouched by this bump.

**Per-tag summary (release bodies):**
- `sg-v2.4.3` (2026-12-24T13:00:04Z; tag `cce50c81…` → `b0940356…`): additive
  patch — preview/test honesty round 2; **no public `src/sg/**` API change**;
  591 tests / 64 files; 134 Preview / 273 components / 36 modules; 282
  self-checks.
- `sg-v2.5.0` (2026-12-24T14:28:53Z; tag `2b4c26ab…` → `f8604d4f…`): additive
  minor — `GlassShortcutInput` wrapper (and `ShortcutInput` alias in
  `kit/base.tsx`) over `nsh/base` `ShortcutInput`; 600 tests / 65 files; 135
  Preview / 275 components / 36 modules; 297 self-checks.
- `sg-v2.6.0` (2026-12-24T16:44:54Z; tag `b7a7210b…` → `c6f41bc6…`): additive
  minor — `ModelSelector` slots (`header`/`empty`/`note`/`footer`),
  `renderOption`, controlled open (`open`/`onOpenChange`); 607 tests / 66
  files; 135 Preview / 275 components / 36 modules; 316 self-checks.
- `sg-v2.7.0` (2026-12-24T19:06:46Z; tag `a41542be…` → `675c69fe…`): additive
  minor — `AIChatCommandView` (second view on the AIChat controller) +
  `aiChatCommandSlice` (`COMMAND_RESULT_LIMIT` module-level); 616 tests / 68
  files; 136 Preview / 276 components / 36 modules; 377 self-checks.
- `sg-v2.8.0` (2026-12-24T21:16:36Z; tag `d4ebe620…` → `2eb17025…`): additive
  minor — `MessageScroller` virtualized `List` body (additive props
  `items`/`renderItem`/`keyExtractor`/`estimatedItemSize`/`contentStyle`/
  `header`/`footer`/`empty`/`onViewableItemsChange`/`onLoadMore*`); 622 tests /
  69 files; 136 Preview / 276 components / 36 modules; 424 self-checks.
- `sg-v2.9.0` (2026-12-25T05:58:16Z; tag `8bfa7733…` → `f34f2612…`): additive
  minor — `DecisionCard` protocol, **new 37th public module
  `src/sg/kit/decision.tsx`** (exported from the barrel); 643 tests / 70 files;
  137 Preview / 277 components / 37 modules; 459 self-checks.
- `sg-v2.9.1` (2026-12-25T08:25:18Z; tag `d5b0e4d8…` → `0f81a895…`): additive
  patch — `ConfirmDialog`/`AlertDialog` open with keyboard focus on the footer
  Cancel (instead of header Close) + `OverlayButton` forwards optional `ref`;
  no new prop, no breaking change; 643 tests / 70 files; 137 Preview / 277
  components / 37 modules; 474 self-checks.

**New barrel exports vs `sg-v2.4.2`** (`git diff sg-v2.4.2..sg-v2.9.1 -- src/sg/index.ts`,
plus `export *` of `kit/ai.tsx`, `kit/base.tsx`):
- `DecisionCard` + types `DecisionAnswer`, `DecisionAnswerRecord`,
  `DecisionCardLabels`, `DecisionCardProps`, `DecisionCardStatus`,
  `DecisionOption`, `DecisionQuestion`, `DecisionReceipt` (`./kit/decision`).
- `GlassShortcutInput` (explicit list from `./controls`); `ShortcutInput` via
  `export * from "./kit/base"` (alias). `GlassShortcutInput` was the only new
  `controls.tsx` export.
- `AIChatCommandView`, `aiChatCommandSlice` + types `AIChatCommandRenderers`,
  `AIChatCommandViewProps`, `AIChatCommandViewSlots` (through the
  `./views/ai-chat/index` barrel).
- `MessageScrollerScrollFacts` (new exported interface from `kit/ai.tsx`);
  `MessageScrollerProps<T = unknown>` becomes generic (was non-generic) and
  gains the virtualized-List additive props; `ModelSelectorSlots` and
  `ModelSelectorOptionState` are new exported interfaces from `kit/ai.tsx`.
- Mode-local: `COMMAND_RESULT_LIMIT` (`command-view.tsx`) is exported from the
  module but not re-exported by `src/sg/views/ai-chat/index.ts`.
- **No removed or renamed export** in `src/sg` (identifier sweep over
  `src/sg/**` at `sg-v2.4.2` vs `sg-v2.9.1`: 20 new exported names, 0 removed).
  The changed older declarations are `SG_VERSION` (`"2.4.2"` → `"2.9.1"`),
  `MessageScrollerProps` (now generic `MessageScrollerProps<T = unknown>`,
  source-compatible) and `ModelSelectorProps` (additive optional props only).
  `floatingCanvas` source (`src/sg/layout.tsx`, `native-shell.tsx`,
  `unified-shell.tsx`, `shell-core.tsx`) is unchanged across the delta.

**What the delta adds (additive, no breaking change):**
- `DecisionCard` protocol (`src/sg/kit/decision.tsx`, 37th module): server-owned
  approval/question card — host-owned `status`/`deadline`/`paused`/`answers`/
  `submitting`/`conflict`/`readOnly`/`receipt`; single and batch (per-question
  locks) modes; 56 pt option rows; free text + sensitive mask/reveal; 100 ms
  deadline clock; typing-pause self-heal; default-deny (`role="group"`, no
  keymap, no auto-focus).
- `AIChatCommandView` (`src/sg/views/ai-chat/command-view.tsx`): bounded
  command/result view over the same AIChat controller (`aiChatCommandSlice`
  latest exchange ≤ `COMMAND_RESULT_LIMIT` 4; IME gated; slots/renderers minus
  `renderModelPicker`).
- `MessageScroller` `items`/`renderItem` virtualized nsh `List` body; raw
  viewport composition unchanged when `items` is absent.
- `ModelSelector` additive `slots`, `renderOption`, controlled `open`.
- `GlassShortcutInput` / `ShortcutInput` wrapper over `nsh/base` `ShortcutInput`.
- `ConfirmDialog`/`AlertDialog` initial keyboard focus on footer Cancel;
  `OverlayButton` optional `ref`.
- Tests added: 643 in 70 files (from 589/64); contract gate 474 self-checks
  (from 282; rules (l)/(m)/(n)/(o)/(p)); theme sha unchanged; motion/i18n
  additive.

**Keel impact:** **no product call-site migration in this bump.** Swept Keel
sources: no Keel call site uses `DecisionCard`, `GlassShortcutInput`,
`AIChatCommandView`/`aiChatCommandSlice`, `MessageScroller`, or `OverlayButton`
(0 references outside `third_party/`); `ModelSelector` appears only in a
negative assertion in `web/src/screens/approval-model-ai-elements.tui.test.tsx`
(stating the sg `ModelSelector` is NOT substituted for the Keel picker — the
new `slots`/controlled-`open` seam is a follow-up candidate, not adopted);
`ConfirmDialog` is consumed through `web/src/ui/kit/components/alert-dialog.tsx`
(unchanged adapter; the new initial focus is additive upstream behaviour and
does not change its API). **Keel symbols imported through
`web/src/ui/solid-glass` all resolve against the `sg-v2.9.1` barrel.** The
disposition partition is unchanged (consumed=46, migrating=1, retained=0,
waiting=0). Next: evaluate `DecisionCard`, `ModelSelector` slots,
`AIChatCommandView`, `MessageScroller` virtual List and `GlassShortcutInput`
adoption in follow-up change(s) — not this PR.

**Theme / runtime:** `git diff sg-v2.4.2..sg-v2.9.1 -- theme
scripts/lint-solid-glass.mjs` is empty; `theme/solid-glass.json` sha256
`75ee5453…` at both tags; `web/theme.solid-glass.json` unchanged (sha256
`e288bd5b…`); `theme-stock-equivalence` passes. Upstream `nsh.json` version
only `2.4.2` → `2.9.1`; runtime pin nsh 0.11.0 unchanged. Upstream OpenSpec
archived `fix-sg-preview-state-honesty-round2`, `feat-sg-shortcut-input`,
`feat-sg-model-selector-slots`, `feat-sg-ai-chat-command-view`,
`feat-sg-message-scroller-list`, `feat-sg-decision-card`,
`fix-sg-confirm-dialog-initial-focus`; `feat-sg-ai-chat-view` stays open
(stage-1; phase 3 delivered).

**Version refs updated to `sg-v2.9.1`:** `NOTICE`, `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.1` +
`sgVersion=2.9.1`; existing assertions kept; no new barrel assertion added for
the 7-tag additive surface), `scripts/kit-disposition.mjs` pin wording, kit
comment current-pin wording, OpenSpec current-pin text. **Visual risk:** theme
identical and no product visual source changed; no new evidence dir (no
screenshot diff claimed). Not merged; independent review follows.

### 9.9.8 `sg-v2.9.3` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.3-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`0f81a895f291e80035dde23b0dcf1e4405307335` (`sg-v2.9.1`, annotated tag
`d5b0e4d8290a2b9f1551db2ac864ede1b5cf2e2f`) →
**`4ae05404d77a562dd6b88c27178e3ac7173146a9`** (`sg-v2.9.3`, annotated tag
object `25e6ec98ae158b4609d73f18ac8e349a04862356` — `git cat-file -t` = `tag`,
tagger 2026-12-26T00:55:16+08:00 = 2026-12-25T16:55:16Z; peeled commit
`4ae05404`, 2026-12-25). One bump lands **2 upstream patch tags at once**:
`sg-v2.9.2` (`53ce9a73c754b7d7df82e67e4c2da45abc762a1a`, annotated tag
`e9818f4f7fab161439090754b22b766d2a65f92d`, published 2026-12-25T13:41:57Z)
and `sg-v2.9.3` (published 2026-12-25T16:56:17Z). GitHub release `sg-v2.9.3`
(`sg-v2.9.3 — Submenu keyboard verification`) has 3 assets:
`nsh-solid-glass-web.zip` 18513696 B sha256
`66575cdbdbf679ab18943e4d294f8abee8e0c96bb19360ce6f25abddcfc9f3b7`,
`nsh-solid-glass-macos-arm64.zip` 20203414 B sha256
`7e1638b73e870b565f1e27c8336ed932d9fd5cf427448af924d64c548a9f317e`,
`SHA256SUMS.txt` 188 B sha256
`7cd210d7f27b4101522c0b7312f24361d70a244b3752367d42f9569ebc5011c6`.
`gh release list` confirms `sg-v2.9.3` is the latest release and
`git ls-remote` confirms upstream `HEAD` = `4ae05404…` (`sg-v2.9.3`).

**Upstream delta `sg-v2.9.1..sg-v2.9.3`:** 9 commits, **24 files changed
(+403/−75)** = 6 `A` + 18 `M` (no `D`, no `R`). `src/sg` diff is only
`src/sg/kit/overlay-a11y.test.tsx` (+85, one new live Submenu keyboard test;
the file now runs 17 tests) and `src/sg/version.ts` (4 lines, `SG_VERSION`
`"2.9.1"` → `"2.9.3"`, release-tag comment). `scripts/check-contrast.mjs`
+24 lines (`measure()` adds `field foreground` 4.5:1, `field muted` 4.5:1,
`field focus edge` 3:1 over the composited `field` pane and `cell foreground`
4.5:1 over the composited `card`; `FIXTURE_THEME` gains `field`; 5 new
self-test cases, 80 → 85). `nsh.json` version only `2.9.1` → `2.9.3`.
Docs: `AGENTS.md`, `INTEGRATION.md`, README ×12 (pin lines, tests count
**644 in 70 files**), upstream OpenSpec archived
`fix-sg-field-contrast-gate` and `test-sg-submenu-keyboard`. Catalog unchanged:
**277 components / 37 modules / 137 Preview entries**; contract gate 474
self-checks; contrast gate 85 self-tests; nsh 0.11.0 (`02c8f4f`) unchanged.

**New barrel exports vs `sg-v2.9.1`:** **NONE.**
`git diff --stat sg-v2.9.1..sg-v2.9.3 -- src/sg` shows only
`src/sg/kit/overlay-a11y.test.tsx` (+85) and `src/sg/version.ts` (4 lines);
no `src/sg/index.ts`, `src/sg/controls.tsx`, `src/sg/views/` or non-test
`src/sg/kit/*.tsx` change, so no removed/renamed/added public export. Only
changed declaration: `SG_VERSION` (`"2.9.1"` → `"2.9.3"`).

**What the delta adds (no API change):**
- `sg-v2.9.2` (field/OTP contrast gate, script/docs-only): `measure()` rows
  over the composited `field` pane and OTP `card` cell; measured at
  `sg-v2.9.1` — light field foreground 17.80/18.50/18.26, muted 6.26/6.51/
  6.42, focus edge 3.36/3.39/3.38, cell 17.18/17.86/17.63; dark 16.37/13.59/
  14.51, 6.89/5.72/6.11, 3.80/3.58/3.67, 16.09/14.50/15.02. No public API,
  theme, motion or runtime change; version metadata `2.9.1` → `2.9.2`.
- `sg-v2.9.3` (Submenu keyboard verification, test/docs-only): new live test
  in `src/sg/kit/overlay-a11y.test.tsx` pinning the `sg-v2.3.0`-recorded
  limitation "Submenu arrow roving does not reach headless default-list rows"
  as no longer reproducing on nsh 0.11.0 — arrows reach the Share trigger,
  Right/Space opens, Enter picks a child, Left closes the level, Escape closes
  the menu, Down wraps. `src/sg` source change is only
  `src/sg/kit/overlay-a11y.test.tsx` (new Submenu keyboard test) plus
  `src/sg/version.ts` `SG_VERSION` 2.9.2→2.9.3; no public API/theme/motion/
  runtime change; `nsh.json` version metadata 2.9.3.

**Keel impact:** **no product call-site migration in this bump** and none
needed: the delta adds no public export and changes only `SG_VERSION`; no
Keel call site references the contrast script or the upstream test. Keel
symbols imported through `web/src/ui/solid-glass` all still resolve. Theme
sha unchanged (`theme/solid-glass.json` sha256
`75ee545364d1244a83edba8b1973d0f5b40f7765537a6aa619f4d82f7c475c92` at both
`sg-v2.9.1` and `sg-v2.9.3`); `git diff sg-v2.9.1..sg-v2.9.3 -- theme
scripts/lint-solid-glass.mjs` is empty; `theme-stock-equivalence` passes.
Upstream `nsh.json` version only `2.9.1` → `2.9.3`; runtime pin nsh 0.11.0
unchanged. Keel's `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files,
CI/release and app version are untouched by this bump.

**Version refs updated to `sg-v2.9.3`:** `NOTICE` (tag `sg-v2.9.3`, commit
`4ae05404d77a562dd6b88c27178e3ac7173146a9`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.3` +
`sgVersion=2.9.3`; existing assertions kept, no new barrel assertion needed
since the delta adds no export), `scripts/kit-disposition.mjs` pin wording,
kit comment current-pin wording, OpenSpec current-pin text. **Visual risk:**
theme identical and no product visual source changed; no new evidence dir
(no screenshot diff claimed). Not merged; independent review follows.

### 9.9.9 `sg-v2.9.5` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.5-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`4ae05404d77a562dd6b88c27178e3ac7173146a9` (`sg-v2.9.3`, annotated tag
`25e6ec98ae158b4609d73f18ac8e349a04862356`) →
**`0fcff310c90db93b8420e6db174c2292f6986ba4`** (`sg-v2.9.5`, annotated tag
object `47d201a36183d0ac37b178142b083fb4fb42fef4` — `git cat-file -t` = `tag`,
tagger `2026-12-26T05:08:09+08:00` = 2026-12-25T21:08:09Z; peeled commit
`0fcff310c90db93b8420e6db174c2292f6986ba4`). One bump lands **2 upstream tags
at once**:
- `sg-v2.9.4` (annotated tag `952ca89e62c8b9d4adea3e35e98d581d41156e74` →
  commit `21eb27ec9df28761bb4cf9fa03daaffcc9e83585`, commit date
  2026-12-26T03:05:49+08:00; published 2026-12-25T19:06:47Z; GitHub release
  `sg-v2.9.4 — Segmented radio semantics (issue #33)`): 3 assets —
  `nsh-solid-glass-web.zip` 18514253 B sha256
  `d5016bec832c7b4250d9639e4b500fc949ffd044e333dc3ae9946a40e96b0088`,
  `nsh-solid-glass-macos-arm64.zip` 20203954 B sha256
  `dd801e6048ccf05c9700fc81c1d23725a387d3fb85d882f00acf4ef19172fa6e`,
  `SHA256SUMS.txt` 188 B sha256
  `36a3ac57f5d93158a6871a73b824b457aaafff916254bbb36a4c2fc4a6ed2f9d`.
- `sg-v2.9.5` (published 2026-12-25T21:09:10Z; GitHub release `sg-v2.9.5 —
  recorded sg-v1.7.0 P3 test gaps closed (test/contract/docs-only)`): 3 assets
  — `nsh-solid-glass-web.zip` 18514320 B sha256
  `6687c4c0cab3aa49776ae06ccc8037a165cd2ae7d7ffc607e9b3739e7fa1dbe9`,
  `nsh-solid-glass-macos-arm64.zip` 20203980 B sha256
  `2681612ad35b9d7096b8a394bd8c2a8b8a91ac237f31d9c3cca72acc31bed438`,
  `SHA256SUMS.txt` 188 B sha256
  `a5a01feacecdf696723dc78c492cce3caf2de56ad39e40c1c9953347f823574d`.
`gh release list` confirms `sg-v2.9.5` is the latest release (nothing newer).

**Upstream delta `sg-v2.9.3..sg-v2.9.5`:** 10 commits, **36 files changed
(+704/−91)** (verified `git diff --stat sg-v2.9.3..sg-v2.9.5`). `src/sg` diff:
`src/sg/kit/navigation.tsx` (+77/−12, Segmented radio semantics),
`src/sg/kit/effects.tsx` (+1/−1, SpotlightCard inner light layer gets a derived
`testID` = `` `${testID}-light` ``, undefined without one), `src/sg/version.ts`
(+2/−2, `SG_VERSION` `"2.9.3"` → `"2.9.5"`), and tests/fixture
(`src/sg/kit/effects.test.tsx` +54/−5, `src/sg/kit/nav.test.tsx` +4/−1,
`src/sg/kit/overlay-a11y.fixture.tsx` +1/−1, `src/sg/kit/overlay-a11y.test.tsx`
+21/−4, `src/sg/kit/overlays.test.tsx` +6). Also:
`scripts/check-kit-contracts.mjs` (+192/−2: `sg-v2.9.4` rule (q) 18 probes +
8 look needles + 16 self-test negatives, 474 → 490 self-checks; `sg-v2.9.5`
rule (r) Combobox chevron `chevron-down`/not `arrow-down`, 3 probes + 2
negatives, 490 → 492 self-checks), `src/preview/panel.test.tsx` (+6/−6),
`src/preview/specimens/navigation.tsx` (+1/−1), `nsh.json` version
`2.9.3` → `2.9.5`, README ×12, `AGENTS.md`, `INTEGRATION.md`, locales,
upstream OpenSpec archived `2026-12-26-fix-sg-segmented-radio` and
`2026-12-26-test-sg-p3-test-gaps`.

**New barrel exports vs `sg-v2.9.3`:** **NONE.**
`git diff --stat sg-v2.9.3..sg-v2.9.5 -- src/sg/index.ts src/sg/controls.tsx
src/sg/views` is empty, and within `src/sg/kit` only `navigation.tsx` and
`effects.tsx` change as source (plus `version.ts` and tests). `SegmentedProps`
is unchanged. Catalog 277 components / 37 modules / 137 Preview entries;
644 tests / 70 files; contract gate 492 self-checks; contrast gate 85
self-tests; runtime nsh 0.11.0 (`02c8f4f`) unchanged.

**What the delta changes (no public API prop/theme/motion/runtime change):**
- `sg-v2.9.4` (behaviour-only inside `Segmented`): renders `nsh/base`
  `RadioGroup` + `Radio` instead of `Tabs` — root `role="radiogroup"` named by
  `accessibilityLabel`, each segment `role="radio"` named by its label with
  `checked` for `value === id` and `disabled` forwarded; keyboard is the base
  contract (Tab enters at checked else first enabled; Left/Right move+check,
  wrapping, skipping disabled; Space checks focused; **no Home/End roving**;
  disabled refuses presses; `onChange` only `event.checked`). Look/API
  unchanged: same 12pt well / 30pt segment / clear-glass `selected()` pane per
  checked segment (replaces the `Tabs` spring indicator), 13pt label, 11pt
  count; TUI draws the base `[●]`/`[ ]` radio marker.
- `sg-v2.9.5` (test/contract/docs-only + one derived testID):
  `SpotlightCard` inner light layer gets derived `testID` =
  `` `${testID}-light` `` (additive; no prop/look/motion/behaviour change; test-only
  hooks for Dialog centering, BlurText stable layout, Spotlight trace, Combobox
  chevron).

**Keel impact:** Keel consumes sg `Segmented` as-is through
`web/src/ui/kit/components/segmented.tsx` at 9 `<Segmented>` JSX call sites in
8 product files under `web/src/screens/`, **12 production mounts**: 3 sites
mount twice — `IdentitySegmented` (`common.tsx:408`) in `identity.tsx:68,177`
(2), `InspectorTabs` (`run.tsx:1142`) in `run.tsx:1128,1660` (2) and
`CredentialField` (`settings-credential.tsx:209`) in `settings.tsx:2865,4572`
(2) — and the other 6 sites mount once (`records.tsx:522`,
`run.tsx:444`, `task-panel.tsx:126`, `teams.tsx:719`,
`settings-devices.tsx:772`, `settings-skills.tsx:510`). One further
non-product file, `web/src/ui/kit/components/alignment.harness.tsx`, mounts a
kit-harness `Segmented` (10th file overall, outside `web/src/screens/`).
`web/src/open-intelligent/**` does NOT consume sg `Segmented` —
its `SegmentedControl` (`ui/selection.tsx`) is a local `NativeToggleGroup`
implementation and is unaffected. Because the DOM/a11y
role changed from `tablist`/`tab`/`selected` to `radiogroup`/`radio`/`checked`,
only the Keel tests that read
`accessibility(...)?.selected` on a Segmented were adapted faithfully to the
new contract (no lookup/behaviour weakened; same switch assertions):
`web/src/screens/books/bots-teams.tui.test.tsx` — `id:run-inspector-tab-tools`
(now asserts `role=radio` + `checked` false→true) and
`id:team-segment-roster`/`id:team-segment-records` (now assert `role=radio` +
`checked` true/false). No product source change, no style override, no sg
source edit. `web/src/ui/kit/components/segmented.tsx` header comment updated
to the radio contract. `alignment.test.tsx` presses by label and asserts
label/geometry only (passes unchanged);
`s3-b0-prereq.test.tsx` uses an explicit RadioGroup harness (passes).
No Keel test pressed Home/End on a Segmented (`grep` across `web/src/**/*.test.*`
found none). `theme`/`scripts/lint-solid-glass.mjs` diff empty; Keel theme
sha unchanged (`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`);
`theme-stock-equivalence` passes. Keel `web/nsh.json`, `web/kit/nsh.json`,
both `nsh.lock` files, CI/release and app version untouched.

**Version refs updated to `sg-v2.9.5`:** `NOTICE` (tag `sg-v2.9.5`, commit
`0fcff310c90db93b8420e6db174c2292f6986ba4`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.5` +
`sgVersion=2.9.5`; existing assertions kept, no new barrel assertion needed
since the delta adds no export), `scripts/kit-disposition.mjs` pin wording,
kit comment current-pin wording (`segmented.tsx` contract comment rewritten to
radio semantics), OpenSpec current-pin text. **Visual risk:** theme identical
and no product visual source changed on desktop/web; the TUI Segmented marker
is the base `[●]`/`[ ]` (`sg-v2.9.4`) and the `Tabs` spring indicator is
replaced by a per-segment checked pane — behaviour/look difference inside the
upstream component, not a Keel style change; no new evidence dir (no
screenshot diff claimed). Not merged; independent review follows.

### 9.9.10 `sg-v2.9.6` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.6-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`0fcff310c90db93b8420e6db174c2292f6986ba4` (`sg-v2.9.5`, annotated tag
`47d201a36183d0ac37b178142b083fb4fb42fef4`) →
**`b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`** (`sg-v2.9.6`, annotated tag
object `d5a15211bf53770213d3db1657e0e077fccca416` — `git cat-file -t` = `tag`,
tagger `Gaubee <GaubeeBangeel@Gmail.com> 1798242281 +0800`
(= 2026-12-26T07:44:41+08:00 / 2026-12-25T23:44:41Z); tag message
`sg-v2.9.6 — consumer lint edges (lint/docs-only)`; peeled commit
`b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`). One tag lands:

- `sg-v2.9.6` (published 2026-12-25T23:45:29Z; GitHub release `sg-v2.9.6 —
  consumer lint edges`): 3 assets — `nsh-solid-glass-macos-arm64.zip` 20203923 B
  sha256 `f5fbbd73ce502b56ae97e3eaa1c2d359582413a1ae7205cea92bf6aabf8adf72`,
  `nsh-solid-glass-web.zip` 18514304 B sha256
  `6e9f253a09db07438a971578adb177c8d54ef70b80b08b6002a314ef238eb257`,
  `SHA256SUMS.txt` 188 B sha256
  `0eca7370e8062cac3de5b3602aa5c0d66fbdf1d07758a12b97b53693f9b99eab`.
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms `sg-v2.9.6`
  is the latest release (nothing newer).

**Upstream delta `sg-v2.9.5..sg-v2.9.6`:** 4 commits (`feff6ea` docs openspec
change `2026-12-26-fix-sg-consumer-lint-edges`; `e68fd00` + `31c490f`
lint-script hardening; `b5a73e6` version pins/counts/migration notes),
**20 files changed (+393/−67)** (verified `git diff --numstat`). `src/sg` diff:
ONLY `src/sg/version.ts` (+2/−2, `SG_VERSION` `"2.9.5"` → `"2.9.6"`); no
barrel export change (`git diff --stat sg-v2.9.5..sg-v2.9.6 -- src/sg/index.ts
src/sg/controls.tsx src/sg/views` empty). `scripts/lint-solid-glass.mjs`
(+200/−14): consumer lint `standard-select` hardened — type-only imports and
re-exports skipped (`import type { Select } from "nsh/base"`,
`import { type Select, Button }`, `export type { Select }`,
`export { type Select }`); namespace imports/uses flagged (`import * as NS
from "nsh/base"` + `NS.Select`/`NS.Combobox`, optional chaining, `$`-leading
namespaces, comments stripped, string/template literals blanked, reported at
the usage line); named/aliased/multiline re-exports and wildcard `export *`/
`export * as` from `nsh/base` flagged; ignore comment still opts out the file;
remaining manual-review boundary documented (namespace alias `const S = Base;
S.Select`, destructuring, `export { Base }`/`export default Base`, computed
`Base["Select"]`, `Base!.Select`, `require`/dynamic `import()`); self-tests
7 → 28 checks. `nsh.json` version `2.9.5` → `2.9.6`. Docs: `AGENTS.md`,
`INTEGRATION.md`, README ×12, upstream OpenSpec archived
`2026-12-26-fix-sg-consumer-lint-edges`. Theme diff empty; tests stay 644 in
70 files; nsh runtime 0.11.0 unchanged; contract gate 492 self-checks;
contrast gate 85.

**New barrel exports vs `sg-v2.9.5`: NONE.** `src/sg` source change is only
`src/sg/version.ts` (`SG_VERSION` `"2.9.5"` → `"2.9.6"`); no public API prop,
theme, motion or runtime change.

**Keel impact / call-site facts:** no product call site changes. The hardened
consumer lint run on the Keel tree at this pin (`scripts/lint-solid-glass.mjs
--self-test` → **28 checks passed**; `--root web/src/ui/kit` → `clean — 78
consumer files`; `--root web` → `clean — 443 consumer files`) reports no new
`standard-select` violations; the existing whole-file ignore comments in
`web/src/ui/kit/components/combobox.tsx` and
`web/src/open-intelligent/ui/menus.tsx` still opt those files out (select.tsx
removed its opt-out when it migrated; `git grep -l solid-glass-lint-ignore --
web` lists only those two). No
`.selected`/lint issue: `web/src/screens/books/bots-teams.tui.test.tsx` needs
no change (v2.9.4 radio semantics already adapted in #649). Keel theme sha
unchanged (`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
Keel `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and
app version untouched. `docs/releases/*` untouched.

**Version refs updated to `sg-v2.9.6`:** `NOTICE` (tag `sg-v2.9.6`, commit
`b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.6` +
`sgVersion=2.9.6`; existing assertions kept, no new barrel assertion needed
since the delta adds no export), `scripts/kit-disposition.mjs` pin wording,
kit comment current-pin wording, OpenSpec current-pin text. **Visual risk:**
theme identical and no product visual source changed; lint/docs-only upstream
delta; no new evidence dir (no screenshot diff claimed). Not merged;
independent review follows.

### 9.9.11 `sg-v2.9.7` additive minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.7-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45` (`sg-v2.9.6`, annotated tag
`d5a15211bf53770213d3db1657e0e077fccca416`) →
**`94b693a398e14bac0a4629041308f394147c25f4`** (`sg-v2.9.7`, annotated tag
object `ffff65da87fa9f3fcb23d70a9b96ab6ea5969754` — `git cat-file -t` = `tag`,
tagger `Gaubee <GaubeeBangeel@Gmail.com> 1798278201 +0800`
(= 2026-12-26T09:43:21Z); tag message `sg-v2.9.7 — public PreviewPanel over
host-owned private catalog`; peeled commit
`94b693a398e14bac0a4629041308f394147c25f4`). One tag lands:

- `sg-v2.9.7` (published 2026-12-26T09:47:06Z; GitHub release `sg-v2.9.7 —
  public PreviewPanel over host-owned private catalog`): 3 assets —
  `nsh-solid-glass-macos-arm64.zip` 20212072 B sha256
  `5ed149dc3a9d43ba36d868e11f17d3fe5260a6df1957594d967c317296b51a2b`,
  `nsh-solid-glass-web.zip` 18817177 B sha256
  `cc73afe5a54a026d56f00cdb0ad26bdc0f14a3b8a7452e039b61f000ef6c81a0`,
  `SHA256SUMS.txt` 188 B sha256
  `3fb2f953d75db3f3290785cbdad0ba4fd99baa3f58022e5073e19e31561ef381`.
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms `sg-v2.9.7`
  is the latest release (nothing newer).

**Upstream delta `sg-v2.9.6..sg-v2.9.7`:** 5 commits (`02bc8cc` docs openspec
`2026-12-26-feat-sg-preview-panel-public`; `35fecf7` feat public PreviewPanel;
`fcbe6fb` review fixes; `9058a70` follow-up; `94b693a` release),
**47 files changed 15 A + 32 M (+4039/−727)** (verified `git diff --numstat`).
New 38th public module **`src/sg/preview/`**: `catalog.ts` (331), `panel.tsx`
(704), `index.ts` (35), tests `catalog.test.ts` (232) + `panel.test.tsx`
(260), 6 fixture files (`preview`, `preview-default`, `preview-deep-link`,
`preview-deep-link-fallback`, `preview-deep-link-late`,
`preview-renderer-swap`). `src/sg/index.ts` +36 lines (explicit exports):
15 values `DEFAULT_PREVIEW_PANEL_LABELS`, `PREVIEW_OTHER_CATEGORY`,
`PREVIEW_STATES`, `PreviewPanel`, `previewExplanationFor`,
`previewFilterEntries`, `previewGroupEntries`, `previewIsStateSupported`,
`previewParseSelection`, `previewResolveEntry`, `previewResolveState`,
`previewResolveVariant`, `previewStateOptions`, `previewSupportFor`,
`resolvePreviewPanelLabels`; 11 types `PreviewCatalogCategory`,
`PreviewCatalogEntry`, `PreviewCatalogGroup`, `PreviewCatalogVariant`,
`PreviewPanelLabels`, `PreviewPanelProps`, `PreviewRenderer`,
`PreviewRendererProps`, `PreviewSelection`, `PreviewStateId`,
`PreviewStateOption`. `src/sg/version.ts` `SG_VERSION` "2.9.6"→"2.9.7";
`nsh.json` version 2.9.6→2.9.7. Demo `src/preview/*` adapts to the public
panel (`ComponentsPreviewPanel.tsx` +59/−527, `helpers.ts` 106/63,
`manifest.ts` +19, `registry.tsx` +2, `specimens/preview.tsx` +182, tests);
`locales/preview-catalog.{en,zh-CN}.yml` +66 each, `preview.{en,zh-CN}.yml`
+1; `scripts/check-kit-contracts.mjs` +912/−4 (new rule (s) public preview
boundary 59 probes + 41 self-test cases → **533 self-checks**);
`scripts/check-kit-coverage.mjs` +4; `scripts/check-contrast.mjs` 85
self-tests unchanged (brand-ink target moved to `src/sg/preview/panel.tsx`);
`scripts/lint-solid-glass.mjs` diff **empty**; `theme/` diff **empty**;
README ×12, `AGENTS.md`, `INTEGRATION.md`; upstream OpenSpec archived
`2026-12-26-feat-sg-preview-panel-public`. Counts **669 tests / 72 files ·
138 Preview entries / 278 components / 38 modules · contract gate 533
self-checks · contrast gate 85 self-tests · nsh runtime 0.11.0 (`02c8f4f`)
unchanged · theme sha unchanged**.

**New barrel exports vs `sg-v2.9.6`:** the 15 values + 11 types above
(explicit, from the new 38th module `src/sg/preview/`). Additive minor; no
breaking change, no removed/renamed export, no public API prop change for
existing components, no theme/lint/nsh runtime change. `PreviewPanel` props:
`entries`, `renderers`, `categories?`, `labels?`, `testID?` (default
`"preview"`), `style?`; host-owned plain-string catalog; no `nsh/i18n` import,
no literal hex, no demo imports inside `src/sg/preview/`. Limit: unstable
renderer function identity remounts the specimen bay (module-level WeakMap
assigns host renderer functions a stable identity).

**Keel impact / call-site facts:** Keel has **no `PreviewPanel` call site**
(no product call-site migration; no product source change). `web/src/ui/solid-glass.ts`
uses `export * from "../../../third_party/nsh-solid-glass/src/sg/index"`, so
the new exports are reachable through the Keel barrel; `solid-glass.smoke.test.tsx`
adds representative additive-surface assertions (`PreviewPanel` function,
`DEFAULT_PREVIEW_PANEL_LABELS` object, `PREVIEW_STATES` array + value list,
`resolvePreviewPanelLabels`/`previewGroupEntries` functions). No style
override, no product call site, no test adaptation needed (no existing
behaviour changed). Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
Keel `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and
app version untouched. `docs/releases/*` untouched.

**Gates run:** `cd web && nsh check` exit 0 (`✓ No type errors`); `cd
web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing `unknown class`
warnings only); `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` →
2 tests passed; `nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` → 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 443 clean; `openspec validate` both changes;
`git diff --check` clean.

**Version refs updated to `sg-v2.9.7`:** `NOTICE` (tag `sg-v2.9.7`, commit
`94b693a398e14bac0a4629041308f394147c25f4`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.7` +
`sgVersion=2.9.7` + new `PreviewPanel` additive assertions),
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
OpenSpec current-pin text. **Visual risk:** theme identical and no product
visual source changed upstream; no new evidence dir (no screenshot diff
claimed). Not merged; independent review follows.

### 9.9.12 `sg-v2.9.8` additive minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.8-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`94b693a398e14bac0a4629041308f394147c25f4` (`sg-v2.9.7`, annotated tag
`ffff65da87fa9f3fcb23d70a9b96ab6ea5969754`) →
**`05583e6fe746e7c8d4e05b1b526366a4adfcae6b`** (`sg-v2.9.8`, annotated tag
object `aef0aa87bce65882852e398ad85516243da0a82f` — `git cat-file -t` = `tag`,
tagger `Gaubee <GaubeeBangeel@Gmail.com> 1798288450 +0800`
(= 2026-12-26T12:34:10Z); tag message `sg-v2.9.8 — lazy page/specimen loading,
preload-on-intent and Solid Glass boot spinner`; peeled commit
`05583e6fe746e7c8d4e05b1b526366a4adfcae6b`). One tag lands:

- `sg-v2.9.8` (published 2026-12-26T12:36:20Z; GitHub release `sg-v2.9.8 —
  lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner`):
  3 assets — `nsh-solid-glass-macos-arm64.zip` 20229784 B sha256
  `5fb79677d8c8189898157c8f88608d4b0d758d75cd8affb61fba678f42e9614d`,
  `nsh-solid-glass-web.zip` 19934108 B sha256
  `492d892f2a2a0fadbe16c7ece428783fd29dd3e4c23e83a73fdb53cdd0a14b08`,
  `SHA256SUMS.txt` 188 B sha256
  `855c896edb95fc9084bb9b1c9f2ea4fca137097bf12e15f0862d60635abc00e9`.
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms `sg-v2.9.8`
  is the latest release (nothing newer).

**Upstream delta `sg-v2.9.7..sg-v2.9.8`:** 5 commits (`8e7d994` docs openspec
`2026-12-26-feat-sg-lazy-page-loading`; `11af3b1` feat lazy pages/specimens,
preload-on-intent, Solid Glass boot spinner, shell `onItemIntent`; `43d516e`
follow-up — dark boot screen + recompressed `.br`/`.gz`, token-scanner lazy
gate, error face + Retry, identity tests, `PreviewPanel.onEntryIntent`,
warm-up tests; `75fcc01` P3 follow-ups — scanner type-binding/regex-after-paren
edges, synchronous loader throw path, render-time identity readout, truthful
lazy docs/counts; `05583e6` release), **52 files +3275/−279** (verified
`git diff --numstat`).

- **Public surface (additive, optional; no new barrel export):**
  `src/sg/index.ts` diff **empty**; `src/sg/version.ts` `SG_VERSION`
  `"2.9.7"` → `"2.9.8"` (only runtime-visible export change).
  New optional props (look/behaviour unchanged when omitted):
  `onItemIntent?: (id: string) => void` on `AppShell` (`layout.tsx` +7),
  `NativeShell` (`native-shell.tsx` +11), `UnifiedShell` (`unified-shell.tsx`
  +6) — rail/sidebar rows, NativeShell Windows strip and phone tabs fired on
  `onMouseEnter`/`onFocusIn`; `Btn` (`ui.tsx` +10) forwards optional
  `onMouseEnter`/`onFocusIn` and adds `testID`; `PreviewPanel`
  (`preview/panel.tsx` +20/−1) `onEntryIntent?: (entryId: string) => void`
  (rail row hover/focus, narrow component picker open, selection change).
- **Demo/preview (upstream demo pages only):** `src/pages/registry.tsx`
  (+283; old `registry.ts` −135) over `src/lazy.tsx` (+276:
  `createLazyResource`, `lazyView`, `lazyComponent`, `LazyLoading`); all 22
  page modules via literal `() => import(...)` loaders; 17 preview specimen
  groups lazy in `src/preview/registry.tsx` (+158/−40), `specimens/shared`
  static; loading pane/error face + Retry; preload on intent / `nav.go` / idle
  warm-up; `src/preview/ComponentsPreviewPanel.tsx` (+2/−2);
  `src/shell/{AppShell,NativeShellDemo,UnifiedShellDemo}.tsx` small passes;
  locales `common.{en,zh-CN}.yml` +3 each, `preview.{en,zh-CN}.yml` +1 each.
- **Web package:** main wasm 12.23 MB → 4.76 MB (12,230,872 → 4,764,337 B);
  app JS 1.70 MB → 0.75 MB / 60 chunks (1,740,943 → 747,205 B); published site
  boots with Solid Glass spinner (`scripts/web-boot.mjs` +520,
  `scripts/publish-pages.sh` +8, `sg-boot.css` from theme tokens, dark-only
  per appearance); browser-host packaging guard. New
  `scripts/check-lazy-loading.mjs` (+961), `.github/workflows/ci.yml` +6.
- **Contract gate:** `scripts/check-kit-contracts.mjs` +49/−5 appends 6
  `onEntryIntent` probes + 6 self-test cases to existing rule (s) (the case
  total becomes 45 negatives + 2 positives; 533 → 539 self-checks). The
  separate upstream lazy-loading gate is `scripts/check-lazy-loading.mjs`
  (49 self-tests, outside the 539); `web-boot --self-test` 38.
- **Counts:** **685 tests / 75 files · 138 Preview entries / 278 components /
  38 modules · contract gate 539 self-checks · contrast gate 85 self-tests ·
  nsh runtime 0.11.0 (`02c8f4f`) unchanged**; `scripts/lint-solid-glass.mjs`
  diff **empty**; `theme/` diff **empty**; upstream OpenSpec archived
  `2026-12-26-feat-sg-lazy-page-loading`.
- **No breaking change:** no export removed/renamed, no public API prop
  removal, no look/behaviour change for existing components, no theme/lint/nsh
  runtime change. Additive only.

**Keel impact / call-site facts:** Keel has **no `PreviewPanel` call site**
and **no call site passing `onItemIntent`/`onEntryIntent`**
(`git grep -n 'onItemIntent={' -- web/src` → 0 hits; the only mentions are
this smoke-test note; the
`onMouseEnter`/`onFocusIn` occurrences in `web/src` are nsh/Keel `View`/`Press`
primitives, not sg components). No product call-site migration, no style
override, no product source change; Keel's own screens are not lazy-loaded by
this bump (upstream demo/preview lazy loading applies to upstream demo pages;
Keel consumes `src/sg/**` only via the barrel `web/src/ui/solid-glass.ts`
`export *`). Because `src/sg/index.ts` diff is empty there is no new barrel
export — `solid-glass.smoke.test.tsx` updates `SG_VERSION`/`sgVersion` to
`2.9.8` and records the additive-props/lazy-demo facts as a note (optional
props are type-level, not runtime-inspectable on the component functions; no
vacuous assertion added). No test adaptation needed (no existing behaviour
changed). Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
Keel `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and
app version untouched. `docs/releases/*` untouched.

**Gates run:** `cd web && nsh check` exit 0 (`✓ No type errors`); `cd
web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing `unknown class`
warnings only); `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` →
2 tests passed; `nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` → 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 443 clean; upstream `check-kit-contracts.mjs
--self-test` 539 checks; `openspec validate` both changes; `git diff --check`
clean.

**Version refs updated to `sg-v2.9.8`:** `NOTICE` (tag `sg-v2.9.8`, commit
`05583e6fe746e7c8d4e05b1b526366a4adfcae6b`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.8` +
`sgVersion=2.9.8` + additive-minor note), `scripts/kit-disposition.mjs` pin
wording, kit comment current-pin wording, OpenSpec current-pin text.
**Visual risk:** theme identical and no product visual source changed
upstream (demo-only lazy loading); no new evidence dir (no screenshot diff
claimed). Not merged; independent review follows.

### 9.9.13 `sg-v2.9.9` test/docs-only patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.9-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`05583e6fe746e7c8d4e05b1b526366a4adfcae6b` (`sg-v2.9.8`, annotated tag
`aef0aa87bce65882852e398ad85516243da0a82f`) →
**`b12d4e023e272465c45be8b6498aafb63ab1094b`** (`sg-v2.9.9`, annotated tag
object `5fd1eec967db5c4d21448ffd732f4467255fd3ed` — `git cat-file -t` = `tag`,
tagger `Gaubee <GaubeeBangeel@Gmail.com> 1798296185 +0800`
(= 2026-12-26T14:43:05Z); tag message `sg-v2.9.9 — NativeShell Windows-strip
and phone-bottom-bar intent tests (test/docs-only)`; peeled commit
`b12d4e023e272465c45be8b6498aafb63ab1094b`). One tag lands:

- `sg-v2.9.9` (published 2026-12-26T15:19:26Z; GitHub release `sg-v2.9.9 —
  NativeShell Windows-strip and phone-bottom-bar intent tests
  (test/docs-only)`): 3 assets — `nsh-solid-glass-macos-arm64.zip` 20229788 B
  sha256 `4472245dab5e324813205dc4cacbe88caaab8621db6de2c4ccadce0b763c0f36`,
  `nsh-solid-glass-web.zip` 19934097 B sha256
  `a60ab332c8e84d71502632123c156a64a8b630c35f58b725b8cb20fe726eeb0e`,
  `SHA256SUMS.txt` 188 B sha256
  `4db2d8b7a27165cf39422affd30d0fa8d4fbf8add59339b1b67cbc9c5286d381`
  (content lists the two zip digests).
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms `sg-v2.9.9`
  is the latest release (nothing newer).

**Upstream delta `sg-v2.9.8..sg-v2.9.9`:** 4 commits (`a6c1af0` docs/openspec
`2026-12-26-test-sg-intent-paths`; `63a92ea` test intent paths; `b466561` test
appearance toggle first Tab stop; `b12d4e0` release pins), **21 files
+247/−79** (verified `git diff --numstat`).

- **Test/docs-only patch — no production code, no public API:**
  `src/sg/index.ts` diff **empty** (no new barrel export); `src/sg/version.ts`
  `SG_VERSION` `"2.9.8"` → `"2.9.9"` (only runtime-visible export change);
  `nsh.json` version lockstep 2.9.8→2.9.9; `scripts/lint-solid-glass.mjs` diff
  **empty**; `theme/` diff **empty**. No theme/motion/runtime change; no
  breaking change; no public API prop removal.
- **Tests:** `src/sg/intent.test.tsx` +109/−4 adds 3 live headless
  `onItemIntent` tests in addition to the existing rail/sidebar rows tests
  (6/6 in the file):
  - NativeShell **Windows nav strip** (`platform: "windows"`, 1280×900):
    hover over `id:native-nav-strip` items fires `onItemIntent`; Tab focus
    into the strip fires it too (first Tab stop is the appearance toggle,
    measured by a Space label flip, no intent); pressing still navigates.
  - NativeShell **phone bottom bar** (420×850, `forceMobile` on a desktop
    engine): `id:native-mobile-nav` rows fire on hover and Tab focus;
    pressing navigates.
  - **Phone idiom** (420×850, default iOS): pressing a bottom tab navigates
    and reports no intent (hover/focus are not delivered on a touch idiom).
  - Mutation-checked (removing the strip/phone-tab `onMouseEnter`/`onFocusIn`
    wiring or `onPress` fails the matching test);
    `src/sg/intent.fixture.tsx` +15/−2 gains an `NSH_SG_INTENT_MOBILE=1`
    switch that passes `forceMobile`.
- **Docs:** README ×12 (counts 685 → 688 in 75 files), `AGENTS.md`
  `feat-sg-lazy-page-loading` limits narrowed, `INTEGRATION.md` test note;
  upstream OpenSpec archived `2026-12-26-test-sg-intent-paths`.
- **Counts:** **688 tests / 75 files** (was 685/75) · 138 Preview entries / 278
  components / 38 modules · contract gate **539** self-checks unchanged ·
  contrast gate **85** self-tests unchanged · nsh runtime 0.11.0 (`02c8f4f`)
  unchanged.
- **Important:** this release does **NOT** contain the #167 Sheet/drawer fix
  (upstream is working on it; a fix release will follow). The bump is
  test/docs-only.

**Keel impact / call-site facts:** no production code changed upstream; Keel
has **no `onItemIntent` call site** in production (`git grep -n
'onItemIntent={' -- web/src` → 0 hits; only the smoke-test note names it); no
product call-site migration, no style override, no product source change; Keel
consumes `src/sg/**` only via the barrel `web/src/ui/solid-glass.ts`
`export *`. Because `src/sg/index.ts` diff is empty there is no new barrel
export — `solid-glass.smoke.test.tsx` updates `SG_VERSION`/`sgVersion` to
`2.9.9` and records the test/docs-only facts (3 new live intent tests;
counts 688/75; no production change; no #167 fix) as a note. No test
adaptation needed. Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
Keel `web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and
app version untouched. `docs/releases/*` untouched.

**Gates run:** `cd web && nsh check` exit 0 (`✓ No type errors`); `cd
web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing `unknown class`
warnings only); `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` →
2 tests passed; `nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` → 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 443 clean; upstream `check-kit-contracts.mjs
--self-test` 539 checks; `openspec validate` both changes; `git diff --check`
clean.

**Version refs updated to `sg-v2.9.9`:** `NOTICE` (tag `sg-v2.9.9`, commit
`b12d4e023e272465c45be8b6498aafb63ab1094b`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.9` +
`sgVersion=2.9.9` + test/docs-only note), `scripts/kit-disposition.mjs` pin
wording, kit comment current-pin wording, OpenSpec current-pin text.
**Visual risk:** none — theme identical and no product visual source changed
upstream (test/docs-only); no new evidence dir (no screenshot diff claimed).
Not merged; independent review follows.

### 9.9.14 `sg-v2.9.10` fix patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.10-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`b12d4e023e272465c45be8b6498aafb63ab1094b` (`sg-v2.9.9`, annotated tag
`5fd1eec967db5c4d21448ffd732f4467255fd3ed`) →
**`f489391570e60dddf3bf775f000f484b3807b7fb`** (`sg-v2.9.10`, annotated tag
object `5964a9591eaf34c2267a876ee2744d19612ea3e3` — `git cat-file -t` = `tag`
→ commit `f489391570e60dddf3bf775f000f484b3807b7fb`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798313785 +0800` (= 2026-12-26T19:36:25Z);
tag message `sg-v2.9.10 — BubbleReactions in-flow pill row + Sheet on the
native Dialog layer (two Owner-reported fixes)`). One tag lands:

- `sg-v2.9.10` (published 2026-12-26T19:37:00Z; GitHub release `sg-v2.9.10 —
  BubbleReactions in-flow pill row + Sheet on the native Dialog layer`):
  3 assets — `nsh-solid-glass-macos-arm64.zip` 20230578 B sha256
  `ef7098df720a6e938125b9f1dcf7953e0219c8c7f6d77e67658a01574a9bacda`,
  `nsh-solid-glass-web.zip` 19935686 B sha256
  `208d47783b94e109131110532d002c4751fbe967038d6a97808dcfd28653ac99`,
  `SHA256SUMS.txt` 188 B sha256
  `318894af22b282a6841a81f97ee2351e894353a7650ae0f6e5206ff6b91c8940`
  (content lists the two zip digests).
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms
  `sg-v2.9.10` is the latest release (nothing newer).

**Upstream delta `sg-v2.9.9..sg-v2.9.10`:** 8 commits (`8e3f11a` docs openspec
`fix-sg-sheet-native-dialog`; `8fafb44` fix(sg) Sheet on the native Dialog
layer with desktop title-bar inset (issue #167); `05421d7` fix(sg) Sheet side
panels clear the title-bar band, web/terminal band, top fade (PR #169 review);
`d658bc4` docs openspec `fix-sg-bubble-reactions`; `4bf631b` fix(sg)
BubbleReactions becomes an in-flow flat glass pill row; `23b59b1` fix(sg)
PR #168 review follow-ups; `229b1f8` docs(sg) reconcile PR #168 with Sheet
PR #169 — rule (u), counts 701/76, gate 586, ai-parity 114; `f489391`
chore(release) sg-v2.9.10 version pins, counts and migration notes), **39
files +1519/−181** (verified `git diff --numstat`).

- **Public surface (patch release, no breaking change):** `src/sg/version.ts`
  `SG_VERSION` `"2.9.9"` → `"2.9.10"` (+2/−2); `src/sg/window.ts` +29 adds
  the new named export **`sheetWindowInset`** (returns `{ top }`); it is
  re-exported through the existing `export * from "./window"` in
  `src/sg/index.ts` — `index.ts` diff **empty** (the barrel module was
  already exported, one new named export);
  `src/sg/kit/overlays.tsx` +130/−42: `Sheet` now renders on `nsh/base`
  `Dialog` (`BaseDialog`, the native modal layer; never `nsh/base`
  `BaseSheet`), owns the `popover()` pane, passes a full-window
  `pointerEvents: "box-none"` layer so outside presses reach the native
  backdrop, uses `animation={fullscreen() || side() === "bottom" ? "slide" :
  "fade"}`, keeps controlled `open`/uncontrolled `defaultOpen`
  (`props.open ?? openState()`), wires `onOpenChange` to
  `openState.set(event.open)` + `props.onOpenChange?.(event.open)`, keeps
  every `SheetProps` field unchanged (`open`/`onOpenChange`/`defaultOpen`/
  `side`/`title`/`description`/`icon`/`children`/`footer`/`grabber`/
  `fullscreen`/`width`/`closeLabel`/`accessibilityLabel`/`popupStyle`/
  `backdropStyle`/`testID`), and pads every top-edge panel
  (`topEdge() = fullscreen() || side() !== "bottom"`: fullscreen, top, left,
  right; a bottom panel keeps none) by `20 + topInset()` where
  `desktopChrome = platform.desktop && platform.os !== "web" && platform.idiom
  !== "terminal"` and `sheetWindowInset({ desktop: desktopChrome,
  titleBarHeight: desktopChrome ? titleBar().height : 0, safeTop: insets().top,
  topEdge: topEdge() })` yields 0 for non-top-edge panels, the desktop band
  `windowBarHeight(true, titleBarHeight, 0)` (minimum 44) + safe top on
  desktops, and 0 band + safe top off the desktops; non-finite measurements
  fall back to 0. `Drawer` inherits Sheet. `src/sg/kit/ai.tsx` +86/−39:
  `BubbleReactions` becomes an in-flow flat glass pill row (no
  `position: "absolute"`, no translate, no pinning, no float zIndex; single
  flat pane `width: "fit-content"`, `maxWidth: "100%"`, gap 4, `corners(R.pill)`,
  `token("popover")` + `BLUR.pane`, flat edge recipe; pills wrap and shrink;
  buttons own padding min 28 pt, px 8 / py 4, 13 pt labels, 13 pt tabular
  count, active selected pane inside 2 pt inset); `BubbleContent` alignment
  defaults from `Bubble` through `BubbleAlignContext` (`props.align ??
  parentAlign()`).
- **Tests/docs:** new `src/sg/kit/sheet-native.test.tsx` (11 tests covering
  the Windows 44 pt caption band, macOS 44 pt title bar traffic lights,
  taller native title bar, iOS/Android safe top, right/left/top/bottom
  panels, web no-band, uncontrolled `defaultOpen`, no CSS popup motion) +
  `src/sg/kit/sheet-native.fixture.tsx`; `src/sg/window.test.ts` +1 (3
  checkpoints on `sheetWindowInset`); `overlay-a11y.test.tsx` +12/−2; AI
  tests +91/fixture +57; preview panel tests +28, preview specimen +7/−4;
  `scripts/check-kit-contracts.mjs` +354/−4: rule (t) Sheet 42 probes + 28
  self-test negatives → 567, rule (u) BubbleReactions → **586** self-checks;
  `scripts/check-ai-parity.mjs` +12/−2 (ai-parity **114**);
  `scripts/check-kit-coverage.mjs` 1/1; locales preview-catalog en/zh;
  docs `INTEGRATION.md` +37/−12, `AGENTS.md` +9/−7, `README*` ×12 (5/5);
  archived upstream OpenSpec `2026-12-27-fix-sg-sheet-native-dialog` and
  `2026-12-27-fix-sg-bubble-reactions`; `nsh.json` version lockstep
  2.9.9→2.9.10; `theme/` diff **empty**; `scripts/lint-solid-glass.mjs` diff
  **empty**.
- **Counts:** **701 tests / 76 files** (was 688/75) · 138 Preview entries / 278
  components / 38 modules · contract gate **586** self-checks · ai-parity
  **114** · contrast gate **85** unchanged · nsh runtime 0.11.0 (`02c8f4f`)
  unchanged.

**Keel impact / call-site facts:** no Keel call-site change. `<Sheet` call
sites (grep `web/src`: `screens/sandbox-grants.tsx` ×2, `screens/sandbox-tree.tsx`,
`screens/board/sync.tsx`, `screens/board/automation.tsx` ×3,
`screens/work-navigation.tsx` ×2, `screens/books/bots.tsx` ×2,
`screens/books/teams.tsx` ×2, `screens/books/records.tsx` ×2,
`screens/books/task-panel.tsx`, `books/groups.tsx` ×2,
`board/surface.tsx` ×5, `board/queue.tsx`, `books/run.tsx` ×2,
`ui/kit/components/harness-overlay.tsx` ×2) rely only on `SheetProps`, which is
unchanged; the kit has a thin Sheet adapter `web/src/ui/kit/components/sheet.tsx`
(exports as `./sheet` from `ui/kit/components/index.ts` → `ui/kit/index.ts`);
it imports `Sheet as GlassSheet` from the barrel `web/src/ui/solid-glass.ts`
(`export * from ".../src/sg/index"`) and forwards `open`/`side`/`onOpenChange`/
`title`/`description`/`icon`/`footer`/`width`/`fullscreen`/`closeLabel`/
`accessibilityLabel`/`testID` — all still supported by `SheetProps`, so **no
adapter change** (it passes `open` explicitly; uncontrolled `defaultOpen` is
not part of the Keel adapter surface, unchanged). `grep -rn "BubbleReactions"
web/src` → 0 product hits (only the smoke-test note names it)
(`BubbleContent` is used in `screens/messages.tsx` ×1 and its test, always
with explicit `align="end"`, so unaffected by the alignment default change);
`grep -rn "sheetWindowInset" web/src` → 0 hits (new export available on the
barrel; smoke asserts `typeof solidGlass.sheetWindowInset === "function"` and
its 0/44/52/safe-top behaviour). No product source change, no style override.
Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
`web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and app
version untouched. `docs/releases/*` untouched.

**#657 evidence:** the Sheet title-bar band fix (#167/#657) is verified by
the upstream headless `sheet-native.test.tsx` (Windows/macOS 44 pt band
assertions — reproducible on this host) and Keel's
`openspec/changes/keel-ui-conversation/evidence/issue-657/` (macOS native build
attempt result + web dev host before/after shots at 1280/768/390; on web
`sheetWindowInset` returns 0 band, so the web shots show no-regression, NOT
the band fix). Real Windows native acceptance remains an Owner residual (no
Windows host in this lane; Owner-facing after-shot must come from a Windows
build).

**Gates run:** `cd web && nsh check` exit 0 (`✓ No type errors`);
`cd web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing
`unknown class` warnings only); `nsh test --target tui
src/ui/solid-glass.smoke.test.tsx` → 2 tests passed; `nsh test --target tui
src/ui/kit/components/overlay.test.tsx src/ui/kit/components/s3-b0-prereq.test.tsx`
→ 12 tests passed; `nsh test --target tui src/screens/sandbox-grants.tui.test.tsx`
→ passed; `theme-stock-equivalence` pass; `kit-disposition`/
`solid-glass-imports`/`sg-no-style-override`/`kit-imports`/
`ui-doctrine-lint` self-tests + clean runs; `web-tests-shards --check`;
`site/scripts/check-citations.mjs` + `parity.mjs`; `lint-solid-glass`
self-test 28 checks + `--root web/src/ui/kit` 78 clean + `--root web` 444
clean (the base `9af76a266` tree also reports 444; the earlier sg-bump docs'
443 predates a consumer file added on main, so 444 is the current tree
count); upstream `check-kit-contracts.mjs --self-test` 586 checks;
`check-ai-parity.mjs --self-test` 114 checks; upstream `nsh test
src/sg/kit/sheet-native.test.tsx` → 11 tests; `openspec validate` both
changes; `git diff --check` clean.

**Test adaptation (TUI host):** under the TUI host the native Dialog-layer
Sheet pane takes its content height (the macOS/web full-height panel stays as
measured in #657 evidence), so in `board.tui.test.tsx` a late-arriving Project
row inside the Filters sheet moves the Done footer between the layout read and
the press; `closeFilters` now waits for Done's layout to settle and retries the
press once if the first raced the relayout. No product code change; the close
path (`finishFilterSheetClose`) is unchanged and unit-tested.

**Version refs updated to `sg-v2.9.10`:** `NOTICE` (tag `sg-v2.9.10`, commit
`f489391570e60dddf3bf775f000f484b3807b7fb`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.10`
+ `sgVersion=2.9.10` + fix-patch note + `sheetWindowInset` barrel assertion),
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
OpenSpec current-pin text.
**Visual risk:** none on web (theme identical; `sheetWindowInset` is 0 on
web — no-band-on-web); the native desktop band fix and the BubbleReactions
in-flow layout are real visual changes intended by #167/#657, verified
headless upstream and via web shots (no-regression) with native macOS/Windows
acceptance noted as residual. Not merged; independent review follows.

### 9.9.15 `sg-v2.9.11` docs/CI/chips-only patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.11-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`f489391570e60dddf3bf775f000f484b3807b7fb` (`sg-v2.9.10`, annotated tag
`5964a9591eaf34c2267a876ee2744d19612ea3e3`) →
**`62da121302ab63661b7cd01aef955b597e539438`** (`sg-v2.9.11`, annotated tag
object `8a8f6d24f1a772343cca24c53024f4b4e5fd3397` — `git cat-file -t` = `tag`
→ commit `62da121302ab63661b7cd01aef955b597e539438`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798327191 +0800` (= 2026-12-26T23:19:51Z);
tag message `sg-v2.9.11 — nsh 0.11.1 runtime pin bump (docs/CI/chips-only)`).
One tag lands:

- `sg-v2.9.11` (published 2026-12-26T23:21:42Z; GitHub release `sg-v2.9.11 —
  nsh 0.11.1 runtime pin bump (docs/CI/chips-only)`): 3 assets —
  `nsh-solid-glass-macos-arm64.zip` 22837961 B sha256
  `9e07ffccd93340e19e66c982581de38866a0f584bc2d9c0ebe09e5cf5370d637`,
  `nsh-solid-glass-web.zip` 20108693 B sha256
  `9db2b03b7bb7b89ec66a11375be3a9048842381d5a29ab9cede992299c266369`,
  `SHA256SUMS.txt` 188 B sha256
  `b495ccfdcbc8a5cd9bd9c527f167e19dd9e6ed7a20c8fc8ae03c01c87d975750`.
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms
  `sg-v2.9.11` is the latest release (nothing newer).

**Upstream delta `sg-v2.9.10..sg-v2.9.11`:** 5 commits (`6e90e2d` docs(openspec)
nsh 0.11.1 runtime pin — re-test and move the pin; `6a2c4fa` chore(sg) move the
runtime pin to nsh 0.11.1 (`9b9260c`); `9b22087` docs(sg) PR #170 review — keep
0.11.0 API attribution, hash argument, wording; `ef8b1bb` docs(openspec)
archive nsh-0111-runtime-pin after PR #170; `62da121` chore(release) sg-v2.9.11
version pins, counts and migration notes), **51 files +295/−133** (verified
`git diff --numstat`).

- **Docs/CI/chips-only patch (no production code, no public API, no theme/motion,
  no test-count change):** the sg tree's runtime pin moves from nsh 0.11.0
  (`02c8f4f`) to **nsh 0.11.1** (`9b9260c`): `.github/workflows/ci.yml`
  `version: "0.11.1"`; `scripts/check-nsh-release.mjs` default pinned
  `0.11.1`/`9b9260c` plus optional `[pinnedHash]` argument; README×12 (header
  line, Runtime & release row, "Requires the NSH CLI (`nsh` 0.11.1+)"); AGENTS;
  INTEGRATION; runtime chips in `src/shell/AppShell.tsx`,
  `src/shell/NativeShellDemo.tsx`, `src/shell/UnifiedShellDemo.tsx` and
  `src/preview/specimens/shell.tsx`; `src/pages/platform-facts.ts` comment;
  current-runtime `locales/**` labels; `scripts/check-i18n.mjs` allowlist +
  `App.test.tsx` expectation; research notes (`research/platform-matrix-0.10.md`,
  `liquid-glass.md`, `reactbits.md`, `solid-glass-ai-parity.md`); `nsh.json`
  version lockstep 2.9.10→2.9.11; archived upstream OpenSpec
  `2026-12-27-nsh-0111-runtime-pin/{proposal,specs/runtime-pin/spec,tasks}.md`.
  Per the upstream proposal: nsh 0.11.1 is a fix/performance release that adds
  no API and removes none ("upgrading is a version bump"), the generated 0.11.1
  stubs declare the same 86 `nsh/base` component exports as 0.11.0 (only doc
  comments differ), verified on the 0.11.1 CLI (`nsh check`, 701/701 tests in
  76 files, `nsh build`, `nsh package --target web` 60 chunks).
- **Public surface:** `src/sg/version.ts` `SG_VERSION` `"2.9.10"` → `"2.9.11"`
  (+2/−2) is the only runtime-visible export change; `src/sg/index.ts` diff
  **empty**; **no new export**; all other `src/sg/**` changes are comments
  (nsh 0.11.0 → 0.11.1 wording in `container.ts`, `kit/liquid.tsx`,
  `page-transition.tsx`, `small-window.tsx`, `window.ts`); `sheetWindowInset`
  export and every other public symbol still present.
- **Tests/docs:** no test-count change — **701 tests / 76 files** unchanged ·
  138 Preview entries / 278 components / 38 modules · contract gate **586**
  unchanged · ai-parity **114** unchanged · contrast gate 85 unchanged;
  `theme/` diff **empty**; `scripts/lint-solid-glass.mjs` diff **empty**.

**Keel impact / call-site facts:** no Keel call-site change. `grep -rn
"sheetWindowInset|BubbleReactions|SG_VERSION" web/src` → only the smoke test /
barrel comment / smoke harness (`SG_VERSION` import); 0 product call sites, 0
`sheetWindowInset` product hits, 0 `BubbleReactions` product hits. **sg's own
dev tree now requires nsh 0.11.1+ (its CI/README); Keel's consumption does not
change** — Keel pins its own nsh toolchain (`web/nsh.json`/`web/kit/nsh.json`
require `nsh-extra ^0.11.0`; both `nsh.lock` files resolve `0.11.0`; CI/release
setup-nsh `v0.11.0`; local `nsh 0.11.0 (02c8f4f)`), untouched by this PR (do
NOT bump Keel's nsh pin here). No product source change, no style override.
Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
`web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and app
version untouched. `docs/releases/*` untouched.

**Gates run:** `cd web && nsh check` exit 0 (`✓ No type errors`);
`cd web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing
`unknown class` warnings + `nsh-extra 0.11.0 ships no API record` note only);
`nsh test --target tui src/ui/solid-glass.smoke.test.tsx` → 2 tests passed;
`nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` → 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 444 clean; upstream `check-kit-contracts.mjs
--self-test` 586 checks; `check-ai-parity.mjs --self-test` 114 checks + plain
run; `openspec validate` both changes; `git diff --check` clean.

**Version refs updated to `sg-v2.9.11`:** `NOTICE` (tag `sg-v2.9.11`, commit
`62da121302ab63661b7cd01aef955b597e539438`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.11`
+ `sgVersion=2.9.11` + docs/CI/chips-only note; `sheetWindowInset` barrel
assertion kept), `scripts/kit-disposition.mjs` pin wording, kit comment
current-pin wording, OpenSpec current-pin text.
**Visual risk:** none — theme identical, no product visual source changed
upstream (docs/CI/chips-only); no new evidence dir (no screenshot diff
claimed). Not merged; independent review follows.

### 9.9.16 `sg-v2.9.12` SearchField + progressive-blur ramps patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.12-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`62da121302ab63661b7cd01aef955b597e539438` (`sg-v2.9.11`, annotated tag
`8a8f6d24f1a772343cca24c53024f4b4e5fd3397`) →
**`b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01`** (`sg-v2.9.12`, annotated tag
object `093b77a60d978481c89e8a13c4a542011422f40c` — `git cat-file -t` = `tag`
→ commit `b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798399709 +0800` (= 2026-12-27T19:28:29Z);
tag message `Solid Glass sg-v2.9.12: SearchField + progressive-blur ramps`).
One tag lands:

- `sg-v2.9.12` (published 2026-12-27T19:36:04Z; GitHub release `sg-v2.9.12 —
  SearchField + progressive-blur ramps (band masks, scroll-driven reveal,
  opaque bases)`): 3 assets — `nsh-solid-glass-macos-arm64.zip` 20737887 B
  sha256 `4f5e0e97d473739efb8ab6183be76c4d2037ec74588f049885c3846509b0d6a6`,
  `nsh-solid-glass-web.zip` 20092471 B sha256
  `2247b5644aed1523943828fa42903338a1bf052f505e02f7056180722e2be6f8`,
  `SHA256SUMS.txt` 188 B sha256
  `3367af050b874b41a4f21faac80636e61dac37ad2e1fef676e5e297351365717`.
  `gh release list --repo jixoai/nsh-solid-glass --limit 3` confirms
  `sg-v2.9.12` is the latest release (nothing newer).

**Upstream delta `sg-v2.9.11..sg-v2.9.12`:** 11 commits (`b3fcc6c` release
pins; `6da5842` archive ramps; `a3a33d6` ramps review follow-ups; `19f9511`
ramps docs; `b108fa5` progressive blur band masks / scroll reveal / opaque
base; `aa25b24` + `024cf6e` archive search field; `bb2fa55` SearchField;
`e3913f4` archive screenshots; `704591f` refresh README screenshots;
`3abc330` screenshots openspec), **68 files +2197/−284** (verified
`git diff --numstat`).

- **New public consumer `SearchField` (additive):** `src/sg/kit/consumer.tsx`
  +160/−1 adds `SearchField` and its `SearchFieldLabels` / `SearchFieldProps`
  types; `src/sg/index.ts` adds `SearchField` to the existing consumer
  re-export line and `SearchFieldLabels`/`SearchFieldProps` to its type
  re-export; it is the kit `Input` with a leading search mark, `role="search"`
  (opt-out `textbox`), `accessibilityLabel ?? placeholder ?? "Search"`,
  controlled `value` / uncontrolled `defaultValue`, conditional clear
  `IconButton` (`x`, "Clear search") while clearable+enabled+non-empty with
  focus restore, Escape clears a focused non-empty query via a `forFocus` +
  `overFocused` `keymap` binding (nothing bound when empty/disabled/not
  clearable) and re-focuses after blur from one owned `setTimeout(0)`,
  `Spinner` ("Searching") + `accessibilityState.busy` while `loading`,
  `onSubmit` (`submitBehavior="submit"`, `returnKeyType="search"`), sm/md,
  `disabled`/`autoFocus`/`onFocus`/`onBlur`/`labels`/`testID`/`style`.
- **Progressive-blur ramp rework (`fix-sg-progressive-blur-ramps`, behaviour at
  existing shell call sites):** `src/sg/progressive-blur.tsx` +184/−27:
  `buildRows` now emits the MagicUI four-stop plateau mask per layer k of N
  (weakest first, strongest on the edge; last layer clipped to
  `transparent (N-1)/N%, black 100%`) instead of hard monotone steps — the
  blurred band is smoother. New pure exports `rampMounted` (overflow/always
  mount; fits/off/unmeasured unmount, 1 pt slack), `rampProgress` (0..1 reveal
  progress: top/left `offsetY / height`, bottom/right
  `(contentHeight − offsetY − viewportHeight) / height`, clamped, rounded to
  0.001, `always`→1, off/fit/empty→0) and `rampBaseStyle` (`backgroundColor:
  token("background")` + flat `linear-gradient(token, token)` per host
  surface token), re-exported through the existing `export * from
  "./progressive-blur"` in `src/sg/index.ts` (`index.test.ts` +9).
  `ProgressiveBlur` gains optional `reveal?: () => number` + `dir?: PBDirection`:
  the stack slides via `translate` + `motion(MOTION.base, MOTION.ease,
  "transform, opacity")` (root opacity stays 1 so nested masked backdrops keep
  sampling), and `reveal` progress is exposed as `accessibilityValue.text`
  for headless reads. Hosts adapt: `shell-core.tsx` adds `SidebarBlurBase`
  (opaque underlay rendered before the nav Scroll) and `useSidebarBlur`
  `mounted()`/`progress()`, `SidebarBlurRamps` stays mounted while overflow and
  passes `reveal`/`dir`; `layout.tsx`, `native-shell.tsx`, `unified-shell.tsx`
  pass a `base` callback only on the in-app token-fill + `backdropFilter` path
  (skipped on floating canvas, Mica, native material and
  `!backdropBlurAvailable()`); `preview/panel.tsx` switches its rail to
  `rampMounted`/`rampProgress` + `rampBaseStyle` base layers. Tests updated
  (`progressive-blur.test.ts`, `sidebar-blur.test.tsx`, `shell-parity.test.tsx`,
  `preview/panel.test.tsx`, `index.test.ts`, + `src/sg/kit/search-field.test.tsx`
  + fixture).
- **Tests/contracts:** 715 tests / 77 files (from 701 / 76), 139 Preview
  entries / 279 components / 38 modules (from 138 / 278 / 38), state matrix
  60/98/158; contract gate **640** self-checks (rule (v) SearchField 586 → 598;
  rule (w) ramps 598 → 640); ai-parity **114** unchanged; contrast gate 85
  unchanged; `theme/` and `scripts/lint-solid-glass.mjs` diffs **empty**.
  Upstream archived OpenSpec `2026-12-28-feat-sg-search-field` and
  `2026-12-28-fix-sg-progressive-blur-ramps`; README/screenshot refresh is
  docs-only.

**Behaviour at Keel's existing call sites (honest assessment):** Keel consumes
`NativeShell` (product `web/App.tsx` with `floatingCanvas`,
`nativeGlass={false}`, `mobileNav`, `contentMode="fill"`; embeds/harnesses) and
`AppShell` (KitGallery `web/kit` + smoke harness) plus `UnifiedShell` only
through the barrel; no product file names `ProgressiveBlur` or the new
`SearchField`/`ramp*` helpers (`web/src/**` has zero product hits). Because the
pinned shell source now renders the reworked ramps, **existing shell screens
receive**: (1) smoother MagicUI band-mask ramps instead of the old hard-step
masks (web/Windows/Linux; native macOS sidebar material unchanged), (2)
scroll-driven translate reveal for sidebar/rail ramps (ramps stay mounted while
the nav overflows, slide in/out with scroll, opacity stays 1), (3) an opaque
`rampBaseStyle` underlay behind nav rows **only** on the in-app token-fill +
blur path — on Keel's product `NativeShell` with `floatingCanvas` +
`nativeGlass={false}` the sidebar base is skipped on the floating canvas (the
chrome owns the surface) and only the drawer path may take it; the
`web/App.tsx` product chrome is not visually repainted by Keel, it inherits
upstream's intended dark-mode white-haze fix. No `SearchField` is wired into
any Keel surface (product call-site migration is out of scope for a pin bump;
`web/src/screens/command-palette` and session-list search keep their existing
fields). No Keel test asserts blur/ramp geometry (`grep "sidebar-blur|blur-base|
rail-blur|ProgressiveBlur" web/src --include='*.test.*'` → 0 test hits (only the smoke test's comments/assertions on the pure ramp helpers; no test asserts shell blur/ramp layout geometry); the `native-sidebar` TUI
tests assert bg `null`/shell visibility only), so no Keel test adaptation is
expected; if the TUI suite surfaces any ramp-related breakage it is recorded
here rather than weakening assertions. The progressive-blur ramp rework is a
real visual change for existing `NativeShell`/`AppShell`/`UnifiedShell` call
sites that cannot be screenshot-verified in this bump (no new evidence dir;
theme sha unchanged; upstream ran headless + Chromium pixel probes and its own
shell-parity/sidebar-blur tests; a native macOS re-capture of upstream
screenshots remains an upstream follow-up). Residual: native macOS/Windows
ramp-look acceptance and Keel visual evidence are not claimed here.

**Keel impact / call-site facts:** no product source change, no style override,
no new evidence dir. `grep -rn "SearchField\|rampMounted\|rampProgress\|
rampBaseStyle" web/src` → smoke test/harness assertions only (the new
`SearchField` presence/pure checks in `web/src/ui/solid-glass.smoke.test.tsx`);
0 product hits. **sg's dev tree still requires nsh 0.11.1+ (its CI/README);
Keel pins its own nsh toolchain** (`web/nsh.json`/`web/kit/nsh.json` require
`nsh-extra ^0.11.0`; both `nsh.lock` files resolve `0.11.0`; CI/release
setup-nsh `v0.11.0`), untouched by this PR (do NOT bump Keel's nsh pin here).
Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
`web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release and app
version untouched. `docs/releases/*` untouched. Note: the local `nsh --version`
on this machine resolved to `nsh 0.11.1 (9b9260c)` during this bump (an
environment fact, not a Keel pin change; the committed `web/nsh.lock` stays
`0.11.0`).

**Gates run (this bump):** `cd web && nsh check` exit 0 (`✓ No type errors`);
`cd web/kit && nsh check` exit 0 (`✓ No type errors`; pre-existing
`unknown class` warnings + `nsh-extra 0.11.0 ships no API record` note only);
`nsh test --target tui src/ui/solid-glass.smoke.test.tsx` → 2 tests passed;
`nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` → 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 444 clean; upstream `check-kit-contracts.mjs
--self-test` 640 checks; `check-ai-parity.mjs --self-test` 114 checks + plain
run; `openspec validate` both changes; `git diff --check` clean.

**Version refs updated to `sg-v2.9.12`:** `NOTICE` (tag `sg-v2.9.12`, commit
`b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.12`
+ `sgVersion=2.9.12` + SearchField/ramp note + `SearchField`/`rampMounted`/
`rampProgress`/`rampBaseStyle`/band-mask assertions; `sheetWindowInset` barrel
assertion kept), `scripts/kit-disposition.mjs` pin wording, kit comment
current-pin wording, OpenSpec current-pin text.
**Visual risk:** existing shell ramps change by design (MagicUI band masks,
scroll-driven reveal, opaque base on token-fill+blur paths); dark-mode ramp
white haze is the upstream-reported fix; theme token file identical. Not
merged; independent review follows.

### 9.9.17 `sg-v2.9.13` SearchField accessible-name fallback patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.9.13-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01` (`sg-v2.9.12`, annotated tag
`093b77a60d978481c89e8a13c4a542011422f40c`) →
**`9de0132ca0fc5221f29ffa6a5adb12e825d94c00`** (`sg-v2.9.13`, annotated tag
object `e5c99ee10a55d8d2b36410371c2941534cbc27fd` — `git cat-file -t` = `tag`
→ commit `9de0132ca0fc5221f29ffa6a5adb12e825d94c00`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798413511 +0800` (= 2026-12-27T23:18:31Z);
tag message `Solid Glass sg-v2.9.13: SearchField accessible-name fallback for
empty label/placeholder (PR #174)`). One tag lands:

- `sg-v2.9.13` (published 2026-12-27T23:20:00Z; GitHub release `sg-v2.9.13 —
  SearchField accessible-name fallback for empty label/placeholder`): 3
  assets — `nsh-solid-glass-macos-arm64.zip` 20737952 B sha256
  `3d4b84e9d715a428b4b5bbed2db42032cf44de071587f437cefaf0423a056cfd`,
  `nsh-solid-glass-web.zip` 20092514 B sha256
  `895fcdf853aa47dff4ab6f321bd5f3570b1b1414416463581de578eae7a62d88`,
  `SHA256SUMS.txt` 188 B sha256
  `3c1fe94cad3e3637fba4241c9d922b9a4003a25d50d0a821a2cd335cc2d79d11`.
  `gh release view sg-v2.9.13 --repo jixoai/nsh-solid-glass` confirms
  `sg-v2.9.13` is the latest release (nothing newer).

**Upstream delta `sg-v2.9.12..sg-v2.9.13`:** 5 commits (`9de0132` release
pins; `26c5135` review P3 wording — `fieldLabel()` trim wording and archive
task ticks; `483d812` archive `fix-sg-search-label-fallback` after PR #174;
`ef7b72c` `SearchField` accessible-name fallback; `ed17cb3` fix
current-release `SG_VERSION` sentences in `AGENTS.md` to `sg-v2.9.12`),
**23 files +138/−56** (verified `git diff --numstat`).

- **`SearchField` accessible-name fallback (the only production change):**
  `src/sg/kit/consumer.tsx` +6/−2 adds the `fieldLabel()` helper
  (`props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
  "Search"`) and passes `accessibilityLabel={fieldLabel()}`; the JSDoc notes
  an empty or whitespace-only label or placeholder counts as absent. Empty and
  whitespace-only strings now count as absent and fall through to the next
  source; non-empty labels and placeholders keep the same precedence and are
  trimmed at their ends. No new prop, no label-fallback change beyond the
  documented chain, no public API/theme/motion/runtime change;
  `src/sg/version.ts` `SG_VERSION` `"2.9.12"` → `"2.9.13"`; `src/sg/index.ts`
  diff empty (no new export).
- **Tests/fixtures and contract gate:** `src/sg/kit/search-field.fixture.tsx`
  +2/0 adds `search-empty-placeholder` (placeholder `""`) and
  `search-blank-placeholder` (placeholder `"   "`);
  `src/sg/kit/search-field.test.tsx` +5/0 asserts both name themselves
  `"Search"`; `scripts/check-kit-contracts.mjs` +6/−4 tightens rule (v) to
  require the `fieldLabel()` helper and its trim chain (`const fieldLabel =
  () => props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
  "Search"` and `accessibilityLabel={fieldLabel()}`), extends the self-test
  negative fixture with an `??` chain, and adds a prose sentence on
  empty/whitespace fall-through; rule (v) stays 12 probes + 12 self-test
  cases → **640** self-checks; ai-parity **114** unchanged; contrast gate 85
  unchanged; `theme/` and `scripts/lint-solid-glass.mjs` diffs **empty**;
  archived upstream OpenSpec `2026-12-28-fix-sg-search-label-fallback`
  (proposal + specs + tasks); docs README×12 / AGENTS / INTEGRATION are
  docs-only. Counts stay 715 tests / 77 files · 139 Preview entries / 279
  components / 38 modules · state matrix 60/98/158.

**Behaviour at Keel's existing call sites (honest assessment):** `SearchField`
is exported from the pinned barrel but has **zero Keel product call sites**
(`grep -rn "SearchField" web/src` → only `web/src/ui/solid-glass.smoke.test.tsx`
comments/`typeof solidGlass.SearchField === "function"`; product hits 0).
The accessible-name fallback only takes effect when a consumer passes an empty
or whitespace-only `accessibilityLabel`/`placeholder`, and no Keel surface
does — so **no Keel product or test change is expected** from this patch. The
prior `sg-v2.9.12` progressive-blur ramp rework remains a real visual change
at existing `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur` call
sites (see §9.9.16); this bump does not alter that assessment, and no new
visual evidence dir is created here. The smoke test asserts `SG_VERSION`
`"2.9.13"`, `sgVersion=2.9.13`, keeps the existing `sheetWindowInset`,
`SearchField` presence and ramp-helper/band-mask assertions, and documents the
new fallback in comments (the component function is not rendered in the smoke
test, so no non-vacuous runtime assertion for `fieldLabel()` is added here
without rendering `SearchField`; the upstream `search-field.test.tsx` covers
the behaviour on the pinned tree). Residual: native macOS/Windows ramp-look
acceptance from §9.9.16 remains a follow-up; `SearchField` product adoption
remains out of scope for a pin bump.

**Keel impact / call-site facts:** no product source change, no style
override, no new evidence dir, no component migrated; disposition partition
unchanged (consumed=46/migrating=1/retained=0/waiting=0). **sg's dev tree
still requires nsh 0.11.1+; Keel's own nsh pin is untouched** (`nsh-extra
^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`; both `nsh.lock` files resolve
`0.11.0`; CI/release setup-nsh `v0.11.0`). Keel theme sha unchanged
(`e288bd5b7f0791ba383a093cfd7ca942afe77e2c92dcb47f7aaa9524a76d8378`).
`web/nsh.json`, `web/kit/nsh.json`, both `nsh.lock` files, CI/release, app
version and `docs/releases/*` untouched.

**Gates run (this bump):** `cd
web && nsh check` exit 0 (`✓ No type errors`); `cd web/kit && nsh check` exit
0 (`✓ No type errors`); `nsh test --target tui src/ui/solid-glass.smoke.test.tsx`
2 tests passed; `nsh test --target tui src/ui/kit/components/overlay.test.tsx
src/ui/kit/components/s3-b0-prereq.test.tsx` 12 tests passed;
`theme-stock-equivalence` pass; `kit-disposition`/`solid-glass-imports`/
`sg-no-style-override`/`kit-imports`/`ui-doctrine-lint` self-tests + clean
runs; `web-tests-shards --check`; `site/scripts/check-citations.mjs` +
`parity.mjs`; `lint-solid-glass` self-test 28 checks + `--root web/src/ui/kit`
78 clean + `--root web` 444 clean; upstream `check-kit-contracts.mjs
--self-test` 640 checks; `check-ai-parity.mjs --self-test` 114 checks + plain
run; `openspec validate` both changes; `git diff --check` clean.

**Version refs updated to `sg-v2.9.13`:** `NOTICE` (tag `sg-v2.9.13`, commit
`9de0132ca0fc5221f29ffa6a5adb12e825d94c00`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.9.13`
+ `sgVersion=2.9.13` + fallback note + `SearchField` presence/ramp assertions
kept), `scripts/kit-disposition.mjs` pin wording, kit comment current-pin
wording, OpenSpec current-pin text.
**Visual risk:** no visual change in this patch (one accessible-name
fallback on an unused-in-Keel component); the `sg-v2.9.12` ramp rework
inventory remains §9.9.16. Not merged; independent review follows.

### 9.9.18 `sg-v2.10.0` progressive-blur removal (breaking), SmallWindow material + drag, Android blur-less + onBack, demo GitHub link minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.10.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`9de0132ca0fc5221f29ffa6a5adb12e825d94c00` (`sg-v2.9.13`, annotated tag object
`e5c99ee10a55d8d2b36410371c2941534cbc27fd`) →
**`33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c`** (`sg-v2.10.0`, annotated tag
object `f751dba6abe3f5cb35c5f056757b4bf2b6f9c19e`; `git cat-file -t` = `tag` →
commit `33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798490350 +0800` (= 2026-12-28T19:39:10Z);
tag message `sg-v2.10.0 — progressive-blur regression fix (removes injected
band-base Views + breaking rampBaseStyle removal), SmallWindow floating-canvas
material + drag, Android always blur-less + shell onBack, demo GitHub link`).
One tag lands:

- `sg-v2.10.0` (published 2026-12-28T20:42:18Z; GitHub release
  `sg-v2.10.0 — Progressive-blur regression fix, SmallWindow floating-canvas
  material + drag, Android always blur-less + shell onBack, demo GitHub link`;
  `gh release view sg-v2.10.0 --repo jixoai/nsh-solid-glass` confirms it is the
  latest release): 3 assets — `nsh-solid-glass-macos-arm64.zip` 20740730 B
  sha256 `49cfa68e20fad158f69a9e1c141a2e10922650755d5649815537624b777fc071`,
  `nsh-solid-glass-web.zip` 20117933 B sha256
  `6a8b87631dc60b3515db2b54d64ec184e39af54eef8e67171a7c28e413a01a49`,
  `SHA256SUMS.txt` 188 B sha256
  `97935f4259efb4cfec98906388dd8849e8833f91a6e915fa8393ea3b3f954ff3`.

**Upstream delta `sg-v2.9.13..sg-v2.10.0`:** 22 commits (4 merged PRs since:
#181 `fix-sg-progressive-blur-regression`, #180 `fix-sg-small-window-material`,
#179 `fix-shell-android-back-fallback`, #178 `feat-sg-github-link`, plus #177
`research-macos-blur-sampling` docs), **113 files +3563/−993** (verified
`git diff --numstat`). `src/sg/version.ts` `SG_VERSION` `"2.9.13"` → `"2.10.0"`;
`src/sg/index.ts` diff **empty** (no new barrel export); `theme/` and
`scripts/lint-solid-glass.mjs` diffs **empty**.

- **Breaking removal (PR #181 `fix-sg-progressive-blur-regression`):** public
  `rampBaseStyle` (public barrel export in sg-v2.9.12–v2.9.13) is **removed**,
  together with `SidebarBlurBase` and every injected opaque band-base overlay
  View (`preview-rail-blur-base-*`, `*-sidebar-blur-base-*`, `pb-stage-base`,
  `pb-edges-base-*`, `layout-blur-base-*`, `preview-blur-base`); per-shell
  `railBlurBase`/`sidebarBlurBase` helpers are gone. Host surfaces ground
  themselves internally through `src/sg/ground.tsx` (`groundedFill`/
  `groundedSurface`, `PageGroundProvider`/`pageGround()`, `PageStack.ground`),
  painting the opaque `background` ground plus pale token layers on the same
  element as the pane's `backdropFilter`; `ProgressiveBlur`/`buildRows` and
  `rampMounted`/`rampProgress` remain exported. Upstream INTEGRATION §6 carries
  the migration note (`{ backgroundColor: token("background"), backgroundImage:
  layers.map((l) => \`linear-gradient(${l}, ${l})\`).join(", "), backdropFilter:
  BLUR.pane }`). Rule (w) rewritten: 61 probes + 55 self-test cases → **705**
  self-checks.
- **SmallWindow floating-canvas material + whole-surface drag (PR #180
  `fix-sg-small-window-material`):** macOS `sidebar` behindWindow on every
  version, Windows Acrylic per-view host blur / Mica 40% wash, iOS `regular` +
  `BLUR.pane`, web 78% + `BLUR.pane`, opaque fallback; frame finish inset-only;
  additive `windowDrag?: boolean` on both roots (default `true`); Preview
  specimen gains a desktop `Open as a native window` action. Exported helper
  values/look change (`smallWindowMaterial()` washAlpha 0 native / 0.4 Mica /
  0.78 web / 1 fallback; `smallWindowTint()` always `undefined`); rule (h) →
  691.
- **Android always blur-less + opaque non-native drawer/overlay fallback +
  shell `onBack` (PR #179 `fix-shell-android-back-fallback`):** new internal
  `src/sg/blur-gate.ts`; Android draws no `backdropFilter`/`glassEffect` at any
  API level in nsh 0.11.1 (longbridge/nsh#8715); **public type change:
  `SmallWindowTier` narrows and drops `"android"`**, `smallWindowTier()`
  returns `"fallback"` for Android; non-native drawer/overlay sidebars paint
  one opaque `nativeSidebarTint(true)`/`sidebarFill(true)` layer (web
  included); additive `onBack?: () => boolean` on `AppShell`/`NativeShell`/
  `UnifiedShell`; rule (x) 41 probes + 36 self-test cases → 676 (rebased with
  (h)/(w) → 691/705).
- **Demo GitHub link (PR #178 `feat-sg-github-link`):** demo-only
  `src/shell/GitHubLink.tsx` top-right entry, `nsh.json`
  `capabilities.openUrl`; additive `IconName` union member `github` (Lucide
  table). PR #177 records macOS masked-blur sampling research docs only.
- **Counts:** 715 tests / 77 files · 139 Preview entries / 279 components / 38
  modules · state matrix 60/98/158 · contract gate **705** self-checks ·
  ai-parity **114** · contrast gate 85; sg dev tree nsh **0.11.1 (9b9260c)** —
  Keel's own nsh pin untouched (`nsh-extra ^0.11.0` in
  `web/nsh.json`/`web/kit/nsh.json`; both `nsh.lock` files resolve `0.11.0`;
  CI/release setup-nsh `v0.11.0`).

**Keel impact / call-site facts (greps on `origin/main` `0a6fb68dc` + this
branch):**

- `rampBaseStyle` / `SidebarBlurBase` / `railBlurBase` / `sidebarBlurBase`:
  `web/src` hits **only** `web/src/ui/solid-glass.smoke.test.tsx` (the old
  `typeof solidGlass.rampBaseStyle === "function"` + `rampBaseStyle(["#2a2a2a"])`
  assertions, lines 341–391 on base). No product call site exists in `web/src`.
  The smoke test now drops those assertions, keeps `rampMounted`/`rampProgress`,
  and documents the breaking removal. A re-introduced export would not be
  caught by a smoke `undefined` check (`export *` mirrors upstream), so the
  removal is recorded in comments, not asserted absent.
- `SmallWindowTier` / `smallWindowTier` / `SmallWindow`: only
  `web/src/ui/solid-glass.smoke.harness.tsx` and `web/src/ui/solid-glass.smoke.test.tsx`;
  product hits **0**. The smoke test adds `smallWindowTier({ os: "android" })`
  → `"fallback"` (and with `version: "35"`) while keeping the existing
  macos/windows/web/linux cases.
- `onBack`: the additive shell prop is optional and Keel's shell JSX call
  sites (`web/src/embed/chat-view.harness.tsx`, `web/src/screens/board/harness.tsx`)
  pass no `onBack`; existing Keel `onBack` identifiers in `screens/**` are
  local callbacks, not shell props. No call-site change.
- `IconName` `github`: additive. Keel's `web/src/ui/icons.tsx` defines its own
  56-name `IconName` and `web/src/ui/kit/components/icon-alias.ts`
  (`Record<IconName, GlassIconName>`) maps every Keel name directly; a new
  upstream `github` member does not affect the mapping or its exhaustiveness
  test. No `github` Keel icon added.
- `src/sg/index.ts` diff empty; `SG_VERSION` is the only runtime-visible
  version change; no Keel barrel/API adaptation.

**Visual risk / honest assessment:** this is the first sg release since
`sg-v2.9.13` with real visual changes at existing shell call sites (grounded
host surfaces replacing injected band bases, SmallWindow material, Android
blur-less, non-native overlay fallbacks). Keel's product code passes no removed
or changed props; the visual effect comes from the pinned shell source
(`NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur`) and is subject to
native macOS/Windows + Keel screenshot acceptance as recorded in §9.9.16. No
new evidence dir is created in this pin bump; no component migrated; no style
override; disposition partition unchanged
(consumed=46/migrating=1/retained=0/waiting=0).

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`node site/scripts/check-citations.mjs`, `node site/scripts/parity.mjs`,
`openspec validate keel-sg-component-migration --strict`,
`openspec validate app-shell --type spec --strict`, `git diff --check`, and
the Solid Glass smoke test + `nsh check` where the local worktree supports it.

**Version refs updated to `sg-v2.10.0`:** `NOTICE` (tag `sg-v2.10.0`, commit
`33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.10.0`
+ `sgVersion=2.10.0` + breaking-removal note + Android tier assertions),
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
OpenSpec current-pin text. Not merged; independent review follows.

### 9.9.19 `sg-v2.11.0` Collapsible framed/bare faces minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.11.0-bump`)

**Pin:** `third_party/nsh-solid-glass` gitlink
`33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c` (`sg-v2.10.0`, annotated tag object
`f751dba6abe3f5cb35c5f056757b4bf2b6f9c19e`) →
**`84603cc74ee7eaf14e57a190e3c4c388d7f6b813`** (`sg-v2.11.0`, annotated tag
object `d1cde3bec1d0fba44b95d57261a3842a4d49ebfb`; `git cat-file -t` = `tag` →
commit `84603cc74ee7eaf14e57a190e3c4c388d7f6b813`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798556002 +0800` (= 2026-12-29T14:53:22Z);
tag message `sg-v2.11.0 — Collapsible framed/bare faces (PR #186,
jixoai/keel#713 Q7): additive optional variant framed|bare, concentric single
outer face, bare variant for embedding`). One tag lands:

- `sg-v2.11.0` (published 2026-12-29T15:06:30Z; GitHub release
  `sg-v2.11.0 — Collapsible framed/bare faces (single outer face + bare variant
  for embedding)`; 3 assets): `nsh-solid-glass-macos-arm64.zip` 20751812 B
  sha256 `3feaea2b06f740d6e80bed77ac54919c798903f04096d1c9f9cb384cfb3630db`,
  `nsh-solid-glass-web.zip` 20132840 B sha256
  `26a816d9b16a1d841db55b6764f73437d07e58291fd996a28483eaff90cb0d96`,
  `SHA256SUMS.txt` 188 B sha256
  `e1442909b19e0622ae08b207758ae7972420ade4f4fb05bee5ae39a34815dd73`.

**Upstream delta `sg-v2.10.0..sg-v2.11.0`:** 11 commits (PR #186
`fix-sg-collapsible-bare` + archived upstream OpenSpec `fix-sg-collapsible-bare`
+ docs/screenshots/archive), **53 files +884/−154** (verified
`git diff --stat`). `src/sg/version.ts` `SG_VERSION` `"2.10.0"` → `"2.11.0"`;
`src/sg/index.ts` diff **empty** (no new barrel export; `export * from
"./kit/navigation"` already carried the module, so the new type
`CollapsibleVariant` — line 1207 of `src/sg/kit/navigation.tsx` — is exported
through the existing barrel without a diff); `theme/` and
`scripts/lint-solid-glass.mjs` diffs **empty**; `nsh.json` only bumps version
`2.10.0` → `2.11.0`; sg dev tree nsh 0.11.1 (`9b9260c`) unchanged.

- **Additive `Collapsible` `variant` (PR #186, jixoai/keel#713 Q7):**
  `CollapsibleVariant = "framed" | "bare"`; `CollapsibleProps.variant?:
  CollapsibleVariant` (optional, default `"framed"`). `"framed"` draws one
  `panel()` face at the root with `padding: COLLAPSIBLE_FRAME_INSET` (6) and
  the trigger row concentric `corners(concentric(R.card, 6))` = 8; icon tile
  `concentric(8, 1)` = 7; the row paints no ring. `"bare"` adds no root panel,
  padding, ring or corners; the row takes `corners(R.control)` = 11 for
  embedding inside a caller `Card` or dialog (single outer face; fixes the
  nested-frame visual regression reported as #713 Q7). Stored props, a11y
  (`role="button"`, `expanded`), content mount and motion are unchanged. Rule
  (y) 11 probes + 11 self-test cases → **724** self-checks; preview fixture
  gains `framed`/`bare` variants; 717 tests / 77 files (unchanged file count
  with the fixture/test additions).
- **Counts:** 717 tests / 77 files · 139 Preview entries / 279 components / 38
  modules · state matrix 60/98/158 · contract gate **724** self-checks · ai-
  parity 114 · contrast gate 85; `src/preview/manifest.ts` adds the two
  Collapsible variants.

**Keel impact / call-site facts (greps on this branch):**

- `Collapsible` product call sites in `web/src`: `screens/settings.tsx` 5
  (`model-advanced` 6055 framed in `ModelMetadataDialog`; `settings-advanced`
  6314, `settings-models-diagnostics` 6414, `settings-plugin-diagnostics` 6956,
  `settings-update-advanced` 7945 → `variant="bare"`), `screens/plugins.tsx`
  1 (`plugin-detail-*`, inside a `Card` — evaluated, not changed in this bump:
  a bare variant is a candidate follow-up; the detail row is a Card-hosted
  disclosure but the bump's scope is the upstream-recommended settings sites),
  `screens/board/task.tsx` 1 (`board-task-copy-error-panel-*`, inside a
  `CopyRow` row, not a `Card`; keeps framed), `screens/messages.tsx` 2
  (`turn-error-detail` inside the `turn-error-banner` `Card`, `segment` fold
  inside the message column — evaluated, not changed in this bump),
  `surfaces/image/index.tsx` 1 (`image-negative-toggle` inside the image
  panel's `CardContent` — evaluated; not in scope), `ui/kit/components/harness-container.tsx`
  1 (kit harness, standalone, keeps framed), `web/src/open-intelligent/catalog/sections-navigation.tsx`
  2 (demo catalog of a separately vendored layer; untouched). `settings.tsx`
  4 Card-hosted disclosures now pass `variant="bare"` (single outer face),
  `model-advanced` keeps the default `framed` (dialog FieldGroup, no outer
  `Card`). No other product file is changed in this bump.
- `scripts/kit-disposition.mjs` pin wording updated (`/sg-v2.11.0` appended to
  the pinned-surface lists); disposition partition unchanged
  (consumed=46/migrating=1/retained=0/waiting=0).
- No theme/nsh/motion change; Keel's own nsh pin untouched (`nsh-extra
  ^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock` resolve
  `0.11.0`, CI/release setup-nsh `v0.11.0`).

**Visual risk / honest assessment:** `framed` (the default and all unchanged
call sites) keeps the same face but the trigger row radius moves from raw 9 to
concentric 8 (and the icon tile from 8 to 7) — a 1 pt visual delta on every
`framed` disclosure; `bare` is a new opt-in face on the 4 migrated settings
disclosures (no own panel/padding/ring, row 11). The pre-existing `framed`
callers outside `settings.tsx` keep one panel face (unchanged structure), so
no cross-page restyle is introduced. No screenshot evidence dir is created in
this bump; the smoke test asserts the geometry in the TUI host (see §9.9.19
gates).

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`cd web && nsh check`, `nsh test --target tui src/ui/solid-glass.smoke.test.tsx`,
`scripts/kit-size-lint.mjs --web web`, `scripts/kit-icon-lint.mjs --web web`,
`scripts/kit-imports.mjs --web web`, `scripts/kit-disposition.mjs --web web`
(+ `--self-test`), `scripts/solid-glass-imports.mjs --web web`,
`scripts/sg-no-style-override.mjs --web web`, `scripts/theme-stock-equivalence.test.mjs`,
`scripts/ui-doctrine-lint.mjs --web web`, `scripts/web-tests-shards.mjs --check`,
`git diff --check`, `node site/scripts/check-citations.mjs` (lock updated for the
`settings.tsx:7139` shift), `openspec validate keel-sg-v2.11.0-bump --strict`.

**Version refs updated to `sg-v2.11.0`:** `NOTICE` (tag `sg-v2.11.0`, commit
`84603cc74ee7eaf14e57a190e3c4c388d7f6b813`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION=2.11.0`
+ `sgVersion=2.11.0` + Collapsible faces test + `Collapsible` assertion),
`web/src/ui/solid-glass.collapsible.harness.tsx` (new),
`web/src/ui/kit/components/collapsible.tsx` (header + `CollapsibleVariant`
re-export), `scripts/kit-disposition.mjs` pin wording, kit comment current-pin
wording, `s3-b0-*`/proposal/tasks/spec current-pin text, `openspec/specs/app-shell/spec.md`
(1 line), `keel-native-header-actions/design.md` (current pin), plus the new
change `keel-sg-v2.11.0-bump`. Not merged; independent review follows.

### 9.9.20 `sg-v2.12.0` PreviewPanel bay scroll + container-layer modals + ChartStatCard minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.12.0-bump`, jixoai/keel#737)

**Pin:** `third_party/nsh-solid-glass` gitlink
`84603cc74ee7eaf14e57a190e3c4c388d7f6b813` (`sg-v2.11.0`, annotated tag object
`d1cde3bec1d0fba44b95d57261a3842a4d49ebfb`) →
**`fd32d9d7fefdae4096f728d504c0e00458bce9db4`** (`sg-v2.12.0`, annotated tag
object `88ed0b9cc0a36e8656052305aae4533211626601`; `git cat-file -t` = `tag` →
commit `fd32d9d7fefdae4096f728d504c0e00458bce9db4`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798632163 +0800` = 2026-12-30T12:02:43Z;
tag message `sg-v2.12.0 — PreviewPanel bounded bay scroll + container-layer
modals (#189, PR #191); ChartStatCard traceable statistics card (#190, PR
#192)`). One tag lands:

- `sg-v2.12.0` (published 2026-12-30T12:08:33Z; GitHub release; 3 assets):
  `nsh-solid-glass-macos-arm64.zip` 20753754 B sha256
  `00516c48098f03e48d6c5e5709ca0f079b4562d77060ec97ae435387814f15d9`,
  `nsh-solid-glass-web.zip` 20137175 B sha256
  `3ef1bd169bb69703509eab8545147b71fca39bee906089cf929c1303d9fea48d`,
  `SHA256SUMS.txt` 188 B sha256
  `78a19dc691bf2ac436a0574cebd4997862028111916d8fa316219035802b0836`.

**Upstream delta `sg-v2.11.0..sg-v2.12.0`:** 9 commits / **47 files
+3166/−214** (PR #191 `fix-sg-preview-bay-scroll-and-scoped-dialog`, PR #192
`feat-sg-chart-stat-card`, release pin commit `fd32d9d`). `src/sg/version.ts`
`SG_VERSION` `"2.11.0"` → `"2.12.0"`; `src/sg/index.ts` adds
`ChartStatCard`/`buildUsageSeriesWindow`/`usagePointsFromSeries`/`utcDayKey`/
`utcDayStartMs` + 4 types (`DialogLayer` already exported through the existing
`export * from "./kit/overlays"`); `theme/` and
`scripts/lint-solid-glass.mjs` diffs **empty**; `nsh.json` only bumps version
`2.11.0` → `2.12.0`; sg dev tree nsh 0.11.1 (`9b9260c`) unchanged.

- **PreviewPanel bounded bay scroll (PR #191, issue #189):** `BAY_MIN_HEIGHT =
  170` / `BAY_MAX_HEIGHT = 420`; the `well()` View clamps `minHeight:
  BAY_MIN_HEIGHT` and caps `maxHeight: BAY_MAX_HEIGHT` with `overflow:
  "hidden"`, holds an inner `Scroll` `${prefix}-bay-scroll` (content `minHeight:
  BAY_MIN_HEIGHT`, padding 24); root/mid row/right column bounded flex chain
  (`flexGrow: 1, flexShrink: 1, minHeight: 0`); wide rail natural height (no
  `alignSelf: stretch` / inner `flex: 1`, `maxHeight: 540`). Short hosts floor
  the bay at 170 pt; tall hosts (764–900 pt pages) scroll inside the well.
- **Additive `layer?: DialogLayer` (`"window" | "container"`, default
  `"window"`)** on `Dialog`/`ConfirmDialog`/`AlertDialog`/`Sheet` (PR #191):
  `"container"` renders `ScopedDialog`/`ScopedSheet` as an in-tree absolute
  layer filling the nearest positioned ancestor (`position: "relative"` host),
  same pane/backdrop/role/name/description/close/testIDs, focus header
  Close/Cancel, Escape keymap while open, backdrop press reports
  `onOpenChange(false)`, `ScopedSheet` `insetWindow={false}` (no desktop
  title-bar band), container layer ignores `animation`. Boundary: nsh 0.11.1
  has no scoped modal host (`crates/nsh-core/src/core/focus.rs`
  `focus_opened_modals`/`tab_neighbor`, web `scopeFocus`; no focused-node
  accessor) — no Tab trap/focus restore/aria-modal inerting; upstream follow-up
  tracked on nsh-solid-glass#189 (no issue filed in `longbridge/nsh`).
- **`ChartStatCard` (PR #192, issue #190):** 39th public module
  `src/sg/kit/stats.tsx`; whole-card `role="button"`, 40 pt no-axis Canvas mini
  stacked bars, read-only detail `Dialog`, `points === undefined` renders
  nothing, all-zero window shows the empty hint; pure UTC-day helpers
  (`buildUsageSeriesWindow` zero-fills omitted days, duplicate days merge by
  summing, non-finite clamps; `usagePointsFromSeries`; `utcDayKey`/
  `utcDayStartMs`); types `ChartStatCardProps`/`ChartStatCardLabels`/
  `UsageSeriesBucket`/`UsageSeriesPoint`.
- **Counts:** 731 tests / 78 files · 140 Preview entries / 280 components / 39
  modules · state matrix 61/99/160 · contract gate **782** self-checks (rule
  (z) 32 probes + 25 self-test cases → 749; rule (aa) 46 probes + 33 self-test
  cases → 782) · ai-parity 114 · contrast gate 85.

**Keel wiring (issue #737):**

- `web/src/ui/kit/components/{dialog,alert-dialog,sheet}.tsx` add the additive
  `layer?: DialogLayer` prop (type imported from `../../solid-glass`), forwarded
  to the sg component; default `"window"` unchanged; docs in each header.
- `web/kit/preview/components-canvas.tsx`: `PreviewWindowOverlay` renders the
  real Dialog/AlertDialog/Sheet with `layer="container"` in
  `canvas-overlay-stage-<entry>` (`position: "relative"`, 220 pt bounded when
  open, 0 while closed, `overflow: "hidden"`, Sheet width 248) **only for the
  canvas card path** (`EntryScenarioOptions.modalLayer = "container"`, passed
  by `CanvasCard`); the default `PreviewPanel` review and the isolated
  Presentation World keep `modalLayer = "window"` (sg default) and open the
  real native window-layer modal (no canvas stage). The legacy
  `windowPopupRequest` callback is still reported by the canvas card; a
  first-paint forced modal (`?overlay=Dialog|AlertDialog|Sheet:open`) and the
  toolbar 打开 action focus the owning card, and `centerOnCard(..., modal=true)`
  aligns a taller-than-view modal card's bottom (bounded re-centering while the
  stage grows the card). `CanvasCard` body is a bounded `Scroll`
  (`canvas-card-body-<entry>`, 420 pt).
- `web/kit/preview/canvas/layer-specimens.tsx`: main-canvas Dialog/AlertDialog/
  Sheet cards render the real adapters with `layer="container"` in
  `layer-specimen-{dialog,alert,sheet}-stage` (220 pt, matching the overlay
  stage; hand-drawn look-alikes removed); non-modal layer entries keep result
  specimens.
- Default review keeps the host's `preview-panel-scroll` outer scroll while the
  sg bay owns specimen overflow; verified on packaged `web/preview-app.tsx`,
  the canonical World player and the canonical five-player page at 1280/390
  dark/light (`openspec/changes/keel-sg-v2.12.0-bump/evidence/20261230-sg-v2.12.0/`,
  188/188 checks, 36 screenshots; canvas modal checks scoped to
  `section=components` because the full eight-group world hits a pre-existing
  base nsh reactive-update limit; protocol timers replace the previous
  layoutTick reactive loop).
- Tests: `web/kit/ComponentsCanvas.test.tsx` (all three contained + close),
  `web/kit/preview/overlay-control.test.ts` (toolbar open → stage grows/panel
  inside), `web/kit/preview/canvas/layer-specimens.test.tsx` +
  `layer-specimens.harness.tsx` (new), `web/kit/preview/canvas/world-app.test.tsx`
  (new), `web/src/ui/kit/components/overlay.test.tsx` + `harness-overlay.tsx`
  (Keel adapter `layer="container"` for all three inside a positioned host),
  `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION`/`sgVersion` `2.12.0`,
  `ChartStatCard` + pure helper assertions).

**Visual risk / honest assessment:** default `PreviewPanel` short-host layout
keeps the well's 170 pt floor and natural rail height; tall pages now scroll
inside the 420 pt bay (before they overflowed the panel or were clipped). The
ComponentsPreview canvas cards for Dialog/AlertDialog/Sheet render the real
contained layer inside a 220 pt stage (closed card height unchanged via a
0-height stage); the default PreviewPanel specimen and the Presentation World
keep the native window-layer modal; main-canvas layer cards use the real
contained layer in the 220 pt stage instead of the hand-drawn specimen; canvas
page cards taller than 420 pt scroll inside the card body. Product screens are
unchanged (default `"window"` layer). No theme/motion/runtime change; no
`nsh.lock` change.

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`cd web && nsh check`, `nsh test --target tui src/ui/solid-glass.smoke.test.tsx`,
targeted kit/preview tests, kit lints, disposition, `ui-doctrine-lint`,
`ui-composition-lint`, `i18n-lint`, `gen-weight-registry --check`,
`gen-weight-renderers --check`, `pages-coverage --check`,
`site/scripts/check-citations.mjs`, `web-tests-shards --check`, `git diff
--check`, `openspec validate keel-sg-v2.12.0-bump --strict`.

**Version refs updated to `sg-v2.12.0`:** `NOTICE` (tag `sg-v2.12.0`, commit
`fd32d9d7fefdae4096f728d504c0e00458bce9db4`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx`,
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
`web/src/ui/kit/test/s3-b0-form-contract.ts`, `s3-b0-*`/proposal/tasks/spec
current-pin text, `openspec/specs/app-shell/spec.md` (1 line),
`keel-native-header-actions/design.md` (current pin), plus the new change
`keel-sg-v2.12.0-bump`. Not merged; independent review follows.

### 9.9.21 `sg-v2.13.1` NativeShell Windows left-sidebar nav + NavPage back contract + consumer test-practice gate patch — compatibility/visual-risk inventory (executed by `chore/sg-v2.13.1-bump`, jixoai/keel#746)

**Pin:** `third_party/nsh-solid-glass` gitlink
`fd32d9d7fefdae4096f728d504c0e00458bce9db4` (`sg-v2.12.0`, annotated tag object
`88ed0b9cc0a36e8656052305aae4533211626601`) →
**`989bed52c954e6d1fd733fc3e087e787440dc866`** (`sg-v2.13.1`, annotated tag
object `df0bbca7f7db6ea6b34206a074eea20312699501`; `git cat-file -t` = `tag` →
commit `989bed52c954e6d1fd733fc3e087e787440dc866`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798670848 +0800` = 2026-12-30T22:47:28Z;
tag message `Solid Glass sg-v2.13.1 — testing practice: one app per test
(nsh#9240), check-test-practice gate (--root consumer mode), suite refactor to
1001 tests / 79 files; patch on sg-v2.13.0`). One tag lands:

- `sg-v2.13.1` (published 2026-12-30T22:48:34Z; GitHub release; 3 assets):
  `nsh-solid-glass-macos-arm64.zip` 20754139 B sha256
  `1b3d166afaa8c3b0a6974a52607f88b76960002f5c0660ceb63fc0bf25ef78fe`,
  `nsh-solid-glass-web.zip` 20152074 B sha256
  `7388a31d3545e3bd862ff6139fc3c864f75396b8922ec3d58ecdf48349e79e65`,
  `SHA256SUMS.txt` 188 B sha256
  `4458720ef85add6a4de3965c7f49b11d2b7681d8b89b91ab9bc857be3e867bb4`.

**Upstream delta `sg-v2.12.0..sg-v2.13.1` (cumulative, superset of
`sg-v2.13.0`):** 17 commits / **65 files +3296/−558** — PR #199
`fix-native-windows-left-rail`, PR #195 `refactor-navpage-back`, PR #197
`feat-sg-testing-best-practice`, release pin commits `379cf1c` (sg-v2.13.0)
and `989bed5` (sg-v2.13.1). Patch on `sg-v2.13.0` (`sg-v2.13.0..sg-v2.13.1`:
11 commits / 49 files +2223/−362; no `src/sg/**` product change except
`src/sg/version.ts` + test files). `src/sg/version.ts` `SG_VERSION` `"2.12.0"`
→ `"2.13.1"`; `src/sg/index.ts` diff **empty** (no new export); `theme/` and
`scripts/lint-solid-glass.mjs` diffs **empty**; `nsh.json` version `2.13.1`;
sg dev tree nsh 0.11.1 (`9b9260c`) unchanged.

- **NativeShell Windows left sidebar (PR #199, issue #198 / jixoai/keel#746):**
  `mode()` in `src/sg/native-shell.tsx` drops the `if (platform.os === "windows")
  return "horizontal"` branch — Windows desktop windows use the same left
  sidebar modes as macOS (`full` pinned / `collapsed` rail hidden with the 31 pt
  toolbar toggle / `drawer` below 760 pt or compact size class), the phone
  layout keeps the bottom bar (`mobile`). `ShellMode` drops `"horizontal"`;
  `stripButton`/`navStrip`/`native-nav-strip` testID removed; toolbar toggle
  exclusion `mode() !== "horizontal"` removed; `controlsInset` /
  `toolbarControlInset` import dropped from the shell (the helper stays public
  in `window.ts`). Windows chrome unchanged (two-pane `TitleBar` caption
  reserve 138 pt, frameless caption buttons, Mica wash path
  `windowBackdrop="window"` + `chromeWindowsBlur(mica())`). **Public TS type
  narrowing:** `nativeToolbarBrandShown(mode, ...)` mode union narrows 5→4
  (`"full" | "collapsed" | "drawer" | "mobile"`; `"horizontal"` removed).
- **NavPage official back contract + conditional shell BackHandler (PR #195,
  issue #194):** `src/sg/layout.tsx`, `native-shell.tsx`, `unified-shell.tsx`
  register the `nsh/mobile` `BackHandler.on("press")` listener only while their
  own drawer/overlay is open OR `props.onBack` is provided, so with neither no
  listener exists (nsh's default back — top `NavStack` pop, else app exit — is
  untouched); `NavPage` doc states the official contract (`popOnBack` reactive
  boolean default true, `onBackPress`, `onDismiss`, `popOnSwipe`; desktop/web
  app-drawn `header` calling `state.pop()`, iOS/Android system header back
  button) and passes props through `{...props}` (no API change). Preview
  `NavStack` specimen gains an in-header back control/guard/discard readouts;
  new `src/sg/kit/navpage-back.fixture.tsx` + `navpage-back.test.tsx`.
- **Consumer test-practice gate (PR #197, issue #196; upstream
  longbridge/nsh#9240):** new token scanner `scripts/check-test-practice.mjs`
  (+ `--self-test` 31 checks; real-path invocation guard; missing-root exit 2;
  rules `[multi-open]`, `[loop-open]` for `for`/`for await`/`while`/`do`/
  `.forEach`/`.map`/`.reduce`, `[block-open]`, `[hook-open]`) with consumer
  mode `--root <consumer-root>` mirroring `lint-solid-glass.mjs --root` — it
  walks the consumer root for `*.test.ts(x)`, skips `node_modules`/`.git`/
  `.worktrees`/`.nsh`/`dist`/`build`/`target`/`coverage`/`.next`/`out` and any
  pinned sg public-layer copy (a dir holding `src/sg/version.ts` at its top
  level, e.g. `third_party/nsh-solid-glass`). Upstream refactored its own suite
  from base `fd32d9d` 78 files / 731 tests (71 multi-open tests, 6 loop-open
  sites) to 1001 tests / 79 files, no assertion removed. Docs:
  `research/testing-practice.md` + `INTEGRATION.md` "Testing practice for
  consumer apps".
- **Counts:** 1001 tests / 79 files · 140 Preview entries / 280 components / 39
  modules · state matrix 61/99/160 · contract gate **804** self-checks (rule
  (x) 782→800; rule (ab) 800→804) · ai-parity 114 · contrast gate 85.

**Keel impact (jixoai/keel#746):**

- **No Keel call-site change required**: Keel never annotates or switches on
  `nativeToolbarBrandShown` / `toolbarControlInset` (grep `web/src` + `web/kit`
  = 0), never renders `native-nav-strip` (grep = 0), passes no shell `onBack`,
  and renders no product `NavPage` (only the kit harness + preview specimen).
  The Windows left sidebar arrives purely through the pinned sg source.
- **New Keel Windows navigation test** (`web/src/screens/windows-nav.tui.test.tsx`,
  **headless-only runtime**: it probes the target and registers its cases as an
  explicit skip under `--target tui`, where `platform.os` is forced to
  `"macos"`, and under `--target web`): opens the product `App.tsx` with
  `platform: "windows"` — at 1280 the left `native-sidebar` is mounted at x 0 /
  width 192, `native-sidebar-bar` exists, `native-nav-strip` is absent,
  `native-toolbar` starts at x 192 (width 1088), `native-toolbar-brand` is
  absent, the workspace row is shown, collapse (`收起侧栏`) hides the sidebar
  and expands the toolbar to 1280, expand restores it; the narrow-window branch
  opens `../embed/chat-view.harness.tsx` (`shell: true`) at 700 and presses
  `Open menu` to open `native-drawer` (then navigates from it); the 390
  Windows layout keeps the phone bottom bar (`native-mobile-nav`, no sidebar).
  The test is non-vacuous: **headless on the previous pin (`sg-v2.12.0)** both
  cases fail (Windows 1280 rendered no `native-sidebar` and a
  `native-nav-strip`); a new `web-extras` headless CI step runs the file.
- **Consumer test-practice gate**: `node third_party/nsh-solid-glass/scripts/check-test-practice.mjs
  --root .` first reported **25 problems in 258 test files** (multi-open /
  loop-open in `web/kit/{ComponentsPreviewShell,KitGallery}.test.tsx`,
  `web/kit/preview/{overlay-control.test.ts,preview-canvas-full.test.tsx}`,
  `web/src/screens/{app-shell-s2a.tui,conversation.tui,conversation.web,settings-ia.tui}.test.tsx`,
  `web/src/screens/board/board.i18n.test.tsx`,
  `web/src/screens/books/{books.tui,bots-teams.tui,plugin-top-panels}.test.tsx`,
  `web/src/ui/kit/components/{alignment,motion}.test.tsx`, `web/speech.test.tsx`);
  **all 25 fixed** by splitting each multi-open test into one `test(...)` per
  scenario and each loop-open into top-level `for (...) test(...)` declared
  cases (one `open(` per callback, no assertion removed), so `--root .` is
  clean (258 files, 1 sg copy skipped) and `--self-test` is 31 checks. The CI
  `gates` job runs `--self-test` then `--root .` beside the solid-glass
  import/disposition/no-style-override gates.
- **Smoke test** (`web/src/ui/solid-glass.smoke.test.tsx`): `SG_VERSION`
  `"2.13.1"`; the `NavPage` back contract is exercised without the product
  shell (TUI `app.back()` works on macOS/headless per upstream
  `navpage-back.test.tsx`): a two-page `NavStack` + `NavPage(popOnBack,
  onBackPress, onDismiss)` pops on back, reports press + dismiss, stays blocked
  while `popOnBack={false}`, and pops after re-enabling — a new harness file is
  added for it. `nativeToolbarBrandShown` is a public export; the narrowed
  union is compile-checked by `nsh check` (4-member call accepted; the removed
  `"horizontal"` member is a type error).
- **Residual boundary:** Windows behavior is verified via `platform:
  "windows"` headless simulation only (no real Windows host run, no Windows
  screenshot); Android predictive-back preview / real-device back is not run in
  Keel; `longbridge/nsh#9242` (nsh 0.12.0 false-return suppression) is
  upstream, Keel stays on nsh 0.11.1. The test-practice gate is syntactic
  within a file (module-level helper `open(` invisible; template interpolation
  not scanned; `.filter`/`.find` not loops).

**Visual risk / honest assessment:** Windows desktop now shows the left
sidebar exactly like macOS (no top nav strip); the toolbar pane starts after
the sidebar (x 192 / width 1088 at 1280) and spans the window when collapsed;
the 1280 caption reserve stays on the toolbar pane. On narrow Windows windows
(700) the shell uses its drawer with the `Open menu` toggle; below 600 / phone
width the bottom bar is unchanged. The sg-v2.13.1 delta is patch-only
(test-practice gate + upstream test refactor) with no product look change. No
theme/motion/runtime change; no `nsh.lock` change; no Keel product call-site
change.

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`cd web && nsh check`, `nsh test --target tui src/ui/solid-glass.smoke.test.tsx`,
`src/screens/windows-nav.tui.test.tsx` headless, the test-practice-refactored
tests, kit/preview tests, kit lints, disposition,
`check-test-practice --self-test` + `--root .`, `ui-doctrine-lint`,
`ui-composition-lint`, `i18n-lint`, `gen-weight-registry --check`,
`gen-weight-renderers --check`, `pages-coverage --check`,
`site/scripts/check-citations.mjs`, `web-tests-shards --check`, `git diff
--check`, `openspec validate keel-sg-v2.13.1-bump --strict`.

**Version refs updated to `sg-v2.13.1`:** `NOTICE` (tag `sg-v2.13.1`, commit
`989bed52c954e6d1fd733fc3e087e787440dc866`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx`,
`scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
`web/src/ui/kit/test/s3-b0-form-contract.ts`, `s3-b0-*`/proposal/tasks/spec
current-pin text, `openspec/specs/app-shell/spec.md` (1 line),
`keel-native-header-actions/design.md` (current pin), plus the renamed change
`keel-sg-v2.13.1-bump` (supersedes the `keel-sg-v2.13.0-bump` draft).
Not merged; independent review follows.

### 9.9.22 `sg-v2.14.0` unified shell header (brand in the top bar, brandMode, centered title) + edgeFade + Liquid Glass nsh#9376 tuning + consumer docs minor bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.14.0-bump`, jixoai/keel#770)

**Pin:** `third_party/nsh-solid-glass` gitlink
`989bed52c954e6d1fd733fc3e087e787440dc866` (`sg-v2.13.1`, annotated tag object
`df0bbca7f7db6ea6b34206a074eea20312699501`) →
**`b28e1663d7bff7edcadee96025259c80652b3b0a`** (`sg-v2.14.0`, annotated tag
object `04fd313025e90ffc7631ab1e7cc8eb865ad93631`; `git cat-file -t` = `tag` →
commit `b28e1663d7bff7edcadee96025259c80652b3b0a`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 1798768580 +0800`; GitHub release published
2026-12-31T15:17:53Z, 3 assets: `nsh-solid-glass-macos-arm64.zip` 21880201 B
sha256 `138e3771…`, `nsh-solid-glass-web.zip` 20165982 B sha256 `111864b7…`,
`SHA256SUMS.txt` 188 B sha256 `831ad30c…`). `sg-v2.14.0` is an additive minor
on `sg-v2.13.2` (12 commits / 37 files +1380/−79: PR #204 test-practice gate
follows simple test/describe aliases #203 + README screenshots) and 35 commits
/ 118 files +11524/−645 after `sg-v2.13.1`:

- **PR #207 `feat-sg-shell-header-brand` (issue #206)** — one unified header
  block per shell: left = navigation toggle + brand block, middle = page
  `title`/`subtitle` centered on wide desktops (left-aligned on narrow/drawer/
  compact bars), right = `headerMeta`/`headerActions`/captions. The brand
  leaves the sidebar body: AppShell rail overlay keeps `sidebarSearch` only;
  NativeShell draws the brand in the sidebar `TitleBar` pane
  (`native-sidebar-brand`) in `full` mode and in the toolbar pane
  (`native-toolbar-brand`) otherwise; UnifiedShell uses
  `unified-sidebar-brand` / `unified-main-brand` (sidebar body `brandRow`
  removed). Additive prop `brandMode?: ShellBrandMode` (`"none" | "logo" |
  "full"`, default `"full"`; `DEFAULT_BRAND_MODE`, `shellBrandMode()` exported
  from the barrel) on `AppShell`/`NativeShell`/`UnifiedShell`; narrow bars
  shrink `"full"` to the mark only. `shellSidebarBrandForm` (`src/sg/window.ts`,
  pure, exported) shrinks the full block to the mark only when the room after
  the runtime `titleBar().left` inset (≈77 pt macOS traffic lights), toggle,
  padding and any `sidebarHeader` slot cannot hold it. `nativeToolbarBrandShown`
  keeps its narrowed 4-member mode union and now answers exactly
  `mode !== "full"`: the two legacy flags (`compactToolbar`, `drawerOpen`) stay
  in the signature for existing callers but no longer change the answer (drawer
  open/closed, collapsed and phone all show the toolbar brand).
- **PR #210 `feat-sg-edge-fade` (issue #206)** — additive `edgeFade?: boolean`
  (default `false`) on `AppShellProps`/`NativeShellProps`/`UnifiedShellProps`
  and `PreviewPanelProps`; pure `edgeFadeMask`, `edgeFadeMaskFor` (8–48 pt
  depth, capped at 50 % per edge), `edgeFadeViewStyle` and the `EdgeFade`
  component (all exported through the existing `export * from
  "./progressive-blur"` in the barrel). `useSidebarBlur` gains `edgeFade()`/
  `edgeState()` and resets the measured offset only on the `measuring()`
  false→true transition.
- **PR #211 `feat-sg-liquid-glass-9376` (issue #206; upstream
  longbridge/nsh#9376)** — native Liquid Glass tiers follow the official guide
  (tint-only: transparent background, borderWidth 0, calibrated
  `glassTintColor`, own edge `liquidEdgeShadow`, disabled drops
  `"interactive"`). New exports `liquidTintFor`, `liquidEdgeShadow`,
  `liquidButtonControl`, `LIQUID_TINT_TABLE`, `LIQUID_GLASS_TINT_MAX` (0.8),
  `LIQUID_GLASS_TINT_MAIN_MAX` (0.9), `LiquidTintSurface`; **helper semantic
  change:** `liquidTint` returns the calibrated native tint (quiet button
  `rgba(255, 255, 255, 0.56)` in light, `rgba(255, 255, 255, 0.08)` in dark;
  primary `rgba(0, 0, 0, 0.88)` / `rgba(255, 255, 255, 0.88)`) instead of
  `token("glass-control")` — Keel has no `liquidTint` call site.
- **PR #208 `docs-agent-and-library-docs`** (consumer skill, `llms.txt`/
  `llms-full.txt`, docs staging; `nsh add` audit: no working recipe on nsh
  0.11.1 — submodule + local barrel stays the path) and **PR #209
  `docs-vitro-icon-standard`** (`docs/ICONS.md`, `assets/icon.icon` template;
  Solid Glass's own PNGs/SVG unchanged). `SG_VERSION` `"2.13.1"` → `"2.14.0"`;
  `nsh.json` 2.14.0; `src/sg/index.ts` adds `DEFAULT_BRAND_MODE` and
  `shellBrandMode`; `theme/` and `scripts/lint-solid-glass.mjs` diffs **empty**.
  Upstream counts at the tag: 1070 tests / 81 files, contract gate 950
  self-checks (rule (ac) 808→855; rule (ad) 855→923; rule (ae) 923→950),
  contrast gate 97 self-tests, 140 Preview entries / 281 components / 39
  modules, state matrix 61/99/160.

**Keel call-site change (brandMode decision, Owner 2027-01-01):** the Owner
rule (jixoai/nsh-solid-glass#214, from the Keel session) is "顶部放 LOGO，而不是
放左侧栏". `web/App.tsx` `ProductShell` and `web/src/screens/board/harness.tsx`
pass `brandMode="logo"` beside the existing
`brand={{ name: "Keel", logo: <KeelMark size={24} /> }}`: the brand draws in the
top bar (sidebar `TitleBar` pane in `full` mode, toolbar pane in collapsed/
drawer/phone) and draws the mark only — the `Keel` name text leaves the product
header. `full` would show the name but shrinks to the mark on macOS (77 pt
left inset) and compact bars and could ellipsis, so it is rejected; `logo` is
the deterministic choice across macOS/Windows/narrow bars. `KitGallery.tsx` and
`ComponentsPreview.tsx` keep the default (`full`) because those are internal
tooling surfaces where the "Keel UI Kit" name helps; the default is also what
proves the full block still has a consumer. No other call site changes: no Keel
product call site calls `liquidTint`/`liquid*` controls, `edgeFade` stays the
default `false`, and no Keel code renders `native-sidebar-brand`/
`native-toolbar-brand` selectors except the tests.

**Tests / pin text updated:** `web/src/ui/solid-glass.smoke.test.tsx`
(`SG_VERSION`/`sgVersion` `2.14.0`; `nativeToolbarBrandShown` full false,
collapsed true, drawer open/closed true; brandMode default/resolver; pure
`shellSidebarBrandForm`, `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle`,
`LIQUID_TINT_TABLE`/`liquidTintFor`/`liquidTint` semantic change/
`liquidEdgeShadow`/`liquidButtonControl` assertions);
`web/src/screens/header-layout.test.tsx` (wide: centered title in
`native-title-region`, `native-sidebar-brand` in the sidebar bar not the body,
`native-toolbar-brand` absent, no `Keel` name text; 768: bar brand mark only;
390: `native-toolbar-brand` mark only); `web/src/screens/windows-nav.tui.test.tsx`
(full mode: sidebar-bar brand, no toolbar brand; collapse → toolbar brand mark
only; 700 drawer toolbar brand; 390 phone toolbar brand). Pin text: `NOTICE`
(tag `sg-v2.14.0`, commit `b28e1663…`), `design/PRODUCT-DESIGN.md`,
`web/README.md`, `scripts/kit-disposition.mjs`, kit comment current-pin wording,
`web/src/ui/kit/test/s3-b0-form-contract.ts`, `s3-b0-*`/proposal/tasks/spec
current-pin text, `openspec/specs/app-shell/spec.md` (1 line),
`keel-native-header-actions/design.md` (current pin), plus the new change
`chore-sg-v2.14.0-bump`.

**Known boundaries / residuals:** `#760` header evidence (title x/width,
sidebar brand row coordinates) was captured on `sg-v2.13.1` and is invalid on
`sg-v2.14.0` — not recaptured in this bump: 1280 long-title title `x/w` moved from `202/864` to
`407/455` and the evidence's `capture.mjs` `titleSpan.w >= 550` assertion (`:517`) no longer holds;
the evidence README is annotated, and the staleness is recorded in
jixoai/keel#770 (comment 8273661115) and jixoai/keel#760 (comment 8273660545), 待重采.
No real macOS/Windows host run or screenshot was captured in this bump
(headless macOS/Windows-sim only; NOT-RUN for real host screenshots). The
Owner's remaining sg#214 items — brand in the main toolbar rather than the
sidebar pane, the Windows left gap, the `toolbarActions` capsule radius —
are SG-side and await a later tag (sg-v2.14.1); Keel notes this in the PR body
and does not work around it locally.

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`cd web && nsh check` (on the pinned nsh 0.11.1 plus the 0.11.0 probe),
targeted smoke/header/window/kit tests, `check-test-practice.mjs --self-test`
+ `--root .`, `kit-disposition.mjs --web web`, `solid-glass-imports.mjs --web
web`, `theme-stock-equivalence.test.mjs`, `gen-weight-registry --check`,
`gen-weight-renderers --check`, `site/scripts/check-citations.mjs`,
`i18n-lint --web web`, `web-tests-shards --check`, `git diff --check`,
`openspec validate chore-sg-v2.14.0-bump --strict`.

### 9.9.23 `sg-v2.14.1` NativeShell top-bar brand in the main toolbar, Windows adaptive sidebar band, capsule all-pill radius + PreviewPanel `syncStateToVariant` patch bump — compatibility/visual-risk inventory (executed by `chore/sg-v2.14.1-bump`, jixoai/keel#770)

**Pin:** `third_party/nsh-solid-glass` gitlink
`b28e1663d7bff7edcadee96025259c80652b3b0a` (`sg-v2.14.0`, annotated tag object
`04fd313025e90ffc7631ab1e7cc8eb865ad93631`) →
**`443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9`** (`sg-v2.14.1`, annotated tag
object `6edba2a987262cc8e00b7a73670aeae487c13e8d`; `git cat-file -t` = `tag` →
commit `443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9`; tagger
`Gaubee <GaubeeBangeel@Gmail.com> 2027-01-01 19:21:53 +0800`; GitHub release
published 2027-01-01T11:23:03Z, 3 assets: `nsh-solid-glass-macos-arm64.zip`
21882829 B sha256 `497dd107…`, `nsh-solid-glass-web.zip` 20167002 B sha256
`15d621c9…`, `SHA256SUMS.txt` 188 B sha256 `c9ceeeec…`). `sg-v2.14.1` is a
patch on `sg-v2.14.0` (12 commits / 54 files +1859/−419; no breaking public
API change; no theme/motion/runtime change; `theme/` and
`scripts/lint-solid-glass.mjs` diffs empty; `nsh.json` 2.14.1):

- **PR #217 `feat(sg): NativeShell top-bar brand, Windows adaptive sidebar
  band, capsule ...` (issue #214; Owner 2027-01-01)** — NativeShell renders the
  brand block (`native-toolbar-brand`) in the MAIN toolbar row on every mode
  (expanded `full`, collapsed, drawer, phone); the sidebar `TitleBar` pane
  keeps only the collapse toggle and the optional `sidebarHeader` slot
  (`native-sidebar-brand` / `sidebarBrandMode` removed);
  `nativeToolbarBrandShown(mode, compactToolbar, drawerOpen)` keeps its
  signature and returns `true` for every mode; `brandMode`
  (`none`/`logo`/`full`) and the narrow shrink still drive the toolbar brand;
  `shellSidebarBrandForm` stays exported for `UnifiedShell`. Narrow-width
  safety: the toolbar brand wrapper carries `minWidth: 24`, the title region a
  72 pt floor. Windows sidebar top band reserves no macOS traffic-controls
  room: `native-sidebar-header` uses `paddingLeft: nativePanelPadding(true)`
  (8 pt), NativeShell no longer reads `titleBar().left` into its layout (the
  runtime `TitleBar` owns `title_bar_insets`). New internal `src/sg/capsule.tsx`
  (`CapsuleGroupProvider` / `inCapsule()` / `capsuleSelectedRadius()` =
  `concentric(R.pill, 3)` = 996) makes every `Btn`/`Button`/`IconButton` inside
  the `toolbarActions`/`toolbarLeading` capsule pill-radius (selected and
  unselected/hover share the capsule outline; outside a capsule the default
  `R.control` 11 is unchanged); no public export change. Contract gate rule
  (ad) 70 self-test cases + new rule (ag) 16 probes + 19 self-test cases → 985
  self-checks; `shell-brand.test.tsx` 57 live tests; suite 1098 tests / 82
  files.
- **PR #216 `fix(sg): PreviewPanel syncStateToVariant` (issue #215)** — new
  pure `previewVariantState(variant)` in `src/sg/preview/catalog.ts` (exported
  from the barrel) returns `variant.props.previewState` only when it is a
  string in `PREVIEW_STATES`, else `undefined`; additive
  `syncStateToVariant?: boolean` (default `false`) on `PreviewPanelProps` sets
  `variantId` and `stateId` in one batch when true and the mapped state is
  declared by the entry (`entry.states.includes`); an unmapped variant or an
  undeclared mapped state leaves the State tab unchanged; picker-only scope.
  Tests: `catalog.test.ts` +1 pure, 6 live panel tests + fixture; contract gate
  rule (af) 14 probes + 14 self-test cases.

**Keel call-site changes:** the product NativeShell keeps `brandMode="logo"`
(Owner 2027-01-01: top-bar LOGO only, no `Keel` name text; `web/App.tsx`
`ProductShell` + `web/src/screens/board/harness.tsx`), now drawn in the main
toolbar row on every mode with the Windows sidebar band at its 8 pt padding.
`web/kit/ComponentsPreview.tsx` passes `syncStateToVariant` to the public
`PreviewPanel`, so a Weight Variant pick sets `variantId` and `stateId` to the
variant's mapped `props.previewState` in one update; `web/kit/preview/weight-catalog.tsx`
keeps `resolveWeightSelection`/`isVariantOnlyChange` as the fallback for
unmapped/undeclared states and pins without the sync (the re-select limit stays:
nsh's Select reports `onChange` only for a value change). No Keel call-site
change is needed for the capsule pill radius (all `AppGlobalActions`
`IconButton`s inside `toolbarActions` follow the pill automatically).

**Tests / pin text updated:** `web/src/ui/solid-glass.smoke.test.tsx`
(`SG_VERSION`/`sgVersion` `2.14.1`; `nativeToolbarBrandShown` all true;
`previewVariantState` pure assertions; notes); `web/src/screens/header-layout.test.tsx`
(1280/768: `native-toolbar >> native-toolbar-brand` true, sidebar pane/body
brand absent, `native-sidebar-header >> native-brand-mark` absent, no `Keel`
text; 390 toolbar brand mark only); `web/src/screens/windows-nav.tui.test.tsx`
(full mode toolbar brand, not sidebar pane; Windows sidebar band toggle
x = bar.x + 8; collapse/drawer/phone kept + no sidebar pane brand);
`web/kit/WeightPreview.test.tsx` (Variant picks sync the State tab:
`loading → loading · loading`, `submitting → loading · loading`, `failed →
error · error`; State-pick priority, entry-switch reset and URL deep link
unchanged). Pin text: `NOTICE` (tag `sg-v2.14.1`, commit `443d92c46…`),
`design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`,
kit comment current-pin wording, `web/src/ui/kit/test/s3-b0-form-contract.ts`,
`s3-b0-*`/proposal/tasks/spec current-pin text,
`openspec/specs/app-shell/spec.md` (1 line),
`keel-native-header-actions/design.md` (current pin),
`keel-preview-738-residual` (#215 upstream), plus the new change
`chore-sg-v2.14.1-bump`.

**Known boundaries / residuals:** Windows `titleBar().left` is a runtime
contract (a stubbed 77 does not move the native `TitleBar` layout; upstream
pins it by absence-of-baked-inset probes + headless toggle-x tests); no real
Windows/macOS re-measure or screenshot in this bump; upstream README
screenshots remain the `sg-v2.14.0` capture (NativeShell recapture pending);
`#760` header evidence remains stale pending recapture on the pinned sg.

**Gates run (this bump):** recorded in the bump PR body (not duplicated here):
`cd web && nsh check`, targeted smoke/header/window/preview tests,
`check-test-practice.mjs --root .`, `kit-disposition.mjs --web web`,
`solid-glass-imports.mjs --web web`, `theme-stock-equivalence.test.mjs`,
`sg-no-style-override.mjs --web web`, `gen-weight-registry --check`,
`gen-weight-renderers --check`, `site/scripts/check-citations.mjs`,
`i18n-lint --web web`, `web-tests-shards --check`, `git diff --check`,
`openspec validate chore-sg-v2.14.1-bump --strict`.

## 10. Explicit non-goals and residuals

- S2 shell (`keel-s2-sg-shell`) and its S2-A PR #547: not duplicated here.
- `resizable.tsx`/`resizable-pane.tsx`/workspace/sidebar/settings-shell layout
  files: S2/S4; untouched.
- S4 deletion of `tokens.ts`/`styles.tsx`/materials/preview old kit: deferred;
  only helpers proven unused by a batch can be removed there.
- `web/src/open-intelligent/**` (vendored `open-intelligent-nsh`) follow-up:
  unresolved; not in the 47-module migration.
- API gaps recorded for Owner (no silent local workaround): Empty's missing
  `accessibilityLabel` (**48** B0-re-audited call sites → TA/no-paint wrapper;
  planning snapshot said 46), Command palette
  props (`onCancel`/`autoFocus`/`loading`/`searchSuffix` are provided by pinned
  `sg-v1.11.1` and consumed in the B4 overlay PR; `maxHeight`/JSX `empty`
  remain gaps),
  titleless/no-close Dialog for command-palette, Table `columns`/`bare` vs sg
  Table/`DataTable`, Card `size="sm"`/hover-style props, Input 44px touch
  height/multiline/readonly/autoFocus/submitBehavior (icon/trailing are sg
  additions, not gaps), Select/Combobox legacy flags, Checkbox/Switch row
  semantics + a11y, ContextMenu missing `disabled`/`accessibilityLabel`,
  menu item testID/a11y, ScrollArea horizontal/scrollbar/fade vs `Scrollbar`,
  Sheet vs `Drawer`, Progress tone, Skeleton a11y/lines, Label/Separator
  testID gaps, NumberInput prop loss (0 product kit callers). Decide per batch:
  migrate call sites to sg native contract, preserve a no-paint a11y/testID
  wrapper, or record accepted delta; do not add Keel restyle.
- Upstream issue/PR creation and session messaging are not done here; only the
  plan in §9 is recorded. **Status update:** the separate post-S2-A dependency
  PR pinned **`sg-v1.8.1`** (`312ad02`, includes v1.7.2/v1.7.1/v1.8.0) and the
  post-bump NativeShell/AppShell visual baseline review is recorded in
  `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`.
  `sg-v1.8.0` Batch 1 is released/tagged: `Toolbar`/`DataTable`/`Scrollbar`/
  `Drawer` are consumable; upstream coverage of the remaining items is still to
  be confirmed via `#NSH-Solid-Glass`; any future wait item is pinned only
  after its released tag.
  **Pin bump (`feat/sg-v1.10.0-bump`, separate PR):** pinned `sg-v1.10.0`
  (`c22f7d11…` → `5b017d8d…`), retargeted to its patch **`sg-v1.10.1`**
  (`a2c4f8e8…` → `825d6e92…`; published; additive Editors, SplitView/DockArea/
  NavStack/NavPage/createNavStack/TitleBar, Accordion parts, Menu, Input/
  Textarea host-prop fixes, plus v1.9.0 Windows 11 Mica NativeShell path; see
  §9.7). With that bump `nav-stack` left the retained list (`NavStack`/
  `NavPage`/`createNavStack` exported; `PageHeader` still absent → **5
  retained**: `input-group`, `item`, `listbox`, `password-input`, `status`),
  `toolbar` stays published/consumable (B4 only migrates its overflow
  dependency), and no pre-tag wait item exists for B1–B4.
  **Pin bump (`feat/sg-v1.11.0-bump`, separate PR):** first pinned
  **`sg-v1.11.0`** (`c6fd2ed5…` → `a12dd900…`), then retargeted before merge
  to its patch **`sg-v1.11.1`** (`f204efcb…` → `fa024ff6…`; published
  2026-12-21T05:30:39Z; v1.11.0 additive `PageStack` clone anchor +
  `cloneTop`/`settleSelection`, `Command` `onCancel`/`autoFocus`/`loading`/
  `searchPrefix`/`searchSuffix`, Preview dialog variant, i18n scanner
  hardening, Overview/Kit/zh demo polish; v1.11.1 patch i18n scanner edges,
  demo IconButton, docs, no public API change; see §9.8). Retained stays 5;
  no retained item is added. Register: `s3-b0-retained-upstream-register.md`.
  **Pin bump (`chore/sg-v2.1.0-bump`, separate PR, 2026-12-22):** pins
  **`sg-v2.1.0`** (`0bf89120…` → `a5e55c8d…`; breaking v2.0.0 shell
  unification + v2.1.0 captions/HUD/overlay-children/disabled/Combobox; theme
  refreshed to stock v2.1.0; AppShell `fullBleed`→`fill`; see §9.9).
  `combobox` (#115 shipped) moved from waiting to migration candidate but is
  NOT migrated in the bump; retained stays 5; disposition consumed=32/
  migrating=9/retained=5/waiting=1.
  **Patch bump (`chore/sg-v2.1.1-bump`, separate PR, 2026-12-23):** pins
  **`sg-v2.1.1`** (`fe25713b…` → `44deada9…`, published 2026-12-22T14:07:25Z;
  patch on v2.1.0: RingMeter HUD primitive #109/#128 + Windows framed Mica
  window demo fix #129/#130; theme sha unchanged; no breaking API; no new
  retained export; RingMeter is a new HUD primitive, not a migration item;
  see §9.9.1). Retained stays 5; disposition partition
  unchanged (consumed=40/migrating=2/retained=5/waiting=0 on current main).
  **Minor bump (`chore/sg-v2.2.0-bump`, separate PR, 2026-12-23):** pins
  **`sg-v2.2.0`** (`8aab89aa…` → `731782b0…`, published 2026-12-23T00:00:31Z;
  additive on v2.1.1: `SmallWindow` layout #133 + consumer components issue
  #135/PR #136: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`, `Status`,
  `PasswordInput`, `PageHeader`, `InputGroup` inline orientation,
  `MenuSectionHeading`; theme sha unchanged; nsh 0.10.1 unchanged; no breaking
  API; see §9.9.2). The 5 retained modules are now available upstream but stay
  retained/frozen until the separate migration PR (not migrated in the bump);
  disposition partition unchanged.

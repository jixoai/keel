# Proposal — Keel UI on nsh-solid-glass: S3, migrate remaining kit components in batches

Refs: #528, #485, #519. Planning only; no product code, no sg pin change, no
issue edit, no upstream issue/PR.

> **Current status (2027-01-01; B0/B1/B2/B3/B4 landed, and the separate
> `chore/sg-v2.14.1-bump` PR now pins `sg-v2.14.1`):** the pinned
> `third_party/nsh-solid-glass` is **`sg-v2.14.1`** (`443d92c46…`, patch on
> `sg-v2.14.0` — 12 commits / 54 files +1859/−419, theme sha unchanged: PR #217
> `feat(sg): NativeShell top-bar brand, Windows adaptive sidebar band, capsule
> ...` (issue #214; Owner 2027-01-01) — NativeShell renders the brand block
> (`native-toolbar-brand`) in the MAIN toolbar row on every mode (expanded
> `full` included; sidebar `TitleBar` pane keeps only the collapse toggle +
> `sidebarHeader` slot; `native-sidebar-brand`/`sidebarBrandMode` removed;
> `nativeToolbarBrandShown` returns true for every mode, signature unchanged;
> `brandMode` `none`/`logo`/`full`, toolbar brand wrapper `minWidth: 24` +
> title region 72 pt floor), Windows sidebar top band reserves no macOS
> traffic-lights room (`native-sidebar-header` `paddingLeft:
> nativePanelPadding(true)` = 8; no `titleBar().left` read; runtime `TitleBar`
> owns `title_bar_insets`), internal `src/sg/capsule.tsx` all-pill radius 996
> for capsule `Btn`/`Button`/`IconButton` (outside stays `R.control` 11); PR #216
> `fix(sg): PreviewPanel syncStateToVariant` (issue #215) — pure
> `previewVariantState` (barrel-exported) + additive `syncStateToVariant`
> (default false) setting `variantId` and `stateId` in one batch when the
> mapped state is declared; `SG_VERSION` `"2.14.0"` → `"2.14.1"`; 1098 tests /
> 82 files; contract gate 985 self-checks (rule (ad) 70 self-test cases; rule
> (ag) 16 probes + 19 self-test cases); contrast gate 97; i18n 4001 keys; 281
> components / 39 modules; theme/ and `scripts/lint-solid-glass.mjs` diffs
> empty; Keel impact: product NativeShell keeps `brandMode="logo"` (Owner
> 2027-01-01: top-bar LOGO only), `ComponentsPreview` passes
> `syncStateToVariant`, `weight-catalog` keeps its pair-diff fallback,
> smoke/header/windows-nav/WeightPreview updated; #760 header evidence stale
> pending recapture; Keel's own nsh pin untouched; §9.9.23). The prior current
> state was the `chore/sg-v2.14.0-bump` PR pinning **`sg-v2.14.0`**
> (`b28e1663…`, added minor on
> `sg-v2.13.2` — 12 commits / 37 files +1380/−79: PR #204 test-practice gate
> follows simple test/describe aliases #203 + README screenshots — and 35
> commits / 118 files +11524/−645 after `sg-v2.13.1`, theme sha unchanged:
> PR #207 `feat-sg-shell-header-brand` (issue #206) — one unified header block
> per shell, brand in the top bar (`native-sidebar-brand` full /
> `native-toolbar-brand` otherwise), additive `brandMode?: "none" | "logo" |
> "full"` default `full`, `DEFAULT_BRAND_MODE`/`shellBrandMode` barrel-exported,
> `shellSidebarBrandForm`, centered page title, `nativeToolbarBrandShown` =
> `mode !== "full"`; PR #210 `feat-sg-edge-fade` — additive `edgeFade` default
> false, `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle`/`EdgeFade`; PR #211
> `feat-sg-liquid-glass-9376` — nsh#9376 tint-only Liquid Glass, `LIQUID_TINT_TABLE`,
> `liquidTintFor`/`liquidEdgeShadow`/`liquidButtonControl`, `liquidTint`
> semantic change; PR #208 consumer skill/llms docs; PR #209 `docs/ICONS.md` +
> `assets/icon.icon`; `SG_VERSION` `"2.13.1"` → `"2.14.0"`; 1070 tests / 81
> files; contract gate 950 self-checks (rule (ac) 808→855; rule (ad)
> 855→923; rule (ae) 923→950); contrast gate 97; 140 Preview entries / 281
> components / 39 modules; state matrix 61/99/160; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; Keel impact: product NativeShell
> `brandMode="logo"` (Owner 2027-01-01: top-bar LOGO only; `web/App.tsx` +
> `web/src/screens/board/harness.tsx`), smoke test updates `SG_VERSION`/
> `nativeToolbarBrandShown` + brandMode/edgeFade/liquid pure assertions,
> `header-layout` adds centered title + top-bar brand + no `Keel` text,
> `windows-nav` adds collapse/drawer/phone brand handoff; #760 header evidence
> invalid pending recapture; sg#214 residuals wait for a later sg tag; Keel's
> own nsh pin untouched; §9.9.22). The prior current state was the
> `chore/sg-v2.13.1-bump` PR pinning
> **`sg-v2.13.1`** (`989bed52…`; PR #197 consumer test-practice gate patch on
> `sg-v2.13.0` and, on top of `sg-v2.12.0`, PR #199 `fix-native-windows-left-rail` (issue
> #198 / jixoai/keel#746): NativeShell's Windows desktop windows keep
> first-level nav in the LEFT sidebar (`full` / `collapsed` / `drawer`),
> `ShellMode` drops `"horizontal"`, the `native-nav-strip` strip/testID is
> removed, and `nativeToolbarBrandShown` narrows its public mode union 5→4;
> PR #195 `refactor-navpage-back` (issue #194): the three shells register their
> `BackHandler` listener only while the drawer is open or `onBack` is given,
> and the kit `NavPage` passes the official back contract
> (`popOnBack`/`onBackPress`/`onDismiss`/`popOnSwipe`) through to `nsh/base`;
> `SG_VERSION` `"2.12.0"` → `"2.13.1"`; cumulative delta
> `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558; 1001 tests / 79
> files; contract gate 804 self-checks (rule (x) 782→800; rule (ab) 800→804);
> catalog 140 Preview entries / 280 components / 39 modules; state matrix
> 61/99/160; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; Keel impact: no Keel code
> consumes the narrowed mode union or `native-nav-strip`; new headless
> `web-extras` test `web/src/screens/windows-nav.tui.test.tsx` proves Windows
> `platform: "windows"` → left sidebar at 1280 (x 0/192, no strip,
> collapse/expand) and narrow drawer at 700 (`Open menu`; `chat-view.harness`
> `shell: true`), phone 390 bottom bar — it skips honestly under `--target
> tui`; smoke test asserts `SG_VERSION` `"2.13.1"` + NavPage back contract; the
> consumer test-practice gate is clean after fixing its 25 initial findings and
> is wired into CI `gates`; Keel's own nsh pin is untouched (`nsh-extra
> ^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock` files resolve
> `0.11.0`, CI/release setup-nsh `v0.11.0`); §9.9.21). No component migrated in
> the bump; disposition partition unchanged
> (consumed=46/migrating=1/retained=0/waiting=0) — the 5 retained modules were
> migrated in the separate `keel-sg-retained-migration` PR (#611). The prior
> current state was the separate `chore/sg-v2.12.0-bump` PR pinning
> **`sg-v2.12.0`** (`fd32d9d7…`, 1 upstream tag after `sg-v2.11.0`, theme sha
> unchanged: `sg-v2.12.0` — PR #191
> `fix-sg-preview-bay-scroll-and-scoped-dialog` (jixoai/keel#737 / nsh-solid-glass#189):
> PreviewPanel bounded bay scroll (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420,
> `${prefix}-bay-scroll`, bounded flex chain, natural rail height) + additive
> `layer?: DialogLayer` (`"window" | "container"`, default unchanged;
> `"container"` in-tree `ScopedDialog`/`ScopedSheet`; nsh 0.11.1 has no scoped
> modal host — Tab trap/focus restore stay upstream), and PR #192
> `feat-sg-chart-stat-card` (39th module `src/sg/kit/stats.tsx` `ChartStatCard`
> + pure UTC-day window helpers/types); `SG_VERSION` `"2.11.0"` → `"2.12.0"`;
> delta 9 commits / 47 files +3166/−214; 731 tests / 78 files; contract gate
> 782 self-checks; catalog 140 Preview entries / 280 components / 39 modules;
> state matrix 61/99/160; Keel wiring for #737: kit Dialog/AlertDialog/Sheet
> forward `layer`, ComponentsPreview canvas cards contain them via
> `layer="container"`, main-canvas layer specimens use the real adapters, canvas
> card bodies scroll; PreviewPanel bay scroll needs no call-site change; smoke
> test asserts `ChartStatCard` + pure helpers; §9.9.20). Before that the
> separate `chore/sg-v2.11.0-bump` PR pinned
> **`sg-v2.11.0`** (`84603cc7…`, 1 upstream tag after `sg-v2.10.0`, theme sha
> unchanged: `sg-v2.11.0` — `Collapsible` framed/bare faces (`fix-sg-collapsible-bare`
> PR #186, jixoai/keel#713 Q7): optional `variant?: "framed" | "bare"` (default
> `framed`: one `panel()` face + row inset 6 pt at `concentric(R.card, 6)` = 8;
> `bare`: no root panel/padding/ring, row `R.control` = 11 for embedding in a
> caller `Card`/dialog), props/a11y/content mount/motion unchanged, preview
> variants `framed`/`bare`; `CollapsibleVariant` exported via the existing
> `export * from "./kit/navigation"`; `src/sg/index.ts` diff empty;
> `SG_VERSION` `"2.10.0"` → `"2.11.0"`; delta 11 commits / 53 files +884/−154;
> 717 tests / 77 files; contract gate 724 self-checks (rule (y)); catalog 139
> Preview entries / 279 components / 38 modules; state matrix 60/98/158;
> ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; Keel call-site migration:
> `settings.tsx` 4 Card-hosted disclosures pass `variant="bare"`
> (`settings-advanced`, `settings-models-diagnostics`,
> `settings-plugin-diagnostics`, `settings-update-advanced`),
> `ModelMetadataDialog` `model-advanced` (FieldGroup, no outer Card) keeps the
> default `framed`; smoke test renders both faces; §9.9.19). Before that the
> separate `chore/sg-v2.10.0-bump` PR pinned
> **`sg-v2.10.0`** (`f751dba6…` → `33a7d74c…`, 1 upstream tag after
> `sg-v2.9.13`, theme sha unchanged: `sg-v2.10.0` — progressive-blur
> regression fix (removes injected band-base Views + breaking `rampBaseStyle`
> removal; host grounding via internal `src/sg/ground.tsx`), SmallWindow
> floating-canvas material + whole-surface `windowDrag`, Android always
> blur-less in nsh 0.11.1 (longbridge/nsh#8715) + opaque non-native
> drawer/overlay fallback + `onBack` on all three shells, public type change:
> `SmallWindowTier` narrows and drops `"android"`, demo GitHub link + additive
> `IconName` `github`; 4 PRs merged since (#181, #180, #179, #178) + #177 docs;
> delta 22 commits / 113 files +3563/−993; §9.9.18). Before that the separate
> `chore/sg-v2.9.12-bump` PR pinned
> **`sg-v2.9.12`** (`093b77a6…` → `b3fcc6c1…`, 1 upstream tag after
> `sg-v2.9.11`, theme sha unchanged: `sg-v2.9.12` — SearchField +
> progressive-blur ramps (band masks, scroll-driven reveal, opaque bases),
> patch — new public consumer `SearchField` (`src/sg/kit/consumer.tsx`; barrel
> `SearchField` + `SearchFieldProps` + `SearchFieldLabels`: glass search field
> on kit `Input` with leading search mark, `role="search"`/`textbox`, clear
> `IconButton` + Escape clear with focus restore, `Spinner` + busy while
> loading, `onSubmit`, sm/md) and the progressive-blur rework — `buildRows`
> MagicUI four-stop band masks, optional `ProgressiveBlur` `reveal`/`dir`
> scroll-driven translate reveal (opacity stays 1), new pure exports
> `rampMounted`/`rampProgress`/`rampBaseStyle` (opaque underlay only on
> token-fill + in-app blur paths; skipped on floating/Mica/native/blur-less
> fallback), host adaptation in `shell-core.tsx`/`layout.tsx`/
> `native-shell.tsx`/`unified-shell.tsx`/`preview/panel.tsx` — fixes the
> Owner-reported dark-mode ramp white haze; `SG_VERSION` `"2.9.11"` →
> `"2.9.12"`; delta 11 commits / 68 files +2197/−284; archived upstream
> OpenSpec `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`; catalog
> 139 Preview entries / 279 components / 38 modules; 715 tests / 77 files;
> state matrix 60/98/158; contract gate 640 self-checks (rule (v) SearchField
> 598; rule (w) ramps 640); ai-parity 114 unchanged; contrast gate 85
> unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel has
> no new call site and no product source change (existing `NativeShell`/
> `AppShell`/`UnifiedShell`/`ProgressiveBlur` call sites receive the reworked
> ramp from pinned shell source) and Keel's own nsh pin is untouched
> (`nsh-extra ^0.11.0` in `web/nsh.json`/`web/kit/nsh.json`, both `nsh.lock`
> files resolve `0.11.0`, CI/release setup-nsh `v0.11.0`); §9.9.16). The
> prior current state was the separate `chore/sg-v2.9.11-bump` PR pinning
> **`sg-v2.9.11`** (`8a8f6d24…` → `62da1213…`, 1 upstream tag after
> `sg-v2.9.10`, theme sha unchanged: `sg-v2.9.11` — nsh 0.11.1 runtime pin
> bump (docs/CI/chips-only), patch — no production code, no public API, no
> theme/motion change, no test-count change; the sg tree's runtime pin moves to
> nsh 0.11.1 (`9b9260c`) across CI, README×12, AGENTS, INTEGRATION, runtime
> chips, locales, research notes and `src/sg/**` comments only; `SG_VERSION`
> `"2.9.10"` → `"2.9.11"` is the only runtime-visible export change;
> `src/sg/index.ts` diff empty; no new export; delta 5 commits / 51 files
> +295/−133; archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`;
> catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76
> files unchanged; contract gate 586 self-checks unchanged; ai-parity 114
> unchanged; contrast gate 85 unchanged; theme/ and
> `scripts/lint-solid-glass.mjs` diffs empty; Keel has no new call site and
> Keel's own nsh pin is untouched; §9.9.15). The prior current
> state was the separate `chore/sg-v2.9.10-bump` PR pinning
> **`sg-v2.9.10`** (`5964a959…` → `f4893915…`, 1 upstream tag after `sg-v2.9.9`,
> nsh 0.11.0 unchanged, theme sha unchanged: `sg-v2.9.10` BubbleReactions
> in-flow pill row + Sheet on the native Dialog layer (two Owner-reported fixes,
> #167/#657), release patch — no breaking change, `SheetProps` unchanged; new
> named export `sheetWindowInset` in `src/sg/window.ts` (+29, re-exported
> through the existing `export * from "./window"` in `src/sg/index.ts`; barrel
> module already exported, one new named export), `SG_VERSION` `"2.9.9"` →
> `"2.9.10"`; delta 8 commits / 39 files +1519/−181; 701 tests / 76 files;
> contract gate 586; ai-parity 114; §9.9.14). The prior current state was the
> separate `chore/sg-v2.9.9-bump` PR pinning **`sg-v2.9.9`** (`5fd1eec9…` →
> `b12d4e02…`, 1 upstream tag after `sg-v2.9.8`, nsh 0.11.0 unchanged, theme
> sha unchanged: `sg-v2.9.9` NativeShell Windows-strip and phone-bottom-bar
> intent tests (test/docs-only patch — no production code, no public API, no
> new barrel export, no theme/motion/runtime change; `SG_VERSION` `"2.9.8"` →
> `"2.9.9"` is the only runtime-visible export change; 3 new live headless
> `onItemIntent` tests in `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2
> with an `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows
> nav strip hover + Tab focus + press (first Tab stop is the appearance
> toggle), phone bottom bar hover + Tab focus + press with the phone layout
> forced via `forceMobile` on a desktop engine, and phone-idiom press-only
> navigation; mutation-checked; catalog 138 Preview entries / 278 components /
> 38 modules; 688 tests / 75 files; contract gate 539 self-checks unchanged;
> contrast gate 85 unchanged; did NOT contain the #167 Sheet/drawer fix —
> landed in sg-v2.9.10; §9.9.13). The prior current state was the
> separate `chore/sg-v2.9.8-bump` PR pinning **`sg-v2.9.8`** (`aef0aa87…` →
> `05583e6f…`, 1 upstream tag after `sg-v2.9.7`, nsh 0.11.0 unchanged, theme
> sha unchanged: `sg-v2.9.8` lazy page/specimen loading, preload-on-intent and
> Solid Glass boot spinner (additive minor — new optional props `onItemIntent`
> on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on
> `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on `Btn`; demo lazy
> page/specimen loading + web bundle split; Solid Glass web boot spinner;
> contract gate rule (s) adds 6 probes + 6 self-test cases for `onEntryIntent`
> (45 negatives + 2 positives; 533 → 539 self-checks); catalog 138 Preview
> entries / 278 components / 38 modules; 685 tests / 75 files; version
> metadata 2.9.7→2.9.8;
> no new barrel export; no breaking API; §9.9.12). The prior current state was
> the separate `chore/sg-v2.9.7-bump` PR pinning **`sg-v2.9.7`** (`ffff65da…` →
> `94b693a3…`, 1 upstream tag after `sg-v2.9.6`, nsh 0.11.0 unchanged, theme
> sha unchanged: `sg-v2.9.7` public PreviewPanel over host-owned private
> catalog (additive minor — new 38th public module `src/sg/preview/` exporting
> `PreviewPanel` plus catalog helpers/types: 15 new value exports, 11 new
> type exports, demo adaptation, contract gate rule (s) 533 self-checks;
> catalog 138 Preview entries / 278 components / 38 modules; 669 tests / 72
> files; version metadata 2.9.6→2.9.7; no breaking API; §9.9.11). The prior
> current state was the
> separate `chore/sg-v2.9.6-bump` PR pinning **`sg-v2.9.6`** (`d5a15211…` →
> `b5a73e6f…`, 1 upstream tag after `sg-v2.9.5`, nsh 0.11.0 unchanged, theme
> sha unchanged: `sg-v2.9.6` consumer lint edges (lint/docs-only —
> `scripts/lint-solid-glass.mjs` `standard-select` hardening: type-only
> imports/re-exports skipped, namespace imports/uses and raw/named/aliased/
> multiline/wildcard re-exports flagged, ignore comment still opts out, self-
> tests 7 → 28, plus docs); version metadata 2.9.5→2.9.6, only
> `src/sg/version.ts` moves, no new barrel export, no breaking API; §9.9.10).
> Before that, the separate `chore/sg-v2.9.5-bump`
> PR pinning **`sg-v2.9.5`** (`47d201a3…` → `0fcff310…`, 2 upstream tags after
> `sg-v2.9.3`: `sg-v2.9.4` Segmented radio semantics (behaviour-only inside
> `Segmented`: `nsh/base` `RadioGroup`/`Radio`, no look/API change) and
> `sg-v2.9.5` recorded sg-v1.7.0 P3 test gaps closed (test/contract/docs-only
> + SpotlightCard inner light derived `-light` testID); no new barrel export,
> no breaking API; §9.9.9), where Keel adapted only its Segmented test
> assertions to the radio role/`checked` vocabulary. Before that, the separate
> `chore/sg-v2.9.3-bump` PR pinning **`sg-v2.9.3`** (`25e6ec98…` →
> `4ae05404…`, 2 upstream patch tags after `sg-v2.9.1`, `sg-v2.9.2` field/OTP
> cell contrast gate (script/docs-only, version metadata 2.9.1→2.9.2) and
> `sg-v2.9.3` Submenu keyboard verification (test/docs-only, 644 tests / 70
> files, version metadata 2.9.2→2.9.3); no new barrel export, no breaking API;
> §9.9.8). Before that, the separate `chore/sg-v2.9.1-bump` PR pinning
> **`sg-v2.9.1`** (`d5b0e4d8…` →
> `0f81a895…`, 7 upstream tags at once from `sg-v2.4.2`, nsh 0.11.0 unchanged,
> theme sha unchanged, additive only: `sg-v2.4.3` preview state honesty round
> 2; `sg-v2.5.0` `GlassShortcutInput`; `sg-v2.6.0` `ModelSelector` slots/
> `renderOption`/controlled open; `sg-v2.7.0` `AIChatCommandView` +
> `aiChatCommandSlice`; `sg-v2.8.0` `MessageScroller` virtualized `List` body;
> `sg-v2.9.0` `DecisionCard` protocol (37th public module
> `src/sg/kit/decision.tsx`); `sg-v2.9.1` `ConfirmDialog`/`AlertDialog` initial
> focus on footer Cancel + optional `OverlayButton` `ref`; no breaking API;
> §9.9.7). Before that, the separate `chore/sg-v2.4.2-bump` PR pinning
> **`sg-v2.4.2`** (`51996799…` → `8a4b6b5f…`, additive patch on `sg-v2.4.1`,
> nsh 0.11.0 unchanged: IME/CJK composition gating for composers — internal
> `compositionGate()` (`src/sg/kit/composition.ts`, not barrel-exported);
> `Composer`/`PromptInput` refuse submit while composing or in the turn a
> composition ends; additive `onCompositionChange?: (composing: boolean) =>
> void` on `Composer`, `PromptInput`, `InputGroupInput`/`InputGroupTextarea`;
> `AIChatView` default composer inherits the gate; theme sha unchanged; no
> breaking API; §9.9.6). Before that, the separate `chore/sg-v2.4.1-bump` PR
> pinning
> **`sg-v2.4.1`** (`c7b50fd3…` → `aa85fcdb0…`, additive patch on `sg-v2.4.0`,
> nsh 0.11.0 unchanged: AI Chat View default attachment thumbnails —
> `attachmentThumbnailSource` (module-only) + `AIChatAttachmentCard` rendering
> `thumbnailUri`/image `uri` through kit `AttachmentMedia variant="image"` +
> nsh `Image` cover 28pt, spinner precedence, icon/onError fallback,
> `renderAttachment` still overrides; Preview default variant thumbnail; theme
> sha unchanged; §9.9.5). Before that, the separate `chore/sg-v2.4.0-bump` PR
> pinning **`sg-v2.4.0`** (`772aa15d…` → `ea1dc514…`, additive minor on
> `sg-v2.3.2`, nsh 0.11.0 unchanged: AI Chat View 36th public module
> `src/sg/views/ai-chat/` barrel-exported `AIChatView`/`AIChatProvider`/
> `useAIChat`/`createAIChat`/`DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` +
> public types, Preview entry `ai`/`AIChatView`, AI-elements consumer asks,
> lazy bar-frame fixes (#141), AI a11y follow-up (#33); theme sha unchanged;
> §9.9.4). Before that, the separate `chore/sg-v2.3.0-bump` PR pinning
> **`sg-v2.3.0`** (`053c2298…` → `eaa9a674…`, additive minor on `sg-v2.2.0`
> with runtime pin nsh 0.11.0: `GradientText` + `gradientTextStyle`,
> `TurnStatus`/`Reasoning` shimmer, native TitleBar height snapshot (issue
> #141 / PR #144), Batch 3 a11y/state-matrix tests; theme sha unchanged;
> §9.9.3). Before that, the separate `chore/sg-v2.2.0-bump` PR pinned
> **`sg-v2.2.0`** (`8aab89aa…` → `731782b0…`, additive minor on `sg-v2.1.1`:
> `SmallWindow` layout #133 + consumer components issue #135/PR #136:
> `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`, `Status`, `PasswordInput`,
> `PageHeader`, `InputGroup` inline orientation, `MenuSectionHeading`; theme
> sha unchanged; nsh 0.10.1 unchanged; §9.9.2). Before that, the separate
> `chore/sg-v2.1.1-bump` PR pinned
> **`sg-v2.1.1`** (`fe25713b…` → `44deada9…`, patch on `sg-v2.1.0`: RingMeter
> HUD primitive #109/#128 + Windows framed Mica window demo fix #129/#130;
> theme sha unchanged; no breaking API; no new retained export; §9.9.1). Before
> that, the `chore/sg-v2.1.0-bump` PR pinned **`sg-v2.1.0`** (`0bf89120…` →
> `a5e55c8d…`, additive on breaking `sg-v2.0.0`; Windows frameless captions,
> HUD primitives, overlay single-construction children, visible disabled
> states, Combobox parity; theme refreshed to stock v2.1.0; §9.9). `combobox`
> upstream #115 shipped → migration candidate, NOT migrated in the bump;
> 5 retained unchanged; `web/theme.solid-glass.json` carries the stock
> v2.1.0 tokens (unchanged in v2.1.1/v2.2.0). **Prior current state (2026-12-21; the
> separate `feat/sg-v1.11.0-bump` PR pinned `sg-v1.11.1`):** the pinned
> `third_party/nsh-solid-glass` was **`sg-v1.11.1`** (`f204efcb…` →
> `fa024ff6…`, patch on v1.11.0; v1.11.0 additive: `PageStack`
> outgoing-clone scroll anchor + `cloneTop`/`settleSelection`, `Command`
> `onCancel`/`autoFocus`/`loading`/`searchPrefix`/`searchSuffix` (#100,
> accepted/closed), Preview dialog variant, i18n scanner hardening,
> Overview/Kit/zh demo polish; v1.11.1 patch: i18n scanner edges, demo
> IconButton, docs, no public API change; latest released upstream too). On
> the pinned surface **5 retained**
> (`input-group`, `item`, `listbox`, `password-input`, `status`) and
> **`toolbar` published/consumable** (wait/consume-later; B4 migrates only its
> overflow dependency). `nav-stack` left the retained list with the `sg-v1.10.1` bump
> (`NavStack`/`NavPage`/`createNavStack` exported; `PageHeader` still absent;
> unchanged on `sg-v1.11.1`); `sg-v1.11.1` adds no retained-item export; it is
> a migration candidate (still frozen, not migrated by B1–B4). B1–B4 are
> tracked in their batch PRs; the B4 overlay PR #561 is rebased onto `sg-v2.1.0`
> (main `6544183a`), consumes its `Command` props, migrates the harness
> Breadcrumb to the B3 `items` API, and closes the upstream `#111` residual
> (single-construction children shipped in `sg-v2.1.0`); B0's files are listed
> in `design.md` §5. **Historical
> snapshot:** B0 was written while `sg-v1.8.1` (`312ad02`) was pinned and
> `sg-v1.10.1` was released-but-unpinned; earlier still, planning was written
> when `sg-v1.7.0` was pinned, `sg-v1.7.2` latest and PR #81 open. Sentences
> marked historical are those planning/B0 records.

## Why

Issue #528 records the Owner's 2026-12-19 direction: `jixoai/nsh-solid-glass`
is the fde2e product line's only UI library. Keel must consume sg components
and shells directly and must not redraw or override their styles:

> 直接用它们提供的 AppShell 去实现项目就好……不建议在组件样式上去做任何改动

S1 and S2 have moved the boundary:

- S1 (`keel-ui-sg-as-is`, PR #533; v0.28.0) deleted the 2B-1 visual overrides
  for Button/IconButton/Badge; 56/56 icons map directly to sg.
- `sg-v1.7.0` (`66ab972`) was pinned on `origin/main` `e8ee0d1d` (v0.28.0).
  **Post-planning update (pinned by the separate `chore/sg-v1.8.1` bump after
  S2-A `f41775ca`):** the released **`sg-v1.8.1`** (annotated tag
  `5ff83383…` → commit `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; at that
  bump's check time `git ls-remote` confirmed no newer tag — upstream later
  released `sg-v1.9.0`/`sg-v1.10.0`/`sg-v1.10.1`, see the current-status block
  above) is now pinned (then retargeted to `sg-v1.10.1`). It contains the earlier
  `sg-v1.7.2` (PR #82; NativeShell/AppShell left-nav scroll, brand/search
  overlay header and sidebarBlur top ramp; `sg-v1.7.1` PR #80: #79 reactive
  Badge/Dot/Button appearance props, #78 Badge `info` tone + `NativeShell`
  collapseSidebar label + Tabs/CardTitle/CardDescription `testID`s, #76
  monitor/arrow-up-right/log-out icons), `sg-v1.8.0` Batch 1 (PR #81 merged,
  tag `3d9a8ee0`): `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` +
  `MenuBar`/`MenuButton`/`Submenu`, `DataTable`/`Tree`/`Scrollbar`, `Drawer`
  (Sheet composition), Calendar/DatePicker/TimeField, color family,
  EmojiPicker, Carousel, AspectRatio — and `sg-v1.8.1` is a demo-only patch
  (`src/sg/**` changes only `version.ts`). The separate dependency-bump PR
  pinned **`sg-v1.8.1`** with its benefits/acceptance in `design.md` §9.4/§9.5
  and ran the post-bump NativeShell visual review
  (`openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`).
  This planning change itself does not bump the pin. **Current pin update
  (separate PR `feat/sg-v1.10.0-bump`):** `third_party/nsh-solid-glass` now
  pins **`sg-v1.10.1`** (`a2c4f8e8…` → commit
  `825d6e928934f9496af0bc0b786034c8a40939cf`, patch on `sg-v1.10.0`
  `5b017d8d…`; v1.10.0 additive Batch 2 editors/layout/navigation + Accordion
  parts + `Menu` + Input/Textarea host-prop fixes + `sg-v1.9.0` Windows 11
  Mica NativeShell path, plus v1.10.1 contrast and platform/layout follow-ups;
  nsh 0.10.1 and theme unchanged), with NOTICE/README/design/smoke updated and
  the post-bump visual smoke under
  `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.10.1/`.
  **Current pin update (separate PR `feat/sg-v1.11.0-bump`):**
  `third_party/nsh-solid-glass` first pinned `sg-v1.11.0` (`c6fd2ed5…` →
  `a12dd900…`) and was retargeted before merge to its patch **`sg-v1.11.1`**
  (`f204efcb…` → commit `fa024ff69518d48e874895f877ec5c42d827245e`,
  published 2026-12-21T05:30:39Z; v1.11.0 additive `PageStack`
  outgoing-clone scroll anchor + `cloneTop`/`settleSelection`, `Command`
  `onCancel`/`autoFocus`/`loading`/`searchPrefix`/`searchSuffix`, Preview
  dialog variant, i18n scanner hardening; v1.11.1 patch i18n scanner edges,
  demo IconButton, docs, no public API change; nsh 0.10.1 and theme
  unchanged; §9.8), with NOTICE/README/design/smoke updated and the post-bump
  visual smoke under
  `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`.
  PR #82's UnifiedShell layout change remains outside the S2 baseline (S2 does
  not select UnifiedShell).
- **`sg-v1.8.0` Batch 1 status:** PR #81 merged and is released/tagged in
  `sg-v1.8.0`/`sg-v1.8.1` — `toolbar`, `DataTable`/`Tree`/`Scrollbar` and
  `Drawer` are **published and consumable** on the pinned surface (no duplicate
  local proposal, no branch/commit pin). The `DataTable`/`Scrollbar`/`Drawer`
  intersections with B3 `table`/`scroll-area` and B4 `sheet` are evaluated
  against the tagged API in those batches (`design.md` §9.6); on the pinned
  `sg-v1.11.1` the 5 retained items remained retained (checked
  `src/sg/index.ts`: no matching exports; `nav-stack` moved out with
  `NavStack`/`NavPage`/`createNavStack`; v1.11.1 added none of the 5); on the
  `sg-v2.2.0` pin all 5 counterparts shipped (issue #135, `kit/consumer.tsx`
  + InputGroup inline orientation) — available upstream, retained/frozen until
  the separate migration PR #611 (now migrated; disposition
  consumed=46/migrating=1/retained=0/waiting=0).
- S2 planning (`keel-s2-sg-shell`, PR #544) selected `NativeShell`/`AppShell`
  and split implementation into S2-A/B/C/D. S2-A merged as `f41775ca` (PR
  #547); S2-B/C/D are not yet merged; this change does not duplicate shell
  work.

What remains is the component kit. The 47-module inventory is unchanged from
the planning snapshot (`origin/main` `e8ee0d1d`; verified again on `82616bbc`,
re-checked on the `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` pins, guarded by `scripts/kit-disposition.mjs`),
split as:

- **8 already consume sg** (`accordion`, `badge`, `button`, `link`,
  `pagination`, `popover`, `toast`, `toggle`): four are direct re-exports and
  four are thin adapters.
- **32 to migrate even though sg exports a counterpart** (on the pinned
  `sg-v2.2.0` all 32 counterparts exist — sg-v1.7.0 already exported them, and
  v1.7.1/v1.7.2/v1.8.0 added testIDs/families; v1.10.0–v2.2.0 add no
  rename to them): `alert`, `alert-dialog`,
  `avatar`, `breadcrumb`, `card`, `checkbox`, `collapsible`, `combobox`,
  `command`, `context-menu`, `dialog`, `dropdown-menu`, `empty`, `field`,
  `input`, `kbd`, `label`, `number-input`, `progress`, `radio-group`,
  `scroll-area`, `segmented`, `select`, `separator`, `sheet`, `skeleton`,
  `spinner`, `switch`, `table`, `tabs`, `textarea`, `tooltip`.
- **5 retained + `toolbar` published/consumable** (current on pinned
  `sg-v2.2.0`): **5 retained** = `input-group`, `item`, `listbox`,
  `password-input`, `status` — **all 5 counterparts are now AVAILABLE upstream
  on `sg-v2.2.0` (issue #135: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`,
  `Status`, `PasswordInput`, `PageHeader` in `src/sg/kit/consumer.tsx`;
  `InputGroup` `orientation: "inline"` in `src/sg/kit/ai.tsx`), but Keel still
  consumes its local implementations until the separate migration PR (not
  migrated in the pin bump)**; and
  **`toolbar` published in `sg-v1.8.0` onward, pinned in `sg-v2.2.0`**
  (`Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/
  `Submenu` in `src/sg/kit/toolbar.tsx`) — no duplicate local Toolbar family;
  B4 migrates only its bounded overflow-menu dependency, and a Toolbar-family
  migration may follow. `nav-stack` moved out of retained with the
  `sg-v1.10.1` pin bump (`NavStack`/`NavPage`/`createNavStack` exported;
  `PageHeader` shipped on `sg-v2.2.0`; still exported on `sg-v2.1.0`/`sg-v2.1.1`) → **5 retained**. *Historical snapshots: B0 was
  written on pinned `sg-v1.8.1` with 6 retained and `sg-v1.10.1` released-
  but-unpinned; the planning snapshot had `sg-v1.7.0` pinned, PR #81 OPEN and
  `toolbar` wait/consume until the tag. Those are no longer the current state.*
  See `s3-b0-retained-upstream-register.md`.

Keeping 32 components (and their tokens, cards, focus rings, sizes and tests)
in Keel duplicates the design system, drifts from sg releases, and makes every
UI fix a two-place change. The Owner's direction is to consume sg as-is, and
`sg-v1.10.1`/`sg-v1.11.1` are published pinned tags, so S3 can delete the second
implementation in reviewable batches without waiting for S4's token/style
cleanup.

## What Changes

- **Inventory and disposition (recorded in `design.md`):** verify the 47
  modules and the 8/32/5+1 split (5 retained + `toolbar`
  published/consumable, consume-later; the B0 snapshot had 6 retained on
  `sg-v1.8.1` and `nav-stack` moved out with the `sg-v1.10.1` pin bump);
  classify every one of the 32 as a direct
  re-export, a thin prop/behaviour adapter, or a business layout wrapper, with
  its Keel → sg API mapping, deletions, known gaps and call-site migration.
  Retained/waiting components keep their current implementation (frozen) and
  receive an explicit interface contract; `toolbar` is published/consumable on
  the pinned `sg-v2.2.0` (wait/consume-later), and neither it nor the 5
  retained items (`nav-stack` moved out) are force-migrated — the 5
  counterparts are available upstream on `sg-v2.2.0` and migrate in a separate
  PR.
- **Four parallel implementation batches + shared batch 0:** every batch is an
  independent PR with its own component scope, tests, script-generated evidence,
  independent three-axis review (security / functional-link / visual-device)
  plus fresh-context vision review, and `UNCOVERED=0` by the project's
  changed-file definition. Batches cover all 32 components:
  - **B0 shared prerequisites (landed in PR `feat/s3-b0-prereq`):** as-is
    consumer lint baseline, no-style-override + dual-export/inventory guards
    (`scripts/sg-no-style-override.mjs`, `scripts/kit-disposition.mjs`),
    selector/a11y/touch contract + shared helpers, form contract matrix +
    shared fixture, per-batch file ownership/lock list and merge protocol,
    evidence/review runbook + `scripts/s3-evidence-template.mjs`,
    retained/upstream register.
  - **B1 display/static (10):** `alert`, `avatar`, `card`, `empty`, `separator`,
    `skeleton`, `spinner`, `progress`, `kbd`, `label`.
  - **B2 forms (9 + evaluation):** `checkbox`, `combobox`, `field`, `input`,
    `number-input`, `radio-group`, `select`, `switch`, `textarea`; plus the
    `input-group` evaluation (and the `password-input` dependency note).
  - **B3 navigation/layout (6):** `breadcrumb`, `collapsible`, `scroll-area`,
    `segmented`, `tabs`, `table`; plus 5-retained + `toolbar`
    published/consumable interface verification.
  - **B4 overlays (7):** `alert-dialog`, `command`, `context-menu`, `dialog`,
    `dropdown-menu`, `sheet`, `tooltip`.
- **Owner as-is rule for S3:** migrated components render pinned sg components
  directly. Keel may translate props, variants, events, data lists, labels,
  accessibility, test IDs and behaviour, but MUST NOT add Keel colours,
  surfaces, ink, borders, radii, shadows, typography, motion or geometry
  overrides on sg components. When a Keel compound API cannot be expressed
  without repainting sg, call sites migrate to sg's native API and the old
  facade is deleted; it is not kept as a second visual layer.
- **No dual exports:** each batch deletes the old implementation in the same
  PR, exports each symbol once through the kit barrel, updates the kit/preview
  manifests and generated registry/pages coverage, and migrates tests to sg
  parts or layout-only wrappers (no paint).
- **Upstream contribution/communication plan (new section in `design.md`):**
  - the 32 upstream-existing components are consumption-only: Keel does not
    open upstream PRs for them;
  - the **5 retained components + `toolbar` published/consumable** are each
    judged generic-upstream vs Keel business composite. Toolbar is already
    published upstream (`sg-v1.8.0` onward, pinned in `sg-v2.2.0`), so Keel
    records no duplicate family proposal; only a folding/overflow extension may
    be proposed if the released family lacks it. The five remaining retained
    items stay drafts with suggested titles/contracts/acceptance and stay
    frozen; `nav-stack`'s `NavStack`/`NavPage`/`createNavStack` shipped in
    `sg-v1.10.1` (PageHeader still absent) and is now pinned, so `nav-stack`
    left the retained list; Keel MUST NOT pin an unreleased commit or hard-build a new
    local replacement;
  - S2's recorded NativeShell API gaps (`onCollapsedChange`/controlled
    collapse; TUI-readable/replaceable/hide collapse-appearance controls) are
    listed as P0 upstream requests; optional mobile bottom-bar-hide request is
    P2. A ready-to-send `#NSH-Solid-Glass` session briefing is included.
  - **`sg-v1.7.2` benefits** (*historical planning text; executed bump went
    to `sg-v1.8.1`*): v1.7.1 reactive appearance props, Badge `info` tone,
    `NativeShell` collapseSidebar label, Tabs/CardTitle/CardDescription
    `testID`s, new icons, plus v1.7.2 NativeShell/AppShell left-nav
    scroll/brand-search header/sidebarBlur ramp. **Executed sequence:** S2-A
    merged (`f41775ca`) → `chore/sg-v1.8.1` bump (`82616bbc`, pinned
    `sg-v1.8.1` = v1.7.1 + v1.7.2 + v1.8.0) → post-bump NativeShell/AppShell
    visual baseline review (`openspec/changes/keel-s2-sg-shell/evidence/
    2026-12-20-sg-v1.8.1/`) → B0/B1–B4 shell-based evidence uses that baseline.
    **Executed dependency bump (separate PR `feat/sg-v1.10.0-bump`): pinned
    `sg-v1.10.0`** (`c22f7d11…` → `5b017d8d…`) **and retargeted to its patch
    `sg-v1.10.1`** (`a2c4f8e8…` → `825d6e92…`, published 2026-12-20; additive
    Editors, SplitView/DockArea/NavStack/NavPage/createNavStack/TitleBar,
    Accordion parts, Menu, Input/Textarea host-prop fixes, v1.10.1 contrast +
    platform/layout follow-ups), which moved `nav-stack` out of retained (5
    retained). **Current pin bump (separate PR `feat/sg-v1.11.0-bump`): first
    pinned `sg-v1.11.0` (`c6fd2ed5…` → `a12dd900…`), retargeted before merge to
    its patch `sg-v1.11.1`** (`f204efcb…` → `fa024ff6…`, published
    2026-12-21T05:30:39Z; v1.11.0 additive `PageStack` clone anchor +
    `cloneTop`/`settleSelection`, `Command` `onCancel`/`autoFocus`/`loading`/
    `searchPrefix`/`searchSuffix`, Preview dialog variant, i18n scanner
    hardening; v1.11.1 patch i18n scanner edges, demo IconButton, docs, no
    public API change), with `design.md` §9.8 inventory and the visual smoke
    under `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`.
  - **`sg-v1.8.0` Batch 1** (*historical planning text: PR #81 was OPEN with
    no tag*): `Toolbar` family is now **published/consumable on `sg-v1.8.0`/
    `sg-v1.8.1`** (no duplicate local draft; B4 migrates only the bounded
    overflow dependency), and `DataTable`/`Tree`/`Scrollbar`/`Drawer` are
    available on the pinned surface for B3 `table`/`scroll-area` and B4 `sheet`
    (no pre-tag wait). Each batch still runs the upstream check for newer
    active work; any confirmed family is wait/consume (no local duplicate, no
    branch/commit pin). Which of the remaining retained items
    (`input-group`/`item`/`listbox`/`password-input`/`status`; `nav-stack` is
    in `sg-v1.10.1`/`sg-v1.11.1`) upstream might cover remains a question for the
    `#NSH-Solid-Glass` session, not an assumption.
  - No upstream issue/PR is opened and no session message is sent by this
    planning change; after Owner confirmation a subagent may open them.

## Goals

- One reviewable plan that covers all 32 self-maintained components, splits
  them into independently shippable PR batches (6–10 components per batch), and
  leaves shell (`S2`) and old-kit/token deletion (`S4`) out of scope.
- Every migrated component has a precise Keel → sg mapping and disposition,
  so a subagent can implement one batch without re-deciding design.
- Keep the Owner's as-is rule testable: no style override, no dual export, no
  unreleased upstream pin, and honest evidence/review per batch.
- Make the upstream-vs-Keel boundary explicit for the 5 retained items on the
  pinned `sg-v2.2.0` (available upstream since issue #135; `nav-stack` moved
  out with the pin bump),
  `toolbar` published/consumable and S2 shell gaps instead of defaulting
  everything to local maintenance.

## Non-goals

- **No shell work:** S2-A PR #547, S2-B (settings secondaryNav/settings shell),
  S2-C (workspace fill/WorkspaceShell/Sidebar), S2-D (KitGallery/preview
  AppShell) stay in `keel-s2-sg-shell`. They may run in parallel only per the
  conflict/merge protocol in `design.md`.
- **No `resizable*` or legacy shell migration:** `web/src/ui/kit/layout/**`
  (`workspace-shell`, `sidebar`, `settings-shell`, `resizable`,
  `resizable-pane`, `materials`) is S2/S4. This change does not delete or
  restyle it.
- **No token/styles deletion:** `web/src/ui/kit/tokens.ts` and
  `web/src/ui/kit/components/styles.tsx` reduction is S4; only helpers proven
  unused by a batch may be removed in that batch (and recorded).
- **No `web/src/open-intelligent/**` migration:** its 13 component `.tsx`
  files (+ 4 helper files: `index.ts`, `file-size.ts`, `styles.ts`,
  `tokens.ts`) belong to the separately vendored `open-intelligent-nsh` layer.
  It is a follow-up, not Keel's old kit; see `design.md` §1.
- No product feature/route/API/schema/permission changes; no new component
  variants invented; no theme override; no sg pin change; no issue #528/#485/
  #519 edits; no upstream repository change, issue/PR or session message in
  this planning change; no merge to main.

## Risks

- **API gaps are real, not cosmetic.** Some sg components are structurally
  different from Keel's compound or rich APIs: `Empty` (compound → data props),
  `Tabs`/`Breadcrumb`/`Collapsible`/`DropdownMenu`/`ContextMenu` (compound →
  data/items), `Command` (missing `autoFocus`/`loading`/`searchSuffix`/
  `maxHeight`/`empty` JSX), `Dialog` (required title/always-visible close vs
  `command-palette`'s titleless/no-close/zero-padding use), `Card`
  (`size="sm"`/header props), `Table` (`columns` template/`bare`),
  `Progress` (0–1 vs 0–100), `Skeleton` (`lines`), `Checkbox`/`Switch` row
  layout, `Select`/`Combobox`/`Input`/`NumberInput` prop gaps, and
  `ScrollArea` (vertical-only). Each mapping/table entry and batch task records
  whether to adapt or migrate call sites; a gap that cannot be expressed without
  a Keel style override becomes a documented residual for Owner, not a local
  restyle.
- **Large batch surface.** B1/B2 touch many screens through high-density kit
  components (Card 25, Empty 20, Input 22, Select 17, Switch/Checkbox 7 each).
  Batch 0's audit, file ownership and per-batch gates bound the work.
- **Shared aggregator conflicts.** `web/kit/kit-manifest.tsx`,
  `web/kit/preview/preview-manifest.tsx`, generated registries and pages
  coverage are touched by every batch. PRs are developed in parallel but
  merged serially with rebase + regeneration; only one registry-touching PR
  merges at a time.
- **Overlap with S2-B/C/D.** Screens and kit manifest/preview files also move
  in S2. Batch 0 records block-level ownership + one merge coordinator; all
  settings blocks (B1/B2/B4) wait for S2-B, B3 navigation/Tabs edits and B1
  workspace edits wait for S2-C, and preview regenerations coordinate with
  S2-D. Component-level work for B4 can start after S2-A.
- **Evidence cost.** Each batch needs before/after packaged builds,
  script-generated HTML/JSON with per-changed-file coverage and independent
  review. This is required per batch, not deferred to S4.
- **Upstream waits.** For the remaining retained items, S2 NativeShell gaps
  and any family under active upstream work, the plan may intentionally wait
  for an upstream tag. Batch tasks must say so and must not pin an unreleased
  commit or create a parallel local implementation. (`toolbar` is published on
  the pinned `sg-v2.2.0`; `nav-stack`'s NavStack/NavPage is published and
  pinned in `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.2.0`, so `nav-stack` left the
  retained list; the 5 retained counterparts shipped in `sg-v2.2.0`, issue
  #135, and migrate in a separate PR.)
- **Upstream churn (`sg-v1.11.1` pinned/released; before it `sg-v1.10.1`).**
  *Historical planning text:* `sg-v1.7.2` was published and PR #81 (`sg-v1.8.0`
  Batch 1) was in re-review. **Current:** S2-A merged (`f41775ca`), the
  `sg-v1.8.1` bump landed (`82616bbc`, includes v1.7.2 + v1.8.0), the
  post-bump NativeShell/AppShell baseline review is
  `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`, and the
  `sg-v1.10.1` bump (`feat/sg-v1.10.0-bump`) pinned `sg-v1.10.1`, and the
  `sg-v1.11.1` bump (`feat/sg-v1.11.0-bump`) pinned `sg-v1.11.1`, the
  `sg-v2.1.0`/`sg-v2.1.1` bumps pinned those tags, and the `sg-v2.2.0` bump
  (`chore/sg-v2.2.0-bump`) now pins the latest released upstream `sg-v2.2.0`
  (additive minor: SmallWindow + consumer components; no breaking change). B0 defines the per-batch upstream
  check/register (`s3-b0-retained-upstream-register.md`); no unpinned commit
  is allowed. A batch whose counterpart is reworked upstream moves to waiting.

## Capabilities

### New Capabilities

- `solid-glass-component-migration`: S3's component migration contract — the
  47-module inventory (8 consumed / 32 migrated / 5 retained on pinned
  `sg-v2.2.0` + 1 published/consumable `toolbar`; `nav-stack` moved out with
  the `sg-v1.10.1` pin bump; the 5 retained counterparts are available
  upstream on `sg-v2.2.0` — issue #135 — and migrate in a separate PR), as-is consumption rules,
  disposition/adapter/wrapper limits,
  no-dual-export rule, batch boundaries/acceptance/evidence,
  retained-interface rules, upstream contribution process and S2/S4
  boundaries.

### Modified Capabilities

None in this planning change. Future batch PRs update the existing base specs
where their requirements name migrated kit behavior (`ui-kit`,
`component-sizing`, `ui-alignment`, `ui-craft`, `localization`,
`web-test-baseline`); this planning change does not edit them.

## Impact

- **This change:** the planning PR added
  `openspec/changes/keel-sg-component-migration/{proposal.md,design.md,
  tasks.md,specs/solid-glass-component-migration/spec.md}`; **B0 (PR
  `feat/s3-b0-prereq`) adds** the shared prerequisites listed in `design.md` §5:
  `scripts/{kit-disposition,sg-no-style-override,s3-evidence-template}.mjs`,
  `web/src/ui/kit/test/{sg-test-helpers.ts,s3-b0-form-contract.ts}` and
  `web/src/ui/kit/components/{harness-s3-b0-prereq.tsx,s3-b0-prereq.test.tsx,
  s3-b0-forms.test.tsx,harness-s3-b0-forms.tsx}`, a re-checked registry
  (the test-only helpers live under `web/src/ui/kit/test/`, which the registry
  scan skips, so `web/kit/kit-registry.generated.tsx` has no diff), the
  regenerated `scripts/web-tests-shards.json`, and B0 docs under the change
  (`s3-b0-*.md`). No product component implementation
  migrated, no `third_party/nsh-solid-glass` pin change, no
  `web/theme.solid-glass.json` change, no issue edit and no upstream repository
  change.
- **Future S3 batches:** `web/src/ui/kit/components/**`, their tests and
  harnesses, `web/kit/{kit-manifest.tsx,kit-registry.generated.tsx,preview/**,
  ComponentsCanvas.test.tsx}` and `page-coverage` generated files, `web/kit`
  tests, affected product screens importing the migrated components, and
  related api/spec clauses. No Go/API/schema/route/permission scope.
- **Gates per batch:** `nsh check` in `web` and `web/kit`; affected kit/TUI/web
  suites; `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs
  --self-test`; `--root web/src/ui/kit` is B0-advisory with the 2 expected raw
  kit hits (`select.tsx:32`, `combobox.tsx:33`) currently masked by S2-A's
  whole-file opt-out comments (see `s3-b0-lint-baseline.md`) and becomes B2's
  clean exit gate after those opt-out comments are removed; full `--root web`
  starts with 2 kit + 2 open-intelligent hits and after B2 keeps only the 2
  recorded open-intelligent hits until the follow-up (recorded, not silently
  passed); `scripts/solid-glass-imports.mjs --self-test --web web`;
  `scripts/kit-imports.mjs --web web`; `scripts/kit-disposition.mjs --self-test`
  and `--web web`; `scripts/sg-no-style-override.mjs --self-test` and
  `--web web`; `scripts/s3-evidence-template.mjs --self-test`;
  `gen-registry --check`; `pages-coverage --check`; `kit-size-vocabulary`,
  `kit-size-lint`, `kit-icon-lint`, `ui-alignment`, `theme-stock-equivalence`,
  `table-columns`, `preview-boundary` (`--web web --kit web/kit`),
  `web-tests-shards --check`; `git diff --check`. Full recipe:
  `s3-b0-evidence-runbook.md` §6.
- **Evidence per batch:** script-generated HTML/JSON report, before/after
  packaged builds, `UNCOVERED=0` by the changed-file definition,
  `sourceDirtyAtCapture` recorded, no `/tmp` paths or production writes,
  390/768/1024/1440 × light/dark (plus TUI where the component is reachable),
  independent A/B/C axes and fresh-context vision PASS, P0/P1 zero.

## Acceptance

- `openspec validate keel-sg-component-migration --strict` passes and
  `git diff --check` is clean.
- `design.md` contains the verified inventory (8/32/5+1 on the pinned
  `sg-v1.11.1`, including the `number-input` and `open-intelligent` reality
  checks), the full
  32-component mapping table, the retained + toolbar interface table, the B0–B4
  batch plan with files/tests/evidence/acceptance, conflict/order rules, and
  the upstream-contribution/communication section with issue/PR titles, minimal
  contracts, acceptance and briefing, plus the `sg-v1.8.1` bump
  benefits/acceptance, the released `sg-v1.8.0` Batch 1 facts and the
  `sg-v1.10.1`/`sg-v1.11.1` pin bump inventories (§9.7/§9.8). Current
  state header + `s3-b0-*.md` companion docs keep the plan truthful as upstream
  releases move.
- `tasks.md` has actionable, assignable tasks per batch (including the
  "由子代理 X 执行 / only batch files / read plan / tick tasks & commit"
  instruction), covering all 32 components, the `input-group` evaluation, the
  retained/waiting documentation and the shared B0 prerequisites; B0's tasks are
  ticked with its landed files.
- B0's PR (`feat/s3-b0-prereq`) is open for independent review and does not
  merge; it changes no product component implementation, no sg pin, no theme,
  no issue, no upstream, and no S2/S4 files.
- The original planning PR is merged (`1b28749e`); it stayed planning-only and
  did not change production code, the sg pin, issues, or upstream.

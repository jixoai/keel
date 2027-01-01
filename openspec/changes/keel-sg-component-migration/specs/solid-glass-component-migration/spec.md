# solid-glass-component-migration Specification

## Purpose

Define S3 of Keel's Solid Glass adoption: migrate the remaining kit components
that have a pinned-sg counterpart as-is in independent reviewable batches,
keep the retained interfaces explicit (**5 retained** historically; the
`sg-v1.10.1` bump dropped `nav-stack`; B0's `sg-v1.8.1` snapshot had 6;
`sg-v2.1.0`/`sg-v2.1.1` added no retained item; **`sg-v2.2.0` shipped all 5
retained counterparts, issue #135 — migrated in the separate
`keel-sg-retained-migration` PR #611; on the current `sg-v2.14.1` pin
disposition is consumed=46/migrating=1/retained=0/waiting=0**; plus
published/consumable `toolbar`), and record the upstream
contribution path without changing upstream. Planning rows written against
`sg-v1.7.0` and B0 snapshots on `sg-v1.8.1` are the historical decision record;
the B0 companion docs (`s3-b0-*.md`) carry the current pin/release register.
The `sg-v2.1.0` bump (2026-12-22, `design.md` §9.9) refreshed the theme to
stock v2.1.0 and moved `combobox` from waiting to migration candidate (still
not migrated in the bump). The `sg-v2.1.1` patch bump (2026-12-23,
`design.md` §9.9.1) carried that surface unchanged: theme sha unchanged, no
breaking API, RingMeter HUD primitive added (not a retained/migration item),
Windows framed Mica demo fix (demo-only), 5 retained unchanged. The
`sg-v2.2.0` additive minor bump (2026-12-23, `design.md` §9.9.2) added the
`SmallWindow` layout (PR #133), the consumer components (issue #135 / PR
#136: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`, `Status`,
`PasswordInput`, `PageHeader`), `InputGroup` inline orientation and
`MenuSectionHeading`; theme sha unchanged, nsh 0.10.1 unchanged, no breaking
API; the 5 retained modules were migrated in the separate
`keel-sg-retained-migration` PR (#611). The `sg-v2.3.0` additive minor bump
(2026-12-23, `design.md` §9.9.3) moves the runtime pin to nsh 0.11.0 and
adds `GradientText` + `gradientTextStyle`, `TurnStatus`/`Reasoning` shimmer,
the native TitleBar height snapshot (issue #141 / PR #144) and Batch 3
a11y/state-matrix tests; theme sha unchanged, no breaking API, no migration
content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.4.0` additive minor bump (2026-12-24, `design.md` §9.9.4) adds the
AI Chat View public module (`src/sg/views/ai-chat/`, 36th module) and Preview
entry, the AI-elements consumer asks, the NativeShell/UnifiedShell lazy
bar-frame styles (#141), and the AI a11y follow-up (#33); theme sha unchanged,
nsh 0.11.0 unchanged, no breaking API, no migration content change;
disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.4.1` additive patch bump (2026-12-24, `design.md` §9.9.5) adds AI
Chat View default attachment thumbnails (`attachmentThumbnailSource`
module-only; `AIChatAttachmentCard` renders `thumbnailUri`/image `uri` through
kit `AttachmentMedia variant="image"` + nsh `Image`, uploading spinner
precedence, icon/onError fallback; Preview default variant thumbnail); theme
sha unchanged, nsh 0.11.0 unchanged, no breaking API, no migration content
change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.4.2` additive patch bump (2026-12-24, `design.md` §9.9.6) adds
IME/CJK composition gating for composers (internal `compositionGate()`,
`Composer`/`PromptInput` refuse submit while composing or in the turn a
composition ends, additive `onCompositionChange` on both plus
`InputGroupInput`/`InputGroupTextarea`, `AIChatView` default composer inherits
the gate); theme sha unchanged, nsh 0.11.0 unchanged, no breaking API, no
migration content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.1` 7-tag pin bump (2026-12-25, `design.md` §9.9.7) lands
`sg-v2.4.3`–`sg-v2.9.1` at once: `DecisionCard` protocol (new 37th module
`src/sg/kit/decision.tsx`), `AIChatCommandView` + `aiChatCommandSlice`,
`MessageScroller` virtualized `List` body, `ModelSelector` slots/`renderOption`/
controlled open, `GlassShortcutInput`, `ConfirmDialog`/`AlertDialog` initial
focus on footer Cancel (`sg-v2.4.3` is preview-only); additive only, no
breaking/renamed export; theme sha unchanged, nsh 0.11.0 unchanged, no
migration content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.3` patch bump (2026-12-26, `design.md` §9.9.8) lands
`sg-v2.9.2`–`sg-v2.9.3`: `sg-v2.9.2` field/OTP cell contrast gate
(`scripts/check-contrast.mjs` self-tests 80 → 85) and `sg-v2.9.3` Submenu
keyboard verification (`src/sg/kit/overlay-a11y.test.tsx` +85, 644 tests in 70
files); both test/docs-only, no new barrel export, no breaking API; theme sha
unchanged, nsh 0.11.0 unchanged, no migration content change; disposition
consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.5` patch bump (2026-12-26, `design.md` §9.9.9) lands
`sg-v2.9.4`–`sg-v2.9.5`: `sg-v2.9.4` gives `Segmented` radio semantics
(`nsh/base` `RadioGroup`/`Radio`, `checked`, Left/Right/Space, no Home/End;
behaviour-only, same look/API) and `sg-v2.9.5` closes recorded sg-v1.7.0 P3
test gaps (test/contract/docs-only + SpotlightCard `-light` derived testID);
no new barrel export, no public API prop/theme/motion/runtime change (version
metadata 2.9.3→2.9.5); theme sha unchanged, nsh 0.11.0 unchanged; Keel adapts
only its Segmented test assertions to the radio role/`checked` vocabulary; no
migration content change; disposition
consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.6` patch bump (2026-12-26, `design.md` §9.9.10) lands
`sg-v2.9.6`: consumer lint edges (lint/docs-only) — `scripts/lint-solid-glass.mjs`
`standard-select` hardening (type-only imports/re-exports skipped; namespace
imports/uses and raw/named/aliased/multiline/wildcard re-exports flagged;
ignore comment still opts out; self-tests 7 → 28) plus docs; only
`src/sg/version.ts` moves (`SG_VERSION` 2.9.5→2.9.6), no new barrel export,
no public API prop/theme/motion/runtime change; theme sha unchanged, nsh
0.11.0 unchanged; hardened lint clean on the Keel tree; no migration content
change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.7` additive minor bump (2026-12-26, `design.md` §9.9.11) lands
`sg-v2.9.7`: public `PreviewPanel` over a host-owned plain-string catalog —
new 38th public module `src/sg/preview/` exporting `PreviewPanel`, the catalog
types and pure helpers (15 new value exports, 11 new type exports); demo
adaptation; contract gate rule (s) 533 self-checks; catalog 138 Preview
entries / 278 components / 38 modules; 669 tests / 72 files; additive only,
no breaking change, no public API prop removal; theme sha unchanged, lint
script unchanged, nsh 0.11.0 unchanged; no migration content change;
disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.8` additive minor bump (2026-12-26, `design.md` §9.9.12) lands
`sg-v2.9.8`: lazy page/specimen loading, preload-on-intent and Solid Glass
boot spinner — new optional props `onItemIntent` on `AppShell`/`NativeShell`/
`UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/
`testID` on `Btn`; demo lazy page/specimen loading + web bundle split; Solid
Glass web boot spinner; contract gate rule (s) adds 6 probes + 6 self-test
cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks);
catalog 138
Preview entries / 278 components / 38 modules; 685 tests / 75 files; no new
barrel export; additive only, no breaking change, no public API prop removal;
theme sha unchanged, lint script unchanged, nsh 0.11.0 unchanged; no migration
content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.10` fix patch bump (2026-12-26, `design.md` §9.9.14) lands
`sg-v2.9.10`: BubbleReactions in-flow pill row + Sheet on the native Dialog
layer (two Owner-reported fixes, #167/#657) — no breaking change, `SheetProps`
unchanged (Drawer inherits); new named export `sheetWindowInset` in
`src/sg/window.ts` (+29, re-exported through the existing `export * from
"./window"` in `src/sg/index.ts`; barrel module already exported, one new
named export), `SG_VERSION` `"2.9.9"` → `"2.9.10"`; Sheet renders on
`nsh/base` Dialog (`BaseDialog`) with a desktop title-bar band inset
(`max(44, titleBar().height)` + safe top) for top-edge panels
(fullscreen/top/left/right; bottom none); BubbleReactions is an in-flow flat
glass pill row (no absolute overlay) and `BubbleContent` alignment defaults
from `Bubble` (`BubbleAlignContext`); delta 8 commits / 39 files +1519/−181;
new tests `src/sg/kit/sheet-native.test.tsx` (11) + fixture, `window.test.ts`
+1; catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76
files; contract gate 586 self-checks (rule (t) Sheet 42 probes + 28 self-test
negatives → 567; rule (u) BubbleReactions → 586); ai-parity 114; contrast gate
85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
breaking change, no public API prop removal; theme sha unchanged, lint script
unchanged, nsh 0.11.0 unchanged; no Keel call-site change; no migration
content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.9` test/docs-only patch bump (2026-12-26, `design.md` §9.9.13)
landed `sg-v2.9.9`: NativeShell Windows-strip and phone-bottom-bar intent
tests — no production code, no public API, no new barrel export (`src/sg/index.ts`
diff empty), no theme/motion/runtime change; `SG_VERSION` `"2.9.8"` → `"2.9.9"`
was the only runtime-visible export change; 3 new live headless `onItemIntent`
tests; catalog 138 Preview entries / 278 components / 38 modules; 688 tests /
75 files; contract gate 539 self-checks unchanged; contrast gate 85 unchanged;
did NOT contain the #167 Sheet/drawer fix — landed in `sg-v2.9.10`; theme sha
unchanged, lint script unchanged, nsh 0.11.0 unchanged; no migration content
change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.11` docs/CI/chips-only patch bump (2026-12-27, `design.md`
§9.9.15) lands `sg-v2.9.11`: nsh 0.11.1 runtime pin bump (docs/CI/chips-only) —
patch: no production code, no public API, no theme/motion change, no
test-count change; the sg tree's runtime pin moves to nsh 0.11.1 (`9b9260c`)
across CI, README×12, AGENTS, INTEGRATION, runtime chips, locales, research
notes and `src/sg/**` comments only; `SG_VERSION` `"2.9.10"` → `"2.9.11"` is
the only runtime-visible export change; `src/sg/index.ts` diff empty; no new
export; delta 5 commits / 51 files +295/−133; archived upstream OpenSpec
`2026-12-27-nsh-0111-runtime-pin`; catalog 138 Preview entries / 278 components
/ 38 modules; 701 tests / 76 files unchanged; contract gate 586 self-checks
unchanged; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
`scripts/lint-solid-glass.mjs` diffs empty; Keel has no call-site change and
Keel's own nsh pin is untouched; theme sha unchanged, lint script unchanged;
no migration content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.10.0` progressive-blur removal (breaking), SmallWindow material +
drag, Android blur-less + onBack, demo GitHub link minor bump (2026-12-29,
`design.md` §9.9.18) lands `sg-v2.10.0`: progressive-blur regression fix
(removes injected band-base Views + breaking public `rampBaseStyle` removal;
host grounding via internal `src/sg/ground.tsx`), SmallWindow floating-canvas
material + whole-surface `windowDrag`, Android always blur-less in nsh 0.11.1
(longbridge/nsh#8715) + opaque non-native drawer/overlay fallback + `onBack`
on AppShell/NativeShell/UnifiedShell, public type change `SmallWindowTier`
narrows and drops `"android"` (`smallWindowTier()` → `"fallback"`), demo
GitHub link + additive `IconName` `github`; 4 PRs merged since
(#181/#180/#179/#178) + #177 docs; `SG_VERSION` `"2.9.13"` → `"2.10.0"`;
`src/sg/index.ts` diff empty (no new export); delta 22 commits / 113 files
+3563/−993; 715 tests / 77 files; contract gate 705 self-checks; catalog 139
Preview entries / 279 components / 38 modules; state matrix 60/98/158; ai-
parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-
solid-glass.mjs` diffs empty; Keel has no product call site for
removed/changed symbols
(`rampBaseStyle`/`SidebarBlurBase`/`railBlurBase`/`sidebarBlurBase` grep 0 in
`web/src` product; only the smoke test updated; no
`SmallWindowTier`/`SmallWindow` product call site; no `onBack` shell prop; no
`github` `IconName`); Keel's own nsh pin untouched; theme sha unchanged, lint
script unchanged; no migration content change; disposition
consumed=46/migrating=1/retained=0/waiting=0.
The current pin is `sg-v2.14.1` (patch on `sg-v2.14.0`, 12 commits / 54 files +1859/−419: PR #217 NativeShell top-bar brand in the main toolbar on every mode (sidebar `TitleBar` pane keeps only the toggle + `sidebarHeader` slot; `native-sidebar-brand` removed; `nativeToolbarBrandShown` all true; brand wrapper `minWidth: 24` + title region 72 pt floor), Windows adaptive sidebar band (`native-sidebar-header` padding 8, no `titleBar().left` read), internal `src/sg/capsule.tsx` all-pill radius 996 for capsule `Btn`/`Button`/`IconButton`; PR #216 `previewVariantState` + additive `syncStateToVariant` (default false); `SG_VERSION` `"2.14.0"` → `"2.14.1"`; 1098 tests / 82 files; contract gate 985 self-checks; 281 components / 39 modules; theme/ and lint diffs empty); prior pin `sg-v2.14.0` landed the unified shell header brand + edgeFade + Liquid Glass tuning; prior pin `sg-v2.13.1` landed the consumer test-practice gate + Windows left-sidebar nav +
NavPage back contract patch bump (2026-12-31, `design.md` §9.9.21,
jixoai/keel#746) lands `sg-v2.13.1` (PR #197 `feat-sg-testing-best-practice`
issue #196; patch on `sg-v2.13.0`: `scripts/check-test-practice.mjs` +
`--self-test` 31 checks + consumer `--root <consumer-root>` mode skipping pinned
sg copies, one app per test; upstream suite refactor to 1001 tests / 79 files;
no `src/sg/**` product change except `version.ts` + tests) and, on top of
`sg-v2.12.0`, PR #199 `fix-native-windows-left-rail` issue #198 + PR #195
`refactor-navpage-back` issue #194: NativeShell's Windows desktop windows keep
first-level nav in the LEFT sidebar (`full` / `collapsed` / `drawer`), `ShellMode`
drops `"horizontal"`, the `native-nav-strip` strip/testID and
`stripButton`/`navStrip` are removed, and `nativeToolbarBrandShown` narrows its
public mode union 5→4 (`"full" | "collapsed" | "drawer" | "mobile"`) while
Windows chrome (frameless caption reserve 138 pt, Mica wash) is unchanged; the
three shells register their `nsh/mobile` `BackHandler` listener only while their
drawer is open or `onBack` is passed, and the kit `NavPage` passes the official
back contract (`popOnBack` / `onBackPress` / `onDismiss` / `popOnSwipe`) through
to `nsh/base` (no API change); `SG_VERSION` `"2.12.0"` → `"2.13.1"`;
`src/sg/index.ts` diff empty; cumulative delta `sg-v2.12.0..sg-v2.13.1` 17
commits / 65 files +3296/−558; 1001 tests / 79 files; contract gate 804
self-checks (rule (x) 782→800; rule (ab) 800→804); catalog 140 Preview entries /
280 components / 39 modules; state matrix 61/99/160; ai-parity 114 unchanged;
contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs
empty; Keel impact: no call-site change (no Keel code consumes the narrowed
union or `native-nav-strip`, no shell `onBack`, no product `NavPage`); new
headless `web-extras` test `web/src/screens/windows-nav.tui.test.tsx` asserts
Windows `platform: "windows"` → left sidebar at 1280 (`native-sidebar` x 0/192,
no strip, collapse/expand), narrow drawer at 700 (`chat-view.harness`
`shell: true`, `Open menu`) and phone 390 bottom bar — it registers an explicit
skip under `--target tui` (where `platform.os` is forced to `"macos"`); smoke
test asserts `SG_VERSION` `"2.13.1"` + the NavPage back contract; the consumer
test-practice gate (`--root .`) is clean after fixing its 25 initial findings
and is wired into CI `gates`; Keel's own nsh pin untouched; no component
migrated; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.12.0` PreviewPanel bay scroll + container-layer modals + ChartStatCard
minor bump (2026-12-30, `design.md` §9.9.20, jixoai/keel#737) lands
`sg-v2.12.0` (PR #191 `fix-sg-preview-bay-scroll-and-scoped-dialog` issue #189
+ PR #192 `feat-sg-chart-stat-card` issue #190): `PreviewPanel` bay bounded
scroll (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420, `${prefix}-bay-scroll`,
bounded flex chain, natural rail height); additive `layer?: DialogLayer`
(`"window" | "container"`, default unchanged; `"container"` in-tree
`ScopedDialog`/`ScopedSheet` over the nearest positioned ancestor; nsh 0.11.1
has no scoped modal host — Tab trap/focus restore/aria-modal inerting stay
upstream); 39th module `src/sg/kit/stats.tsx` `ChartStatCard` + pure UTC-day
window helpers/types; `SG_VERSION` `"2.11.0"` → `"2.12.0"`; delta 9 commits /
47 files +3166/−214; 731 tests / 78 files; contract gate 782 self-checks (rule
(z) 749 + rule (aa) 782); catalog 140 Preview entries / 280 components / 39
modules; state matrix 61/99/160; ai-parity 114 unchanged; contrast gate 85
unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel wiring:
kit Dialog/AlertDialog/Sheet adapters forward `layer`; ComponentsPreview canvas
Dialog/AlertDialog/Sheet cards render `layer="container"` inside their
positioned card stage, main-canvas layer specimens use real adapters, canvas
card bodies scroll; the PreviewPanel bay scroll needs no call-site change;
smoke test asserts `ChartStatCard` + pure helpers; Keel's own nsh pin untouched;
no component migrated; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.11.0` `Collapsible` framed/bare faces minor bump (2026-12-29,
`design.md` §9.9.19) lands `sg-v2.11.0`: `Collapsible` gains optional
`variant?: "framed" | "bare"` (type `CollapsibleVariant` via the existing
`export * from "./kit/navigation"`; `src/sg/index.ts` diff empty) — `framed`
(default) one `panel()` face + row inset 6 pt at `concentric(R.card, 6)` = 8,
icon tile 7; `bare` no root panel/padding/ring, row `R.control` = 11 for
embedding in a caller `Card`/dialog; props/a11y/content mount/motion
unchanged; PR #186 `fix-sg-collapsible-bare` (jixoai/keel#713 Q7); preview
variants `framed`/`bare`; `SG_VERSION` `"2.10.0"` → `"2.11.0"`; delta 11
commits / 53 files +884/−154; 717 tests / 77 files; contract gate 724
self-checks (rule (y)); catalog 139 Preview entries / 279 components / 38
modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85
unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel
migrates `settings.tsx` 4 Card-hosted disclosures to `variant="bare"` and
keeps `ModelMetadataDialog` `model-advanced` framed; smoke test renders both
faces; Keel's own nsh pin untouched; no component migrated; disposition
consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.13` SearchField accessible-name fallback patch bump
(2026-12-28, `design.md` §9.9.17) lands `sg-v2.9.13`: SearchField
accessible-name fallback for empty label/placeholder (PR #174) — patch:
`src/sg/kit/consumer.tsx` (+6/−2) computes `SearchField`'s accessible name
with a new `fieldLabel()` helper (`props.accessibilityLabel?.trim() ||
props.placeholder?.trim() || "Search"`), so an empty-string or whitespace-only
`accessibilityLabel`/`placeholder` counts as absent and falls through to
`"Search"` instead of producing an empty accessible name; no new prop, no
public API/theme/motion/runtime change; `SG_VERSION` `"2.9.12"` →
`"2.9.13"`; `src/sg/index.ts` diff empty (no new export); delta 5 commits /
23 files +138/−56; archived upstream OpenSpec
`2026-12-28-fix-sg-search-label-fallback`; contract gate rule (v) probe
tightened to require `fieldLabel()` + the trim chain and self-test negative
extended with an `??` chain (rule (v) stays 12 probes + 12 self-test cases →
640 self-checks); new SearchField fixture cases `search-empty-placeholder` /
`search-blank-placeholder` and live assertions in
`src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77 files);
catalog 139 Preview entries / 279 components / 38 modules; state matrix
60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
`scripts/lint-solid-glass.mjs` diffs empty; Keel has no new call site and no
product source change — `SearchField` is exported but unused in Keel product
code, so the accessible-name fallback changes nothing at existing call sites;
Keel's own nsh pin untouched; theme sha unchanged, lint script unchanged; no
migration content change; disposition consumed=46/migrating=1/retained=0/waiting=0.
The `sg-v2.9.12` SearchField + progressive-blur ramps patch bump (2026-12-28,
`design.md` §9.9.16) lands `sg-v2.9.12`: SearchField + progressive-blur ramps
(band masks, scroll-driven reveal, opaque bases) — patch: new public consumer
`SearchField` (`src/sg/kit/consumer.tsx`; barrel `SearchField` +
`SearchFieldProps` + `SearchFieldLabels`: glass search field on kit `Input`
with leading search mark, `role="search"`/`textbox`, clear `IconButton` +
Escape clear with focus restore, `Spinner` + busy while loading, `onSubmit`,
sm/md) and the progressive-blur rework — `buildRows` MagicUI four-stop band
masks (last layer `transparent (N-1)/N%, black 100%`), `ProgressiveBlur`
optional `reveal`/`dir` scroll-driven translate reveal (root opacity stays 1),
new pure exports `rampMounted`/`rampProgress`/`rampBaseStyle` (opaque underlay
only on token-fill + in-app blur paths; skipped on floating/Mica/native/
blur-less fallback), host adaptation in `shell-core.tsx`/`layout.tsx`/
`native-shell.tsx`/`unified-shell.tsx`/`preview/panel.tsx` — fixing the
Owner-reported dark-mode ramp white haze; `SG_VERSION` `"2.9.11"` →
`"2.9.12"`; delta 11 commits / 68 files +2197/−284; archived upstream OpenSpec
`feat-sg-search-field` + `fix-sg-progressive-blur-ramps`; catalog 139 Preview
entries / 279 components / 38 modules; 715 tests / 77 files; state matrix
60/98/158; contract gate 640 self-checks (rule (v) SearchField 598; rule (w)
ramps 640); ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
`scripts/lint-solid-glass.mjs` diffs empty; Keel has no new call site and no
product source change — existing `NativeShell`/`AppShell`/`UnifiedShell`/
`ProgressiveBlur` call sites receive the reworked ramp from pinned shell
source; Keel's own nsh pin untouched; theme sha unchanged, lint script
unchanged; no migration content change; disposition
consumed=46/migrating=1/retained=0/waiting=0.
Refs #528, #485, #519.

## ADDED Requirements

### Requirement: S3 inventory and scope are exact

The change MUST record the 47-component inventory as 8 already consuming sg,
32 to migrate, 5 retained on the pinned `sg-v2.2.0`, and `toolbar`
published/consumable. The 5 retained counterparts are available upstream on
`sg-v2.2.0` (issue #135) and were migrated in PR #611 (current `sg-v2.14.0`
disposition: consumed=46/migrating=1/retained=0/waiting=0).

#### Scenario: the 47-module split is verified

- **WHEN** the S3 plan is reviewed against the pinned `sg-v2.2.0` source
  (the B0 snapshot was `origin/main` `82616bbc` on `sg-v1.8.1`; the
  `sg-v1.10.0`/`sg-v1.10.1`, `sg-v1.11.0`/`sg-v1.11.1`, `sg-v2.0.0`/`sg-v2.1.0`,
  `sg-v2.1.1` and `sg-v2.2.0` pin bumps are separate PRs)
- **THEN** the 8 already-consuming modules are `accordion`, `badge`, `button`,
  `link`, `pagination`, `popover`, `toast`, `toggle`
- **AND** the 32 migration modules are `alert`, `alert-dialog`, `avatar`,
  `breadcrumb`, `card`, `checkbox`, `collapsible`, `combobox`, `command`,
  `context-menu`, `dialog`, `dropdown-menu`, `empty`, `field`, `input`, `kbd`,
  `label`, `number-input`, `progress`, `radio-group`, `scroll-area`,
  `segmented`, `select`, `separator`, `sheet`, `skeleton`, `spinner`, `switch`,
  `table`, `tabs`, `textarea`, `tooltip`
- **AND** the 5 retained modules on the pinned `sg-v2.2.0` are `input-group`,
  `item`, `listbox`, `password-input`, `status` — their counterparts are
  available upstream on `sg-v2.2.0` (`Item`/`ItemGroup`/`ItemSeparator`,
  `Listbox`, `Status`, `PasswordInput`, `PageHeader` in
  `src/sg/kit/consumer.tsx`; `InputGroup` `orientation: "inline"` in
  `src/sg/kit/ai.tsx`) but Keel keeps its local implementations until the
  separate migration PR; `toolbar` is
  published/consumable (`Toolbar`/`ToolbarGroup`/`ToolbarSeparator` +
  `MenuBar`/`MenuButton`/`Submenu` in `src/sg/kit/toolbar.tsx`, released in
  `sg-v1.8.0` and pinned in `sg-v2.2.0`; no duplicate local family)
- **AND** with the `sg-v1.10.1` pin bump `nav-stack` is NOT retained
  (`NavStack`/`NavPage`/`createNavStack` exported in `sg-v1.10.1`; `PageHeader`
  was absent through `sg-v2.1.1` and is now available on `sg-v2.2.0` in
  `src/sg/kit/consumer.tsx`, local consumption migration pending; B0's
  `sg-v1.8.1` snapshot had 6 retained) and the retained set
  is the 5 `input-group`, `item`, `listbox`, `password-input`, `status`;
  `sg-v1.8.1` vs `sg-v1.10.1` facts are recorded with the pin they belong to
  (never a timeless "latest = v1.8.1")
- **AND** `styles.tsx`, tests, fixtures and harness files are not counted as
  component modules

#### Scenario: the CI disposition guard is evolvable

- **WHEN** B0 adds its kit inventory/dual-export guard
- **THEN** it asserts exactly 47 component modules, every module has a
  disposition (consumed / migrating / retained / waiting), and no dual export
  or stale compound export exists (`scripts/kit-disposition.mjs`, with
  `--self-test`; B0 landed)
- **AND** it does NOT freeze the current 8/32/6+1 partition as a permanent CI
  constant; after B1/B2/B3/B4 land, modules move between dispositions while the
  47 total and the classification requirement stay true
- **AND** the guard (self-test + `--web web`) runs in `scripts/kit-gate.sh`
  and the CI `kit hygiene lint` step, so the disposition invariant is not only
  a per-batch manual command
- **AND** the planning snapshot remains documentation, not a frozen count
  assertion; the retained/waiting registries are keyed by module slug and
  documented against the pinned sg surface (so removing `nav-stack` after the
  `sg-v1.10.1` pin bump was a registry edit, not a count change; `sg-v1.11.1`
  and `sg-v2.1.0`/`sg-v2.1.1` keep the 5 retained and edit only the pin wording; the
  `sg-v2.1.0` bump also moved `combobox` from waiting to migrating; the
  `sg-v2.1.1` patch bump adds RingMeter (new HUD primitive, not a retained item) and keeps the pin; the
  `sg-v2.2.0` minor bump ships the 5 retained counterparts (issue #135) — their
  registry rationale now records availability upstream while keeping the 5
  retained/frozen until the separate migration PR, disposition partition
  unchanged)

#### Scenario: scope boundaries stay out

- **WHEN** the S3 diff or plan is read
- **THEN** it modifies no S2 shell files, no `web/src/ui/kit/layout/**`
  (`resizable*`, workspace/sidebar/settings-shell/materials), no
  `web/src/open-intelligent/**`, no sg pin, no theme file and no issue
- **AND** the plan records that `web/src/open-intelligent/ui` has 13 component
  `.tsx` files plus 4 helper files and is a separately vendored
  `open-intelligent-nsh` layer, not Keel's old kit

### Requirement: Migrated components consume sg as-is without style overrides

Every migrated component MUST render the pinned sg component from
`web/src/ui/solid-glass.ts` without Keel visual overrides. Keel may only adapt
props/events/data/icons/labels/a11y/testID/behaviour. An API that cannot be
expressed without paint MUST migrate its call sites to sg's native API and
delete the old facade.

#### Scenario: migrated files contain no Keel visual layer

- **WHEN** a batch's component files are inspected
- **THEN** each imports sg components only through `web/src/ui/solid-glass.ts`
  and renders them without Keel colour/surface/geometry style tables or
  `glassCard`/`glassPanel`/`glassPrimary`/`glassGroove` painting
- **AND** no migrated file passes a Keel style override to an sg component's
  `style`/`popupStyle`/`trackStyle`/`indicatorStyle` to imitate the old look;
  **B0 landed `scripts/sg-no-style-override.mjs`** (`--self-test` + `--web web`),
  wired into `scripts/kit-gate.sh` and CI, which rejects Keel paint helpers and,
  for every module migrated after the 8-module S1/S2-A baseline, Keel
  token/style helpers or raw paint keys (including `height`/`minHeight`/
  `maxHeight`) passed to an sg component's style-like props or
  `class`/`classList` (layout-only wrapper style is allowed; the 8 baseline
  modules keep their recorded S1/S2-A exceptions; named and namespace imports
  are scanned and all 8 baseline consumers must be discovered)
- **AND** `web/theme.solid-glass.json` remains the stock theme and contrast is
  measured on sg's palette rather than fixed with a Keel colour
- **AND** icons use sg `IconName` (adapters map through `glassIconName`; no
  Keel glyph fallback)

#### Scenario: adapters and wrappers stay data/behaviour only

- **WHEN** an adapter or business wrapper is reviewed
- **THEN** its mapping table/header names the Keel legacy API, the sg target
  and each unsupported/gap prop
- **AND** its code only maps variants/tones/sizes, converts values/events,
  translates data lists, forwards labels/a11y/testID, or composes sg parts for
  layout; it does not restyle them
- **AND** any gap that would require a style override is either migrated at
  the call site to sg's native contract (visual delta recorded) or recorded
  as an explicit Owner residual, not implemented as a local restyle

#### Scenario: each disposition is explicit

- **WHEN** a component is migrated in B1, B2, B3 or B4
- **THEN** `design.md` records its disposition as direct re-export, thin
  adapter, or business layout wrapper, with its Keel → sg mapping
- **AND** direct re-exports use explicit named exports (no `export *` from a
  private path); thin adapters/business wrappers state the exact legacy
  props/behaviour they preserve; retained components are not claimed migrated

### Requirement: A11y and testIDs are preserved without paint

Keel MUST preserve accessible names, roles, state and call-site testIDs for
migrated components. Where the pinned sg lacks a prop, the batch MUST use a
no-paint wrapper, migrate selectors to localized label/text/role, or record an
explicit Owner residual; silent a11y/testID loss is forbidden. `Empty` MUST be
a thin adapter, not a direct re-export, because sg `Empty` has no
`accessibilityLabel`. `s3-b0-selector-a11y-touch.md` + `sg-test-helpers.ts`
pin the B0 spelling.

#### Scenario: Empty keeps its accessible labels

- **WHEN** B1 migrates `empty`
- **THEN** the **48** product `<Empty accessibilityLabel>` call sites (B0
  re-audit on `origin/main` `82616bbc`, 20 files; planning snapshot said 46)
  keep an accessible label via a no-paint wrapper/thin adapter (or an explicit
  Owner residual if wrapper semantics are wrong), and the
  `EmptyMedia/Title/Description/Content` parts (172 refs / 22 files; 3 child
  part testIDs) are migrated to data props or explicitly recorded
- **AND** compound parts are removed from the barrel/manifests/registries; no
  Keel visual styling is added to reproduce them

#### Scenario: other a11y pressure points are handled per batch

- **WHEN** a batch touches Skeleton, Checkbox, Switch, Dialog, DropdownMenu or
  ContextMenu
- **THEN** it records and handles the B0-re-audited pressure points
  (`s3-b0-selector-a11y-touch.md` §3: Skeleton 59 a11y sites / 85 tags / 19
  files; Checkbox 9 a11y, 8 custom; Switch 9 a11y, 8 custom; Dialog 3 a11y;
  DropdownMenu 5 custom; ContextMenu 6 custom; plus menu item testIDs
  4/9) with a no-paint wrapper, selector migration, or explicit Owner residual
  (the earlier planning snapshot 57/3/5/2/5/2 was an earlier review count; each
  batch re-checks its exact active sites)
- **AND** the no-paint wrapper carries only layout/a11y attributes/testID; it
  adds no colour, surface, ink, border, radius, shadow, typography or geometry
  override on sg
- **AND** A/B/C + vision review verifies no accessible-name/role/testID
  regression in its product screens

### Requirement: No dual exports and old implementations are deleted

Each batch MUST delete the old Keel implementation(s) it replaces in the same
PR, keep a single public export path through the kit barrel, and remove
compound exports that the sg API does not keep. There MUST NOT be an old
implementation kept beside the sg component for fallback, and there is **no
frozen-toolbar exception**: B4 MUST migrate `toolbar.tsx`'s overflow-menu
dependency in the same PR so no legacy `DropdownMenu` export remains.

#### Scenario: old implementation and deleted exports are gone

- **WHEN** a batch's diff is inspected
- **THEN** the replaced component's old rendering/style code is deleted and
  the file exports exactly one implementation (the sg re-export or its thin
  adapter/business wrapper)
- **AND** obsolete compound exports are removed from the barrel, types,
  `kit-manifest.tsx`, preview manifest, generated registry and tests
- **AND** no `export *` in a component file and no direct
  `third_party/nsh-solid-glass` import exists; `solid-glass-imports.mjs` and
  `kit-imports.mjs` pass; **B0's `scripts/kit-disposition.mjs`** (`--self-test`
  + `--web web`) proves 47 modules, one disposition each, no dual-export symbol
  across modules, barrel correctness and no stale legacy compound export on a
  consumed module

#### Scenario: gallery and registry stay synchronized

- **WHEN** a batch is verified
- **THEN** `kit-manifest.tsx`, `preview/preview-manifest.tsx`,
  `kit-registry.generated.tsx`, preview registry and pages coverage are
  updated for the batch's entries
- **AND** `gen-registry --check`, `pages-coverage --check`, preview-boundary
  and ComponentsCanvas/preview tests pass with no stale symbol references

### Requirement: S3 is delivered as four independent component batches plus B0

The 32 components MUST be assigned to four batches of 6–10 components:
B1 display/static (10), B2 forms (9 plus `input-group` evaluation), B3
navigation/layout (6), B4 overlays (7). Each batch MUST be an independently
shippable PR with its own scope, tests, script-generated evidence, independent
three-axis review and fresh-context vision review; no batch is a single giant
rewrite, and no batch edits another batch's components or shell files.

#### Scenario: all 32 are covered exactly once

- **WHEN** the batch assignments are read
- **THEN** B1 covers `alert`, `avatar`, `card`, `empty`, `separator`,
  `skeleton`, `spinner`, `progress`, `kbd`, `label` (10)
- **AND** B2 covers `checkbox`, `combobox`, `field`, `input`, `number-input`,
  `radio-group`, `select`, `switch`, `textarea` (9) plus the `input-group`
  evaluation (**delivered 2026-12-21:** 8 migrated on pinned `sg-v1.11.1`;
  `combobox` moved to `waiting` on upstream `jixoai/nsh-solid-glass#115`
  (frozen unchanged, no migration claimed, S2-A lint opt-out kept as the single
  waiting exception; searchable Select sites use the frozen Keel `Combobox`);
  upstream `jixoai/nsh-solid-glass#118` disabled-state gaps recorded as a
  blocking residual, no Keel paint override. **Pinned `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` update:**
  #115 shipped (Combobox parity) → `combobox` is a migration candidate but NOT
  migrated in the bump; #118 fixed/shipped)
- **AND** B3 covers `breadcrumb`, `collapsible`, `scroll-area`, `segmented`,
  `tabs`, `table` (6) plus retained/waiting-interface verification
  (**delivered 2026-12-22:** five direct re-exports of the pinned `sg-v1.11.1` (now `sg-v2.2.0`)
  data APIs and compound parts deleted; `table` keeps the documented
  column-template business layout wrapper with no Keel paint (non-bare frame is
  sg `Table`, `bare` removes only that outer panel, header band sg
  `TableHeader` in both forms);
  released `DataTable` recorded as the future family but not adopted; accepted
  deltas: sg Collapsible trigger 42pt + custom trigger decorations collapse to
  title/description/icon, Segmented 36pt tray + no per-item a11y label,
  Tabs `wrap`→`scrollable` + no deep-link reveal/per-tab underline, sg Tab's
  accessible name is its visible label only (task-panel counts are separate
  visible text — recorded AT residual), tab touch 44/38→30 high and 44→36 wide, and
  Segmented tray 34/44→36, one horizontal ScrollArea moved to `nsh` `Scroll`,
  model-picker `fade` dropped; Collapsible `testID` lands on the disclosure
  panel (trigger pressed by its accessible label — external automation
  residual);
  the 5 retained + `toolbar` stay frozen/consume-later and their suites green)
- **AND** the conversation header-bleed gate uses the painted region: CI run
  `50950232102` actual failing output at the approval row is `header 0..44`,
  `viewport.y=44`, leaf `y=38,bottom=62,clipped=true` (painted `44..62`; a
  local re-measure printed `y=34,bottom=58`), so `visibleTop=44` equals the
  header bottom and no visible pixel enters the header; an unclipped row whose
  visible top is above the header bottom still fails (negative control in
  `conversation.web.test.tsx`).
- **AND** B4 covers `alert-dialog`, `command`, `context-menu`, `dialog`,
  `dropdown-menu`, `sheet`, `tooltip` (7), delivered on pinned `sg-v2.1.0`
  (main `6544183a`), carried unchanged on `sg-v2.1.1`/`sg-v2.2.0`: the sg-v2.1.0 overlay API is unchanged from `sg-v1.11.1`
  for all seven, the upstream `#111` single-construction fix is consumed and
  pinned (`overlay.test.tsx` mount counters; `sandbox-grants.tui.test.tsx`
  `bot-sheet` read counters: one read per open), the kit harness Breadcrumb
  uses the B3 `items` API, and the harness `Command` props
  (`onCancel`/`autoFocus`/`loading`/`searchSuffix`) are forwarded
- **AND** B0 shared prerequisites land first and cover the advisory as-is lint
  baseline, evolvable inventory/dual-export guard, selector/a11y/touch
  contract, form contract matrix, intra-kit/shared-screen ownership and merge
  protocol, evidence/review runbook and retained/waiting/upstream register
  (B0 landed: `scripts/kit-disposition.mjs`, `scripts/sg-no-style-override.mjs`,
  `scripts/s3-evidence-template.mjs`, `sg-test-helpers.ts` + fixture/tests,
  form contract + shared fixture, `s3-b0-*.md` docs; see `design.md` §5)
- **AND** B4 may merge before B3 (B4 does not depend on B3; B3 waits for S2-C),
  while B4's settings call sites remain gated by S2-B

#### Scenario: a batch is independently reviewable

- **WHEN** a batch PR is ready for review
- **THEN** the PR lists only its batch's component files, tests/harnesses,
  call-site migrations and manifest/registry updates, follows the B0 ownership
  table, and states it read `keel-sg-component-migration` first
- **AND** shared screens use B0 block-level owners plus one merge coordinator
  (`settings.tsx`: B2 form blocks / B1 display blocks / B4 dialog-sheet blocks;
  `command-palette.tsx`: B4; `work-navigation.tsx`: B3;
  `session-status-pane.tsx`: B1; system-bar/root overlay: B4); a batch edits
  only its blocks, and B4's bounded `toolbar.tsx` overflow-menu migration is
  the documented cross-component exception
- **AND** every changed file has before/after evidence or an allowed
  exemption with `UNCOVERED=0` by the project's changed-file definition,
  script-generated HTML/JSON, real packaged builds, `sourceDirtyAtCapture`
  must be `[]` (the template exits 1 on a dirty capture) and no `/tmp` paths or
  production writes
- **AND** independent A (security), B (functional/link) and C
  (visual/device) reviews plus fresh-context vision review PASS with P0/P1
  zero before "done" wording
- **AND** each batch runs `nsh check` web+kit, affected TUI/web/kit suites,
  import/registry/pages/theme/size/icon/alignment/table/preview/shards gates
  and `git diff --check`
- **AND** consumer lint is scoped correctly: B0 is advisory with the 2 expected
  raw kit hits (`select.tsx:32`, `combobox.tsx:33`) masked by S2-A's
  whole-file opt-out comments (documented in `s3-b0-lint-baseline.md`); B2's
  exit gate (adjusted per Owner decision, 2026-12-21) removes `select.tsx`'s
  opt-out when select migrates and makes `--root web/src/ui/kit` clean, while
  `combobox` moved to WAITING on upstream `jixoai/nsh-solid-glass#115`
  (since shipped on `sg-v2.1.0`; now a migration candidate but still frozen,
  so its S2-A opt-out remains masked as the single waiting exception); local B2
  exit output is `clean — 83 consumer files` (kit) and `clean — 431 consumer
  files` (web; on the `sg-v2.1.0` tree `81`/`433`); `--root web`
  then shows only the 2 recorded open-intelligent hits until the follow-up.
  Because `--root` takes one root, the commands run as separate invocations.

#### Scenario: B4 migrates toolbar's overflow dependency, not a legacy export

- **WHEN** B4 migrates `dropdown-menu` (toolbar's family is published on the
  pinned `sg-v2.2.0`, not yet consumed as a family)
- **THEN** B4 edits only `toolbar.tsx`'s overflow-menu block and migrates its
  usage from the legacy `DropdownMenu`/`DropdownMenuLabel`/
  `DropdownMenuSeparator` + event-shaped `onOpenChange`/`margin`/
  `accessibilityLabel` to the new sg-based `DropdownMenu` API
- **AND** **headings/group labels** are non-interactive `Text` children of sg
  `DropdownMenu` using sg `text.muted()`/`text.faint()` text roles plus
  explicit literal `fontSize`/`fontWeight` (e.g. 11/600); they must not use
  Keel `typeScale`/`weight` or become a `MenuItem`, including every folded
  section heading. This is the allowed **"sg text role + literal type values"
  no-paint composition exception**: owner = B4 toolbar overflow; sg has no
  `MenuSectionHeading` today, so it is recorded as an upstream request;
  deletion condition = replace the `Text` composition when upstream exports
  that primitive and Keel pins the tag
- **AND** **`margin`** is **removed** (no prop/export); per call site it maps
  to sg `DropdownMenu.offset` / `popupStyle` or trigger-wrapper spacing;
  `ToolbarOverflow` keeps `offset={sideOffset ?? 6}` and does not pass the old
  `margin`
- **AND** **menu-level `accessibilityLabel`** has no sg prop: keep the name on
  the trigger/IconButton and item labels; a product-level need becomes an
  accepted residual/upstream request (non-blocking B4), not a "preserve all"
  claim
- **AND** **`onOpenChange.reason`** is an **accepted residual**, not preserved:
  sg's boolean can only approximate `"trigger"`/`"dismiss"` and cannot recover
  escape/outside/selection; B4's single adapter maps it or the call site drops
  `reason`, and the adapter is deleted when callers use boolean or toolbar
  consumes the published `Toolbar` family (pinned `sg-v2.2.0`)
- **AND** the old `DropdownMenuLabel` visual implementation and the legacy
  exports are deleted; no dual export/compatibility branch remains
- **AND** the Toolbar family itself stays frozen/migrated later (published in
  `sg-v1.8.0` onward, pinned in `sg-v2.2.0`; no duplicate local family); only its overflow
  dependency is changed, and `toolbar-followup` tests are updated and green;
  B0 records the intra-kit dependency owner (`s3-b0-ownership.md` §3) so no
  later batch can break it silently

#### Scenario: high-density component gaps are recorded per batch

- **WHEN** a component's sg API differs structurally from Keel's API
- **THEN** the batch records the exact gap and migration choice (call-site
  migration or accepted delta/residual) for at least: Empty compound→data +
  missing `accessibilityLabel` (**48** B0-re-audited call sites → TA/no-paint
  wrapper; planning snapshot 46); Tabs/Breadcrumb/Collapsible/DropdownMenu/
  ContextMenu compound→data; Command missing `autoFocus`/`loading`/
  `searchSuffix`/`maxHeight`/`empty` JSX (on `sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0` `onCancel`/
  `autoFocus`/`loading`/`searchPrefix`/`searchSuffix` exist and are consumed
  by B4; `maxHeight`/JSX `empty` remain gaps); Dialog required title/always-visible
  close vs command-palette; Card `size="sm"`/header props; Table
  `columns`/`bare` vs the released `DataTable` on pinned `sg-v2.2.0`;
  Progress 0–1 vs 0–100; Skeleton `lines`/a11y; Checkbox/Switch row semantics
  + a11y; Select/Combobox/Input/NumberInput prop gaps (`icon`/`trailing` are
  sg additions, not gaps); ScrollArea vertical-only vs the released `Scrollbar`
  on pinned `sg-v2.2.0`; Sheet vs the released `Drawer` on pinned `sg-v2.2.0`;
  ContextMenu missing `disabled`/`accessibilityLabel`; the B2 form matrix
  (`s3-b0-form-contract.ts`) already classifies every differing form prop as
  map/forward/migrate/delta/residual
- **AND** table is not omitted: B3 includes a Table/DataTable spike and either
  migrates call sites to sg Table parts or keeps only a documented no-paint
  business layout wrapper, with `table-columns`/`table-geometry` tests updated

### Requirement: Retained components keep explicit interfaces and are not force-migrated

The 5 retained components on pinned `sg-v2.2.0` MUST stay frozen (no new
styles/variants, no migration claim) with a documented interface contract,
usage and upstream-vs-Keel decision; their counterparts shipped in `sg-v2.2.0`
(issue #135) but are not adopted here. `toolbar` is published/consumable, not
a retained draft. With the `sg-v1.10.1` pin bump `nav-stack` left the
retained list (a frozen migration candidate). B3 verifies interfaces; B4 only
edits toolbar's overflow dependency.

#### Scenario: retained interfaces are documented and guarded

- **WHEN** the retained/waiting table or batch B3 evidence is read
- **THEN** `input-group`, `item`, `listbox`, `password-input`,
  `status` each have their current exported interface, real usage,
  pinned-surface absence/difference and decision recorded
  (`s3-b0-retained-upstream-register.md` §2); `nav-stack` is recorded as moved
  out of retained with the `sg-v1.10.1` pin (`NavStack`/`NavPage`/
  `createNavStack` exported without `PageHeader`; 5 retained)
- **AND** `toolbar` is recorded as published/consumable on the pinned
  `sg-v2.2.0` (`Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/
  `MenuButton`/`Submenu` from `sg-v1.8.0`) with no duplicate family draft and
  no branch/commit pin
- **AND** B3 does not delete or restyle them and no batch claims they are
  migrated
- **AND** existing retained-tests remain green (`p1-batch2`, `input-group`,
  `toolbar-followup`, etc.); `scripts/kit-disposition.mjs` keeps the `RETAINED`
  registry truthful against the 47 modules

### Requirement: Upstream contribution is planned, not executed here

The 32 upstream-existing components MUST be consumption-only (no upstream
PRs). The 5 retained components on pinned `sg-v2.2.0` (#135 shipped all 5
counterparts; not migrated in the bump), published `toolbar` (no duplicate
family) and S2 NativeShell gaps MUST be evaluated as upstream candidates.
Planning/B0 MUST NOT modify upstream, open issues/PRs or send session
messages. Accepted items wait for a tagged release; no unreleased pin or
parallel local replacement.

#### Scenario: the upstream list is actionable and correctly scoped

- **WHEN** `design.md` §9 is read
- **THEN** it states the 32 are consumption-only (no upstream PRs)
- **AND** it lists the 5 retained items (plus `nav-stack` as a migrated-out
  candidate) with priority, title, minimal
  contract, acceptance and Keel usage/tests, plus the S2 NativeShell P0 gaps
  (`onCollapsedChange`/controlled collapse; TUI-readable/replaceable/hide
  collapse-appearance controls) and the optional draft-bottom-bar request
- **AND** it records `toolbar` as published/consumable on the pinned
  `sg-v2.2.0` (`Toolbar`/`ToolbarGroup`/`ToolbarSeparator` from `sg-v1.8.0`),
  with no duplicate family draft; only a priority/folding/overflow extension
  may be proposed if the released family lacks it
- **AND** it records the released `DataTable`/`Scrollbar`/`Drawer`
  intersections with `table`/`scroll-area`/`sheet` (available on pinned
  `sg-v2.2.0`) and the earliest-tag policy
- **AND** it includes a ready-to-send `#NSH-Solid-Glass` briefing (historical
  planning snapshot in §9.3, **current briefing in
  `s3-b0-retained-upstream-register.md` §3**) and the process "Owner confirms →
  subagent opens issues/PRs or sends session briefing → wait for upstream
  version/tag → separate pin bump → migrate"
- **AND** coverage columns for the remaining retained items and the 32
  components say 待确认/不假设 except the verified released exports
  (`sg-v1.8.1`/`sg-v1.10.1`: `Toolbar`/`DataTable`/`Scrollbar`/`Drawer`;
  `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`: `NavStack`/`NavPage`/`createNavStack`
  — pinned; `sg-v1.11.1`/`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.2.0`: `Command` `onCancel`/`autoFocus`/`loading`/`searchPrefix`/
  `searchSuffix`, `cloneTop`/`settleSelection`, `PageStackProps.scrollY` — pinned)

#### Scenario: no upstream action happens in this change

- **WHEN** the planning / B0 PR is inspected
- **THEN** the planning PR contains only OpenSpec planning files under
  `openspec/changes/keel-sg-component-migration/`; **B0 adds only** the B0
  shared prerequisites (`scripts/{kit-disposition,sg-no-style-override,
  s3-evidence-template}.mjs`, the `web/src/ui/kit/components/` harnesses/tests,
  the `web/src/ui/kit/test/` helpers, `s3-b0-*.md` docs, a registry freshness
  re-check with no registry diff and the shards manifest entry) — no product
  component implementation is migrated
- **AND** neither changes `third_party/nsh-solid-glass`, creates upstream
  issues/PRs, sends session messages, modifies issues #528/#485/#519, changes
  the theme, or merges to main
- **AND** Keel-side waiting tasks explicitly say “等上游版本/标签后再接，不 pin
  未发布 commit”

### Requirement: Upstream releases are consumed by tagged bumps and waiting items

The plan MUST consume tagged upstream releases by separate dependency-bump PRs
and keep waiting items tagged-only. Each batch MUST check upstream status; an
active family becomes a waiting item. No duplicate work, no assumed coverage
beyond verified exports, no untagged pin.

#### Scenario: sg-v1.7.2 -> pinned sg-v1.8.1 with acceptance; sg-v2.2.0 now pinned

- **WHEN** the plan and a future dependency PR are reviewed
- **THEN** the plan records `sg-v1.7.2` (PR #82, merged; tag `sg-v1.7.2`,
  annotated object `77eeaa8`, peeled commit `90f4233`) as the *historical*
  planning-time latest baseline change (NativeShell/AppShell left-nav scroll +
  brand/search overlay header + sidebarBlur top ramp, plus the included v1.7.1
  fixes #79/#78/#76)
- **AND** the executed bump pinned the released tag **`sg-v1.8.1`** (annotated
  tag object `5ff83383…`, peeled commit
  `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; never untagged main/branch),
  updated NOTICE/smoke `SG_VERSION`/family representative assertions, re-ran
  web/kit/theme gates, and verified the v1.7.2 shell changes + v1.7.1 fixes
  (inherited) as acceptance
- **AND** after S2-A (`f41775ca`) the executed sequence is bump
  `sg-v1.8.1` → post-bump NativeShell visual baseline review
  (`openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`: nav
  scroll top = panel top, brand/search overlay, top/bottom sidebarBlur ramp,
  drawer/collapsed/mobile) → only then B0 shell-based evidence; the
  pre-v1.7.2 shell is not the S3 baseline
- **AND** the plan records that latest *released* upstream is now
  **`sg-v1.10.0`** (annotated tag `c22f7d11…` → commit `5b017d8d…`, GitHub
  release published 2026-12-20T16:26:42Z) and its patch **`sg-v1.10.1`**
  (annotated tag `a2c4f8e8…` → commit `825d6e92…`, published
  2026-12-20T20:32:55Z; `sg-v1.9.0` `fb2e2dad…` → `f5f47d0c…` exists as a tag
  without its own release object at B0 check time): v1.10.0 additive: Editors
  (`Editor`/`RichEditor`/`TextView`), `SplitView`/`DockArea`/`NavStack`/
  `NavPage`/`createNavStack`/`TitleBar`, Accordion parts, `Menu`,
  Input/Textarea host-prop fixes; v1.10.1 contrast + platform/layout
  follow-ups; the B0 PR kept the pin at `sg-v1.8.1` and the separate
  `sg-v1.10.0-bump` PR pinned `sg-v1.10.1`, recording the new surface,
  NOTICE/SG_VERSION/gates, the visual smoke and the `nav-stack`
  retained→candidate change (`design.md` §9.7)
- **AND** the plan never says "latest published sg-v1.8.1" as timeless text:
  every release fact carries its pin/release status
  (`s3-b0-retained-upstream-register.md` §1)
- **AND** the planning/B0 changes did not bump the pin; the `sg-v1.10.1` bump
  is its own PR (`feat/sg-v1.10.0-bump`), the `sg-v1.11.0`/`sg-v1.11.1` bump
  is its own PR (`feat/sg-v1.11.0-bump`), and the `sg-v2.0.0`/`sg-v2.1.0` bump
  is its own PR (`chore/sg-v2.1.0-bump`, `design.md` §9.9): first targeted `sg-v1.11.0`
  (`c6fd2ed5…` → `a12dd900…`), retargeted before merge to its patch
  `sg-v1.11.1` (annotated tag `f204efcb…` → commit `fa024ff6…`, published
  2026-12-21T05:30:39Z; v1.11.0 additive `PageStack` clone anchor +
  `cloneTop`/`settleSelection`, `Command` `onCancel`/`autoFocus`/`loading`/
  `searchPrefix`/`searchSuffix`, Preview dialog variant, i18n scanner
  hardening, Overview/Kit/zh demo polish; v1.11.1 patch i18n scanner edges,
  demo IconButton, docs, `src/sg` only `version.ts`; theme sha unchanged; nsh
  0.10.1 unchanged; `design.md` §9.8); the `sg-v2.1.0` bump (2026-12-22)
  pins `sg-v2.1.0` (`0bf89120…` → `a5e55c8d…`, breaking v2.0.0 shell
  unification + v2.1.0 additive captions/HUD/overlays/disabled/Combobox;
  theme refreshed to stock v2.1.0; `fullBleed`→`fill`; 5 retained unchanged;
  `combobox` WAITING→migration candidate, NOT migrated; `design.md` §9.9);
  the `sg-v2.1.1` patch bump (2026-12-23) pins `sg-v2.1.1` (`fe25713b…` →
  `44deada9…`, published 2026-12-22T14:07:25Z; issue #109/#128 RingMeter HUD
  primitive + issue #129/#130 Windows framed Mica demo fix; theme sha
  unchanged; no breaking API; 5 retained unchanged; `design.md` §9.9.1); the
  `sg-v2.2.0` minor bump (2026-12-23) pins `sg-v2.2.0` (`8aab89aa…` →
  `731782b0…`, published 2026-12-23T00:00:31Z; SmallWindow layout #133 +
  consumer components issue #135/PR #136 — Item family, Listbox, Status,
  PasswordInput, PageHeader, InputGroup inline orientation, MenuSectionHeading;
  theme sha unchanged; nsh 0.10.1 unchanged; no breaking API; 5 retained
  counterparts available upstream but not migrated in the bump; `design.md`
  §9.9.2)

#### Scenario: sg-v1.8.0/PR #81 activates the waiting gate, not assumptions

- **WHEN** a B1–B4 batch is about to start or merge
- **THEN** the batch runs the B0-established gate (`s3-b0-retained-upstream-
  register.md` §4): checks upstream tags/releases (`git ls-remote`, `gh release
  list`) and asks the `#NSH-Solid-Glass` session whether its component family
  (or any retained item) is under active upstream work; at planning time
  `toolbar` was wait/consume on PR #81, and **post-planning PR #81 merged and
  was tagged `sg-v1.8.0` (`3d9a8ee0`) / included in pinned `sg-v1.8.1`**
- **AND** `toolbar`, `DataTable`, `Tree`, `Scrollbar`, `Drawer` and the other
  Batch 1 families are **available on the pinned `sg-v2.2.0`** (no pre-tag wait
  wording remains; Keel never pinned `feat/sg-kit-batch1` or an untagged
  commit); B3/B4 evaluate the released `DataTable`/`Scrollbar`/`Drawer`
  surfaces rather than old-pin APIs; `toolbar` is wait/consume-later (no
  duplicate local family)
- **AND** the 5 retained items (`input-group`, `item`, `listbox`,
  `password-input`, `status`) are **available upstream on the pinned
  `sg-v2.2.0`** (issue #135: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`,
  `Status`, `PasswordInput`, `PageHeader` in `src/sg/kit/consumer.tsx`;
  `InputGroup` `orientation: "inline"` in `src/sg/kit/ai.tsx`) — previously
  uncovered through `sg-v2.1.0`/`sg-v2.1.1`; they remain retained/frozen on
  their local implementations until the separate migration PR (not migrated
  in the bump), and
  `nav-stack` is upstream-covered (`NavStack`/`NavPage`/`createNavStack`;
  `PageHeader` shipped in `sg-v2.2.0`, not yet adopted) and left the retained
  set with the pin bump (5 retained); **`combobox` was the B2 `waiting` item** on upstream
  `jixoai/nsh-solid-glass#115` (controlled query/filterable, free-text commit,
  prefix slot) — shipped in pinned `sg-v2.1.0` (carried in `sg-v2.1.1`/`sg-v2.2.0`), so it is now a migration
  candidate (still frozen unchanged; NOT migrated in the bump);
  upstream `#118` disabled-state gaps are recorded as a blocking residual for
  disabled visuals (no Keel paint override); any *other* active upstream family still moves
  to the waiting register with “等上游版本/标签后再接，不 pin 未发布 commit”
- **AND** no coverage is assumed beyond the verified exports of the pinned
  `sg-v2.2.0` (the 5 retained counterparts are verified shipped, not adopted)
  and no waiting item is integrated before its tag

### Requirement: Planning/B0 changes validate cleanly

The planning change and B0 MUST pass strict OpenSpec validation and repository
diff checks, and their PRs MUST be open for independent review without merging.

#### Scenario: validation and review handoff

- **WHEN** the planning PR or the B0 PR (`feat/s3-b0-prereq`) is prepared
- **THEN** `openspec validate keel-sg-component-migration --strict` passes and
  `git diff --check` is clean
- **AND** the PR body starts with `🤖jixoai/keel@wedge1⌨️`, includes
  `Refs #528 #485 #519`, states its scope (planning-only / B0 shared
  prerequisites not merged; the 32/5+1 on pinned `sg-v2.2.0` and the
  `sg-v1.8.1` historical register), batches, acceptance gates and waits for
  independent review, and is not merged

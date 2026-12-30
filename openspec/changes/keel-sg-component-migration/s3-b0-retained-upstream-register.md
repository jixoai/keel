# S3 B0.7/B0.8 — retained/waiting + upstream release register

Confirmed against source on **2026-12-20** via `git ls-remote --tags` and
`gh release list -R jixoai/nsh-solid-glass` (proxy env unset), plus the pinned
submodule source; re-checked on **2026-12-21** for `sg-v1.11.1`, again on
**2026-12-22** for `sg-v2.1.0`, again on **2026-12-23** for `sg-v2.1.1`,
`sg-v2.2.0` and `sg-v2.3.0`, again on **2026-12-24** for `sg-v2.3.1`,
  `sg-v2.3.2`, `sg-v2.4.0`, `sg-v2.4.1` and `sg-v2.4.2`, and again on
  **2026-12-25** for `sg-v2.4.3`, `sg-v2.5.0`, `sg-v2.6.0`, `sg-v2.7.0`,
  `sg-v2.8.0`, `sg-v2.9.0` and `sg-v2.9.1` (also noting `sg-v2.9.2` released
  upstream during the bump — contrast gate script/docs + version metadata
  2.9.1→2.9.2, no public API or theme change), and again on **2026-12-26**
  for `sg-v2.9.2` and `sg-v2.9.3` (field/OTP cell contrast gate + Submenu
  keyboard verification, both test/docs-only, no public API or theme change,
  644 tests / 70 files, nsh 0.11.0 unchanged), and again on **2026-12-26**
  for `sg-v2.9.4` and `sg-v2.9.5` (`sg-v2.9.4` Segmented radio semantics
  behaviour-only inside `Segmented`; `sg-v2.9.5` recorded sg-v1.7.0 P3 test
  gaps closed test/contract/docs-only + SpotlightCard inner light derived
  `-light` testID; no public API prop/theme/motion/runtime change, 644 tests /
  70 files, contract gate 492 self-checks, nsh 0.11.0 unchanged), and again
  on **2026-12-26** for `sg-v2.9.6` (consumer lint edges — lint/docs-only:
  `scripts/lint-solid-glass.mjs` `standard-select` hardened, self-tests
  7 → 28, only `src/sg/version.ts` moves, no new barrel export, no public API
  prop/theme/motion/runtime change; version metadata 2.9.5→2.9.6; 644 tests /
  70 files, contract gate 492 self-checks, nsh 0.11.0 unchanged; `sg-v2.9.6`
  is the latest release and upstream `HEAD`), and again on **2026-12-26** for
  `sg-v2.9.7` (public PreviewPanel over host-owned private catalog — additive
  minor: new 38th public module `src/sg/preview/` exporting `PreviewPanel` +
  catalog helpers/types; 15 new value exports, 11 new type exports; demo
  adaptation; contract gate rule (s) 533 self-checks; catalog 138 Preview
  entries / 278 components / 38 modules; 669 tests / 72 files; no breaking
  change, no public API prop removal; theme sha unchanged, lint script
  unchanged, nsh 0.11.0 unchanged; `sg-v2.9.7` is the latest release and
  upstream `HEAD`), and again on **2026-12-26** for `sg-v2.9.8` (lazy
  page/specimen loading, preload-on-intent and Solid Glass boot spinner —
  additive minor: new optional props `onItemIntent` on `AppShell`/`NativeShell`/
  `UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/
  `testID` on `Btn`; demo lazy page/specimen loading + web bundle split (main
  wasm 12.23 MB → 4.76 MB, app JS 1.70 MB → 0.75 MB / 60 chunks); Solid Glass
  web boot spinner; contract gate rule (s) adds 6 probes + 6 self-test cases
  for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks);
  catalog 138 Preview entries / 278 components / 38 modules; 685 tests / 75
  files; no new
  barrel export (`src/sg/index.ts` diff empty), no breaking change, no public
  API prop removal; theme sha unchanged, lint script unchanged, nsh 0.11.0
  unchanged; `sg-v2.9.8` is the latest release and upstream `HEAD`), and again
  on **2026-12-26** for `sg-v2.9.9` (NativeShell Windows-strip and
  phone-bottom-bar intent tests — test/docs-only patch: no production code, no
  public API, no new barrel export, no theme/motion/runtime change; `SG_VERSION`
  `"2.9.8"` → `"2.9.9"` is the only runtime-visible export change; 3 new live
  headless `onItemIntent` tests in `src/sg/intent.test.tsx` (+109/−4; fixture
  +15/−2 with an `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell
  Windows nav strip hover + Tab focus + press (first Tab stop is the appearance
  toggle), phone bottom bar hover + Tab focus + press with the phone layout
  forced via `forceMobile` on a desktop engine, and phone-idiom press-only
  navigation; mutation-checked; catalog 138 Preview entries / 278 components /
  38 modules; 688 tests / 75 files; contract gate 539 self-checks unchanged;
  contrast gate 85 unchanged; no breaking change, no public API prop removal;
  theme sha unchanged, lint script unchanged, nsh 0.11.0 unchanged; does NOT
  contain the #167 Sheet/drawer fix — a later upstream fix release will
  follow; `sg-v2.9.9` is the latest release and upstream `HEAD`), and again on
  **2026-12-26** for `sg-v2.9.10` (BubbleReactions in-flow pill row + Sheet on
  the native Dialog layer — the two Owner-reported fixes, #167/#657, release
  patch: no breaking change, `SheetProps` unchanged; new named export
  `sheetWindowInset` in `src/sg/window.ts` (+29, re-exported through the
  existing `export * from "./window"` in `src/sg/index.ts`; barrel module
  already exported, one new named export), `SG_VERSION` `"2.9.9"` →
  `"2.9.10"`; Sheet renders on `nsh/base` Dialog (`BaseDialog`) with a desktop
  title-bar band inset for every top-edge panel (fullscreen/top/left/right;
  bottom none); BubbleReactions is an in-flow flat glass pill row (no absolute
  overlay) and `BubbleContent` alignment defaults from `Bubble`
  (`BubbleAlignContext`); delta 8 commits / 39 files +1519/−181; new tests
  `src/sg/kit/sheet-native.test.tsx` (11) + fixture, `window.test.ts` +1;
  catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76
  files; contract gate 586 self-checks (rule (t) Sheet 42 probes + 28
  self-test negatives → 567; rule (u) BubbleReactions → 586); ai-parity 114;
  contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs
  empty), and again on **2026-12-26** for `sg-v2.9.11` (nsh 0.11.1 runtime pin
  bump — docs/CI/chips-only patch: no production code, no public API, no
  theme/motion change, no test-count change; the sg tree's runtime pin moves
  to nsh 0.11.1 (`9b9260c`) across CI, README×12, AGENTS, INTEGRATION, runtime
  chips, current-runtime locales, research notes and `src/sg/**` comments
  only; `SG_VERSION` `"2.9.10"` → `"2.9.11"` is the only runtime-visible
  export change; `src/sg/index.ts` diff empty; no new export; delta 5 commits
  / 51 files +295/−133; archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`;
  catalog 138 Preview entries / 278 components / 38 modules; 701 tests / 76
  files unchanged; contract gate 586 self-checks unchanged; ai-parity 114
  unchanged; contrast gate 85 unchanged; theme/ and
  `scripts/lint-solid-glass.mjs` diffs empty), and again on **2026-12-28** for `sg-v2.9.12` (SearchField + progressive-blur ramps
  — band masks, scroll-driven reveal, opaque bases; patch: new public
  consumer `SearchField` from `src/sg/kit/consumer.tsx` via the barrel + new
  `SearchFieldProps`/`SearchFieldLabels` types; progressive-blur rework:
  `buildRows` MagicUI four-stop band masks, `ProgressiveBlur` optional
  `reveal`/`dir` scroll-driven translate reveal (opacity 1), pure exports
  `rampMounted`/`rampProgress`/`rampBaseStyle`, host adaptation in
  `shell-core.tsx`/`layout.tsx`/`native-shell.tsx`/`unified-shell.tsx`/
  `preview/panel.tsx`, opaque band underlay only on token-fill + in-app blur
  paths; fixes the Owner-reported dark-mode ramp white haze; `SG_VERSION`
  `"2.9.11"` → `"2.9.12"`; delta 11 commits / 68 files +2197/−284; archived
  upstream OpenSpec `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`;
  catalog 139 Preview entries / 279 components / 38 modules; 715 tests / 77
  files; state matrix 60/98/158; contract gate 640 (rule (v) SearchField 598;
  rule (w) ramps 640); ai-parity 114 unchanged; contrast gate 85 unchanged;
  theme/ and `scripts/lint-solid-glass.mjs` diffs empty; sg dev tree still
  requires nsh 0.11.1+, Keel's own nsh pin untouched; `sg-v2.9.12` is the
  latest release and upstream `HEAD`), and again on **2026-12-28** for
  `sg-v2.9.13` (SearchField accessible-name fallback for empty
  label/placeholder (PR #174) — patch: `src/sg/kit/consumer.tsx` (+6/−2)
  computes `SearchField`'s accessible name with a new `fieldLabel()` helper
  (`props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
  "Search"`), so an empty-string or whitespace-only
  `accessibilityLabel`/`placeholder` counts as absent and falls through to
  `"Search"` instead of producing an empty accessible name; no new prop, no
  public API/theme/motion/runtime change; `SG_VERSION` `"2.9.12"` →
  `"2.9.13"`; `src/sg/index.ts` diff empty (no new export); delta 5 commits /
  23 files +138/−56; archived upstream OpenSpec
  `2026-12-28-fix-sg-search-label-fallback`; contract gate rule (v) probe
  tightened to require `fieldLabel()` + the trim chain and self-test negative
  extended with an `??` chain (640 self-checks); new SearchField fixture cases
  `search-empty-placeholder` / `search-blank-placeholder` and live assertions
  in `src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77
  files); catalog 139 Preview entries / 279 components / 38 modules; state
  matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged;
  theme/ and `scripts/lint-solid-glass.mjs` diffs empty; sg dev tree still
  requires nsh 0.11.1+, Keel's own nsh pin untouched); `sg-v2.9.13` is the
  latest release and upstream `HEAD`).
The B0 register was written on `sg-v1.8.1`; the separate `sg-v1.10.1` pin
bump (PR `feat/sg-v1.10.0-bump`) moved the pin, the separate `sg-v1.11.1`
pin bump (PR `feat/sg-v1.11.0-bump`) pinned `sg-v1.11.1`, the separate
`sg-v2.1.0` pin bump (`chore/sg-v2.1.0-bump`) pinned `sg-v2.1.0` (additive on
the breaking `sg-v2.0.0` shell unification), the separate `sg-v2.1.1`
patch bump (`chore/sg-v2.1.1-bump`) pinned `sg-v2.1.1`, the separate
`sg-v2.2.0` minor bump (`chore/sg-v2.2.0-bump`) pinned `sg-v2.2.0` (which
**ships the counterparts of all 5 retained modules, issue #135**), the
separate `sg-v2.3.0` minor bump (`chore/sg-v2.3.0-bump`) pinned `sg-v2.3.0`
(nsh 0.11.0 runtime pin + `GradientText`/`gradientTextStyle`, TitleBar height
snapshot #141, a11y coverage), the separate `sg-v2.4.0` minor bump
(`chore/sg-v2.4.0-bump`) pinned `sg-v2.4.0` (AI Chat View public module 36th
module `src/sg/views/ai-chat/`, Preview entry `ai`/`AIChatView`, AI-elements
consumer asks, NativeShell/UnifiedShell lazy bar-frame styles #141, AI a11y
follow-up #33), the separate `sg-v2.4.1` patch bump (`chore/sg-v2.4.1-bump`)
pinned `sg-v2.4.1` (AI Chat View default attachment thumbnails —
`attachmentThumbnailSource` module-only + `AIChatAttachmentCard`
`thumbnailUri`/image `uri` via kit `AttachmentMedia variant="image"` + nsh
`Image`, spinner precedence, icon/onError fallback; Preview default variant
thumbnail), the separate `sg-v2.4.2` patch bump (`chore/sg-v2.4.2-bump`)
pinned `sg-v2.4.2` (IME/CJK composition gating for composers — internal
`compositionGate()` (`src/sg/kit/composition.ts`, not barrel-exported);
`Composer`/`PromptInput` refuse submit while composing or in the turn a
composition ends; additive `onCompositionChange?: (composing: boolean) =>
void` on both plus `InputGroupInput`/`InputGroupTextarea`; `AIChatView`
default composer inherits the gate), the separate **`sg-v2.9.1` 7-tag pin
bump (`chore/sg-v2.9.1-bump`)** pinned `sg-v2.9.1` — 7 upstream tags at
once from `sg-v2.4.2` (`v2.4.3` preview state honesty round 2; `v2.5.0`
`GlassShortcutInput`; `v2.6.0` `ModelSelector` slots/`renderOption`/controlled
open; `v2.7.0` `AIChatCommandView` + `aiChatCommandSlice`; `v2.8.0`
`MessageScroller` virtualized `List` body; `v2.9.0` `DecisionCard` protocol,
37th public module `src/sg/kit/decision.tsx`; `v2.9.1` `ConfirmDialog`/
`AlertDialog` initial focus on footer Cancel + optional `OverlayButton`
`ref`) — theme sha unchanged; nsh 0.11.0 unchanged; no retained/migration
change — the separate **`sg-v2.9.3` patch bump (`chore/sg-v2.9.3-bump`)**
pinned `sg-v2.9.3` (2 upstream patch tags after `sg-v2.9.1`: `sg-v2.9.2`
field/OTP cell contrast gate script/docs-only; `sg-v2.9.3` Submenu keyboard
verification test/docs-only; no new barrel export, no public API/theme/motion/
runtime change) — the separate **`sg-v2.9.5` patch bump
(`chore/sg-v2.9.5-bump`)** pinned `sg-v2.9.5` (2 upstream tags after
`sg-v2.9.3`: `sg-v2.9.4` Segmented radio semantics behaviour-only inside
`Segmented`; `sg-v2.9.5` recorded sg-v1.7.0 P3 test gaps closed
test/contract/docs-only + SpotlightCard inner light derived `-light` testID;
no new barrel export, no public API prop/theme/motion/runtime change; theme
sha unchanged; nsh 0.11.0 unchanged; Keel adapted only its Segmented test
assertions) — and the separate **`sg-v2.9.6` patch bump
(`chore/sg-v2.9.6-bump`) pinned `sg-v2.9.6`** — 1 upstream tag after
`sg-v2.9.5` (`sg-v2.9.6` consumer lint edges: lint/docs-only, consumer lint
`scripts/lint-solid-glass.mjs` `standard-select` hardened — type-only
imports/re-exports skipped; namespace imports/uses and raw/named/aliased/
multiline/wildcard re-exports flagged; ignore comment still opts out; self-
tests 7 → 28 — plus docs; only `src/sg/version.ts` moves, `SG_VERSION`
2.9.5→2.9.6; no new barrel export, no public API prop/theme/motion/runtime
change); theme sha unchanged; nsh 0.11.0 unchanged; no retained/migration
change; no Keel call-site change — the separate **`sg-v2.9.7` additive
minor bump (`chore/sg-v2.9.7-bump`)** pinned `sg-v2.9.7` — 1 upstream tag
after `sg-v2.9.6` (`sg-v2.9.7` public PreviewPanel over host-owned private
catalog: additive minor — new 38th public module `src/sg/preview/` exporting
`PreviewPanel` + catalog helpers/types (15 new value exports, 11 new type
exports), demo adaptation, contract gate rule (s) 533 self-checks; catalog
138 Preview entries / 278 components / 38 modules; 669 tests / 72 files; no
breaking change, no public API prop removal; theme sha unchanged, lint script
unchanged, nsh 0.11.0 unchanged; no retained/migration change; no Keel
call-site change) — the separate **`sg-v2.9.8` additive minor bump
(`chore/sg-v2.9.8-bump`)** pinned `sg-v2.9.8` — 1 upstream tag after
`sg-v2.9.7` (`sg-v2.9.8` lazy page/specimen loading, preload-on-intent and
Solid Glass boot spinner: additive minor — new optional props `onItemIntent`
on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on `PreviewPanel`,
`onMouseEnter`/`onFocusIn`/`testID` on `Btn`; demo lazy page/specimen loading
+ web bundle split; Solid Glass web boot spinner; contract gate rule (s) adds
6 probes + 6 self-test cases for `onEntryIntent` (45 negatives + 2 positives;
533 → 539 self-checks); catalog 138 Preview entries / 278 components / 38
modules; 685
tests / 75 files; no new barrel export, no breaking change, no public API
prop removal; theme sha unchanged, lint script unchanged, nsh 0.11.0
unchanged; no retained/migration change; no Keel call-site change) — and the
separate **`sg-v2.9.9` test/docs-only patch bump (`chore/sg-v2.9.9-bump`) now
pins `sg-v2.9.9`** — 1 upstream tag after `sg-v2.9.8` (`sg-v2.9.9` NativeShell
Windows-strip and phone-bottom-bar intent tests: test/docs-only patch — no
production code, no public API, no new barrel export, no theme/motion/runtime
change; `SG_VERSION` `"2.9.8"` → `"2.9.9"` is the only runtime-visible export
change; 3 new live headless `onItemIntent` tests in
`src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with an
`NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows nav strip
hover + Tab focus + press (first Tab stop is the appearance toggle), phone
bottom bar hover + Tab focus + press with the phone layout forced via
`forceMobile` on a desktop engine, and phone-idiom press-only navigation;
mutation-checked; catalog 138 Preview entries / 278 components / 38 modules;
688 tests / 75 files; contract gate 539 self-checks unchanged; contrast gate
85 unchanged; does NOT contain the #167 Sheet/drawer fix — a later upstream
fix release will follow; no breaking change, no public API prop removal; theme
sha unchanged, lint script unchanged, nsh 0.11.0 unchanged; no
retained/migration change; no Keel call-site change) — and the
separate **`sg-v2.9.10` fix patch bump (`chore/sg-v2.9.10-bump`)** pinned
`sg-v2.9.10` — 1 upstream tag after `sg-v2.9.9` (`sg-v2.9.10`
BubbleReactions in-flow pill row + Sheet on the native Dialog layer: the two
Owner-reported fixes #167/#657, release patch — no breaking change,
`SheetProps` unchanged; new named export `sheetWindowInset` in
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
files; contract gate 586 self-checks; ai-parity 114; contrast gate 85
unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
retained/migration change; no Keel call-site change) — and the separate
**`sg-v2.9.11` docs/CI/chips-only patch bump (`chore/sg-v2.9.11-bump`) now
pins `sg-v2.9.11`** — 1 upstream tag after `sg-v2.9.10` (`sg-v2.9.11` — nsh
0.11.1 runtime pin bump (docs/CI/chips-only), patch: no production code, no
public API, no theme/motion change, no test-count change; the sg tree's
runtime pin moves to nsh 0.11.1 (`9b9260c`) across CI, README×12, AGENTS,
INTEGRATION, runtime chips, current-runtime locales, research notes and
`src/sg/**` comments only; `SG_VERSION` `"2.9.10"` → `"2.9.11"` is the only
runtime-visible export change; `src/sg/index.ts` diff empty; no new export;
delta 5 commits / 51 files +295/−133; archived upstream OpenSpec
`2026-12-27-nsh-0111-runtime-pin`; catalog 138 Preview entries / 278
components / 38 modules; 701 tests / 76 files unchanged; contract gate 586
self-checks unchanged; ai-parity 114 unchanged; contrast gate 85 unchanged;
theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
retained/migration change; no Keel call-site change; Keel's own nsh pin
untouched) — and the separate
**`sg-v2.9.12` SearchField + progressive-blur ramps patch bump
(`chore/sg-v2.9.12-bump`) now pins `sg-v2.9.12`** — 1 upstream tag after
`sg-v2.9.11` (`sg-v2.9.12` SearchField + progressive-blur ramps: band masks,
scroll-driven reveal, opaque bases — patch: new public consumer `SearchField`
(`src/sg/kit/consumer.tsx`; barrel `SearchField` + `SearchFieldProps` +
`SearchFieldLabels`: glass search field on kit `Input` with leading search
mark, `role="search"`/`textbox`, clear `IconButton` + Escape clear with focus
restore, `Spinner` + busy while loading, `onSubmit`, sm/md) and the
progressive-blur rework — `buildRows` MagicUI four-stop band masks (last layer
`transparent (N-1)/N%, black 100%`), `ProgressiveBlur` optional
`reveal`/`dir` scroll-driven translate reveal (root opacity stays 1), pure
exports `rampMounted`/`rampProgress`/`rampBaseStyle` (opaque underlay only on
token-fill + in-app blur paths; skipped on floating/Mica/native/blur-less
fallback), host adaptation in `shell-core.tsx` (`SidebarBlurBase`/
`SidebarBlurRamps`/`useSidebarBlur` mounted+progress), `layout.tsx`,
`native-shell.tsx`, `unified-shell.tsx`, `preview/panel.tsx`; `SG_VERSION`
`"2.9.11"` → `"2.9.12"`; delta 11 commits / 68 files +2197/−284; archived
upstream OpenSpec `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`;
catalog 139 Preview entries / 279 components / 38 modules; 715 tests / 77
files; state matrix 60/98/158; contract gate 640 self-checks (rule (v)
SearchField 598; rule (w) ramps 640); ai-parity 114 unchanged; contrast gate
85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
retained/migration change; no new Keel call site; existing shell ramp call
sites receive the reworked ramp from pinned source; Keel's own nsh pin
untouched) — and the separate
**`sg-v2.11.0` `Collapsible` framed/bare faces minor bump
(`chore/sg-v2.11.0-bump`) now pins `sg-v2.11.0`** — 1 upstream tag after
`sg-v2.10.0` (`sg-v2.11.0` — PR #186 `fix-sg-collapsible-bare` (jixoai/keel#713
Q7): `Collapsible` gains optional `variant?: "framed" | "bare"` (type
`CollapsibleVariant` via the existing `export * from "./kit/navigation"`;
`src/sg/index.ts` diff empty): `framed` (default) one `panel()` face + row
inset 6 pt at `concentric(R.card, 6)` = 8, icon tile 7; `bare` no root
panel/padding/ring, row `R.control` = 11 for embedding in a caller
`Card`/dialog; props/a11y/content mount/motion unchanged; preview variants
`framed`/`bare`; `SG_VERSION` `"2.10.0"` → `"2.11.0"`; delta 11 commits / 53
files +884/−154; 717 tests / 77 files; contract gate 724 self-checks (rule
(y)); 139 Preview entries / 279 components / 38 modules; state matrix
60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
`scripts/lint-solid-glass.mjs` diffs empty; Keel migrates settings.tsx 4
Card-hosted disclosures to `variant="bare"` and keeps `ModelMetadataDialog`
`model-advanced` framed; no component migrated; disposition
consumed=46/migrating=1/retained=0/waiting=0; Keel's own nsh pin untouched) —
and the separate
**`sg-v2.10.0` progressive-blur removal (breaking), SmallWindow material + drag, Android blur-less + onBack, demo GitHub link minor bump
(`chore/sg-v2.10.0-bump`) now pins `sg-v2.10.0`** — 1 upstream tag after
`sg-v2.9.13` (`sg-v2.10.0` — 4 PRs since #181/#180/#179/#178 + #177 docs;
breaking removal of public `rampBaseStyle` (public in sg-v2.9.12–v2.9.13) and
`SidebarBlurBase`, host grounding via internal `src/sg/ground.tsx`; SmallWindow
floating-canvas material + whole-surface `windowDrag` (additive default true);
Android always blur-less in nsh 0.11.1 (longbridge/nsh#8715) + opaque
non-native drawer/overlay fallback + additive `onBack` on AppShell/NativeShell/
UnifiedShell; public type change `SmallWindowTier` drops `"android"`; additive
`IconName` `github`; `SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts`
diff empty (no new export); delta 22 commits / 113 files +3563/−993; 715 tests
/ 77 files; contract gate 705 self-checks; 139 Preview entries / 279 components
/ 38 modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85
unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
retained/migration change; no new Keel product call site for removed/changed
symbols (`rampBaseStyle`/`SidebarBlurBase`/`railBlurBase`/`sidebarBlurBase`
grep 0 in `web/src` product; only the smoke test updated; no
`SmallWindowTier`/`SmallWindow` product call site; no `onBack` shell prop; no
`github` `IconName`); Keel's own nsh pin untouched) — and the separate
**`sg-v2.9.13` SearchField accessible-name fallback patch bump
(`chore/sg-v2.9.13-bump`) now pins `sg-v2.9.13`** — 1 upstream tag after
`sg-v2.9.12` (`sg-v2.9.13` SearchField accessible-name fallback for empty
label/placeholder (PR #174) — patch: `src/sg/kit/consumer.tsx` (+6/−2)
computes `SearchField`'s accessible name with a new `fieldLabel()` helper
(`props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
"Search"`), so an empty-string or whitespace-only
`accessibilityLabel`/`placeholder` counts as absent and falls through to
`"Search"` instead of producing an empty accessible name; no new prop, no
public API/theme/motion/runtime change; `SG_VERSION` `"2.9.12"` →
`"2.9.13"`; `src/sg/index.ts` diff empty (no new export); delta 5 commits /
23 files +138/−56; archived upstream OpenSpec
`2026-12-28-fix-sg-search-label-fallback`; contract gate 640 self-checks
(rule (v) probe/self-test tightened to require `fieldLabel()` + trim chain
and a new `??` negative); new fixture cases `search-empty-placeholder` /
`search-blank-placeholder` and live assertions in
`src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77 files);
catalog 139 Preview entries / 279 components / 38 modules; state matrix
60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and
`scripts/lint-solid-glass.mjs` diffs empty; no retained/migration change; no
new Keel call site and `SearchField` is unused in Keel product code; Keel's
own nsh pin untouched) — and updated the current-state facts below. No
migrations, no upstream actions. Historical B0-check facts remain marked as
historical.

**B2 upstream wait gate check (2026-12-21, before B2 commit; Owner decision
Option 1 upstream waiting on `jixoai/nsh-solid-glass#115`):**
`gh release list -R jixoai/nsh-solid-glass --limit 5` lists a newer release
**`sg-v2.0.0`** (published 2026-12-21T11:06:21Z; annotated tag `377e407b…` →
commit `20c26768…`): **breaking** shell layer unification (PR #116) plus
edge-ramp clipping (#112) and scroll-gutter (#113) on top of `sg-v1.11.1`;
release notes touch no B2 form component (combobox/inputs/select/checkbox/
switch/radio-group/number-input/field are unchanged at the v2.0.0 tag; later
v2.1.0 ships #118 disabled visuals and #115 Combobox parity; theme adds HUD
tokens; nsh 0.10.1 unchanged). The pin stayed **`sg-v1.11.1`** in B2 — no pin
bump in this PR; the later `chore/sg-v2.1.0-bump` consumes `sg-v2.0.0` and
`sg-v2.1.0`. Open
upstream issues include **#115** (`[P2][sg] Combobox: forward controlled
query/filterable, free-text commit and a prefix slot (generic form parity)`,
OPEN — the B2 waiting item; later **accepted upstream** — the maintainer
implemented additive Combobox pass-throughs (controlled query/onQueryChange/
defaultQuery/filterable/loading, open/onOpenChange, free-text commitQuery,
prefix/suffix slots, item group/detail/icon + renderItem/renderGroup,
Preview credential variant, headless tests) on the `sg-v2.0.0` worktree and
targets the next minor/patch tag **`sg-v2.1.0`**, not released yet; no PR
number/tag yet, so the B2 waiting rationale is “accepted upstream, pending
sg-v2.1.0 tag”), plus #110/#109/#108/#107/#106/#105/#104 (HUD
family, unrelated) and #33/#32/#24. `git ls-remote --tags` failed once with a
TLS error on the direct git call; tags/releases were verified via `gh release
list`/`gh release view` and the issue view.

## 1. Version facts (time-stamped, not timeless)

| Fact | Value | Verified how |
|---|---|---|
| **Pinned in this repo** (`third_party/nsh-solid-glass`) | **`sg-v2.12.0`** — annotated tag `88ed0b9cc0a36e8656052305aae4533211626601` → commit `fd32d9d7fefdae4096f728d504c0e00458bce9db4` (pinned by PR `chore/sg-v2.12.0-bump`, 2026-12-30; 1 upstream tag from `sg-v2.11.0`: `sg-v2.12.0` — PR #191 `fix-sg-preview-bay-scroll-and-scoped-dialog` (jixoai/keel#737 / nsh-solid-glass#189): PreviewPanel bounded bay scroll (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420, `${prefix}-bay-scroll`, bounded root/mid-row/right-column flex chain, wide rail natural height up to 540) + additive `layer?: DialogLayer` (`"window" | "container"`, default `"window"` unchanged; `"container"` = in-tree `ScopedDialog`/`ScopedSheet` over nearest positioned ancestor, focus Close/Cancel, Escape keymap, backdrop press, no desktop title-bar band, `animation` ignored; nsh 0.11.1 has no scoped modal host — Tab trap/focus restore/aria-modal inerting stay upstream), and PR #192 `feat-sg-chart-stat-card` (issue #190: 39th public module `src/sg/kit/stats.tsx` `ChartStatCard` + `buildUsageSeriesWindow`/`usagePointsFromSeries`/`utcDayKey`/`utcDayStartMs` + 4 types); `SG_VERSION` `"2.11.0"` → `"2.12.0"`; `src/sg/index.ts` adds the stats exports (the existing `export * from "./kit/overlays"` already carried `DialogLayer`); delta 9 commits / 47 files +3166/−214; 731 tests / 78 files; contract gate 782 self-checks (rule (z) 749 + rule (aa) 782); 140 Preview entries / 280 components / 39 modules; state matrix 61/99/160; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel wiring: kit Dialog/AlertDialog/Sheet forward `layer`, ComponentsPreview canvas cards contain them via `layer="container"`, main-canvas layer specimens use the real adapters, canvas card bodies scroll, PreviewPanel bay scroll needs no call-site change; Keel's own nsh pin untouched; prior pin `sg-v2.11.0` — annotated tag `d1cde3bec1d0fba44b95d57261a3842a4d49ebfb` → commit `84603cc74ee7eaf14e57a190e3c4c388d7f6b813` (pinned by PR `chore/sg-v2.11.0-bump`, 2026-12-29; 1 upstream tag from `sg-v2.10.0`: `sg-v2.11.0` — `Collapsible` framed/bare faces (`fix-sg-collapsible-bare` PR #186, jixoai/keel#713 Q7): optional `variant?: "framed" | "bare"` (`framed` default one panel face + row 8, tile 7; `bare` no root face + row 11), `CollapsibleVariant` via existing kit/navigation barrel; `src/sg/index.ts` diff empty; `SG_VERSION` `"2.10.0"` → `"2.11.0"`; delta 11 commits / 53 files +884/−154; 717 tests / 77 files; contract gate 724 self-checks (rule (y)); 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel migrates settings.tsx 4 Card-hosted disclosures to `variant="bare"`; Keel's own nsh pin untouched; prior pin `sg-v2.10.0` — annotated tag `f751dba6abe3f5cb35c5f056757b4bf2b6f9c19e` → commit `33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c` (pinned by PR `chore/sg-v2.10.0-bump`, 2026-12-29; 1 upstream tag from `sg-v2.9.13`: `sg-v2.10.0` — progressive-blur regression fix (removes injected band-base Views + breaking `rampBaseStyle` removal; host grounding via internal `src/sg/ground.tsx`), SmallWindow floating-canvas material + whole-surface `windowDrag`, Android always blur-less in nsh 0.11.1 (longbridge/nsh#8715) + opaque non-native drawer/overlay fallback + `onBack` on all three shells, public type change: `SmallWindowTier` narrows and drops `"android"`, demo GitHub link + additive `IconName` `github`; 4 PRs merged since (#181, #180, #179, #178) + #177 docs; `SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts` diff empty (no new export); delta 22 commits / 113 files +3563/−993; 715 tests / 77 files; contract gate 705 self-checks; 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel's own nsh pin untouched; prior pin `sg-v2.9.13` — annotated tag `e5c99ee10a55d8d2b36410371c2941534cbc27fd` → commit `9de0132ca0fc5221f29ffa6a5adb12e825d94c00` (pinned by PR `chore/sg-v2.9.13-bump`, 2026-12-28; 1 upstream tag from `sg-v2.9.12`: `sg-v2.9.13` — SearchField accessible-name fallback for empty label/placeholder (PR #174), patch — `src/sg/kit/consumer.tsx` (+6/−2) computes `SearchField`'s accessible name with a new `fieldLabel()` helper (`props.accessibilityLabel?.trim() || props.placeholder?.trim() || "Search"`), so an empty-string or whitespace-only `accessibilityLabel`/`placeholder` counts as absent and falls through to `"Search"` instead of producing an empty accessible name; no new prop, no public API/theme/motion/runtime change; `SG_VERSION` `"2.9.12"` → `"2.9.13"`; `src/sg/index.ts` diff empty (no new export); delta 5 commits / 23 files +138/−56; archived upstream OpenSpec `2026-12-28-fix-sg-search-label-fallback`; contract gate rule (v) probe tightened to require `fieldLabel()` + the trim chain and self-test negative extended with an `??` chain (640 self-checks); new SearchField fixture cases `search-empty-placeholder` / `search-blank-placeholder` and live assertions in `src/sg/kit/search-field.test.tsx` (+5/0; suite stays 715 tests / 77 files); catalog 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel's own nsh pin untouched; prior pin `sg-v2.9.12` — annotated tag `093b77a60d978481c89e8a13c4a542011422f40c` → commit `b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01` (pinned by PR `chore/sg-v2.9.12-bump`, 2026-12-28; 1 upstream tag from `sg-v2.9.11`: `sg-v2.9.12` — SearchField + progressive-blur ramps (band masks, scroll-driven reveal, opaque bases), patch — new public consumer `SearchField` (`src/sg/kit/consumer.tsx`; barrel `SearchField` + `SearchFieldProps` + `SearchFieldLabels`: glass search field on kit `Input` with leading search mark, `role="search"`/`textbox`, clear `IconButton`, Escape clear with focus restore, `Spinner` + busy while loading, `onSubmit`, sm/md); progressive-blur rework — `buildRows` MagicUI four-stop band masks (last layer `transparent (N-1)/N%, black 100%`), `ProgressiveBlur` optional `reveal`/`dir` scroll-driven translate reveal (root opacity stays 1), new pure exports `rampMounted`/`rampProgress`/`rampBaseStyle` (opaque underlay only on token-fill + in-app blur paths; skipped on floating/Mica/native/blur-less fallback), host adaptation in `shell-core.tsx` (`SidebarBlurBase`/`SidebarBlurRamps`/`useSidebarBlur` mounted+progress), `layout.tsx`, `native-shell.tsx`, `unified-shell.tsx`, `preview/panel.tsx`; `SG_VERSION` `"2.9.11"` → `"2.9.12"`; delta 11 commits / 68 files +2197/−284; archived upstream OpenSpec `feat-sg-search-field` + `fix-sg-progressive-blur-ramps`; 139 Preview entries / 279 components / 38 modules; 715 tests / 77 files; state matrix 60/98/158; contract gate 640 self-checks (rule (v) SearchField 598; rule (w) ramps 640); ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel's own nsh pin untouched; prior pin `sg-v2.9.11` — annotated tag `8a8f6d24f1a772343cca24c53024f4b4e5fd3397` → commit `62da121302ab63661b7cd01aef955b597e539438` (pinned by PR `chore/sg-v2.9.11-bump`, 2026-12-27; 1 upstream tag from `sg-v2.9.10`: `sg-v2.9.11` — nsh 0.11.1 runtime pin bump (docs/CI/chips-only), patch — no production code, no public API, no theme/motion change, no test-count change; `SG_VERSION` `"2.9.10"` → `"2.9.11"`; `src/sg/index.ts` diff empty; no new export; delta 5 commits / 51 files +295/−133; archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`; 138 Preview entries / 278 components / 38 modules; 701 tests / 76 files unchanged, contract gate 586 self-checks unchanged, ai-parity 114 unchanged, contrast gate 85 unchanged); prior pin `sg-v2.9.10` — annotated tag `5964a9591eaf34c2267a876ee2744d19612ea3e3` → commit `f489391570e60dddf3bf775f000f484b3807b7fb`, PR `chore/sg-v2.9.10-bump`, 1 upstream tag from `sg-v2.9.9`: `sg-v2.9.10` BubbleReactions in-flow pill row + Sheet on the native Dialog layer, two Owner-reported fixes #167/#657, release patch — no breaking change, `SheetProps` unchanged; new named export `sheetWindowInset` in `src/sg/window.ts` (+29, re-exported through the existing `export * from "./window"` in `src/sg/index.ts`; barrel module already exported, one new named export), `SG_VERSION` `"2.9.9"` → `"2.9.10"`; BubbleReactions in-flow flat glass pill row; `BubbleContent` alignment defaults from `Bubble` (`BubbleAlignContext`); 701 tests / 76 files, contract gate 586 self-checks, ai-parity 114, contrast gate 85 unchanged; prior pin `sg-v2.9.9` — annotated tag `5fd1eec967db5c4d21448ffd732f4467255fd3ed` → commit `b12d4e023e272465c45be8b6498aafb63ab1094b`, PR `chore/sg-v2.9.9-bump`, 1 upstream tag from `sg-v2.9.8`: `sg-v2.9.9` NativeShell Windows-strip and phone-bottom-bar intent tests, test/docs-only patch — no production code, no public API, no new barrel export, no theme/motion/runtime change; `SG_VERSION` `"2.9.8"` → `"2.9.9"` is the only runtime-visible export change; 3 new live headless `onItemIntent` tests in `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with an `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows nav strip hover + Tab focus + press (first Tab stop is the appearance toggle), phone bottom bar hover + Tab focus + press with the phone layout forced via `forceMobile` on a desktop engine, and phone-idiom press-only navigation; mutation-checked; 688 tests / 75 files, contract gate 539 self-checks unchanged, contrast gate 85 unchanged; does NOT contain the #167 Sheet/drawer fix — a later upstream fix release will follow; prior pin `sg-v2.9.8` — annotated tag `aef0aa87bce65882852e398ad85516243da0a82f` → commit `05583e6fe746e7c8d4e05b1b526366a4adfcae6b`, PR `chore/sg-v2.9.8-bump`, 1 upstream tag from `sg-v2.9.7`: `sg-v2.9.8` lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner, additive minor — new optional props `onItemIntent` on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on `Btn`; demo lazy page/specimen loading + web bundle split; Solid Glass web boot spinner; contract gate rule (s) adds 6 probes + 6 self-test cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks), 685 tests / 75 files, 138 Preview entries / 278 components / 38 modules; no new barrel export; prior pin `sg-v2.9.7` — annotated tag `ffff65da87fa9f3fcb23d70a9b96ab6ea5969754` → commit `94b693a398e14bac0a4629041308f394147c25f4`, PR `chore/sg-v2.9.7-bump`, 1 upstream tag from `sg-v2.9.6`: `sg-v2.9.7` public PreviewPanel over host-owned private catalog, additive minor — new 38th public module `src/sg/preview/` exporting `PreviewPanel` + catalog helpers/types, 15 new value exports + 11 new type exports, contract gate rule (s) 533 self-checks, 669 tests / 72 files, 138 Preview entries / 278 components / 38 modules; before that `sg-v2.9.6` — annotated tag `d5a15211bf53770213d3db1657e0e077fccca416` → commit `b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`, PR `chore/sg-v2.9.6-bump`, 1 upstream tag from `sg-v2.9.5`: `sg-v2.9.6` consumer lint edges lint/docs-only — lint script hardening, self-tests 7 → 28, only `src/sg/version.ts` moves; before that `sg-v2.9.5` — annotated tag `47d201a36183d0ac37b178142b083fb4fb42fef4` → commit `0fcff310c90db93b8420e6db174c2292f6986ba4`, PR `chore/sg-v2.9.5-bump`, 2 upstream tags at once from `sg-v2.9.3`: `sg-v2.9.4` Segmented radio semantics + `sg-v2.9.5` P3 test gaps closed; before that `sg-v2.9.3` — annotated tag `25e6ec98ae158b4609d73f18ac8e349a04862356` → commit `4ae05404d77a562dd6b88c27178e3ac7173146a9`, PR `chore/sg-v2.9.3-bump`; before that `sg-v2.9.1` — annotated tag `d5b0e4d8290a2b9f1551db2ac864ede1b5cf2e2f` → commit `0f81a895f291e80035dde23b0dcf1e4405307335`, PR `chore/sg-v2.9.1-bump`, 7 upstream tags at once from `sg-v2.4.2`; before that `sg-v2.4.2` — annotated tag `51996799218d59f204d7c6aa2a4de21b91c6a5c2` → commit `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`, PR `chore/sg-v2.4.2-bump`; before that `sg-v2.4.1` — annotated tag `c7b50fd3501798681fab14849ac1f180a8ae9bb8` → commit `aa85fcdb0c7fccd965fd637b6813daf62c6aa3d8`, PR `chore/sg-v2.4.1-bump`; before that `sg-v2.4.0` — annotated tag `772aa15de71cadc842c08b94f61c7decb0d02ea8` → commit `ea1dc514e63bfaac99f35026b5d2cea13dcdcd72`, PR `chore/sg-v2.4.0-bump`; before that `sg-v2.3.0` — annotated tag `053c229876fcda17df902060a3dae86a2f458d42` → commit `eaa9a6746e241d6dd32e055e3b82da3f87d625b0`, PR `chore/sg-v2.3.0-bump`; before that `sg-v2.2.0` — annotated tag `8aab89aa137ffd1789b74cc0176bdafb0c1d79e6` → commit `731782b05e6abdec38ca6fd8d95dec727470655e`, PR `chore/sg-v2.2.0-bump`; before that `sg-v2.1.1` — annotated tag `fe25713bd8d9ec61f18f18fa7051282521f6d361` → `44deada93e88096a3183708f6f9c1eef051b2448`, PR `chore/sg-v2.1.1-bump`; before that `sg-v2.1.0` — annotated tag `0bf89120460c623131703974059213f8b465a3c7` → `a5e55c8de29d9b78e6f7f03eb5c353fa698156ce`, PR `chore/sg-v2.1.0-bump`; `sg-v1.11.1` — annotated tag `f204efcb…` → `fa024ff6…`, PR `feat/sg-v1.11.0-bump`; `sg-v1.10.1` was `feat/sg-v1.10.0-bump`; B0 had pinned `sg-v1.8.1`, `5ff83383…` → `312ad02…`) | `git submodule status`, `git ls-remote --tags`, `gh release view sg-v2.9.13`, `gh release view sg-v2.9.12`, `gh release view sg-v2.9.11`, `gh release view sg-v2.9.10`, `gh release view sg-v2.9.9`, `gh release view sg-v2.9.8`, `gh release view sg-v2.9.7`, `gh release view sg-v2.9.6` |
| **Latest released upstream** | **`sg-v2.12.0`** (published `2026-12-30T12:08:33Z`, 3 assets; latest release at verification time, also upstream `HEAD` `fd32d9d7…`; `sg-v2.12.0` PR #191 PreviewPanel bay scroll + container-layer modals (`layer?: DialogLayer`, default `"window"`; nsh 0.11.1 boundary noted) and PR #192 `ChartStatCard` (39th module `src/sg/kit/stats.tsx`) + pure UTC-day helpers; `SG_VERSION` "2.11.0"→"2.12.0"; `src/sg/index.ts` adds stats exports; 9 commits / 47 files +3166/−214; 731 tests / 78 files; 140 Preview entries / 280 components / 39 modules; state matrix 61/99/160; contract gate 782 self-checks; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and lint script diffs empty; additive (no breaking change); pinned here by `chore/sg-v2.12.0-bump`) — prior latest **`sg-v2.11.0`** (published `2026-12-29T15:06:30Z`, 3 assets; latest release at verification time, also upstream `HEAD` `84603cc7…`; `sg-v2.11.0` `Collapsible` framed/bare faces (`fix-sg-collapsible-bare` PR #186, jixoai/keel#713 Q7): optional `variant?: "framed" | "bare"` (`framed` default one panel face + row 8, tile 7; `bare` no root face + row 11), `CollapsibleVariant` via existing kit/navigation barrel; `SG_VERSION` "2.10.0"→"2.11.0"; `src/sg/index.ts` diff empty; 11 commits / 53 files +884/−154; 717 tests / 77 files; 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; contract gate 724 self-checks (rule (y)); ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and lint script diffs empty; additive (no breaking change); pinned here by `chore/sg-v2.11.0-bump`) — prior latest **`sg-v2.10.0`** (published `2026-12-28T20:42:18Z`, 3 assets; latest release at verification time, also upstream `HEAD` `33a7d74c…`; `sg-v2.10.0` progressive-blur regression fix / SmallWindow floating-canvas material + drag / Android blur-less + shell `onBack` / demo GitHub link; `SG_VERSION` "2.9.13"→"2.10.0"; `src/sg/index.ts` diff empty; 22 commits / 113 files +3563/−993; 715 tests / 77 files; 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; contract gate 705 self-checks; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and lint script diffs empty; breaking removal `rampBaseStyle`; pinned here by `chore/sg-v2.10.0-bump`) — prior latest **`sg-v2.9.13`** (published `2026-12-27T23:20:00Z`, 3 assets; latest release at verification time, also upstream `HEAD` `9de0132c…`; `sg-v2.9.13` SearchField accessible-name fallback for empty label/placeholder (PR #174), patch — `src/sg/kit/consumer.tsx` (+6/−2) `fieldLabel()` fallback on empty/whitespace label or placeholder; `SG_VERSION` "2.9.12"→"2.9.13"; `src/sg/index.ts` diff empty; 5 commits / 23 files +138/−56; 715 tests / 77 files; 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; contract gate 640 self-checks; ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and lint script diffs empty; no new prop/API/theme/motion/runtime change; pinned here by `chore/sg-v2.9.13-bump`) — prior latest **`sg-v2.9.12`** (published `2026-12-27T19:36:04Z`, 3 assets; latest release at verification time, also upstream `HEAD` `b3fcc6c1…`; `sg-v2.9.12` SearchField + progressive-blur ramps (band masks, scroll-driven reveal, opaque bases), patch — new public consumer `SearchField` (`src/sg/kit/consumer.tsx`; barrel `SearchField` + `SearchFieldProps` + `SearchFieldLabels`), progressive-blur rework (`buildRows` MagicUI four-stop band masks; `ProgressiveBlur` optional `reveal`/`dir` scroll-driven translate reveal with root opacity 1; pure exports `rampMounted`/`rampProgress`/`rampBaseStyle`; opaque underlay only on token-fill + in-app blur paths, skipped on floating/Mica/native/blur-less fallback; host adaptation in `shell-core.tsx`/`layout.tsx`/`native-shell.tsx`/`unified-shell.tsx`/`preview/panel.tsx`; fixes the Owner-reported dark-mode ramp white haze); `SG_VERSION` "2.9.11"→"2.9.12"; 11 commits / 68 files +2197/−284; 715 tests / 77 files; 139 Preview entries / 279 components / 38 modules; state matrix 60/98/158; contract gate 640 self-checks (rule (v) SearchField 598; rule (w) ramps 640); ai-parity 114 unchanged; contrast gate 85 unchanged; theme/ and lint script diffs empty; pinned here by `chore/sg-v2.9.12-bump`) — prior latest **`sg-v2.9.11`** (published `2026-12-26T23:21:42Z`, 3 assets; latest release at verification time, also upstream `HEAD` `62da1213…`; `sg-v2.9.11` — nsh 0.11.1 runtime pin bump (docs/CI/chips-only), patch — no production code, no public API, no theme/motion change, no test-count change; the sg tree's runtime pin moves to nsh 0.11.1 (`9b9260c`) across CI, README×12, AGENTS, INTEGRATION, runtime chips, locales, research notes and `src/sg/**` comments only; `SG_VERSION` "2.9.10"→"2.9.11"; `src/sg/index.ts` diff empty; no new export; 5 commits / 51 files +295/−133; 701 tests / 76 files unchanged; contract gate 586 self-checks unchanged; ai-parity 114 unchanged; contrast gate 85 unchanged; pinned here by `chore/sg-v2.9.11-bump`) — prior latest **`sg-v2.9.10`** (published `2026-12-26T19:37:00Z`, 3 assets; latest release at that time, also upstream `HEAD` `f4893915…`; `sg-v2.9.10` BubbleReactions in-flow pill row + Sheet on the native Dialog layer — two Owner-reported fixes #167/#657, release patch: no breaking change, `SheetProps` unchanged; new named export `sheetWindowInset` (`src/sg/window.ts` +29; re-exported through the existing `export * from "./window"` in `src/sg/index.ts`), `SG_VERSION` "2.9.9"→"2.9.10"; 8 commits / 39 files +1519/−181; 701 tests / 76 files; contract gate 586 self-checks; ai-parity 114; contrast gate 85 unchanged; pinned here by `chore/sg-v2.9.10-bump`) — prior latest **`sg-v2.9.9`** (published `2026-12-26T15:19:26Z`, 3 assets; latest release at that time, also upstream `HEAD` `b12d4e02…`; `sg-v2.9.9` NativeShell Windows-strip and phone-bottom-bar intent tests test/docs-only patch — no production code, no public API, no new barrel export, no theme/motion/runtime change; `SG_VERSION` "2.9.8"→"2.9.9"; 3 new live headless `onItemIntent` tests in `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch); 688 tests / 75 files; contract gate 539 self-checks unchanged; contrast gate 85 unchanged; does NOT contain the #167 Sheet/drawer fix — a later upstream fix release will follow; version metadata 2.9.8→2.9.9; pinned here by `chore/sg-v2.9.9-bump`) — prior latest **`sg-v2.9.8`** (published `2026-12-26T12:36:20Z`, 3 assets; latest release at that time, also upstream `HEAD` `05583e6f…`; `sg-v2.9.8` lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner additive minor — new optional props `onItemIntent` on `AppShell`/`NativeShell`/`UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on `Btn`; demo lazy page/specimen loading + web bundle split (main wasm 12.23 MB → 4.76 MB, app JS 1.70 MB → 0.75 MB / 60 chunks); Solid Glass web boot spinner; contract gate rule (s) adds 6 probes + 6 self-test cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks); catalog 138 Preview entries / 278 components / 38 modules; 685 tests / 75 files; no new barrel export, no breaking change, no public API prop removal, theme/lint/nsh unchanged; version metadata 2.9.7→2.9.8; pinned here by `chore/sg-v2.9.8-bump`) — prior latest **`sg-v2.9.7`** (published `2026-12-26T09:47:06Z`, 3 assets; latest release at that time, also upstream `HEAD` `94b693a3…`; `sg-v2.9.7` public PreviewPanel over host-owned private catalog additive minor — new 38th public module `src/sg/preview/` exporting `PreviewPanel` + catalog helpers/types (15 new value exports, 11 new type exports); demo adaptation; contract gate rule (s) 533 self-checks; catalog 138 Preview entries / 278 components / 38 modules; 669 tests / 72 files; no breaking change, no public API prop removal, theme/lint/nsh unchanged; version metadata 2.9.6→2.9.7; pinned here by `chore/sg-v2.9.7-bump`) — prior latest **`sg-v2.9.6`** (published `2026-12-25T23:45:29Z`, 3 assets; latest release at that time, also upstream `HEAD` `b5a73e6f…`; `sg-v2.9.6` consumer lint edges lint/docs-only — `scripts/lint-solid-glass.mjs` `standard-select` hardened, self-tests 7 → 28; only `src/sg/version.ts` moves, `SG_VERSION` 2.9.5→2.9.6; no new barrel export, no public API prop/theme/motion/runtime change; 644 tests / 70 files; contract gate 492 self-checks; version metadata 2.9.5→2.9.6; pinned here by `chore/sg-v2.9.6-bump`) — prior latest **`sg-v2.9.5`** (published `2026-12-25T21:09:10Z`, 3 assets; latest release at that time, also upstream `HEAD` `0fcff310…`; `sg-v2.9.4` Segmented radio semantics behaviour-only inside `Segmented` + `sg-v2.9.5` recorded sg-v1.7.0 P3 test gaps closed test/contract/docs-only + SpotlightCard inner light derived `-light` testID; 644 tests / 70 files; contract gate 492 self-checks; no new barrel export, no public API prop/theme/motion/runtime change; version metadata 2.9.3→2.9.5; pinned here by `chore/sg-v2.9.5-bump`) — prior latest **`sg-v2.9.3`** (published `2026-12-25T16:56:17Z`, 3 assets; test/docs-only patch on `sg-v2.9.2`: Submenu keyboard verification — new live test in `src/sg/kit/overlay-a11y.test.tsx` (+85, file runs 17 tests; the `sg-v2.3.0`-recorded limitation "Submenu arrow roving does not reach headless default-list rows" no longer reproduces on nsh 0.11.0); 644 tests / 70 files; `src/sg` source change is only `src/sg/kit/overlay-a11y.test.tsx` (new Submenu keyboard test) plus `src/sg/version.ts` `SG_VERSION` 2.9.2→2.9.3; no public API/theme/motion/runtime change; `nsh.json` version metadata 2.9.3; pinned here by `chore/sg-v2.9.3-bump`) — prior latest **`sg-v2.9.2`** (published `2026-12-25T13:41:57Z`, 3 assets; field/OTP cell contrast gate — `scripts/check-contrast.mjs` `measure()` adds `field foreground`/`field muted`/`field focus edge`/`cell foreground` rows, `FIXTURE_THEME` gains `field`, self-tests 80 → 85; gate/test/docs-only, no public API/theme/motion/runtime change; version metadata 2.9.1→2.9.2 — `src/sg/version.ts` `SG_VERSION` and `nsh.json`; tests 643/70 unchanged; pinned at `sg-v2.9.3`) — prior latest **`sg-v2.9.1`** (published `2026-12-25T08:25:18Z`, 3 assets; additive patch on `sg-v2.9.0`: `ConfirmDialog`/`AlertDialog` open with keyboard focus on the footer Cancel + optional `OverlayButton` `ref`; the 7-tag bundle from `sg-v2.4.2` adds `GlassShortcutInput`, `ModelSelector` slots/`renderOption`/controlled open, `AIChatCommandView`/`aiChatCommandSlice`, `MessageScroller` virtualized `List` body and the `DecisionCard` protocol (37th module `src/sg/kit/decision.tsx`); 643 tests / 70 files, contract gate 474 self-checks; theme sha unchanged; nsh 0.11.0 unchanged; pinned here by `chore/sg-v2.9.1-bump`) — prior latest `sg-v2.4.2` (published `2026-12-24T08:36:12Z`, 3 assets; additive patch on `sg-v2.4.1`: IME/CJK composition gating for composers — internal `compositionGate()` (`src/sg/kit/composition.ts`, not barrel-exported), `Composer`/`PromptInput` refuse submit while composing or in the turn a composition ends, additive `onCompositionChange` on both plus `InputGroupInput`/`InputGroupTextarea`, `AIChatView` default composer inherits the gate; 589 tests / 64 files, contract gate 282 self-checks; theme sha unchanged; nsh 0.11.0 unchanged; pinned here by `chore/sg-v2.4.2-bump`) — prior latest `sg-v2.4.1` (published `2026-12-24T02:28:22Z`, 3 assets; additive patch on `sg-v2.4.0`: AI Chat View default attachment thumbnails — `AIChatAttachmentCard` renders `thumbnailUri`/image `uri` via kit `AttachmentMedia variant="image"` + nsh `Image` cover 28pt, uploading spinner precedence, icon/onError fallback, `attachmentThumbnailSource` module-only; Preview default variant thumbnail; 585 tests / 62 files, contract gate 262 self-checks; theme sha unchanged; nsh 0.11.0 unchanged; pinned here by `chore/sg-v2.4.1-bump`) — prior latest `sg-v2.4.0` (published `2026-12-23T23:25:37Z`, 3 assets; additive minor on `sg-v2.3.2`: AI Chat View public module `src/sg/views/ai-chat/` (36th module: `AIChatView`/`AIChatProvider`/`useAIChat`/`createAIChat`/`DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` + public types, Preview entry `ai`/`AIChatView`), AI-elements consumer asks (`Suggestion` rows, `AttachmentMedia` image children, `MessageHeader`/`MessageFooter` testID), NativeShell + UnifiedShell lazy bar-frame styles (#141 follow-ups), AI a11y follow-up (#33); theme sha unchanged; nsh 0.11.0 unchanged; pinned here by `chore/sg-v2.4.0-bump`) — prior latest `sg-v2.3.2` (published `2026-12-23T18:18:55Z`, 3 assets; patch on `sg-v2.3.1`: AI-elements consumer asks + UnifiedShell lazy bar-frame; not pinned here) and `sg-v2.3.1` (published `2026-12-23T17:13:03Z`, 3 assets; patch on `sg-v2.3.0`: AI a11y follow-up #33 + NativeShell lazy bar-frame; not pinned here) and `sg-v2.3.0` (published `2026-12-23T13:29:33Z`, 3 assets; additive minor on `sg-v2.2.0`: nsh 0.11.0 runtime pin + `GradientText`/`gradientTextStyle`, `TurnStatus`/`Reasoning` shimmer, native TitleBar height snapshot #141/PR #144, Batch 3 a11y/state-matrix tests; theme sha unchanged; pinned here by `chore/sg-v2.3.0-bump`) — prior latest `sg-v2.2.0` (published `2026-12-23T00:00:31Z`, 3 assets; additive minor on `sg-v2.1.1`: `SmallWindow` layout #133 + consumer components issue #135/PR #136 — `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`, `Status`, `PasswordInput`, `PageHeader`, `InputGroup` inline orientation, `MenuSectionHeading`; theme sha unchanged; nsh 0.10.1 unchanged; pinned here by `chore/sg-v2.2.0-bump`) — prior latest `sg-v2.1.1` (published `2026-12-22T14:07:25Z`, 3 assets; patch on `sg-v2.1.0`: RingMeter HUD primitive #109/#128, Windows framed Mica window demo fix #129/#130; pinned by `chore/sg-v2.1.1-bump`) and `sg-v2.1.0` (published `2026-12-22T08:23:53Z`, 3 assets; additive on breaking `sg-v2.0.0`: Windows frameless captions #126, HUD primitives #104–#108/#123, overlay single-construction children #111/#114, visible disabled states #118/#120/#124, Combobox parity #119, SmallWindow design #121; pinned by `chore/sg-v2.1.0-bump`), before it `sg-v2.0.0` (published `2026-12-21T11:06:21Z`, **breaking** shell unification #116 + scroll gutter #113 + edge ramps #112, no B2 form component change at that tag) and `sg-v1.11.1` (`2026-12-21T05:30:39Z`, patch on v1.11.0) | `gh release list -R jixoai/nsh-solid-glass`, `gh release view sg-v2.9.13`, `gh release view sg-v2.9.12`, `gh release view sg-v2.9.11`, `gh release view sg-v2.9.10`, `gh release view sg-v2.9.9`, `gh release view sg-v2.9.8`, `gh release view sg-v2.9.7`, `gh release view sg-v2.9.6`, `gh release view sg-v2.9.5`, `gh release view sg-v2.9.2`, `gh release view sg-v2.9.1`, `gh release view sg-v2.1.1` |
| Between them | `sg-v2.1.1` — annotated tag `fe25713b…` → commit `44deada9…` (patch on `sg-v2.1.0`: RingMeter HUD primitive #109/#128, Windows framed Mica demo fix #129/#130; published 2026-12-22T14:07:25Z; 3 assets); `sg-v2.1.0` — annotated tag `0bf89120…` → commit `a5e55c8d…` (additive on breaking `sg-v2.0.0`: Windows frameless captions #126, HUD primitives #104–#108/#123, overlay single-construction children #111/#114, visible disabled states #118/#120/#124, Combobox parity #119, SmallWindow design #121; published 2026-12-22T08:23:53Z); `sg-v1.11.0` — annotated tag `c6fd2ed5…` → commit `a12dd900…` (additive: `PageStack` clone anchor, `Command` props, Preview dialog variant, i18n scanner hardening; published 2026-12-21T02:49:03Z, prior pin); `sg-v1.10.1` — annotated tag `a2c4f8e8…` → commit `825d6e92…` (contrast + platform/layout follow-ups, published 2026-12-20T20:32:55Z); `sg-v1.10.0` — annotated tag `c22f7d11…` → commit `5b017d8d…` (Batch 2 editors/layout/nav + review follow-ups, published 2026-12-20T16:26:42Z); `sg-v1.9.0` — annotated tag `fb2e2dad…` → commit `f5f47d0c…` (Windows 11 Mica window-backdrop for NativeShell; tag-only, no GitHub release object at B0; v1.10.0/v1.10.1 notes record v1.9.0 PRs #93–#95). `sg-v1.10.1` is a patch on v1.10.0; `sg-v1.11.1` is a patch on v1.11.0; `sg-v2.0.0` (`377e407b…` → `20c26768…`, published 2026-12-21T11:06:21Z, breaking shell unification #116 + #112/#113) has `sg-v2.1.0` as its additive successor | `git ls-remote --tags`, `gh release view sg-v1.10.0`, `gh release view sg-v2.1.0` |
| Prior releases | `sg-v1.8.0` `857d4e4c…` → `3d9a8ee0`; `sg-v1.7.2` `77eeaa85…` → `90f42330`; `sg-v1.7.1` `8c968d9e…` → `d1f16455`; `sg-v1.7.0` `54a343db…` → `66ab9724` | `git ls-remote --tags` |

**Historical B0 check (2026-12-20):** `sg-v1.8.1` was then the *pinned*
version on `main` `82616bbc` while `sg-v1.10.0` was the latest released
version; a separate dependency-bump PR moved the pin (first to `sg-v1.10.0`,
then retargeted to the patch release **`sg-v1.10.1`** `825d6e92…`); a later
separate bump pinned **`sg-v1.11.0`** `a12dd900…` and was retargeted to its
patch **`sg-v1.11.1`** `fa024ff6…` (2026-12-21). **Now:** the pin
is `sg-v2.12.0`, the latest released version at verification time;
`sg-v1.8.1`/`sg-v1.10.0`/`sg-v1.10.1`/`sg-v1.11.0`/`sg-v1.11.1`/`sg-v2.0.0`/
`sg-v2.1.0`/`sg-v2.1.1`/`sg-v2.4.0`/`sg-v2.4.1`/`sg-v2.4.2`/`sg-v2.9.1`/
`sg-v2.9.2`/`sg-v2.9.3`/`sg-v2.9.4`/`sg-v2.9.5`/`sg-v2.9.6`/`sg-v2.9.7`/`sg-v2.9.8`/`sg-v2.9.9`/`sg-v2.9.10`/`sg-v2.9.11`/`sg-v2.9.12`/`sg-v2.9.13`/`sg-v2.10.0`/`sg-v2.11.0` are historical. Any batch PR
records the pin it captured on.

### What `sg-v2.12.0` is (1 tag on `sg-v2.11.0`: PreviewPanel bay scroll + container-layer modals + ChartStatCard minor bump; PR #191 `fix-sg-preview-bay-scroll-and-scoped-dialog` (jixoai/keel#737 / nsh-solid-glass#189), PR #192 `feat-sg-chart-stat-card` (issue #190); release notes + source diff vs `sg-v2.11.0`)

- **Pin facts:** annotated tag object `88ed0b9cc0a36e8656052305aae4533211626601`
  (`git cat-file -t` = `tag`) → commit
  `fd32d9d7fefdae4096f728d504c0e00458bce9db4`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798632163 +0800` (= 2026-12-30T12:02:43Z);
  tag message `sg-v2.12.0 — PreviewPanel bounded bay scroll + container-layer
  modals (#189, PR #191); ChartStatCard traceable statistics card (#190, PR
  #192)`; GitHub release published `2026-12-30T12:08:33Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 20753754 sha256
  `00516c48098f03e48d6c5e5709ca0f079b4562d77060ec97ae435387814f15d9`,
  `nsh-solid-glass-web.zip` 20137175 sha256
  `3ef1bd169bb69703509eab8545147b71fca39bee906089cf929c1303d9fea48d`,
  `SHA256SUMS.txt` 188 sha256
  `78a19dc691bf2ac436a0574cebd4997862028111916d8fa316219035802b0836`).
  Upstream delta `sg-v2.11.0..sg-v2.12.0`: 9 commits, **47 files +3166/−214**;
  `src/sg/version.ts` `SG_VERSION` `"2.11.0"` → `"2.12.0"`;
  `src/sg/index.ts` adds `ChartStatCard`/`buildUsageSeriesWindow`/
  `usagePointsFromSeries`/`utcDayKey`/`utcDayStartMs` + 4 types (the existing
  `export * from "./kit/overlays"` already carried `DialogLayer`); `theme/` and
  `scripts/lint-solid-glass.mjs` diffs empty; `nsh.json` version only.
- **PreviewPanel bay scroll + container layer (PR #191):** `BAY_MIN_HEIGHT`
  170 / `BAY_MAX_HEIGHT` 420, inner `Scroll` `${prefix}-bay-scroll`, bounded
  root/mid-row/right-column flex chain, wide rail natural height up to 540;
  additive `layer?: DialogLayer` (`"window" | "container"`, default `"window"`
  unchanged; `"container"` = in-tree `ScopedDialog`/`ScopedSheet` over the
  nearest positioned ancestor — focus Close/Cancel, Escape keymap, backdrop
  press, no desktop title-bar band, `animation` ignored; nsh 0.11.1 has no
  scoped modal host — Tab trap/focus restore/aria-modal inerting stay
  upstream). `ChartStatCard` (PR #192): 39th public module
  `src/sg/kit/stats.tsx`, whole-card button, 40 pt Canvas mini bars, read-only
  detail Dialog, pure UTC-day helpers.
- **Counts:** 731 tests / 78 files · 140 Preview entries / 280 components / 39
  modules · state matrix 61/99/160 · contract gate 782 self-checks (rule (z) 749
  + rule (aa) 782) · ai-parity 114 · contrast gate 85; sg dev tree nsh 0.11.1
  (`9b9260c`).
- **Keel impact:** kit `Dialog`/`AlertDialog`/`Sheet` adapters forward `layer`;
  ComponentsPreview canvas cards contain Dialog/AlertDialog/Sheet via
  `layer="container"` in `canvas-overlay-stage-*`; main-canvas layer specimens
  use the real adapters in `layer-specimen-*-stage` (220 pt); canvas card bodies
  scroll (420 pt cap); PreviewPanel bay scroll needs no call-site change; smoke
  test asserts `SG_VERSION` `"2.12.0"` + `ChartStatCard` + pure helpers;
  `ChartStatCard` has no Keel product call site yet; Keel's own nsh pin untouched
  (`nsh-extra ^0.11.0`; both `nsh.lock` resolve `0.11.0`); theme sha unchanged.

### What `sg-v2.11.0` is (1 tag on `sg-v2.10.0`: Collapsible framed/bare faces — additive optional `variant`, single outer face; PR #186 `fix-sg-collapsible-bare`, jixoai/keel#713 Q7; release notes + source diff vs `sg-v2.10.0`)

- **Pin facts:** annotated tag object `d1cde3bec1d0fba44b95d57261a3842a4d49ebfb`
  (`git cat-file -t` = `tag`) → commit
  `84603cc74ee7eaf14e57a190e3c4c388d7f6b813`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798556002 +0800` (= 2026-12-29T14:53:22Z);
  tag message `sg-v2.11.0 — Collapsible framed/bare faces (PR #186,
  jixoai/keel#713 Q7): additive optional variant framed|bare, concentric
  single outer face, bare variant for embedding`; GitHub release
  `sg-v2.11.0 — Collapsible framed/bare faces (single outer face + bare
  variant for embedding)` published `2026-12-29T15:06:30Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 20751812 sha256
  `3feaea2b06f740d6e80bed77ac54919c798903f04096d1c9f9cb384cfb3630db`,
  `nsh-solid-glass-web.zip` 20132840 sha256
  `26a816d9b16a1d841db55b6764f73437d07e58291fd996a28483eaff90cb0d96`,
  `SHA256SUMS.txt` 188 sha256
  `e1442909b19e0622ae08b207758ae7972420ade4f4fb05bee5ae39a34815dd73`).
  Upstream delta `sg-v2.10.0..sg-v2.11.0`: 11 commits, **53 files
  +884/−154**; `src/sg/version.ts` `SG_VERSION` `"2.10.0"` → `"2.11.0"`;
  `src/sg/index.ts` diff empty (no new export; `export * from
  "./kit/navigation"` already carried the module so `CollapsibleVariant` is
  barrel-exported without a diff); `theme/` and `scripts/lint-solid-glass.mjs`
  diffs empty; `nsh.json` version only.
- **Additive `Collapsible` `variant` (PR #186):** `CollapsibleVariant =
  "framed" | "bare"`; `collapsibleFrameStyle`/`collapsibleRowRadius`:
  `framed` (default) = `panel()` face + `padding: COLLAPSIBLE_FRAME_INSET` (6)
  + row `corners(concentric(R.card, 6))` = 8, icon tile
  `concentric(8, 1)` = 7, row paints no ring; `bare` = `{ ...style }` root (no
  panel/padding/ring/corners) + row `corners(R.control)` = 11. Stored props,
  a11y (`role="button"` with `expanded`), content mount and motion unchanged.
  Preview `manifest.ts` adds `framed`/`bare` variants; rule (y) 11 probes + 11
  self-test cases → **724** self-checks.
- **Counts:** 717 tests / 77 files · 139 Preview entries / 279 components / 38
  modules · state matrix 60/98/158 · contract gate 724 · ai-parity 114 ·
  contrast gate 85; sg dev tree nsh 0.11.1 (`9b9260c`).
- **Keel impact:** settings.tsx 4 Card-hosted disclosures migrated to
  `variant="bare"` (`settings-advanced` 6314, `settings-models-diagnostics`
  6414, `settings-plugin-diagnostics` 6956, `settings-update-advanced` 7945);
  `ModelMetadataDialog` `model-advanced` (6055, FieldGroup, no outer Card)
  keeps the default `framed`; smoke test renders both faces via
  `web/src/ui/solid-glass.collapsible.harness.tsx`; `CollapsibleVariant`
  re-exported by `web/src/ui/kit/components/collapsible.tsx`; other
  `Collapsible` sites (`plugins.tsx` `plugin-detail-*` in Card,
  `board/task.tsx` copy error row, `messages.tsx` turn-error banner Card /
  segment fold, `surfaces/image` negative prompt in CardContent,
  `harness-container` kit harness, open-intelligent demo) evaluated, not
  changed in this bump; Keel's own nsh pin untouched (`nsh-extra ^0.11.0`;
  both `nsh.lock` resolve `0.11.0`; CI setup-nsh `v0.11.0`); theme sha
  unchanged.

### What `sg-v2.10.0` is (1 tag on `sg-v2.9.13`: progressive-blur regression fix (removes injected band-base Views + breaking rampBaseStyle removal), SmallWindow floating-canvas material + drag, Android always blur-less + shell onBack, demo GitHub link; 4 PRs #181/#180/#179/#178 + #177 docs; release notes + source diff vs `sg-v2.9.13`)

- **Pin facts:** annotated tag object `f751dba6abe3f5cb35c5f056757b4bf2b6f9c19e`
  (`git cat-file -t` = `tag`) → commit
  `33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798490350 +0800` (= 2026-12-28T19:39:10Z);
  tag message `sg-v2.10.0 — progressive-blur regression fix (removes injected
  band-base Views + breaking rampBaseStyle removal), SmallWindow floating-canvas
  material + drag, Android always blur-less + shell onBack, demo GitHub link`;
  GitHub release `sg-v2.10.0 — Progressive-blur regression fix, SmallWindow
  floating-canvas material + drag, Android always blur-less + shell onBack,
  demo GitHub link` published `2026-12-28T20:42:18Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 20740730 sha256
  `49cfa68e20fad158f69a9e1c141a2e10922650755d5649815537624b777fc071`,
  `nsh-solid-glass-web.zip` 20117933 sha256
  `6a8b87631dc60b3515db2b54d64ec184e39af54eef8e67171a7c28e413a01a49`,
  `SHA256SUMS.txt` 188 sha256
  `97935f4259efb4cfec98906388dd8849e8833f91a6e915fa8393ea3b3f954ff3`).
  Upstream delta `sg-v2.9.13..sg-v2.10.0`: 22 commits, **113 files
  +3563/−993**; `src/sg/version.ts` `SG_VERSION` `"2.9.13"` → `"2.10.0"`;
  `src/sg/index.ts` diff empty (no new export); `theme/` and
  `scripts/lint-solid-glass.mjs` diffs empty.
- **Breaking (PR #181):** public `rampBaseStyle` removed (public in
  sg-v2.9.12–v2.9.13), with `SidebarBlurBase` and all injected band-base
  overlay Views; host grounding via `src/sg/ground.tsx`
  (`groundedFill`/`groundedSurface`, `PageGroundProvider`/`pageGround()`,
  `PageStack.ground`); per-shell `railBlurBase`/`sidebarBlurBase` gone;
  `rampMounted`/`rampProgress`/`buildRows` remain; rule (w) 61 probes + 55
  self-test cases → **705** self-checks.
- **SmallWindow (PR #180):** floating-canvas material (`sidebar` behindWindow
  on macOS, Acrylic/Mica 40% on Windows, iOS `regular` + `BLUR.pane`, web 78% +
  `BLUR.pane`, opaque fallback) + whole-surface `windowDrag` (additive default
  `true`); rule (h) → 691.
- **Android/onBack (PR #179):** Android always blur-less in nsh 0.11.1
  (longbridge/nsh#8715), opaque non-native drawer/overlay fallback (web
  included), public type change `SmallWindowTier` drops `"android"`
  (`smallWindowTier()` → `"fallback"`), additive `onBack?: () => boolean` on
  AppShell/NativeShell/UnifiedShell; rule (x) 41 probes + 36 self-test cases →
  676.
- **Demo GitHub link (PR #178):** demo top-right link + `capabilities.openUrl`
  + additive `IconName` `github`. PR #177 docs-only research.
- **Counts:** 715 tests / 77 files · 139 Preview entries / 279 components / 38
  modules · state matrix 60/98/158 · contract gate 705 · ai-parity 114 ·
  contrast gate 85; sg dev tree nsh 0.11.1 (`9b9260c`).
- **Keel impact:** no product call site for `rampBaseStyle`/`SidebarBlurBase`/
  `railBlurBase`/`sidebarBlurBase`/`SmallWindowTier`/`SmallWindow` (`web/src`
  product grep 0); smoke test updated for `SG_VERSION` `"2.10.0"`, removed
  `rampBaseStyle` assertions, and Android tier assertions; no `onBack` shell
  prop; no `github` `IconName`; Keel's own nsh pin untouched (`nsh-extra
  ^0.11.0`; both `nsh.lock` resolve `0.11.0`; CI setup-nsh `v0.11.0`); theme
  sha unchanged.

### What `sg-v2.9.13` is (1 tag on `sg-v2.9.12`: SearchField accessible-name fallback for empty label/placeholder — PR #174; patch; release notes + source diff vs `sg-v2.9.12`)

- **Pin facts:** annotated tag object `e5c99ee10a55d8d2b36410371c2941534cbc27fd`
  (`git cat-file -t` = `tag`) → commit
  `9de0132ca0fc5221f29ffa6a5adb12e825d94c00`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798413511 +0800` (= 2026-12-27T23:18:31Z);
  tag message `Solid Glass sg-v2.9.13: SearchField accessible-name fallback for
  empty label/placeholder (PR #174)`; GitHub release `sg-v2.9.13 —
  SearchField accessible-name fallback for empty label/placeholder` published
  `2026-12-27T23:20:00Z` with 3 assets (`nsh-solid-glass-macos-arm64.zip`
  20737952 sha256
  `3d4b84e9d715a428b4b5bbed2db42032cf44de071587f437cefaf0423a056cfd`,
  `nsh-solid-glass-web.zip` 20092514 sha256
  `895fcdf853aa47dff4ab6f321bd5f3570b1b1414416463581de578eae7a62d88`,
  `SHA256SUMS.txt` 188 sha256
  `3c1fe94cad3e3637fba4241c9d922b9a4003a25d50d0a821a2cd335cc2d79d11`).
  Upstream delta `sg-v2.9.12..sg-v2.9.13`: 5 commits (`9de0132` release pins;
  `26c5135` review P3 wording — `fieldLabel()` trim wording, archive task
  ticks; `483d812` archive `fix-sg-search-label-fallback` after PR #174;
  `ef7b72c` `SearchField` accessible-name fallback; `ed17cb3` fix
  current-release `SG_VERSION` sentences in `AGENTS.md` to `sg-v2.9.12`),
  **23 files +138/−56**.
- **SearchField accessible-name fallback (only production change):**
  `src/sg/kit/consumer.tsx` +6/−2 adds `const fieldLabel = () =>
  props.accessibilityLabel?.trim() || props.placeholder?.trim() ||
  "Search"` and passes `accessibilityLabel={fieldLabel()}`; the JSDoc says an
  empty or whitespace-only label or placeholder counts as absent. Empty and
  whitespace-only strings now count as absent and fall through to the next
  source; non-empty labels and placeholders keep the same precedence and are
  trimmed at their ends. No new prop, no public API/theme/motion/runtime
  change; `src/sg/version.ts` `SG_VERSION` `"2.9.12"` → `"2.9.13"`;
  `src/sg/index.ts` diff empty (no new export).
- **Tests/contract gate/docs:** `src/sg/kit/search-field.fixture.tsx` +2/0
  adds `search-empty-placeholder` (`placeholder=""`) and
  `search-blank-placeholder` (`placeholder="   "`);
  `src/sg/kit/search-field.test.tsx` +5/0 asserts both name themselves
  `"Search"`; `scripts/check-kit-contracts.mjs` +6/−4 tightens rule (v) to
  require the `fieldLabel()` helper and its trim chain plus
  `accessibilityLabel={fieldLabel()}`, extends the self-test negative fixture
  with an `??` chain, and documents empty/whitespace fall-through; rule (v)
  stays 12 probes + 12 self-test cases → **640** self-checks; archived
  upstream OpenSpec `2026-12-28-fix-sg-search-label-fallback` (proposal +
  specs + tasks); README×12 / AGENTS / INTEGRATION docs-only.
- **Counts:** 715 tests / 77 files (unchanged) · 139 Preview entries / 279
  components / 38 modules (unchanged) · state matrix 60/98/158 (unchanged) ·
  contract gate **640** self-checks · ai-parity **114** unchanged · contrast
  gate 85 unchanged · `theme/` and `scripts/lint-solid-glass.mjs` diffs
  **empty**; sg's dev tree still requires nsh 0.11.1+.
- **Keel impact:** no new call site, no product call-site migration, no style
  override, no product source change; `SearchField` is exported but unused in
  Keel product code, so the accessible-name fallback changes nothing at
  existing Keel call sites (the `sg-v2.9.12` ramp rework at existing shell call
  sites remains as recorded under `sg-v2.9.12`); Keel's own nsh pin untouched
  (`web/nsh.json`/`web/kit/nsh.json` require `nsh-extra ^0.11.0`; both
  `nsh.lock` files resolve `0.11.0`; CI/release setup-nsh `v0.11.0`); theme
  sha unchanged.

### What `sg-v2.9.12` is (1 tag on `sg-v2.9.11`: SearchField + progressive-blur ramps — band masks, scroll-driven reveal, opaque bases; patch; release notes + source diff vs `sg-v2.9.11`)

- **Pin facts:** annotated tag object `093b77a60d978481c89e8a13c4a542011422f40c`
  (`git cat-file -t` = `tag`) → commit
  `b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798399709 +0800` (= 2026-12-27T19:28:29Z);
  tag message `Solid Glass sg-v2.9.12: SearchField + progressive-blur ramps`;
  GitHub release `sg-v2.9.12 — SearchField + progressive-blur ramps (band masks,
  scroll-driven reveal, opaque bases)` published `2026-12-27T19:36:04Z` with 3
  assets (`nsh-solid-glass-macos-arm64.zip` 20737887 sha256
  `4f5e0e97d473739efb8ab6183be76c4d2037ec74588f049885c3846509b0d6a6`,
  `nsh-solid-glass-web.zip` 20092471 sha256
  `2247b5644aed1523943828fa42903338a1bf052f505e02f7056180722e2be6f8`,
  `SHA256SUMS.txt` 188 sha256
  `3367af050b874b41a4f21faac80636e61dac37ad2e1fef676e5e297351365717`).
  Upstream delta `sg-v2.9.11..sg-v2.9.12`: 11 commits (`b3fcc6c` release pins;
  `6da5842` archive ramps; `a3a33d6` ramps review follow-ups; `19f9511` ramps
  docs; `b108fa5` progressive blur band masks / scroll reveal / opaque base;
  `aa25b24` + `024cf6e` archive search field; `bb2fa55` SearchField;
  `e3913f4` archive screenshots; `704591f` refresh README screenshots;
  `3abc330` screenshots openspec), **68 files +2197/−284**.
- **SearchField (new public consumer, additive):** `src/sg/kit/consumer.tsx`
  +160/−1 adds `SearchField` + `SearchFieldLabels` / `SearchFieldProps`;
  `src/sg/index.ts` adds `SearchField` to the consumer re-export and its two
  types to the type re-export; it is the kit `Input` with a leading search
  mark, `role="search"` (opt-out `textbox`), `accessibilityLabel ?? placeholder
  ?? "Search"`, controlled/uncontrolled, conditional clear `IconButton`
  (`x`, "Clear search") while clearable+enabled+non-empty with focus restore,
  Escape clears a focused non-empty query via `forFocus` + `overFocused`
  `keymap` binding (nothing bound when empty/disabled/not clearable) and
  re-focuses after blur from one owned `setTimeout(0)`, `Spinner` ("Searching")
  + `accessibilityState.busy` while `loading`, `onSubmit`
  (`submitBehavior="submit"`, `returnKeyType="search"`), sm/md,
  `disabled`/`autoFocus`/`onFocus`/`onBlur`/`labels`/`testID`/`style`.
- **Progressive-blur ramp rework:** `src/sg/progressive-blur.tsx` +184/−27: `buildRows`
  emits MagicUI four-stop plateau band masks (last layer clipped to
  `transparent (N-1)/N%, black 100%`); new pure exports `rampMounted` (1 pt
  slack; `always` with content), `rampProgress` (clamped 0.001-rounded 0..1
  reveal progress), `rampBaseStyle` (`token("background")` + flat
  `linear-gradient(token, token)` per host surface token); `ProgressiveBlur`
  gains optional `reveal?: () => number` + `dir?` (translate slide via
  `motion(MOTION.base, MOTION.ease, "transform, opacity")`, root opacity stays
  1; progress exposed as `accessibilityValue.text`). Host adaptation in
  `shell-core.tsx` (`SidebarBlurBase`, `SidebarBlurRamps`, `useSidebarBlur`
  `mounted`/`progress`), `layout.tsx`, `native-shell.tsx`, `unified-shell.tsx`,
  `preview/panel.tsx`; opaque underlay only on token-fill + in-app blur paths
  (skipped on floating canvas, Mica, native material and blur-less fallback);
  fixes the Owner-reported dark-mode ramp white haze. Tests updated
  (`progressive-blur.test.ts`, `sidebar-blur.test.tsx`,
  `shell-parity.test.tsx`, `preview/panel.test.tsx`, `index.test.ts`,
  `src/sg/kit/search-field.test.tsx` + fixture).
- **Counts:** 715 tests / 77 files (from 701 / 76) · 139 Preview entries / 279
  components / 38 modules (from 138 / 278 / 38) · state matrix 60/98/158 ·
  contract gate **640** self-checks (rule (v) SearchField 586 → 598; rule (w)
  ramps 598 → 640) · ai-parity **114** unchanged · contrast gate 85 unchanged ·
  `theme/` and `scripts/lint-solid-glass.mjs` diffs **empty**; archived
  upstream OpenSpec `2026-12-28-feat-sg-search-field` +
  `2026-12-28-fix-sg-progressive-blur-ramps`.
- **Keel impact:** no new call site; no product source change; no style
  override; existing `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur`
  call sites receive the reworked ramp from pinned source (band masks, reveal,
  opaque base on token-fill+blur paths). Keel's own nsh pin untouched
  (`web/nsh.json`/`web/kit/nsh.json` require `nsh-extra ^0.11.0`; both
  `nsh.lock` files resolve `0.11.0`; CI/release setup-nsh `v0.11.0`); sg's dev
  tree still requires nsh 0.11.1+ (a dev-tree requirement only). theme sha
  unchanged.

### What `sg-v2.9.11` is (1 tag on `sg-v2.9.10`: nsh 0.11.1 runtime pin bump — docs/CI/chips-only patch; release notes + source diff vs `sg-v2.9.10`)

- **Pin facts:** annotated tag object `8a8f6d24f1a772343cca24c53024f4b4e5fd3397`
  (`git cat-file -t` = `tag`) → commit
  `62da121302ab63661b7cd01aef955b597e539438`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798327191 +0800` (= 2026-12-26T23:19:51Z);
  tag message `sg-v2.9.11 — nsh 0.11.1 runtime pin bump (docs/CI/chips-only)`;
  GitHub release `sg-v2.9.11 — nsh 0.11.1 runtime pin bump
  (docs/CI/chips-only)` published `2026-12-26T23:21:42Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 22837961 B sha256
  `9e07ffccd93340e19e66c982581de38866a0f584bc2d9c0ebe09e5cf5370d637`,
  `nsh-solid-glass-web.zip` 20108693 B sha256
  `9db2b03b7bb7b89ec66a11375be3a9048842381d5a29ab9cede992299c266369`,
  `SHA256SUMS.txt` 188 B sha256
  `b495ccfdcbc8a5cd9bd9c527f167e19dd9e6ed7a20c8fc8ae03c01c87d975750`).
  Upstream delta `sg-v2.9.10..sg-v2.9.11`: 5 commits (`6e90e2d` docs(openspec)
  nsh 0.11.1 runtime pin — re-test and move the pin; `6a2c4fa` chore(sg) move
  the runtime pin to nsh 0.11.1 (`9b9260c`); `9b22087` docs(sg) PR #170
  review; `ef8b1bb` archive nsh-0111-runtime-pin; `62da121` release pins), **51
  files +295/−133**. **No production code, no public API, no theme/motion, no
  test-count change:** the sg tree's runtime pin moves from nsh 0.11.0
  (`02c8f4f`) to **nsh 0.11.1** (`9b9260c`): `.github/workflows/ci.yml`
  `version: "0.11.1"`, `scripts/check-nsh-release.mjs` default
  `0.11.1`/`9b9260c`, README×12, AGENTS, INTEGRATION, runtime chips in
  `src/shell/{AppShell,NativeShellDemo,UnifiedShellDemo}.tsx` +
  `src/preview/specimens/shell.tsx`, `src/pages/platform-facts.ts` comment,
  current-runtime locales, `scripts/check-i18n.mjs` allowlist + `App.test.tsx`,
  research notes, `nsh.json` version lockstep 2.9.10→2.9.11, and the archived
  upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin/`. Public surface:
  `src/sg/version.ts` `SG_VERSION` `"2.9.10"` → `"2.9.11"` (only
  runtime-visible export change); `src/sg/index.ts` diff **empty**; no new
  export; all other `src/sg/**` changes are comments (nsh 0.11.0 → 0.11.1
  wording). Counts **701 tests / 76 files** unchanged · 138 Preview entries /
  278 components / 38 modules · contract gate 586 unchanged · ai-parity 114
  unchanged · contrast gate 85 unchanged; `theme/` and
  `scripts/lint-solid-glass.mjs` diffs **empty**.
- **Keel impact:** no call-site change; no product source change; no style
  override; `sheetWindowInset` still exported; Keel's own nsh pin untouched
  (`web/nsh.json`/`web/kit/nsh.json` require `nsh-extra ^0.11.0`; both
  `nsh.lock` files resolve `0.11.0`; CI/release setup-nsh `v0.11.0`; local
  `nsh 0.11.0 (02c8f4f)`).
  sg's own dev tree now requires nsh 0.11.1+ (its CI/README) — a dev-tree
  requirement only. theme sha unchanged.

### What `sg-v2.9.10` is (1 tag on `sg-v2.9.9`: BubbleReactions in-flow pill row + Sheet on the native Dialog layer — two Owner-reported fixes #167/#657, release patch; release notes + source diff vs `sg-v2.9.9`)

- **Pin facts:** annotated tag object `5964a9591eaf34c2267a876ee2744d19612ea3e3`
  (`git cat-file -t` = `tag`) → commit
  `f489391570e60dddf3bf775f000f484b3807b7fb`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798313785 +0800` (= 2026-12-26T19:36:25Z);
  tag message `sg-v2.9.10 — BubbleReactions in-flow pill row + Sheet on the
  native Dialog layer (two Owner-reported fixes)`; GitHub release
  `sg-v2.9.10 — BubbleReactions in-flow pill row + Sheet on the native Dialog
  layer` published `2026-12-26T19:37:00Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 20230578 sha256 `ef7098df…`,
  `nsh-solid-glass-web.zip` 19935686 sha256 `208d4778…`, `SHA256SUMS.txt`
  188 sha256 `318894af…`; SHA256SUMS.txt lists both zip digests). Upstream
  delta `sg-v2.9.9..sg-v2.9.10`: 8 commits (`8e3f11a` docs openspec
  `fix-sg-sheet-native-dialog`; `8fafb44` Sheet on the native Dialog layer;
  `05421d7` Sheet side panels clear the title-bar band, web/terminal band;
  `d658bc4` docs openspec `fix-sg-bubble-reactions`; `4bf631b` BubbleReactions
  in-flow pill row; `23b59b1` review follow-ups; `229b1f8` reconcile PR
  #168/#169 rule (u), counts; `f489391` release pins), **39 files
  +1519/−181**. Public surface: `src/sg/version.ts` `SG_VERSION` `"2.9.9"` →
  `"2.9.10"`; `src/sg/window.ts` +29 adds the new named export
  `sheetWindowInset` (re-exported through the existing `export * from
  "./window"` in `src/sg/index.ts`; `index.ts` diff is empty because the
  barrel module was already exported, one new named export);
  `src/sg/kit/overlays.tsx` Sheet now renders on `nsh/base` Dialog
  (`BaseDialog`) — the native modal layer — owning the popover pane and
  passing a full-window `pointerEvents: "box-none"` layer, with the desktop
  title-bar band inset (`max(44, titleBar().height)` + safe top) for every
  top-edge panel (fullscreen/top/left/right; bottom none); `SheetProps` is
  unchanged (Drawer inherits); `src/sg/kit/ai.tsx` BubbleReactions becomes an
  in-flow flat glass pill row (no absolute overlay; 13 pt labels, min 28 pt,
  px 8 / py 4; active selected pane inside 2 pt inset; pills wrap) and
  BubbleContent alignment defaults from Bubble (`BubbleAlignContext`). Tests:
  new `src/sg/kit/sheet-native.test.tsx` (11 tests, Windows/macOS 44 pt band,
  top/left/right/bottom, web/terminal band 0, iOS/Android safe top,
  uncontrolled defaultOpen) + `sheet-native.fixture.tsx`, `window.test.ts`
  +1 (`sheetWindowInset`), `overlay-a11y.test.tsx` Sheet section,
  `ai.test.tsx`, `ai.fixture.tsx`, preview panel tests; `check-kit-contracts.mjs`
  rule (t) Sheet 42 probes + 28 self-test negatives → 567, rule (u)
  BubbleReactions → **586** self-checks; `check-ai-parity.mjs` updated
  (ai-parity **114**); locales preview-catalog en/zh; docs INTEGRATION/AGENTS/
  README×12; archived upstream OpenSpec `2026-12-27-fix-sg-sheet-native-dialog`
  and `2026-12-27-fix-sg-bubble-reactions`; `theme/` and
  `scripts/lint-solid-glass.mjs` diffs **empty**. Counts **701 tests / 76
  files** · 138 Preview entries / 278 components / 38 modules · contract gate
  586 self-checks · ai-parity 114 · nsh runtime 0.11.0 (`02c8f4f`) unchanged.
- **Keel impact:** `<Sheet>` call sites (sandbox-grants ×2, sandbox-tree,
  board/sync, board/automation ×3, work-navigation ×2, kit harness-overlay)
  need **no change** (`SheetProps` unchanged, API-compatible); no
  `sheetWindowInset` call site in `web/src` (new export exists on the barrel
  for future use; the smoke test asserts it); no `BubbleReactions` call site
  in `web/src` (`BubbleContent` call site in `screens/messages.tsx` passes
  explicit `align="end"` so unchanged). No production source change, no style
  override; theme sha unchanged; nsh 0.11.0 unchanged.
- **#657 evidence:** the fix is verified upstream via the headless
  `sheet-native.test.tsx` (Windows/macOS 44 pt band assertions) plus Keel's
  `openspec/changes/keel-ui-conversation/evidence/issue-657/` (macOS native
  attempt + web dev host before/after shots labelled no-band-on-web). Real
  Windows native acceptance remains an Owner residual.

### What `sg-v2.9.9` is (1 tag on `sg-v2.9.8`: NativeShell Windows-strip and phone-bottom-bar intent tests — test/docs-only patch; release notes + source diff vs `sg-v2.9.8`)

- **Pin facts:** annotated tag object `5fd1eec967db5c4d21448ffd732f4467255fd3ed`
  (`git cat-file -t` = `tag`) → commit
  `b12d4e023e272465c45be8b6498aafb63ab1094b`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798296185 +0800` (= 2026-12-26T14:43:05Z);
  tag message `sg-v2.9.9 — NativeShell Windows-strip and phone-bottom-bar
  intent tests (test/docs-only)`; GitHub release `sg-v2.9.9 — NativeShell
  Windows-strip and phone-bottom-bar intent tests (test/docs-only)` published
  `2026-12-26T15:19:26Z` with 3 assets (`nsh-solid-glass-macos-arm64.zip`
  20229788 B sha256 `4472245d…`, `nsh-solid-glass-web.zip` 19934097 B sha256
  `a60ab332…`, `SHA256SUMS.txt` 188 B sha256 `4db2d8b7…`; SHA256SUMS.txt
  lists both zip digests). Upstream delta `sg-v2.9.8..sg-v2.9.9`: 4 commits
  (`a6c1af0` docs/openspec `2026-12-26-test-sg-intent-paths`; `63a92ea` test
  intent paths; `b466561` test appearance toggle first Tab stop; `b12d4e0`
  release pins), **21 files +247/−79**. **No production code, no public API,
  no new barrel export:** `src/sg/index.ts` diff empty; `src/sg/version.ts`
  `SG_VERSION` `"2.9.8"` → `"2.9.9"` (only runtime-visible export change);
  `nsh.json` version lockstep 2.9.8→2.9.9; `scripts/lint-solid-glass.mjs` diff
  **empty**; `theme/` diff **empty**. Test/docs-only: `src/sg/intent.test.tsx`
  +109/−4 adds 3 live headless `onItemIntent` tests (NativeShell Windows nav
  strip hover + Tab focus + press with the appearance toggle as first Tab
  stop; phone bottom bar hover + Tab focus + press with `forceMobile` on a
  desktop engine; phone-idiom press-only navigation); `src/sg/intent.fixture.tsx`
  +15/−2 adds an `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch;
  README ×12, `AGENTS.md`, `INTEGRATION.md`; archived OpenSpec
  `2026-12-26-test-sg-intent-paths`. Counts **688 tests / 75 files** (was
  685/75) · 138 Preview entries / 278 components / 38 modules · contract gate
  539 self-checks unchanged · contrast gate 85 self-tests unchanged · nsh
  runtime 0.11.0 (`02c8f4f`) unchanged. This release does **not** contain the
  #167 Sheet/drawer fix — upstream is working on it; a fix release will
  follow.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.9` does
  not touch production code; Keel has no `onItemIntent` call site in production
  (`git grep -n 'onItemIntent={' -- web/src` → 0 hits; only the smoke-test note
  names it); no breaking change; theme sha unchanged; nsh 0.11.0 unchanged;
  `git diff sg-v2.9.8..sg-v2.9.9 -- theme scripts/lint-solid-glass.mjs` empty.
  No Keel call-site change.

### What `sg-v2.9.8` is (1 tag on `sg-v2.9.7`: lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner — additive minor; release notes + source diff vs `sg-v2.9.7`)

- **Pin facts:** annotated tag object `aef0aa87bce65882852e398ad85516243da0a82f`
  (`git cat-file -t` = `tag`) → commit
  `05583e6fe746e7c8d4e05b1b526366a4adfcae6b`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798288450 +0800` (= 2026-12-26T12:34:10Z);
  tag message `sg-v2.9.8 — lazy page/specimen loading, preload-on-intent and
  Solid Glass boot spinner`; GitHub release `sg-v2.9.8 — lazy page/specimen
  loading, preload-on-intent and Solid Glass boot spinner` published
  `2026-12-26T12:36:20Z` with 3 assets (`nsh-solid-glass-macos-arm64.zip`
  20229784 sha256 `5fb79677…`, `nsh-solid-glass-web.zip` 19934108 sha256
  `492d892f…`, `SHA256SUMS.txt` 188 sha256 `855c896e…`). Upstream delta
  `sg-v2.9.7..sg-v2.9.8`: 5 commits (`8e7d994` docs openspec; `11af3b1` feat
  lazy pages/specimens, preload-on-intent, Solid Glass boot spinner, shell
  `onItemIntent`; `43d516e` follow-up; `75fcc01` P3 follow-ups; `05583e6`
  release), **52 files +3275/−279**; public surface additive with **no new
  barrel export** (`src/sg/index.ts` diff empty), `src/sg/version.ts`
  `SG_VERSION` "2.9.7"→"2.9.8" (only runtime-visible export change); new
  optional props `onItemIntent?: (id: string) => void` on `AppShell`
  (`layout.tsx` +7), `NativeShell` (+11), `UnifiedShell` (+6) — rail/sidebar
  rows, NativeShell Windows strip and phone tabs fired on `onMouseEnter`/
  `onFocusIn`; `Btn` (`ui.tsx` +10) forwards optional `onMouseEnter`/`onFocusIn`
  and adds `testID`; `PreviewPanel` (`preview/panel.tsx` +20/−1)
  `onEntryIntent?: (entryId: string) => void` (rail row hover/focus, narrow
  component picker open, selection change). Demo/preview: `src/pages/registry.tsx`
  (+283; old `registry.ts` −135) over `src/lazy.tsx` (+276:
  `createLazyResource`, `lazyView`, `lazyComponent`, `LazyLoading`); all 22
  pages via literal `() => import(...)`; 17 preview specimen groups lazy in
  `src/preview/registry.tsx` (+158/−40), `specimens/shared` static; loading
  pane/error face + Retry; preload on intent / `nav.go` / idle warm-up;
  `ComponentsPreviewPanel.tsx` (+2/−2); `src/shell/{AppShell,NativeShellDemo,UnifiedShellDemo}.tsx`
  small passes; locales `common.{en,zh-CN}.yml` +3 each,
  `preview.{en,zh-CN}.yml` +1 each. Web package: main wasm 12.23 MB → 4.76 MB
  (12,230,872 → 4,764,337 B); app JS 1.70 MB → 0.75 MB / 60 chunks (1,740,943
  → 747,205 B); published site boots with Solid Glass spinner
  (`scripts/web-boot.mjs` +520, `scripts/publish-pages.sh` +8, `sg-boot.css`
  from theme tokens, dark-only per appearance); browser-host packaging guard;
  new `scripts/check-lazy-loading.mjs` (+961), `.github/workflows/ci.yml` +6;
  `scripts/check-kit-contracts.mjs` +49/−5 (appends 6 `onEntryIntent` probes
  + 6 self-test cases to existing rule (s); the case total becomes 45
  negatives + 2 positives; 533 → 539 self-checks); the separate upstream
  lazy-loading gate `scripts/check-lazy-loading.mjs` adds 49 self-tests
  outside the 539;
  `scripts/lint-solid-glass.mjs` diff **empty**; `theme/` diff **empty**;
  README ×12, `AGENTS.md`, `INTEGRATION.md`; upstream OpenSpec archived
  `2026-12-26-feat-sg-lazy-page-loading`; counts **685 tests / 75 files · 138
  Preview entries / 278 components / 38 modules · contract gate 539
  self-checks · contrast gate 85 self-tests · nsh runtime 0.11.0 (`02c8f4f`)
  unchanged**.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.8` adds
  optional props and demo/web-package changes, no retained/migration
  counterpart change; no breaking change; no public API prop removal. Keel has
  no `PreviewPanel` call site and passes `onItemIntent`/`onEntryIntent` nowhere
  (`git grep -n 'onItemIntent={' -- web/src` → 0 hits; only the smoke-test note
  names them); Keel consumes `src/sg/**` only via the
  barrel `export *`, and `src/sg/index.ts` diff is empty so there is no new
  barrel export (smoke records the additive-minor note; `SG_VERSION` updates to
  `2.9.8`). Theme sha unchanged; nsh 0.11.0 unchanged; `git diff
  sg-v2.9.7..sg-v2.9.8 -- theme scripts/lint-solid-glass.mjs` empty. No Keel
  call-site change; Keel's own screens are not lazy-loaded by this bump.

### What `sg-v2.9.7` is (1 tag on `sg-v2.9.6`: public PreviewPanel over host-owned private catalog — additive minor; release notes + source diff vs `sg-v2.9.6`)

- **Pin facts:** annotated tag object `ffff65da87fa9f3fcb23d70a9b96ab6ea5969754`
  (`git cat-file -t` = `tag`) → commit
  `94b693a398e14bac0a4629041308f394147c25f4`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798278201 +0800` (= 2026-12-26T09:43:21Z);
  tag message `sg-v2.9.7 — public PreviewPanel over host-owned private
  catalog`; GitHub release `sg-v2.9.7 — public PreviewPanel over host-owned
  private catalog` published `2026-12-26T09:47:06Z` with 3 assets
  (`nsh-solid-glass-macos-arm64.zip` 20212072 sha256 `5ed149dc…`,
  `nsh-solid-glass-web.zip` 18817177 sha256 `cc73afe5…`, `SHA256SUMS.txt`
  188 sha256 `3fb2f953…`). Upstream delta `sg-v2.9.6..sg-v2.9.7`: 5 commits
  (`02bc8cc` docs openspec; `35fecf7` feat public PreviewPanel; `fcbe6fb`
  review fixes; `9058a70` follow-up; `94b693a` release), **47 files 15 A +
  32 M (+4039/−727)**; `src/sg/preview/` new 38th public module (`catalog.ts`
  331, `panel.tsx` 704, `index.ts` 35, tests `catalog.test.ts` 232 +
  `panel.test.tsx` 260, 6 fixture files); `src/sg/index.ts` +36 explicit
  exports (15 values: `DEFAULT_PREVIEW_PANEL_LABELS`,
  `PREVIEW_OTHER_CATEGORY`, `PREVIEW_STATES`, `PreviewPanel`,
  `previewExplanationFor`, `previewFilterEntries`, `previewGroupEntries`,
  `previewIsStateSupported`, `previewParseSelection`,
  `previewResolveEntry`, `previewResolveState`, `previewResolveVariant`,
  `previewStateOptions`, `previewSupportFor`, `resolvePreviewPanelLabels`;
  11 types: `PreviewCatalogCategory`, `PreviewCatalogEntry`,
  `PreviewCatalogGroup`, `PreviewCatalogVariant`, `PreviewPanelLabels`,
  `PreviewPanelProps`, `PreviewRenderer`, `PreviewRendererProps`,
  `PreviewSelection`, `PreviewStateId`, `PreviewStateOption`);
  `src/sg/version.ts` `SG_VERSION` "2.9.6"→"2.9.7"; `nsh.json` version
  2.9.6→2.9.7; demo `src/preview/*` adapts to the public panel; locales
  `preview-catalog.{en,zh-CN}.yml` +66 each and `preview.{en,zh-CN}.yml` +1;
  `scripts/check-kit-contracts.mjs` +912/−4 (new rule (s) public preview
  boundary 59 probes + 41 self-test cases → 533 self-checks);
  `scripts/check-contrast.mjs` 85 self-tests unchanged; `scripts/check-kit-coverage.mjs`
  +4; `scripts/lint-solid-glass.mjs` diff empty; theme diff empty; README ×12,
  `AGENTS.md`, `INTEGRATION.md`; upstream OpenSpec archived
  `2026-12-26-feat-sg-preview-panel-public`; counts **669 tests / 72 files ·
  138 Preview entries / 278 components / 38 modules · contract gate 533
  self-checks · contrast gate 85 self-tests · nsh runtime 0.11.0 (`02c8f4f`)
  unchanged**.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.7` adds
  the new public module `src/sg/preview/` and explicit barrel exports, but no
  retained/migration counterpart change; no breaking change; no public API
  prop removal. Keel has no `PreviewPanel` call site; its `export *` barrel
  mirrors upstream so the new exports are reachable (smoke assertions added).
  Theme sha unchanged; nsh 0.11.0 unchanged; `git diff sg-v2.9.6..sg-v2.9.7 --
  theme scripts/lint-solid-glass.mjs` empty. No Keel call-site change.

### What `sg-v2.9.6` is (1 tag on `sg-v2.9.5`: consumer lint edges — lint/docs-only; release notes + source diff vs `sg-v2.9.5`)

- **Pin facts:** annotated tag object `d5a15211bf53770213d3db1657e0e077fccca416`
  (`git cat-file -t` = `tag`) → commit
  `b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798242281 +0800` (= 2026-12-26T07:44:41+08:00
  / 2026-12-25T23:44:41Z); tag message `sg-v2.9.6 — consumer lint edges
  (lint/docs-only)`; GitHub release `sg-v2.9.6 — consumer lint edges` published
  `2026-12-25T23:45:29Z` with 3 assets (`nsh-solid-glass-macos-arm64.zip`
  20203923 sha256 `f5fbbd73…`, `nsh-solid-glass-web.zip` 18514304 sha256
  `6e9f253a…`, `SHA256SUMS.txt` 188 sha256 `0eca7370…`). Upstream delta
  `sg-v2.9.5..sg-v2.9.6`: 4 commits, 20 files (+393/−67); `src/sg` diff only
  `src/sg/version.ts` (+2/−2, `SG_VERSION` `"2.9.5"` → `"2.9.6"`);
  `scripts/lint-solid-glass.mjs` +200/−14 (consumer lint `standard-select`
  hardened: type-only imports/re-exports skipped; namespace imports/uses
  flagged; named/aliased/multiline + wildcard re-exports flagged; ignore
  comment still opts out the file; manual-review boundary documented;
  self-tests 7 → 28 checks); `nsh.json` version `2.9.5` → `2.9.6`; theme diff
  empty; tests stay 644 in 70 files; contract gate 492 self-checks; contrast
  gate 85; runtime nsh 0.11.0 unchanged; docs `AGENTS.md`, `INTEGRATION.md`,
  README ×12, upstream OpenSpec archived `2026-12-26-fix-sg-consumer-lint-edges`.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.6` ships
  no new barrel export (`src/sg/index.ts`/`controls.tsx`/`views` untouched),
  no public API prop, theme, motion or runtime change. Hardened consumer lint
  re-run clean on the Keel tree (`--self-test` 28 checks; `--root
  web/src/ui/kit` 78 consumer files; `--root web` 443 consumer files); the
  existing whole-file ignore comments (`kit/components/combobox.tsx`,
  `open-intelligent/ui/menus.tsx`) still opt those files out (`select.tsx`
  removed its opt-out when it migrated); `bots-teams.tui.test.tsx` needs no
  change.

### What `sg-v2.9.5` is (2 tags on `sg-v2.9.3`: Segmented radio semantics + recorded sg-v1.7.0 P3 test gaps closed; release notes + source diff vs `sg-v2.9.3`)

- **Pin facts:** annotated tag object `47d201a36183d0ac37b178142b083fb4fb42fef4`
  (`git cat-file -t` = `tag`) → commit
  `0fcff310c90db93b8420e6db174c2292f6986ba4`; tagger
  `2026-12-26T05:08:09+08:00`; GitHub release `sg-v2.9.5 — recorded sg-v1.7.0
  P3 test gaps closed (test/contract/docs-only)` published
  `2026-12-25T21:09:10Z` with 3 assets (`nsh-solid-glass-web.zip` 18514320
  sha256 `6687c4c0…`, `nsh-solid-glass-macos-arm64.zip` 20203980 sha256
  `2681612a…`, `SHA256SUMS.txt` 188 sha256 `a5a01fea…`). Upstream delta
  `sg-v2.9.3..sg-v2.9.5`: 10 commits, 36 files (+704/−91); contract gate 492
  self-checks; contrast gate 85 self-tests; catalog 277 components / 37 modules
  / 137 Preview entries; **644 tests in 70 files**. Upstream `src/sg/version.ts`
  `SG_VERSION = "2.9.5"`; `nsh.json` version `2.9.3` → `2.9.5`.
- **Per-tag additions (no public API prop/theme/motion/runtime change):**
  - `sg-v2.9.4` (annotated tag `952ca89e…` → commit `21eb27ec…`, published
    2026-12-25T19:06:47Z): Segmented radio semantics (issue #33) — `Segmented`
    renders `nsh/base` `RadioGroup` + `Radio` instead of `Tabs`: root
    `role="radiogroup"` named by `accessibilityLabel`, each segment
    `role="radio"` named by its label with `checked` for `value === id` and
    `disabled` forwarded; keyboard Tab/Left/Right/Space only (no Home/End
    roving); disabled refuses presses, `onChange` only `event.checked`; look
    and `SegmentedProps` unchanged, per-segment clear-glass `selected()` pane
    replaces the Tabs spring indicator; TUI draws the base `[●]`/`[ ]` radio
    marker; contract gate rule (q) 474 → 490 self-checks.
  - `sg-v2.9.5` (tag `47d201a3…` → `0fcff310…`, published 2026-12-25T21:09:10Z):
    recorded sg-v1.7.0 P3 test gaps closed (test/contract/docs-only) —
    `overlays.test.tsx` Dialog centering, `effects.test.tsx` BlurText stable
    layout, SpotlightCard trace (`src/sg/kit/effects.tsx` inner light layer
    derived `testID` = `` `${testID}-light` ``, undefined without one; additive, no
    look/motion/behaviour change), Combobox chevron contract rule (r) 490 → 492
    self-checks.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.5` ships
  no retained/migration counterpart change and **no new barrel export**
  (`src/sg/index.ts`/`controls.tsx`/`views` unchanged; `SegmentedProps`
  unchanged). Theme sha unchanged; nsh 0.11.0 (`02c8f4f`) unchanged;
  `git diff sg-v2.9.3..sg-v2.9.5 -- theme scripts/lint-solid-glass.mjs` empty.
  Keel consumes sg `Segmented` as-is at 9 `<Segmented>` JSX call sites in 8
  product files under `web/src/screens/` (**12 production mounts**: 3 sites
  mount twice — `IdentitySegmented` in `identity.tsx:68,177`, `InspectorTabs`
  in `run.tsx:1128,1660`, `CredentialField` in `settings.tsx:2865,4572` — and
  the other 6 sites mount once; plus the non-product kit harness
  `alignment.harness.tsx`, a 10th file overall);
  `web/src/open-intelligent/**` uses its own local `SegmentedControl`
  (`NativeToggleGroup`), not sg `Segmented`. The role change
  (`tablist`/`tab`/`selected` → `radiogroup`/`radio`/`checked`) required only
  faithful test-assertion updates in `bots-teams.tui.test.tsx` (no product
  call-site migration, no style override).

### What `sg-v2.9.3` is (patch stack on `sg-v2.9.1`: field/OTP cell contrast gate + Submenu keyboard verification; release notes + source diff vs `sg-v2.9.1`)

- **Pin facts:** annotated tag object `25e6ec98ae158b4609d73f18ac8e349a04862356`
  (`git cat-file -t` = `tag`) → commit
  `4ae05404d77a562dd6b88c27178e3ac7173146a9`; tagger 2026-12-26T00:55:16+08:00;
  GitHub release `sg-v2.9.3 — Submenu keyboard verification` published
  `2026-12-25T16:56:17Z` with 3 assets (`nsh-solid-glass-web.zip` 18513696
  sha256 `66575cdb…`, `nsh-solid-glass-macos-arm64.zip` 20203414 sha256
  `7e1638b7…`, `SHA256SUMS.txt` 188 sha256 `7cd210d7…`). Upstream delta
  `sg-v2.9.1..sg-v2.9.3`: 9 commits, 24 files (+403/−75), 6 `A` + 18 `M`;
  catalog 277 components / 37 modules / 137 Preview entries; **644 tests in 70
  files**; contract gate 474 self-checks; contrast gate 85 self-tests.
  Upstream `src/sg/version.ts` `SG_VERSION = "2.9.3"`.
- **Per-tag additions (no public API change):**
  - `sg-v2.9.2` (annotated tag `e9818f4f…` → commit `53ce9a73…`, published
    2026-12-25T13:41:57Z): field/OTP cell contrast gate — `scripts/check-contrast.mjs`
    `measure()` adds `field foreground` (4.5:1), `field muted` (4.5:1), `field
    focus edge` (3:1) over the composited `field` pane and `cell foreground`
    (4.5:1) over the composited `card` (OTP cell); `FIXTURE_THEME` gains `field`;
    self-test 80 → 85; gate/test/docs-only; version metadata 2.9.1 → 2.9.2.
  - `sg-v2.9.3` (tag `25e6ec98…` → `4ae05404…`, published 2026-12-25T16:56:17Z):
    Submenu keyboard verification test/docs-only — new live test in
    `src/sg/kit/overlay-a11y.test.tsx` (+85; file runs 17 tests) pins that the
    `sg-v2.3.0`-recorded limitation "Submenu arrow roving does not reach
    headless default-list rows" no longer reproduces on nsh 0.11.0; README ×12
    pin lines/tests count 644 in 70 files; `src/sg` source change is only
    `src/sg/kit/overlay-a11y.test.tsx` (new Submenu keyboard test) plus
    `src/sg/version.ts` `SG_VERSION` 2.9.2→2.9.3; no public API/theme/motion/
    runtime change; `nsh.json` version metadata 2.9.3.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.3` ships
  no retained/migration counterpart change and **no new barrel export**.
  Theme sha unchanged (`75ee5453…`); nsh 0.11.0 (`02c8f4f`) unchanged;
  `git diff sg-v2.9.1..sg-v2.9.3 -- theme scripts/lint-solid-glass.mjs` empty.
  Keel has no call site referencing the contrast script or the upstream test —
  no product migration in the bump.

### What `sg-v2.9.1` is (7-tag bundle from `sg-v2.4.2`: preview state honesty round 2, ShortcutInput wrapper, ModelSelector slots, AIChatCommandView, MessageScroller virtual List, DecisionCard protocol, ConfirmDialog initial focus; release notes + source diff vs `sg-v2.4.2`)

- **Pin facts:** annotated tag object `d5b0e4d8290a2b9f1551db2ac864ede1b5cf2e2f`
  (`git cat-file -t` = `tag`) → commit
  `0f81a895f291e80035dde23b0dcf1e4405307335`; tagger 2026-12-25T16:24:02+08:00;
  GitHub release `Solid Glass v2.9.1 — ConfirmDialog initial focus on Cancel`
  published `2026-12-25T08:25:18Z` with 3 assets (`nsh-solid-glass-web.zip`
  18510727 sha256 `333cb671…`, `nsh-solid-glass-macos-arm64.zip` 20202532
  sha256 `815692ff…`, `SHA256SUMS.txt` 188 sha256 `637cac4e…`). Upstream
  delta `sg-v2.4.2..sg-v2.9.1`: 28 commits, 72 files (+9178/−260), 35 `A` + 37
  `M`; catalog **277 public components in 37 modules · 137 interactive Preview
  entries · 643 tests in 70 files**; contract gate 474 self-checks (282 → 474;
  rules (l)–(p)). Upstream `src/sg/version.ts` `SG_VERSION = "2.9.1"`.
- **Per-tag additions (all additive):**
  - `sg-v2.4.3` (tag `cce50c81…` → `b0940356…`, published 2026-12-24T13:00:04Z):
    preview state honesty round 2; no public `src/sg/**` API change; 591
    tests / 64 files; 282 self-checks.
  - `sg-v2.5.0` (tag `2b4c26ab…` → `f8604d4f…`, published 2026-12-24T14:28:53Z):
    `GlassShortcutInput` wrapper (+ `ShortcutInput` alias in `kit/base.tsx`)
    over `nsh/base` `ShortcutInput`; 600 tests / 65 files; 297 self-checks.
  - `sg-v2.6.0` (tag `b7a7210b…` → `c6f41bc6…`, published 2026-12-24T16:44:54Z):
    `ModelSelector` slots (`header`/`empty`/`note`/`footer`), `renderOption`,
    controlled open (`open`/`onOpenChange`); 607 tests / 66 files; 316
    self-checks.
  - `sg-v2.7.0` (tag `a41542be…` → `675c69fe…`, published 2026-12-24T19:06:46Z):
    `AIChatCommandView` (second view on the AIChat controller) +
    `aiChatCommandSlice`; 616 tests / 68 files; 377 self-checks.
  - `sg-v2.8.0` (tag `d4ebe620…` → `2eb17025…`, published 2026-12-24T21:16:36Z):
    `MessageScroller` virtualized `List` body (`items`/`renderItem`/
    `keyExtractor`/`estimatedItemSize`/`contentStyle`/`header`/`footer`/
    `empty`/`onViewableItemsChange`/`onLoadMore*`); 622 tests / 69 files; 424
    self-checks.
  - `sg-v2.9.0` (tag `8bfa7733…` → `f34f2612…`, published 2026-12-25T05:58:16Z):
    `DecisionCard` protocol — new 37th public module `src/sg/kit/decision.tsx`;
    643 tests / 70 files; 137 Preview / 277 components / 37 modules; 459
    self-checks.
  - `sg-v2.9.1` (tag `d5b0e4d8…` → `0f81a895…`, published 2026-12-25T08:25:18Z):
    `ConfirmDialog`/`AlertDialog` open with keyboard focus on the footer
    Cancel + `OverlayButton` optional `ref`; 643 tests / 70 files; 474
    self-checks.
- **No retained-item coverage claim changed in the bump:** `sg-v2.9.1` ships
  no retained/migration counterpart change. Theme sha unchanged (`75ee5453…`);
  nsh 0.11.0 (`02c8f4f`) unchanged; barrel additive only (new `DecisionCard`
  + types; `GlassShortcutInput`; `AIChatCommandView`/`aiChatCommandSlice` +
  types; `MessageScrollerScrollFacts`/`ModelSelectorSlots`/
  `ModelSelectorOptionState`); no breaking public API (only `SG_VERSION` value).
  Keel has no call site for the new symbols — no product migration in the bump.

### What `sg-v2.4.2` is (additive patch on `sg-v2.4.1`: IME composition gating for composers; release notes + source diff vs `sg-v2.4.1`)

- **Pin facts:** annotated tag object `51996799218d59f204d7c6aa2a4de21b91c6a5c2`
  (`git cat-file -t` = `tag`) → commit
  `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`; tagger date
  2026-12-24T16:30:55+08:00; GitHub release `Solid Glass v2.4.2 — IME
  composition gating for composers` published `2026-12-24T08:36:12Z` with 3
  assets (`nsh-solid-glass-web.zip` 18377224 sha256 `278778b1…`,
  `nsh-solid-glass-macos-arm64.zip` 20418207 sha256 `51f5d511…`,
  `SHA256SUMS.txt` 188 sha256 `d4a98327…`); upstream `main` is at the same
  commit (0 post-tag commits at verification). Upstream delta
  `sg-v2.4.1..sg-v2.4.2`: 7 commits, 33 files (+795/−96), 1 `D` row
  (9 `A` + 22 `M` + 1 `R100` + 1 `D`); catalog **273 public components in 36
  modules · 134 interactive Preview entries · 589 tests in 64 files**;
  contract gate 282 self-checks (262 → 282; 20 IME composition cases, rule
  (k)).
- **IME/CJK composition gating (PR #151, upstream OpenSpec
  `fix-sg-composer-ime-composition` archived 2026-12-24):** internal
  `compositionGate()` (`src/sg/kit/composition.ts`, not barrel-exported)
  tracks nsh 0.11.0 `onCompositionChange` events; `composing()` is true while
  an IME composition is active, `blocked()` is true while composing or in the
  turn a composition ends (one-macrotask hold, timer cleaned on cleanup).
  `Composer` (`src/sg/kit/solid-ai.tsx`) and `PromptInput`
  (`src/sg/kit/ai.tsx`) build the gate, wire it to the `nsh/base` Input's
  `onCompositionChange`, and refuse `onSubmit` while `blocked()` (covers
  Enter, programmatic submit and Send press); additive
  `onCompositionChange?: (composing: boolean) => void` on `ComposerProps` and
  `PromptInputProps` plus forwarding on `InputGroupInput`/`InputGroupTextarea`.
  `AIChatView` default composer inherits the gate through kit `Composer`.
  Tests: `composer-ime.test.tsx` (3) and `src/sg/views/ai-chat/ime.test.tsx`
  (1) → 589 tests / 64 files. Limits: real-host IME confirm (macOS Pinyin /
  Windows IME) unverified on a physical host; a Send press while composing is
  refused, not commit-and-send; the one-macrotask hold assumes composition-end
  and its submit share a turn.
- **No retained-item coverage claim changed in the bump:** `sg-v2.4.2` ships
  no retained/migration counterpart change. Theme sha unchanged (`75ee5453…`);
  nsh 0.11.0 (`02c8f4f`) unchanged; `src/sg/index.ts` unchanged (no new barrel
  export); no breaking public API (only `SG_VERSION` value plus additive
  `onCompositionChange`).

### What `sg-v2.4.1` is (additive patch on `sg-v2.4.0`: AI Chat View default attachment thumbnails; release notes + source diff vs `sg-v2.4.0`)

- **Pin facts:** annotated tag object `c7b50fd3501798681fab14849ac1f180a8ae9bb8`
  (`git cat-file -t` = `tag`) → commit
  `aa85fcdb0c7fccd965fd637b6813daf62c6aa3d8`; GitHub release
  `Solid Glass v2.4.1` published `2026-12-24T02:28:22Z` with 3 assets
  (`nsh-solid-glass-web.zip` 18376723, `nsh-solid-glass-macos-arm64.zip`
  20418391, `SHA256SUMS.txt` 188); upstream `main` is at the same commit
  (0 post-tag commits at verification). Upstream delta `sg-v2.4.0..sg-v2.4.1`:
  4 commits, 27 files (+619/−87), no `D` rows (4 `A` + 23 `M`); catalog
  **273 public components in 36 modules · 134 interactive Preview entries ·
  585 tests in 62 files**; contract gate 262 self-checks (248 → 262; 14
  attachment-thumbnail probes).
- **AI Chat View default attachment thumbnails (PR #150, upstream OpenSpec
  `feat-sg-ai-chat-attachment-thumbnails` archived 2026-12-24):**
  `AIChatAttachmentCard` renders `thumbnailUri` (any MIME) or `uri` only when
  `mimeType` is `image/*` through kit `AttachmentMedia variant="image"` + nsh
  `Image` (`objectFit: "cover"`, fills the 28 pt square, `<prefix>-attachment-
  <id>-thumb`, `accessible={false}`); uploading/processing keeps the kit
  spinner precedence; missing URI or `Image.onError` falls back to the type
  icon (failed URI recorded, a changed URI retries); `attachmentThumbnailSource
  (attachment)` returns `{ kind: "thumb", src }` / `{ kind: "icon" }` /
  `{ kind: "spinner" }` (module-only, not barrel-exported); no cache/timers/
  bytes in the controller; `renderAttachment` override still wins. Preview
  `AIChatView` default variant shows a data-URI thumbnail + document icon
  attachment (`catalog.spec.aiChat.thumbnailName` en/zh-CN); `compact` no
  longer inherits attachment parts.
- **No retained-item coverage claim changed in the bump:** `sg-v2.4.1` ships
  no retained/migration counterpart change. Theme sha unchanged (`75ee5453…`);
  nsh 0.11.0 (`02c8f4f`) unchanged; `src/sg/index.ts` unchanged; no breaking
  public API (only `SG_VERSION` value).

### What `sg-v2.4.0` is (additive minor on `sg-v2.3.2`: AI Chat View public module + Preview entry; release notes + source diff vs `sg-v2.3.0`)

- **Pin facts:** annotated tag object `772aa15de71cadc842c08b94f61c7decb0d02ea8`
  (`git cat-file -t` = `tag`) → commit
  `ea1dc514e63bfaac99f35026b5d2cea13dcdcd72`; GitHub release
  `Solid Glass v2.4.0` published `2026-12-23T23:25:37Z` with 3 assets
  (`nsh-solid-glass-web.zip` 20417578, `nsh-solid-glass-macos-arm64.zip`
  18374806, `SHA256SUMS.txt` 188); upstream `main` is at the same commit
  (0 post-tag commits at verification). Upstream delta `sg-v2.3.0..sg-v2.4.0`:
  22 commits, 65 files (+9845/−333), no `D` rows (28 `A` + 37 `M`); catalog
  **273 public components in 36 modules · 134 interactive Preview entries ·
  583 tests in 62 files**; contract gate 248 self-checks. Intermediate
  releases in the delta: `sg-v2.3.1` (annotated tag `92916e4e…` → commit
  `afd4639d…`, published `2026-12-23T17:13:03Z`; AI a11y follow-up #33/PR #145
  + NativeShell lazy bar-frame fix #141/PR #146) and `sg-v2.3.2` (annotated
  tag `5f9b1e5c…` → commit `39cadaa9…`, published `2026-12-23T18:18:55Z`;
  AI-elements consumer asks + UnifiedShell lazy bar-frame fix #141/PR #148).
- **AI Chat View — 36th public module (`src/sg/views/ai-chat/`, PR #149):**
  barrel exports `AIChatView`, `AIChatProvider`, `useAIChat`, `createAIChat`,
  `DEFAULT_AI_CHAT_LABELS`, `resolveAIChatLabels` and the public types;
  controller/runtime `createAIChat` (optimistic send, coalesced streaming,
  stop/abort, retry, tool steps, default-deny approvals, bounded attachment
  queue, model selection, capability gating, paged history with a bounded
  window, eviction anchor, streaming ceilings, lazy `loadPart` LRU, telemetry
  ring, `release()`/`clearCache`); view `AIChatView` (virtualized `List`
  transcript keyed by message id, auto-follow within 48 pt, visible polite
  `role="status"` line, `load-earlier` control at the start edge, jump-to-
  latest, controlled `Tool` rows, `Confirmation` approvals, prefixed testIDs
  `ai-chat-*`); seams `renderTranscript`, `renderModelPicker`, `slots.composer`,
  `renderApproval` (`details`), `AIChatModel.data`; Preview entry `ai`/
  `AIChatView` with scripted transport and en/zh-CN copy. `contract gate 248
  self-checks` (40 AI Chat View probes on top of 208).
- **AI-elements consumer asks (sg-v2.3.2, PR #147):** `Suggestion` gains
  `layout: "pills" | "rows"` + `rowMinHeight` + `SuggestionOption.description`/
  `testID`; `AttachmentMedia` image `children`; `MessageHeader`/`MessageFooter`
  `testID`.
- **Shell bar-frame fixes:** `NativeShell` (sg-v2.3.1) and `UnifiedShell`
  (sg-v2.3.2) `barFrame` take lazy style accessors; `AppShell` and kit
  `TitleBar` unchanged; `floatingCanvas` unchanged across the delta.
- **No retained-item coverage claim changed in the bump:** the 5 retained
  modules (`input-group`, `item`, `listbox`, `password-input`, `status`) were
  already migrated in `keel-sg-retained-migration` (#611) on `sg-v2.3.0`;
  `sg-v2.4.0` ships no retained/migration counterpart change. Theme sha
  unchanged (`75ee5453…`); nsh 0.11.0 (`02c8f4f`) unchanged; no breaking public
  API (only `SG_VERSION` value).

### What `sg-v2.2.0` is (additive minor on `sg-v2.1.1`: SmallWindow + consumer components; release notes + source diff vs `sg-v2.1.1`)

- **Pin facts:** annotated tag object `8aab89aa137ffd1789b74cc0176bdafb0c1d79e6`
  (`git cat-file -t` = `tag`) → commit
  `731782b05e6abdec38ca6fd8d95dec727470655e`; GitHub release
  `Solid Glass v2.2.0` published `2026-12-23T00:00:31Z` with 3 assets
  (`nsh-solid-glass-web.zip`, `nsh-solid-glass-macos-arm64.zip`,
  `SHA256SUMS.txt`); upstream `main` is at the same commit (0 post-tag commits
  at verification). Upstream delta `sg-v2.1.1..sg-v2.2.0`: 8 commits, 74 files
  (+5309/−285), no `D` rows; catalog **270 public components in 35 modules ·
  132 interactive Preview entries**; **475 tests in 55 files**; contract gate
  168 self-checks.
- **SmallWindow layout (#133, PR `7881629`, OpenSpec `feat-sg-small-window`):**
  new public layout `SmallWindow` (`src/sg/small-window.tsx`, exported from
  the barrel): compact native-material window with variants `top`/`bottom`/
  `whole`, slots `header?`/`children`/`footer` plus `brand`/`title`/
  `kindLabel`/`labels`/`nativeGlass`/`webGlass`/`windowBackdrop`/`onClose`;
  pure helpers `smallWindowTier`, `smallWindowMaterial`, `smallWindowWash`,
  `smallWindowTint`, `smallWindowWindow`, `smallWindowBand`,
  `smallWindowLabel` + constants `SMALL_WINDOW_TOP_BAND` 44,
  `SMALL_WINDOW_BOTTOM_BAND` 64, `SMALL_WINDOW_FACE_INSET` 4,
  `DEFAULT_SMALL_WINDOW_LABELS`; `materials.ts` recipes
  `smallWindowFrameSurface`/`smallWindowFaceSurface`.
- **Consumer components (issue #135, PR #136, `src/sg/kit/consumer.tsx`, 35th
  module):** `Item`/`ItemGroup`/`ItemSeparator`; `Listbox` (inline
  keyboard-navigable single/multiple list); `Status` (dot + label + optional
  detail, tones ok/warn/bad/muted/busy); `PasswordInput` (masked `Input` +
  eye/eye-off reveal toggle); `PageHeader` (title/description/eyebrow/leading/
  actions, container-query stack below 520 pt). **`InputGroup` gains
  `orientation?: "stacked" | "inline"`** (`kit/ai.tsx`, default `"stacked"` —
  the AI composer unchanged). **`MenuSectionHeading`** (`kit/overlays.tsx`)
  add a muted non-focusable section heading for `Menu`/`DropdownMenu`
  children (`role="header"`). Preview entries: `Item`, `Status`, `Listbox`,
  `PasswordInput`, `PageHeader`; `InputGroup` gains `stacked`/`singleLine`
  variants; `Menu` covers `MenuSectionHeading`.
- **Mica follow-ups included:** the Windows framed-Mica shell refinements
  from `sg-v2.1.1`'s `main` follow-ups (`f18a565`/`b591c7b`/`5500a70`/`1db1d24`)
  move the 40% wash + bottom hairline onto the `native-toolbar-bar`/
  `native-sidebar-bar` `TitleBar` frame on the `windowBackdrop="window"`
  Windows path; the inner `id:native-toolbar` `View` still exists without its
  own wash/fill. Keel passes no `windowBackdrop`, so nothing on Keel's path
  changes.
- **No retained-item coverage claim changed in the bump:** `sg-v2.2.0` ships
  all 5 retained counterparts, so the **5 retained modules become AVAILABLE
  upstream** (`input-group`, `item`, `listbox`, `password-input`, `status`)
  and `PageHeader` ships upstream too (`nav-stack` continues as `migrating`,
  not adopted in the bump). **Keel still consumes its local implementations
  until the separate migration PR; disposition counts are unchanged
  (consumed=40, migrating=2, retained=5, waiting=0).**
- **Runtime/theme pins unchanged:** nsh `0.10.1` (`b799cb0`); theme
  `theme/solid-glass.json` blob `ec6f7d3a…` / sha256 `75ee5453…` identical to
  `sg-v2.1.1` (`git diff sg-v2.1.1 sg-v2.2.0 -- theme` empty); upstream
  `nsh.json` changes only `version` (`2.1.1` → `2.2.0`); Keel `web/nsh.lock`
  unchanged. Additive minor, no breaking public API, no removed or renamed
  export (only `SG_VERSION` value `2.1.1` → `2.2.0`).


### What `sg-v1.11.1` is (v1.11.0 additive release + v1.11.1 patch; release notes + source diff vs `sg-v1.10.1`)

- **v1.11.1 patch — i18n scanner edge hardening (#32, PR #102; demo gate
  script only, no `src/sg/**` change):** `scripts/check-i18n.mjs` shared
  `skipRegexLiteral`, operand-end `/` treated as division, `/>/g`-leading
  regexes kept, comparison string operands not reported as copy, same-line
  dedupe fixes; `--self-test` 91 → 114 checks.
- **v1.11.1 patch — demo primitives / docs (#33, PR #103; demo-only):**
  hand-drawn `View role="button"` icon actions replaced with kit
  `IconButton` in Showcase Store/Downloads and Overlays toast dismiss; new
  `src/pages/showcase-primitives.test.tsx`; Kit evidence; docs updated.
- **v1.11.1 public API:** `git diff sg-v1.11.0..sg-v1.11.1 -- src/sg` touches
  only `src/sg/version.ts` (`SG_VERSION` `1.11.0` → `1.11.1`, release tag
  comment); no public API change; `nsh.json` changes only `version`.
- **i18n scanner hardening (#32, PR #99, in v1.11.0):** `scripts/check-i18n.mjs` walks real
  JSX elements with a string-safe parser (expression children, slot props,
  handler bodies, object values, mixed text); demo
  copy localized (Forms/Overlays/AI specimens, dialog sample name). Demo gate
  script only; no `src/sg/**` change.
- **Page transition (#33, PR #99, in v1.11.0):** additive `PageStackProps.scrollY?: number`
  fed by all three shells' outer content `Scroll` offset; `PageStack` latches it
  at navigation start (`untracked()`) and offsets the outgoing clone by
  `cloneTop(scrollY)` so the leaving page stays anchored while the outer scroll
  resets; fill mode keeps the clone at the page top. New exports
  `cloneTop(scrollY)` and `settleSelection(id, last, direction)` from
  `page-transition` (barrel `export *`); reduced-motion branch uses
  `settleSelection()`. Clone is a fresh `renderPage(previous)` instance
  (mount effects re-run once for the ~280 ms exit).
- **Command props (#100, PR #101, in v1.11.0; upstream issue closed/accepted):** additive
  optional `CommandProps` `onCancel` (Escape with an empty query; non-empty
  query clears first, next Escape cancels), `autoFocus` (default false),
  `loading` (default false; hides the empty state), `searchPrefix`/
  `searchSuffix` (replace the search icon / `esc` pill; defaults unchanged).
  Preview `Command` entry gains a `dialog` variant; new headless
  `src/sg/kit/command.test.tsx`.
- **Visual polish (#24, #32, #33, PR #98, in v1.11.0; Preview/demo only):** Overview hero
  `heroCompact` 990pt threshold + token `overview-hero-rig` pill, changes grid
  wraps below 720; Kit Actions/Display rows `alignItems: "stretch"`, Spinner
  `toneInk("brand")`; zh-CN copy polish; `NativeShell` More-sheet grabber gets
  `testID="native-more-grabber"` + centering test.
- **Runtime/theme pins unchanged:** nsh `0.10.1` (`b799cb0`); theme stock
  unchanged (sha256 `3b0eb72b…`); `nsh.json` changes only `version`
  (`1.10.1` → `1.11.1`). Additive (v1.11.0) + patch (v1.11.1), no breaking
  public API change. Upstream counts: 345 tests / 48 files (v1.11.0: 341/47;
  v1.10.1: 333/46), 257 components / 32 modules / 122 Preview entries.
- No retained-item export: the 5 retained modules (`input-group`, `item`,
  `listbox`, `password-input`, `status`) are still absent from
  `src/sg/index.ts`; `nav-stack` is still exported (`NavStack`/`NavPage`/
  `createNavStack`, no `PageHeader`).

### What `sg-v1.10.1` was (v1.10.0 additive/typing patch + v1.10.1 contrast/platform patch; release notes + source diff vs `sg-v1.8.1`)

- **Batch 2 editors:** `Editor`, `RichEditor`, `TextView` (`kit/editors.tsx`)
  and their types.
- **Batch 2 layout/navigation:** `SplitView`, `DockArea`, **`NavStack`,
  `NavPage`, `createNavStack`** (`kit/layout.tsx`), `TitleBar` (with
  `nativeGlass`), plus `Accordion` parts (`AccordionHeader`, `AccordionItem`,
  `AccordionTrigger`, `AccordionPanel`) and `Menu` (`kit/overlays.tsx`).
- **Review follow-ups:** `Input`/`Textarea` prop typing fixes (`InputProps`
  omits `multiline`/`onContentSizeChange`; `TextareaProps` omits `onSubmit`;
  remaining nsh/base Input host props forwarded via `split()`; caller
  `accessibilityState` preserved under `invalid: true`; `class`/`classList`
  bound on the frame), `DataTable` sort chevron opacity fix.
- **v1.10.1 patch — contrast follow-ups (#69, PR #97):** `Link` hover/active
  opacity 0.72/0.55 → 0.94/0.92; selected/checked class accents moved to the
  shared `glass-state` pane + foreground ink (Collections Pagination/Tree,
  Calendar/DatePicker month/year/day cells, etc.); focus edges use
  `focus-line` (calendar day/month focus, OTP cell ring, DataTable selection
  outline, Tree/DockArea focus-visible); `RichEditor` task checkbox and
  `TextView` checked task marker use `primary` + `primary-foreground`;
  `DataTable` moveIndicator + `Editor` dropCursor/definitionLink/table marks
  use `toneInk("brand")`; contrast gate adds probes/self-tests (42).
- **v1.10.1 patch — platform/layout follow-ups (#14, #75, PR #96):**
  `AppShell` optional `defaultCollapsed`/`onCollapsedChange` (pinned rail
  toggle only; `NativeShell` already had `defaultCollapsed` and still has **no**
  `onCollapsedChange`); Layout **demo** narrow threshold
  `LAYOUT_NARROW_BREAKPOINT = 840` (demo page only; library shell thresholds
  remain NativeShell 760 / AppShell `RAIL_COMPACT_BREAKPOINT` 960 /
  `RAIL_DRAWER_BREAKPOINT` 600); AppShell drawer and NativeShell drawer/More
  sheet widen/pad by side safe-area insets; `sidebarBlurMode` now also drives
  the AppShell dock ramp (`sg-shell-dock-ramp`) and NativeShell phone ramp
  (`native-mobile-ramp`), default still `nativeMode()`; Android facts Android
  8+ / blur API 31; INTEGRATION.md states NSH-only boundary.
- **Runtime/theme pins unchanged:** nsh `0.10.1`; theme stock unchanged;
  additive/patch, no breaking public API change (per release notes). Upstream
  counts: 257 components / 32 modules / 122 Preview entries / 333 tests / 46
  files (v1.10.0 had 326/45).
- None of B1–B4's 32 components outside `nav-stack` are renamed/superseded by
  v1.10.0/v1.10.1; `Menu`/Accordion parts are new upstream primitives for
  future work, not part of the B4 set.

## 2. Retained / waiting register

### On the pinned `sg-v2.1.1` (what B1–B4 must treat as retained today) — *historical after the `sg-v2.2.0` bump*

> **2026-12-23 update (`sg-v2.2.0`, issue #135):** all 5 counterparts below
> now ship upstream; see **§2.1** for the current availability. The table is
> kept as the `sg-v2.1.1` snapshot the batches were written against.

| Component | Keel interface | Pinned sg-v2.1.1 status | Decision |
|---|---|---|---|
| `input-group` | form frame `size`/`height`/`invalid`/`disabled`, `InputGroupInput/Textarea/Addon/Text/Button` | Only **AI composer** `InputGroup` in `kit/ai.tsx` (composer padding/gap, input lacks `defaultValue`/`invalid`/`size`, has `disabled`; button requires `icon`+`label`) | **Retained** (B2.10 evaluation only, no implementation change; `password-input` blocked on it) |
| `item` | `ItemGroup/Item/ItemMedia/ItemContent/ItemTitle/ItemDescription/ItemActions/ItemHeader/ItemFooter/ItemSeparator` | No matching export (checked `src/sg/index.ts` and `kit/base.tsx`) | **Retained**; upstream candidate P1 (highest reuse) |
| `listbox` | keyboard listbox/selection (`value/multiple/readOnly/typeahead/Shift/Cmd+A`) | No matching export | **Retained**; upstream candidate P1 |
| `password-input` | masked `InputGroup` + eye toggle | No direct component (only masked `Input` + trailing slot) | **Retained**; upstream candidate P1, blocked by InputGroup decision |
| `status` | quiet dot + label with tones | No matching export (except demo `ui.Dot` atom) | **Retained**; upstream candidate P1 |

### 2.1 On the pinned `sg-v2.2.0` — the 5 retained components are now AVAILABLE upstream (not yet adopted)

**Dated note, 2026-12-23 — release `sg-v2.2.0` / upstream issue #135 (PR #136,
`src/sg/kit/consumer.tsx`, 35th module; `kit/ai.tsx` InputGroup inline
orientation).** The 5 retained modules now have direct upstream counterparts
(checked at tag `sg-v2.2.0`, commit `731782b0…`, annotated tag `8aab89aa…`):

| Component | Keel local implementation (migrated by `keel-sg-retained-migration`, 2026-12-23) | Upstream counterpart on pinned `sg-v2.2.0` | Disposition after the migration PR |
|---|---|---|---|
| `input-group` | `web/src/ui/kit/components/input-group.tsx` direct re-export of sg `InputGroup` family (`orientation: "stacked"\|"inline"`, strict controlled input, icon-only `InputGroupButton`, JSX-only `InputGroupText`); Keel `size`/`height`/`invalid` frame, `InputGroupButtonSize`, ghost shell and paint deleted; product call sites migrated to sg `InputGroup orientation="inline"` + sg `Button` or the sg-backed kit `Input`/`Button` where sg lacks masked/readonly/autoFocus/maxLength | `InputGroup` `orientation?: "stacked" \| "inline"` (`src/sg/kit/ai.tsx`), `InputGroupInput/Textarea/Addon/Button/Text`; no `size`/`height`/`invalid` frame/input, no `defaultValue`/`masked`/`readonly`/`autoFocus`/`submitBehavior` on the input, `InputGroupButton` requires `icon`+`label` (icon-only), `InputGroupAddon` has no testID, group `disabled` does not propagate to parts (recorded gaps) | **Consumed** (migrated; `RETAINED` entry removed; alpha zero-compat, gap call sites use kit `Input`/`Button`) |
| `item` | `item.tsx` direct re-export of sg `Item`/`ItemGroup`/`ItemSeparator` (data props `title`/`description`/`leading`/`trailing`/`icon`/`selected`/`disabled`/`onPress`; `ItemGroup.title`); Keel `ItemMedia/Content/Title/Description/Actions/Header/Footer`, `variant`/`size`/`selectable`, `role="list"` semantics and paint deleted | `Item`, `ItemGroup`, `ItemSeparator` (`src/sg/kit/consumer.tsx`); no compound parts, row is a pressable `role="button"` 44pt row with 28pt icon tile (`leading`/`icon`/`trailing` slots) | **Consumed** (migrated; `RETAINED` removed) |
| `listbox` | `listbox.tsx` direct re-export of sg `Listbox`/`ListboxItem`/`ListboxProps` (data `items`, single/multiple `value`, clamped arrows, Home/End, Enter/Space, groups, empty, disabled); Keel `ListboxItem`/`Group`/`GroupLabel`/`ItemIndicator`/`Separator` compound parts, selection model, paint deleted; Keel-only keyboard extras (loop/wrap, readOnly, deselectable, horizontal, automatic/manual, typeahead, Shift/Cmd+A) recorded as gaps | `Listbox` (`ListboxItem`, `ListboxProps`, `src/sg/kit/consumer.tsx`) | **Consumed** (migrated; `RETAINED` removed) |
| `password-input` | `password-input.tsx` direct re-export of sg `PasswordInput` (controlled `value`/`onChange`, internal reveal `IconButton` `${testID}-reveal`, `labels`, `error`/`invalid`/`size`); Keel `PasswordInputToggle`, uncontrolled/visible/onVisibleChange/autoComplete/maxLength/readonly/autoFocus/children/extra testIDs deleted | `PasswordInput` (`src/sg/kit/consumer.tsx`) | **Consumed** (migrated; `RETAINED` removed) |
| `status` | `status.tsx` direct re-export of sg `Status` (tones `ok/warn/bad/muted/busy`, `detail`, `size`, `testID-dot`, busy live region); Keel tone aliases (`neutral/primary/success/warning/destructive/info`), dot/label style overrides and paint deleted | `Status` (`StatusProps`, `StatusTone`, `src/sg/kit/consumer.tsx`) | **Consumed** (migrated; `RETAINED` removed) |

Also shipped upstream on `sg-v2.2.0`: `PageHeader`
(`title`/`description`/`eyebrow`/`leading`/`actions`, stacks under 520 pt),
`MenuSectionHeading` for `Menu`/`DropdownMenu` section headings, and the
`SmallWindow` compact-window layout (#133). **Migrated by the separate
`keel-sg-retained-migration` PR (2026-12-23, no pin bump):** `nav-stack.tsx`
now direct-re-exports `NavStack`/`NavPage`/`createNavStack` (sg `kit/layout.tsx`)
plus `PageHeader` (sg `kit/consumer.tsx`); the Keel `NavPageSlot` context and
48px painted header bar are deleted; `toolbar.tsx`'s hand-rolled overflow
heading (B4 §3.1 deletion condition) is replaced by sg `MenuSectionHeading`.

**Recorded availability fact (post-migration, 2026-12-23):** the 47-module
disposition partition is **consumed=46, migrating=1 (`combobox`), retained=0,
waiting=0**. `scripts/kit-disposition.mjs` `RETAINED` is now an empty
(evolvable) registry: the 5 entries were removed as each module migrated to
its sg-v2.2.0 counterpart, and `nav-stack` is `consumed` via its sg import.
`combobox` remains the one `migrating` module (not migrated here). The
bump itself changed no component implementation or product call site; the
migration PR's evidence lives under
`openspec/changes/keel-sg-retained-migration/evidence/`.

**`nav-stack` is no longer retained after the `sg-v1.10.1` pin bump:** the
pinned surface now exports `NavStack`/`NavPage`/`createNavStack`
(`kit/layout.tsx`, `src/sg/index.ts:146`), not `PageHeader`. There are
**5 retained** modules today; `nav-stack` is an ordinary `migrating` module (a
migration candidate, still frozen and NOT migrated by B1–B4).

### Waiting / consume-later

| Component | Status | Decision |
|---|---|---|
| `toolbar` | **Published from `sg-v1.8.0` onward (pinned in `sg-v2.2.0`) and consumable** — `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/`Submenu` (`kit/toolbar.tsx`). No duplicate local family | **B4 consumed the bounded overflow-menu dependency** (`toolbar.tsx` now imports the sg barrel for the overflow DropdownMenu and its section headings), so the module's disposition is `consumed` and it left this waiting registry. The Toolbar-family migration still follows the pin, not B4. Keel drafts no duplicate Toolbar family; only a priority/folding/overflow extension may be proposed if the released family lacks it |
| `combobox` | Keel `Combobox` (`items/value[]/onChange/multiple/query/onQueryChange/height/invalid/cleanable/prefix/suffix/a11y/testID/inputTestID/empty`; single product call site `screens/settings-credential.tsx` free-text credential-reference reader + inline `env`/`secret` kind slot; 6 additional searchable-Select sites migrated to the frozen Keel Combobox in B2) | On pinned `sg-v1.11.1` (and `sg-v2.0.0`) sg `Combobox` was strict over `nsh/base`: `items → {value,title,disabled}` (drops group/detail/icon), owns filtering (no `query`/`onQueryChange`/`filterable`), no free-text commit, hardcodes `prefix` to value chips (no prefix/suffix slot), no `renderItem`/`leading`. **Upstream issue `jixoai/nsh-solid-glass#115` shipped in `sg-v2.1.0` (PR #119):** `ComboboxProps` gains controlled `query`/`defaultQuery`/`onQueryChange`/`filterable`/`loading`/`open`/`onOpenChange`/`autoFocus`, free-text `commitQuery`/`onEnter`, `prefix`/`suffix`, `renderItem`/`renderGroup`/`groupStyle`; `SelectItem.group` + `Select` forwarding. | **Migration candidate (moved from WAITING by the `sg-v2.1.0` bump; NOT migrated in that bump)** — `combobox.tsx` stays frozen unchanged (current nsh/base implementation + its S2-A `solid-glass-lint-ignore standard-select` opt-out; no dual export, no paint); `scripts/kit-disposition.mjs` `WAITING` no longer lists `combobox` (it is now `migrating`: consumed=32/migrating=9/retained=5/waiting=1). **Keel usage:** `web/src/screens/settings-credential.tsx` (free-text `env:NAME` commit + ToggleGroup prefix), `books/bots.tsx`/`accounts.tsx`/`teams.tsx`, `sandbox-grants.tsx`, `share-dialog.tsx`, `ComponentsPreview.tsx` (searchable single-select via frozen `Combobox`). **Next:** a separate B2 follow-up PR migrates `combobox.tsx` → thin adapter over sg `Combobox` forwarding controlled `query`/`onQueryChange`/`filterable`, free-text commit hook, `prefix`/`suffix` slots, `group`/`detail`/`icon`/`renderItem` parity; call sites/tests migrated; no Keel paint. |
| `#118` disabled-state gaps (B2 residual, upstream blocking for disabled visuals) | B2 migrated 8 components as-is on pinned `sg-v1.11.1`, where disabled `GlassCheckbox`/`GlassRadio`/`RadioGroup`/`GlassNumberInput` were visually identical to default, `GlassSwitch` disabled kept label/detail at full brightness, and a label-less `GlassSwitch` painted a stray 46px top divider | **Upstream issue `jixoai/nsh-solid-glass#118` is fixed and shipped in `sg-v2.1.0`** (#120/#124: normalized controls dim at 55%, Switch dims label/detail/track together, label-less switch paints no divider, `GlassSwitch` gains `accessibilityLabel`); Keel side had fixed label-less sites with visible labels + `first`; wrappers carry only `testID` (visible label is accessible name; no duplicate announcement) | **Resolved on the pinned surface (`sg-v2.1.0`, carried on `sg-v2.1.1`/`sg-v2.2.0`)** — the v2.1.0 bump is the pin move; Keel adapters consume it as-is (no paint override/fork); adapting Keel `Checkbox`/`Switch` to pass sg `accessibilityLabel` is a follow-up, not a bump requirement. **Recorded in:** evidence report `residuals.residualOwnerItems`, `design.md` §4/§5, `tasks.md` B2.4/B2.5/B2.14, `specs/.../spec.md`, PR body. |
| `#111` Dialog/Sheet children constructed twice | **Fixed and shipped in `sg-v2.1.0` (#114):** `DialogBody`/`DialogFooter`/`SheetBody`/`SheetFooter` use one `computed()` memo per open (reactive, single construction) | **Resolved on the pinned surface** — B4 PR #561 rebased onto the pin and pins single construction (`overlay.test.tsx` mount counters; `sandbox-grants.tui.test.tsx` `bot-sheet` read counters: one read per open) |
| any other family under active upstream work | none at B2 check beyond #115 (HUD #104–#110 unrelated) | move to waiting register with “等上游版本/标签后再接，不 pin 未发布 commit” |

On 2026-12-21 B2 moved `combobox` to `waiting` on the Owner's upstream issue
#115. Upstream shipped #115 in **`sg-v2.1.0`** (PR #119), so with the 2026-12-22
`chore/sg-v2.1.0-bump` pin `combobox` left `WAITING` like `nav-stack` left
`RETAINED` on its bump: it is now `migrating` (a migration candidate) but NOT
migrated in the bump. With B4 rebased onto `sg-v2.1.0` (the 7 overlays plus
toolbar's bounded overflow dependency) the live partition is
consumed=40, migrating=2, retained=5, waiting=0. B0
records the register and the check; B1–B4 run the gate before starting/merging.

### `sg-v1.11.1` pin effect on the register (bump landed; same 5 retained)

- **Historical (pin `sg-v1.8.1`, B0):** the 6 retained items stayed frozen and
  `nav-stack` was retained/frozen (`scripts/kit-disposition.mjs` kept it in
  `RETAINED`). No batch migrated any retained item.
- **After the pin bump to `sg-v1.10.1` (historical; v1.10.0 already carried
  these exports; current pin at that time was `sg-v1.11.1`, now `sg-v2.12.0`):** the pinned surface gained
  `NavStack`/`NavPage`/`createNavStack`, so **`nav-stack` left the retained
  list** (`scripts/kit-disposition.mjs` removed its `RETAINED` entry; it
  is now `migrating`, a migration candidate — NOT migrated by this bump or by
  B1–B4). `NavStack`/`NavPage` can become a thin adapter/direct re-export over
  sg's exports (native routes/state/header props preserved per
  `kit/layout.tsx`), while **`PageHeader`** (Keel's desktop/web page header
  wrapper) has no sg export and stays a Keel no-paint layout wrapper or an
  explicit residual. That migration is a follow-up, not part of the bump PR.
- **Retained on the pinned `sg-v1.10.1` (historical; same 5 retained through `sg-v2.1.1`, now available upstream on `sg-v2.2.0`):** `input-group`, `item`, `listbox`,
  `password-input`, `status` — **5 retained** (checked against `sg-v1.10.1`
  `src/sg/index.ts` + `kit/ai.tsx` + `kit/layout.tsx`: no `ItemGroup`,
  `Listbox`, `Status`, `PasswordInput`; `InputGroup` remains the AI composer
  family only). No claim that any of the 5 is covered.
- **After the `sg-v1.11.1` pin bump (historical; v1.10.1 → v1.11.0 additive +
  v1.11.1 patch):** the 5 retained items were unchanged — `sg-v1.11.1` added
  no export for any of them. `scripts/kit-disposition.mjs` `RETAINED` stayed
  5; `toolbar` stayed published/consumable.
- **After the `sg-v2.1.0` pin bump (historical at `sg-v2.1.1`/`sg-v2.2.0`; v1.11.1 → breaking v2.0.0 shell
  unification + additive v2.1.0):** the 5 retained items are unchanged —
  `sg-v2.1.0` adds no export for any of them (checked `src/sg/index.ts`: no
  `ItemGroup`, `Listbox`, `Status`, `PasswordInput`; `InputGroup` remains the
  AI composer family only). `scripts/kit-disposition.mjs` `RETAINED` stays 5
  with pin wording `sg-v2.1.0`; `combobox` (#115 shipped) left `WAITING` like
  `nav-stack` left `RETAINED` (now `migrating`, NOT migrated in the bump);
  `toolbar` stays published/consumable. Themes: `web/theme.solid-glass.json`
  refreshed to stock v2.1.0 (adds `signal*`/`hud-fill`/`hud-edge`). Upstream
  #118 disabled visuals are fixed on the pinned surface.
- **After the `sg-v2.1.1` patch bump (historical at `sg-v2.2.0`; v2.1.0 → patch: RingMeter HUD
  primitive #109/#128 + Windows framed Mica window demo fix #129/#130):** the
  5 retained items are unchanged — `sg-v2.1.1` adds no export for any of them
  (RingMeter is a new HUD primitive, not a retained-item counterpart);
  `scripts/kit-disposition.mjs` `RETAINED` stays 5 with pin wording
  `sg-v2.1.1`; `toolbar` stays published/consumable; theme sha unchanged,
  nsh 0.10.1 unchanged; no breaking API.
- **After the `sg-v2.2.0` minor bump (current; v2.1.1 → additive minor:
  `SmallWindow` layout #133 + consumer components issue #135/PR #136):** all
  5 retained items **become AVAILABLE upstream** — `Item`/`ItemGroup`/
  `ItemSeparator`, `Listbox`, `Status`, `PasswordInput`, `PageHeader` in
  `src/sg/kit/consumer.tsx`, and `InputGroup` `orientation: "inline"` form
  mode in `src/sg/kit/ai.tsx` (plus `MenuSectionHeading` in
  `kit/overlays.tsx`). **No migration in this bump:** the 5 modules keep
  their local implementations (retained/frozen); `scripts/kit-disposition.mjs`
  `RETAINED` stays 5 with rationale wording updated to "available on
  sg-v2.2.0, still consumed locally until the migration PR"; disposition
  partition unchanged (consumed=40, migrating=2, retained=5, waiting=0);
  `toolbar` stays published/consumable; theme sha unchanged, nsh 0.10.1
  unchanged; no breaking API. The migration is a separate follow-up PR
  (see §2.1).

## 3. Ready-to-send `#NSH-Solid-Glass` briefing (updated facts)

> Snapshot as of `sg-v2.2.0` (when this briefing was drafted); the current pin
> is `sg-v2.12.0`.
>
> 我们是 Keel（jixoai/keel），S1 已完成 Button/IconButton/Badge 原样消费，S2
> 已确认 NativeShell/AppShell 路线（S2-A 已合并；当时 pin `sg-v2.2.0`，当前
> pin `sg-v2.12.0`）。
> 现在准备 S3 组件迁移（B0 前置已落地），想确认剩余通用组件的去向：
>
> 1) 通用组件：`InputGroup`（单行表单 frame，区别于现有 AI InputGroup，
>    请不要破坏 composer 消费者）、`Item` 家族、`Listbox`、`Status`（dot+label）、
>    `PasswordInput`（masked + reveal）是否在后续计划里？（已确认：#135 随
>    `sg-v2.2.0` 交付：`Item`/`ItemGroup`/`ItemSeparator`、`Listbox`、`Status`、
>    `PasswordInput`、`PageHeader` + `InputGroup` `orientation:"inline"`；
>    Keel 将在后续迁移 PR 对齐。）
> 2) 已 pin **`sg-v2.2.0`**（annotated tag `8aab89aa…` → commit `731782b0…`，
>    release 已发布，2026-12-23T00:00:31Z；v2.1.1 之上加法 minor：SmallWindow
>    布局 #133 + 消费端组件 issue #135/PR #136：Item/ItemGroup/ItemSeparator、
>    Listbox、Status、PasswordInput、PageHeader、InputGroup inline orientation、
>    MenuSectionHeading；theme sha 与 nsh 0.10.1 不变；无 breaking API；前 pin
>    **`sg-v2.1.1`**（annotated tag `fe25713b…` → commit `44deada9…`，
>    release 2026-12-22T14:07:25Z；v2.1.0 之上补丁：RingMeter HUD
>    原语 #109/#128 + Windows framed Mica 演示窗口修复 #129/#130），再前 **`sg-v2.1.0`**（annotated tag `0bf89120…` → commit `a5e55c8d…`，
>    release 已发布，2026-12-22；在 breaking 的 `sg-v2.0.0` shell 合一
>    （`contentMode:"padded"|"fill"`、`sg-shell-fill`、统一 status 槽、
>    edge-ramp/scroll-gutter 修复）之上新增 Windows 无边框标题栏按钮、
>    HUD 原语与材质、overlay 单次构造子节点、可见禁用态、Combobox parity
>    （#115 已随本标签交付）与 SmallWindow 设计文档）。
>    `nav-stack` 已从 retained 清单移出、后续按 sg `NavStack`/`NavPage` 迁移。
>    `PageHeader`（desktop/web 页头 wrapper）已随 `sg-v2.2.0` 提供
>    （`kit/consumer.tsx`），后续迁移 PR 对齐。
> 3) `Toolbar` 家族（v1.8.0 起已发布，v2.1.0 已 pin）我们只做消费，不再另提重复草案；
>    想确认是否有 priority/folding/overflow 扩展计划。
> 4) 我们在 S3 里用到 sg `DropdownMenu` 的自定义 heading；上游 `Menu`（v1.10.0）
>    是否有分组标题（`MenuSectionHeading`）计划？（已确认：`sg-v2.2.0` 已提供
>    `MenuSectionHeading`，后续迁移对齐。）
> 5) Keel 侧原则不变：等上游版本/标签后再接，不 pin 未发布 commit；不在 Keel
>    本地重画样式；32 个 sg 已有组件只做消费迁移，不麻烦上游开 PR。
>
> 每个项的 Keel 真实用法、最小契约、测试与验收见
> `openspec/changes/keel-sg-component-migration/design.md` §9（快照为 v1.7.0
> 规划时点；当前 pin 与保留清单以同目录 `s3-b0-retained-upstream-register.md`
> 为准）。

## 4. Per-batch upstream wait gate (B0 establishes; every batch runs it)

Before starting and before merging each B1–B4 PR:

1. `env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY git ls-remote --tags https://github.com/jixoai/nsh-solid-glass.git`
2. `env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY gh release list -R jixoai/nsh-solid-glass --limit 10`
3. Ask `#NSH-Solid-Glass` whether any batch component family (or one of the
   remaining retained items) is under active upstream development.
4. If a family is active upstream: move it to the waiting register, do not
   migrate it against the current pin, do not duplicate upstream work, and do
   not pin an unreleased commit; the waiting task wording is
   “等上游版本/标签后再接，不 pin 未发布 commit”. The rest of the batch may
   proceed.
5. After a tagged release: a separate dependency-bump PR updates the pin (with
   NOTICE/`SG_VERSION`/gates/theme equivalence), then the waiting batch
   consumes it. **B0 does not bump the pin and opens no upstream issue/PR or
   session message.**
6. **B2 2026-12-21 result recorded here:** the gate listed `sg-v2.0.0` (breaking
   shell unification; no form-component impact; pin kept `sg-v1.11.1`) and
   open issue **#115** (Combobox controlled query/free-text/prefix). Owner
   decision: **Option 1 upstream waiting** — `combobox` moved to `WAITING`
   (frozen unchanged; S2-A lint opt-out remains as the single waiting
   exception) and the other 8 B2 form components migrated on pinned
   `sg-v1.11.1`. Lint exit gate: `--root web/src/ui/kit` clean after `select`
   migrates (select opt-out removed) with the `combobox.tsx` opt-out masked as
   the one waiting exception; `--root web` shows only the 2 recorded
   open-intelligent hits. `sg-v2.0.0` was released (breaking shell
   unification; no form-component impact) and is not pinned in B2. Upstream
   issue **#118** (OPEN P1: disabled states invisible on Checkbox/Radio/
   RadioGroup/NumberInput; Switch disabled label full brightness; label-less
   Switch stray divider) is recorded as a blocking upstream residual for
   disabled visuals; Keel-side label-less switch rows pass visible labels +
   `first` to suppress the divider stub; wrapper a11y is removed (visible
   label is the accessible name, no duplicate announcement); no Keel paint
   override/fork.

Commands used for this register (results in §1):

```bash
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  git ls-remote --tags https://github.com/jixoai/nsh-solid-glass.git
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  gh release list -R jixoai/nsh-solid-glass --limit 10
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  gh api repos/jixoai/nsh-solid-glass/releases/tags/sg-v2.2.0
```

## 5. No upstream action in B0

This B0 PR changes no `third_party/nsh-solid-glass` gitlink, opens no
upstream issue/PR, sends no session message, and edits no Keel issue. Owner
confirmation is required before any §3 briefing is sent.

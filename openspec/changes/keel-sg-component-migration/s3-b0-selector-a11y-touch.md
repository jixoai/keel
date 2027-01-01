# S3 B0.3 — selector / a11y / touch contract

Applies to every migrated kit component and its tests/harnesses. The B0
snapshot below was verified against the then-pinned `sg-v1.8.1` (`312ad02`)
its `src/sg/**` and its TUI a11y tree (no paint added). The current pin is
**`sg-v2.14.1`** (`443d92c46…`, annotated tag object `6edba2a9…`; patch on
`sg-v2.14.0`, 12 commits / 54 files +1859/−419: PR #217 NativeShell top-bar
brand in the main toolbar on every mode (`native-toolbar-brand`; sidebar
`TitleBar` pane keeps only the toggle + `sidebarHeader` slot;
`native-sidebar-brand` removed; `nativeToolbarBrandShown` all true; brand
wrapper `minWidth: 24` + title region 72 pt floor), Windows adaptive sidebar
band (`native-sidebar-header` padding 8, no `titleBar().left` read), internal
`src/sg/capsule.tsx` all-pill radius 996 for capsule `Btn`/`Button`/`IconButton`;
PR #216 `previewVariantState` + additive `syncStateToVariant` (default false);
`SG_VERSION` `"2.14.0"` → `"2.14.1"`; 1098 tests / 82 files; contract gate 985
self-checks; 281 components / 39 modules; theme/ and lint diffs empty); prior
pin `sg-v2.14.0` (`b28e1663…`, annotated tag `04fd3130…`; additive minor on
`sg-v2.13.2` + 35 commits / 118 files after `sg-v2.13.1`: PR #207 unified
shell header brand (`brandMode` `none`/`logo`/`full`, centered page title), PR
#210 `edgeFade`, PR #211 Liquid Glass nsh#9376 tuning, PR #208/#209 consumer
docs + icons; `SG_VERSION` `"2.13.1"` → `"2.14.0"`; `src/sg/index.ts` adds
`DEFAULT_BRAND_MODE` + `shellBrandMode`; 1070 tests / 81 files; catalog 140
Preview entries / 281 components / 39 modules; contract gate 950 self-checks);
prior pin `sg-v2.13.1`
(`989bed52…`, annotated tag `df0bbca7…`, 1 tag on `sg-v2.13.0`: PR #197
`feat-sg-testing-best-practice` consumer test-practice gate
(`scripts/check-test-practice.mjs` + `--self-test` 31 checks + `--root`
consumer mode, one app per test; upstream suite refactor to 1001 tests / 79
files) — patch; no `src/sg/**` product change except `version.ts` + tests);
`SG_VERSION` `"2.13.0"` → `"2.13.1"`; `src/sg/index.ts` diff empty; cumulative
delta `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558; 1001 tests /
79 files; catalog 140 Preview entries / 280 components / 39 modules; state
matrix 61/99/160; contract gate 804 self-checks; 1 tag on `sg-v2.13.0` — PR
#199 NativeShell Windows left-sidebar nav (no top strip, `ShellMode` drops
`"horizontal"`, `nativeToolbarBrandShown` 5→4), PR #195 NavPage official back
contract + conditional shell `BackHandler`; Keel: no call-site change, new
headless `web-extras` test proves Windows → left sidebar (skips honestly under
`--target tui`), smoke test asserts NavPage back contract, consumer
test-practice gate `--root .` clean after fixing 25 findings); prior pin
`sg-v2.13.0` (`379cf1c6…`, annotated tag `6562936b…`, PR #199 + PR #195);
prior pin `sg-v2.12.0`
(`fd32d9d7…`, annotated tag `88ed0b9c…`, 1 tag on `sg-v2.11.0`: PR #191
PreviewPanel bay scroll + additive `layer?: DialogLayer` container layer, PR
#192 `ChartStatCard`; delta 9 commits / 47 files +3166/−214; 731 tests / 78
files; state matrix 61/99/160; contract gate 782 self-checks); prior pin
`sg-v2.11.0` (`84603cc7…`, annotated
tag `d1cde3be…`, 1 tag on `sg-v2.10.0`: `Collapsible` framed/bare faces
(additive optional `variant`; `framed` default one panel face, row 8; `bare`
no root face, row 11), delta 11 commits / 53 files +884/−154; 717 tests / 77
files; catalog 139 Preview entries / 279 components / 38 modules; state matrix
60/98/158; contract gate 724 self-checks; Keel migrates 4 Card-hosted
settings.tsx disclosures to `variant="bare"`); prior pin `sg-v2.10.0`
(`33a7d74c…`, annotated tag `f751dba6…`, 1 tag on
`sg-v2.9.13`: progressive-blur regression fix (removes injected band-base
Views + breaking `rampBaseStyle` removal; host grounding via internal
`src/sg/ground.tsx`), SmallWindow floating-canvas material + whole-surface
`windowDrag`, Android always blur-less in nsh 0.11.1 (longbridge/nsh#8715) +
opaque non-native drawer/overlay fallback + `onBack` on all three shells,
public type change `SmallWindowTier` drops `"android"`, demo GitHub link +
additive `IconName` `github`; 4 PRs #181/#180/#179/#178 + #177 docs;
`SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts` diff empty (no new
export); delta 22 commits / 113 files +3563/−993; 715 tests / 77 files;
catalog 139 Preview entries / 279 components / 38 modules; state matrix
60/98/158; contract gate 705 self-checks; ai-parity 114 unchanged; contrast
gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no
Keel product call site for removed/changed symbols; Keel's own nsh pin
untouched); prior pin `sg-v2.9.13` (`9de0132c…`, annotated tag `e5c99ee1…`, 1
tag on `sg-v2.9.12`: SearchField accessible-name fallback (PR #174) — patch:
`fieldLabel()` trim chain, 715 tests / 77 files, contract gate 640, delta 5
commits / 23 files +138/−56);
prior pin
`sg-v2.9.12` (`b3fcc6c1…`, annotated tag `093b77a6…`, 1 tag on `sg-v2.9.11`:
SearchField + progressive-blur ramps (band masks, scroll-driven reveal, opaque
bases) — patch: new public consumer `SearchField` + progressive-blur rework,
715 tests / 77 files, contract gate 640 (rule (v) SearchField 598; rule (w)
ramps 640), ai-parity 114, theme/ and lint diffs empty; prior pin `sg-v2.9.11`
(`62da1213…`, annotated tag `8a8f6d24…`, 1 tag on `sg-v2.9.10`: nsh 0.11.1
runtime pin bump (docs/CI/chips-only) — patch: no production code, no public
API, no theme/motion change, no test-count change; 701 tests / 76 files
unchanged; contract gate 586; ai-parity 114); prior pin `sg-v2.9.10`
(`f4893915…`, annotated tag `5964a959…`, 1 tag on `sg-v2.9.9`: BubbleReactions
in-flow pill row + Sheet on the native Dialog layer — fix patch for
#167/#657, new `sheetWindowInset` export; 701 tests / 76 files; contract gate
586; ai-parity 114); prior pin `sg-v2.9.9`
(`b12d4e02…`, 1 tag on `sg-v2.9.8`: NativeShell Windows-strip and
phone-bottom-bar intent tests — test/docs-only patch; 688 tests / 75 files;
contract gate 539; did not contain the #167 Sheet/drawer fix — landed in
`sg-v2.9.10`); prior pin `sg-v2.9.8` (`05583e6f…`, annotated tag `aef0aa87…`,
1 tag on `sg-v2.9.7`:
lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner —
additive minor: new optional props `onItemIntent` on `AppShell`/`NativeShell`/
`UnifiedShell`, `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/
`testID` on `Btn`; demo lazy page/specimen loading + web bundle split; Solid
Glass web boot spinner; contract gate rule (s) adds 6 probes + 6 self-test
cases for `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks);
catalog 138
Preview entries / 278 components / 38 modules; 685 tests / 75 files; no new
barrel export, no breaking change, no public API prop removal, theme sha
unchanged, lint script unchanged, runtime nsh 0.11.0 unchanged); prior pin
`sg-v2.9.7` (`94b693a3…`, annotated tag `ffff65da…`, 1 tag on `sg-v2.9.6`:
public `PreviewPanel` over a host-owned plain-string catalog — additive minor:
new 38th public module `src/sg/preview/` exporting `PreviewPanel` + catalog
helpers/types (15 new value exports, 11 new type exports), demo adaptation,
contract gate rule (s) 533 self-checks; catalog 138 Preview entries / 278
components / 38 modules; 669 tests / 72 files; no breaking change, no public
API prop removal, theme sha unchanged, lint script unchanged, runtime nsh
0.11.0 unchanged); prior pin `sg-v2.9.6` (`b5a73e6f…`, annotated tag
`d5a15211…`, 1 tag on `sg-v2.9.5`: `sg-v2.9.6` consumer lint edges —
lint/docs-only: consumer lint `standard-select` hardened (type-only
imports/re-exports skipped; namespace imports/uses and
raw/named/aliased/multiline/wildcard re-exports flagged; ignore comment still
opts out; self-tests 7 → 28) + docs; only `src/sg/version.ts` moves, no new
barrel export, no public API prop; theme sha unchanged; runtime nsh 0.11.0
unchanged); prior pin `sg-v2.9.5` (`0fcff310…`,
2 tags on `sg-v2.9.3`: `sg-v2.9.4` Segmented radio semantics — behaviour-only
inside `Segmented`: root `role="radiogroup"`, each segment `role="radio"`
with `checked`, keyboard Left/Right/Space only, no Home/End — and
`sg-v2.9.5` recorded sg-v1.7.0 P3 test gaps closed (test/contract/docs-only +
SpotlightCard `-light` derived testID); no new barrel export, no public API
prop; theme sha unchanged; runtime nsh 0.11.0 unchanged); prior pin
`sg-v2.9.3` `4ae05404…`, patch stack on `sg-v2.9.1`:
`sg-v2.9.2` field/OTP cell contrast gate (script/docs-only) and `sg-v2.9.3`
Submenu keyboard verification (test/docs-only)); prior pin `sg-v2.9.1`
`0f81a895…`, additive patch on `sg-v2.9.0`: `ConfirmDialog`/`AlertDialog`
open with keyboard focus on the footer Cancel + optional `OverlayButton`
`ref`; the bundle from `sg-v2.4.2` also adds `GlassShortcutInput`,
`ModelSelector` slots/`renderOption`/controlled open,
`AIChatCommandView`/`aiChatCommandSlice`, `MessageScroller` virtual `List`
body and the `DecisionCard` protocol (37th module); prior pin `sg-v2.4.2`
`8a4b6b5f…`, additive
patch on `sg-v2.4.1`: IME/CJK composition gating — internal
`compositionGate()`, `Composer`/`PromptInput` refuse submit while composing or
in the turn a composition ends; additive `onCompositionChange`; prior pin
`sg-v2.4.1` `aa85fcdb…`, additive patch on `sg-v2.4.0`: AI Chat
View default attachment thumbnails — `AttachmentMedia variant="image"` + nsh
`Image` cover 28pt, spinner precedence, icon/onError fallback,
`attachmentThumbnailSource` module-only; prior pin `sg-v2.4.0` `ea1dc514…`,
additive minor on `sg-v2.3.2`: AI Chat View
public module + Preview entry, AI-elements consumer asks, lazy bar-frame fixes,
AI a11y follow-up; prior pin
`sg-v2.3.0` `eaa9a674…`, additive minor on `sg-v2.2.0`:
`GradientText`/`gradientTextStyle`, TitleBar height snapshot #141, a11y
coverage; prior pin `sg-v2.2.0`
`731782b0…`, additive minor on `sg-v2.1.1`: `SmallWindow` +
consumer components issue #135: `Item`/`ItemGroup`/`ItemSeparator`, `Listbox`,
`Status`, `PasswordInput`, `PageHeader`, `InputGroup` inline orientation,
`MenuSectionHeading`; theme sha unchanged; nsh 0.10.1 unchanged; no breaking
API; prior pins `sg-v2.1.1` `44deada9…`, `sg-v2.1.0` `a5e55c8d…`,
`sg-v1.11.1` `fa024ff6…` and v1.10.1 `825d6e92…`);
the v1.10.0 additive `Editor`/`RichEditor`/`TextView`, `SplitView`/`DockArea`/
`NavStack`/`NavPage`/`TitleBar`, Accordion parts and `Menu` + Input/Textarea
host-prop follow-ups, the v1.10.1 contrast/platform-layout follow-ups, the
v1.11.0 `PageStack` clone anchor (`cloneTop`/`settleSelection`) and `Command`
props (`onCancel`/`autoFocus`/`loading`/`searchPrefix`/`searchSuffix`), and the
v2.0.0/v2.1.0 shell unification (AppShell `fullBleed`→`fill`, `sg-shell-fill`,
HUD primitives, visible disabled states, `GlassSwitch accessibilityLabel`,
Combobox parity #115) do not change these selector rules for the B1–B4 set
(NavStack/NavPage remain exported — see the retained register; they are still
not migrated; the new `Command`/Combobox props leave the selector surface
unchanged except `combobox` is now a migration candidate, not yet migrated).
`sg-v2.1.1` adds only the RingMeter HUD primitive and the Windows framed Mica
demo fix (no form/overlay/shell selector change); `sg-v2.2.0` adds the
`SmallWindow` layout, the consumer module (new `Item`/`Listbox`/`Status`/
`PasswordInput`/`PageHeader` roles: `role="button"`, `role="listbox"`/
`role="option"`, `role="status"`, plus `MenuSectionHeading` `role="header"`)
and `InputGroup` inline orientation — the B1–B4 selector rules for already
migrated components are unchanged, and the new modules are not consumed by
Keel in the bump (their selector contracts belong to the migration PR).

## 1. Rule summary

1. **Preserve roles, accessible names, expanded/selected/checked/disabled
   state.** A migration may not silently drop an accessible name or role.
2. **Use sg's own testID when sg has it** (`id:<testID>`) for
   press/waitFor/shows. For `app.accessibility()` assertions, resolve by
   role/accessible name (`role:<role>[<name>]`/`label:<name>`): the Linux TUI
   does not expose every testID-bearing part (observed for Select) through
   `accessibility(id:...)`, while `id:` still drives press/waitFor. When sg
   exposes only a wrapper testID (Input/Textarea `${testID}-field`, Combobox
   wrapper + `inputTestID`), keep both.
3. **When sg has no testID** (Label, Checkbox, Switch, RadioGroup/Radio,
   Separator, Progress, Empty child parts, menu items), choose one of:
   - **migrate the selector** to the localized label/text/role the user sees
     (`label:<name>`, `role:checkbox[<name>]`, `role:tab[<name>]`,
     `text:<localized text>`), or
   - **a no-paint layout wrapper** that carries only `testID` and a11y
     attributes (`View testID=... style={{}}`/layout only, no colour, surface,
     ink, border, radius, shadow, typography, motion or geometry override), or
   - **an explicit Owner residual** recorded in the batch PR when neither is
     safe (never a styled copy).
4. **No paint for a selector.** A stable test selector never justifies Keel
   colour/surface/style on an sg component or its parts.
5. **Touch:** do not wrap/resize/paint sg controls to force a 44px target.
   Evaluate sg's own touch behaviour, record the accepted delta and require
   phone verification in the batch evidence (`390` reachable press target);
   layout-only wrappers may add spacing only if they add no paint.
6. **TUI + web parity:** a batch updates its TUI/web tests to the sg contract
   in the same PR; gallery/preview entries use sg's API.

## 2. sg-v1.8.1 selector surface observed by B0 (snapshot; current pin is sg-v2.14.1; Segmented's row changed at sg-v2.9.4)

| Component | testID on sg? | role / accessible name | state exposed | Recommended test selector |
|---|---|---|---|---|
| `Input` | `testID` on inner input; wrapper `${testID}-field` | input, `accessibilityLabel` (default placeholder in adapter) | `disabled`, `accessibilityState.invalid` (web aria-invalid; TUI node does not print invalid) | `id:<testID>` / `label:<label>` |
| `Textarea` | same (`testID` + `${testID}-field`) | input, `accessibilityLabel` | `disabled`, invalid state | `id:<testID>` / `label:<label>` |
| `Select` | `testID` on trigger; no `inputTestID` | `combobox`, `accessibilityLabel` (required), `value` = chosen title, `expanded` | `disabled`, `expanded`, `value` | `role:combobox[<name>]` for a11y; `id:<testID>` for press/waitFor |
| `Combobox` | wrapper `testID`, inner `inputTestID` | `combobox`, `accessibilityLabel` (required), `value` | `disabled`, `expanded`, `value` | `id:<inputTestID>` / `label:<name>` |
| `Checkbox` (`GlassCheckbox`) | **none** | `checkbox`, name from `label` (accessibleLabel = label) | `checked` ("true"/"false"/"mixed"), `disabled` | `role:checkbox[<label>]` / `label:<label>` or no-paint wrapper |
| `Switch` (`GlassSwitch`) | **none** | `switch`, name from `label` | `checked`, `disabled` | `role:switch[<label>]` / `label:<label>` or no-paint wrapper |
| `RadioGroup` + `Radio` | **none** | `radiogroup` (accessibilityLabel), each `radio` named by `label` | `selected`/`checked`, `disabled` | `role:radiogroup[<group>]`, `role:radio[<label>]` |
| `Label` | **none** | no role, no accessibilityLabel; renders text + `*` | – | wrapper testID or `text:<label>` (never `label:`) |
| `Separator` | **none** | no role, no label; optional text | – | `text:<label>` / wrapper testID |
| `Empty` | wrapper `testID`; **no `accessibilityLabel` prop** | no role; accessible name = joined text (`title + description`) | – | wrapper testID + accessible name via no-paint wrapper; parts by `text:` |
| `Skeleton` | `testID` | hidden from AT (`accessibilityElementsHidden`) | – | `id:<testID>` (test-only); label needs no-paint wrapper |
| `Progress` (`GlassProgress`) | `testID` | `progressbar`, name from `label` | `value` (0–100) | `id:<testID>` / `role:progressbar[<label>]` |
| `Spinner` | `testID` | `progressbar`, `accessibilityLabel` (default "Loading"; `decorative` hides) | – | `id:<testID>` / `label:<label>` |
| `Tabs` | root `testID`; per-item `item.testID` (v1.7.2+) | `tablist` + `tab` named by item label | `selected`, `disabled` | `id:<root>` / `role:tab[<label>]` |
| `DropdownMenu` / `ContextMenu` | popup `testID` only; `MenuAction` rows have **no per-item testID** | menu/menuitem named by `label`; trigger keeps its role + `expanded` | `expanded`, `checked`, `disabled`, `destructive` paint | trigger by its own label/id; item `role:menuitem[<label>]`; custom `MenuItem` children may carry item testID/a11y |
| `Dialog` | root `testID` (+ `-panel`, `-body`) | `dialog` role; accessible name/description from `title`/`description`; **no `accessibilityLabel` prop** | open/close | `id:<testID>`; titleless cases need title/description migration or residual |
| `Card`, `CardTitle`, `CardDescription` | `testID` (title/description since v1.7.1) | card text; `onPress` adds press | `selected` | `id:<testID>` |
| `Alert` | `testID` | `alert`, `accessibilityLabel?` | – | `id:<testID>` |
| `Avatar` | `testID` | `accessibilityLabel ?? name` | – | `id:<testID>` |
| `Sheet` | `testID` | `accessibilityLabel ?? title ?? closeLabel` | open/close | `id:<testID>` |
| `Tooltip` | `testID` wrapper | bubble `accessibilityLabel` | open/close | `id:<testID>` / `label:<label>` |
| `ScrollArea` | `testID` | scroll view `accessibilityLabel` | – | `id:<testID>` |
| `Segmented` | root `testID` + per-item `testID` | sg-v2.9.4+: root `radiogroup` named by `accessibilityLabel`; each segment `radio` named by its visible label (sg-v1.8.1 snapshot: `tablist` + tab names) | sg-v2.9.4+: `checked` (`"true"`/`"false"`), `disabled` (snapshot: `selected`/`disabled`) | `id:<testID>` / `role:radio[<label>]` (was `role:tab[<label>]`) |
| `Breadcrumb` | `testID` | `navigation` + item buttons named by label | current = location | `id:<testID>` / `role:button[<label>]` |
| `Collapsible` | `testID` | trigger `button` named `accessibilityLabel ?? title`, `expanded` | `expanded`, `disabled` | `id:<testID>` / `role:button[<title>]` |
| `Table` | `testID`; `TableRow` has optional `testID`; parts via wrappers | table/columnheader/cell roles (nsh/base) | `selected` on row | `id:<testID>` / `role:cell[...]` |

Shared helpers live in `web/src/ui/kit/test/sg-test-helpers.ts`
(`sgId`, `sgLabel`, `sgRole`, `sgText`, `sgWithin`, `sgA11y`, `sgName`,
`sgRoles`, `sgChildByRole`, `sgStateOf`, `sgStateSummary`, `sgPressFirst`).
`web/src/ui/kit/components/s3-b0-prereq.test.tsx` + `harness-s3-b0-prereq.tsx`
pin this table against the pinned sg surface on the TUI target.

## 3. Review-audit pressure points (B0 re-audit, origin/main `82616bbc`)

Method: AST scan of product `web/src/**` excluding `web/src/ui/kit/**`,
`web/src/open-intelligent/**`, `*.test.*`, `*.harness.*`, `harness-*`; counts
are opening-tag occurrences (`custom a11y` = `accessibilityLabel` whose value
differs from the visible `label`/`title` or has no visible label/title).

| Component | Tags / files | `accessibilityLabel` sites (files) | Custom a11y | `testID` sites | Batch |
|---|---|---|---|---|---|
| `Empty` | 48 / 20 | 48 (20 files) — **all 48** | 48 | 38 (18 files) | B1 |
| `EmptyMedia` / `EmptyTitle` / `EmptyDescription` / `EmptyContent` | 42/17, 47/19, 51/19, 32/17 = **172 refs / 22 files** | – | – | part testIDs: 3 (`image-config-reason`, `unsupported-title`, `unsupported-reason`) | B1 |
| `Skeleton` | 85 / 19 | 59 (16 files) | 59 | 12 | B1 |
| `Checkbox` | 12 / 7 | 9 (4 files) | 8 | 12 | B2 |
| `Switch` | 10 / 7 | 9 (6 files) | 8 | 10 | B2 |
| `Dialog` | 37 / 15 | 3 (3 files) | 3 | 37 | B4 |
| `DropdownMenu` (root) | 5 / 5 | 5 (5 files) | 5 | 4 | B4 |
| `ContextMenu` (root) | 6 / 2 | 6 (2 files) | 6 | 1 | B4 |
| `DropdownMenuItem` / `ContextMenuItem` | 13 / 18 | 0 | – | 4 / 9 | B4 |

Planning review-audit numbers (`Empty` 46, `Skeleton` 57, `Checkbox` 3,
`Switch` 5, `Dialog` 2, `DropdownMenu` 5, `ContextMenu` 2, 157 compound refs)
were an earlier review snapshot; the B0 re-audit above is measured on
`origin/main 82616bbc` and is the count the batches own (a batch records its
exact active list in its PR; call sites move as S2 widgets land).

Exact site lists (B0 re-audit):

- **Checkbox custom a11y (8)**: `board/page.tsx:600`, `board/task.tsx:1309`,
  `settings.tsx:2875,4475,4601,4816`, `work-navigation.tsx:694,705`
  (plus `board/page.tsx:573` where a11y equals the label).
- **Switch custom a11y (8)**: `board/automation.tsx:174,258`,
  `board/sync.tsx:635`, `composer-commands.tsx:319`, `settings-skills.tsx:605`,
  `settings.tsx:874,5534`, `system-bar.tsx:222` (plus `settings.tsx:5346`
  equal).
- **Dialog custom a11y (3)**: `command-palette.tsx:336`, `model-picker.tsx:496`,
  `surfaces/mcp-app/view.tsx:786`. (`command-palette.tsx` is also the one
  titleless/no-close Dialog — B4.1 spike.)
- **DropdownMenu root a11y (5)**: `app-chrome.tsx:230`,
  `books/accounts.tsx:759`, `books/bots.tsx:390`, `books/teams.tsx:549`,
  `session-list.tsx:345`.
- **ContextMenu root a11y (6)**: `session-list.tsx:376`,
  `work-navigation.tsx:459,770,1128,1624,1663`.
- **Empty child-part testIDs (3)**: `surfaces/image/index.tsx:858`
  (`EmptyDescription`), `surfaces/unsupported/index.tsx:59,60`
  (`EmptyTitle`/`EmptyDescription`); all other Empty parts have none.

## 4. Per-batch strategy (no re-deciding in B1–B4)

| Batch | Selector strategy | Touch / a11y notes |
|---|---|---|
| **B1** | `Empty` is **TA** with a no-paint wrapper: wrapper carries `testID`, `accessibilityLabel` (48 sites) and role only if A11y review finds it safe; `EmptyMedia/Title/Description/Content` data props (`icon`/`title`/`description`/`action`/`children`); the 3 part testIDs move to the wrapper/child `testID` or `text:` selectors. `Skeleton` a11y (59 sites) via a no-paint wrapper or label/role selector; `testID` (12) stays. `Separator` (19 sites, no a11y/testID) → `text:`/wrapper; `Label` (6) → wrapper/`text:`; `Kbd` (3) → adapter composes sg `Kbd`s + text; `Spinner` keeps testID/a11y; `Avatar` keeps testID/a11y; `Alert` keeps testID; `Card` keeps testID + CardTitle/Description testID. | Card `size="sm"` (14 tags / 10 files) removed → accepted sg padding delta; Spinner numeric sizes → 13/17/22 buckets (14/16 delta); Avatar numeric sizes → nearest token; Progress 0–1 → ×100; no sg touch override. |
| **B2** | `Checkbox`/`Switch` row: keep `testID` (12/10 sites) via **testID-only no-paint wrapper** (no wrapper a11y — no duplicate announcement) and migrate the 9/9 a11y sites (Checkbox 9, Switch 9; 8 custom each) to the **visible label as the accessible name**; custom a11y names dropped (sg has no `accessibilityLabel` prop; upstream parity request recorded). Label-less Switch product sites (board automation/sync) gained visible labels from existing i18n + `first` (no 46px divider stub). Selectors use `id:<testID> >> role:checkbox|switch` or `role:checkbox/switch[<visible label>]`. `RadioGroup` 3 testIDs → no-paint wrapper (existing outer View) or role selector. `Select` keeps 54 testIDs; `Combobox` keeps testID/inputTestID; `Input`/`Textarea` keep testID (+`-field`). `Field` drops `accessibilityLabel` group label. `NumberInput` has 0 product sites — gallery/harness selectors migrate to `label:`. | `ui-alignment` rules for the old shells are replaced by sg's field frames; B2 removes the select consumer-lint opt-out, leaving only the frozen `combobox.tsx` waiting exception (see `s3-b0-lint-baseline.md`). Touch: `height` (59 Input / 39 Select / 1 Combobox) and `optionStyle` (3) are accepted sg 30/36 deltas with phone verification; `Field orientation="horizontal"` (2) migrates to a row layout. Upstream #118 disabled visuals recorded as blocking residual. |
| **B3** | `Tabs` 8 files / 133 symbols: root testID + per-item `item.testID` (v1.7.2 available now), `role:tab[<label>]`; `TabsContent` deleted → conditional panel. `Segmented` keeps testIDs/`role:tab` (since `sg-v2.9.4` the runtime role is `radiogroup`/`radio` + `checked`). `Breadcrumb` `items` + `text:`/`role:button`; `Collapsible` trigger `role:button[<title>]`/testID, 26 product trigger refs migrate. `ScrollArea` keeps testID (27) + accessibilityLabel (21); `Table` keeps testID (5) + accessibilityLabel (8), row/cell selectors per `table-geometry`. | `ScrollArea` vertical-only (no product horizontal usage); `Table` `columns`/`bare` spike vs sg Table/`DataTable`; `table-layout.ts` wrapper keeps no paint. |
| **B4** | `Dialog` 37 testIDs + root `testID` (+`-panel`/`-body`); 3 custom a11y sites migrate to title/description (command-palette titleless spike) or no-paint wrapper/residual. `DropdownMenu`/`ContextMenu`: trigger label/id + `role:menuitem[<label>]`; custom `MenuItem` children can carry item testID/a11y (4 DropdownMenu items, 9 ContextMenu items); the 5/6 root `accessibilityLabel` become accepted residual / label-on-trigger + item labels (design §3.1). `Sheet` keeps 26 testIDs; `AlertDialog` keeps `-confirm`/`-cancel` testIDs; `Command`/`Tooltip` keep testID + a11y. Toolbar overflow block: trigger keeps `id`/label; menu items by role/label. | `margin` removed; `onOpenChange.reason` accepted residual; menu-level a11y residual; no Keel modal paint; toolbar 44×44 tests stay green. |

## 5. Touch contract

- Do **not** scale, pad or paint sg controls to fake a 44px target (the
  `touchStyle()`/`touchTargetStyle()` calls in existing product screens were
  Keel-shell helpers; B1–B4 migrate them out of sg components or keep them on
  a **layout-only wrapper** that adds no paint, and record the accepted delta).
- Where a phone press target sits under 44px, the batch records the measured
  box in its 390 evidence and requires phone reachability verification; the
  `toolbar-followup` 44×44 TUI/web test must stay green through the migration
  (the S1/S2 adapters currently keep the floor; B4's toolbar-block migration
  must not regress it).
- No new `height` prop on sg components; a batch that needs spacing uses layout
  wrapper/gap/token, not geometry overrides.

## 6. Guard cross-reference

`scripts/sg-no-style-override.mjs` rejects Keel paint helpers and raw paint keys
on sg components for every module that consumes the barrel; the 8 S1/S2-A
modules keep their recorded exceptions. `scripts/kit-disposition.mjs` guards the
47-module inventory/barrel/dual-export invariants. Both run with `--self-test`.

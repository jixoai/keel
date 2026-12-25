# Design — keel-sg-retained-migration

Pinned surface: **`sg-v2.2.0`** (`8aab89aa…` → `731782b0…`). Owner as-is rule
(2026-12-19) applies: no Keel surface/ink/geometry/radius/shadow override, no
dual export, no compatibility facade where a direct sg export exists. The
register (`openspec/changes/keel-sg-component-migration/s3-b0-retained-upstream-register.md`
§2.1) explicitly defers these moves to this separate migration PR.

## 1. Audited upstream contracts (sg-v2.2.0 source)

- `src/sg/kit/consumer.tsx` (issue #135):
  - `Item({title, description?, leading?, trailing?, icon?, selected?,
    disabled?, onPress?, accessibilityLabel?, testID?, style?})` — pressable
    row `role="button"`, `accessibilityState.selected/disabled`, 44pt
    `minHeight`, selected pane / hover / press / focus ring; `ItemGroup({title?,
    children, style?, testID?})` (`role="group"`, heading `role="header"`);
    `ItemSeparator({style?, testID?})`.
  - `Listbox({items: ListboxItem[], value: string|string[]|null, onChange,
    multiple?, accessibilityLabel: string, disabled?, testID?, style?, empty?})`
    — inline `role="listbox"`, options `role="option"` with `accessibilityLabel`
    = label and `accessibilityState.selected/disabled`; arrows clamp at the
    ends (no wrap), Home/End jump, Enter/Space choose the focused option
    (single id; multiple toggles array), disabled options skipped; groups from
    adjacent `item.group`; selected row wears the shared selected pane and a
    check icon; empty line or `empty` element.
  - `Status({label, tone?: ok|warn|bad|muted|busy, detail?, size?: sm|md,
    accessibilityLabel?, testID?, style?})` — `role="status"`, busy
    `accessibilityState.busy` + polite live region, decorative dot
    (`testID-dot`) hidden from AT.
  - `PasswordInput({value, onChange, placeholder?, disabled?, error?, invalid?,
    size?: sm|md, labels?: {reveal?, hide?}, accessibilityLabel?, testID?,
    style?})` — controlled masked kit `Input` + eye/eye-off `IconButton` in
    trailing slot (`testID-reveal`, label flips, `selected` while revealed);
    internal uncontrolled `revealed` state; error line renders when `error` set.
  - `PageHeader({title, description?, eyebrow?: string|JSX.Element, leading?,
    actions?, style?, testID?, titleTestID?})` — pure layout; `containerQuery`
    stacks actions below the title under 520pt; title `role="header"` level 1.
- `src/sg/kit/ai.tsx`: `InputGroup({children, orientation?: "stacked"|"inline",
  disabled?, style?, testID?})`; `orientation="inline"` = 36pt one-row frame
  (paddingHorizontal 11, gap 8, borderless 34pt/14pt input via internal
  `InputSurface`); no `size`/`height`/`invalid`/`accessibilityLabel` on frame.
  `InputGroupInput({value: string (required), onChange, placeholder?, disabled?,
  accessibilityLabel?, testID?, onSubmit?, style?})`; `InputGroupTextarea`
  (controlled, grows, `maxHeight?`); `InputGroupAddon({align?, children?,
  style?})` (no testID/a11y); `InputGroupButton({icon, label required, onPress?,
  disabled?, loading?, variant?, testID?})` → `IconButton size="sm"` icon-only
  (label is the accessible name, not visible text); `InputGroupText({children?:
  JSX.Element, style?})`.
- `src/sg/kit/overlays.tsx`: `MenuSectionHeading({label, style?, testID?})` —
  muted non-focusable `role="header"` level 3 row.

## 2. Module dispositions

| Keel module | Disposition | Mapping / deleted legacy | Recorded gaps / decisions |
|---|---|---|---|
| `status` | DR (`export { Status }`) | `Status`: Keel tones `neutral/primary/success/warning/destructive/info` → sg `muted/ok/ok?` — NOT aliased: alpha zero-compat drops the Keel tone names and call sites/harness use sg's `ok/warn/bad/muted/busy`; `dotStyle`/`labelStyle` dropped (paint overrides), `detail`/`size` are sg additions. | 0 product call sites. The harness/gallery/preview move to sg tones. |
| `password-input` | DR (`export { PasswordInput }`) | sg controlled `value`/`onChange`; internal reveal state; `error`/`invalid`/`size`/`labels`; `testID-reveal`. Deleted: `PasswordInputToggle`, uncontrolled `defaultValue`, `visible/defaultVisible/onVisibleChange`, `onValueChange`, `onSubmit`, `autoComplete`, `maxLength`, `readonly`, `autoFocus`, `children` replacement, `inputTestID`/`toggleTestID` (sg uses `testID` + `-reveal`), `height`. | 0 product call sites. Kit harness migrates to controlled `value` + `onChange` and asserts reveal flips labels. |
| `listbox` | DR (`export { Listbox }`) | sg data `items: ListboxItem[]` (`id/label/description?/icon?/disabled?/group?`), `value`/`onChange`, `multiple`, `disabled`, `empty`, `testID`, `accessibilityLabel`. Deleted value exports: `ListboxItem` (was component), `ListboxGroup`, `ListboxGroupLabel`, `ListboxItemIndicator`, `ListboxSeparator`; types `ListboxChangeDetails/Reason/Source/Activation/Orientation/Group*/Item*/Separator*` removed. | 0 product call sites. Recorded gaps (Keel-only, not re-added): loop/wrap (sg clamps), readOnly, deselectable, horizontal orientation, activation automatic/manual, typeahead, Shift range, Cmd/Ctrl+A, per-part testIDs, function children. Upstream request note: these are not blockers for any product site (no callers). |
| `item` | DR (`export { Item, ItemGroup, ItemSeparator }`) | sg data API `title/description/leading/trailing/icon/selected/disabled/onPress/accessibilityLabel/testID`. Deleted: `ItemMedia`, `ItemContent`, `ItemTitle`, `ItemDescription`, `ItemActions`, `ItemHeader`, `ItemFooter`, `variant`, `size`, `selectable`, `role="list"`/`li` semantics. | 0 product call sites. sg row is 44pt min-height, 10/8 padding, 13/11.5pt text, pressable `role="button"`; old static list family collapsed to sg's pressable row (accepted). `ItemGroup` is `role="group"` with optional heading; no `ItemMedia` slot (the sg row has `leading`/`icon`). |
| `input-group` | DR (`export { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput, InputGroupText, InputGroupTextarea }`) | sg `orientation="inline"` for form rows; `InputGroupInput` strict controlled; addon align same four names; `InputGroupButton` sg contract (icon+label icon-only); `InputGroupText` children type is `JSX.Element` (strings must be wrapped, e.g. `<Text>`). Deleted: `size` ladder (`sm/default/lg/field`), `height`, `invalid` frame, group `accessibilityLabel`, `InputGroupButtonSize`, visible-label group button (`InputGroupButton` old rendered Button label), `InputGroupInput` `defaultValue`/`masked`/`maxLength`/`readonly`/`autoFocus`/`submitBehavior`/`autoComplete`, `InputGroupTextarea` `rows`/`defaultValue`/`maxLength`/`autoFocus`. | Product call sites (audited 4 files / 9 instances): settings-credential service-key (masked+invalid+maxLength+save button) → kit `Input` (sg Input) with `masked`/`invalid`/`disabled`/`maxLength` + `trailing` sg `Button`; settings.tsx provider/model inputs (2 sites) → sg `InputGroup orientation="inline"` + `InputGroupInput` + `InputGroupAddon` + sg `Button` (visible 添加模型 label) where Enter submit works; provider-add search → sg `InputGroup orientation="inline"` + `InputGroupInput` (autoFocus gap: drop or migrate to kit `Input` with `icon="search"` and `autoFocus`). We will use kit `Input` with `icon="search"`, `autoFocus`, `size="md"` for search to preserve autoFocus behavior (sg Input host props include autoFocus; 36pt vs old 34, accepted). accounts/bots plaintext key fields (3 sites, readonly+mono) → kit `Input` (sg Input) with `readonly` + `trailing` sg copy `Button` (mono font delta accepted); account-create-password + account-reset-password (2 sites) → sg `InputGroup orientation="inline"` + `InputGroupInput` + `InputGroupAddon` + sg `Button` regenerate. Frame `invalid`/group `accessibilityLabel`/`size` gaps recorded; touch 44pt delta accepted (sg 36pt). |
| `nav-stack` | DR (`export { NavStack, NavPage, createNavStack, PageHeader }`) | sg `NavStack` requires `state` (no `initialRoutes`); `NavPage` is base with `header`, `testID` and host props (no `title`/`headerRight`); `createNavStack` from nsh/base; `PageHeader` from sg consumer. Deleted: Keel `NavStack`/`NavPage` adapters, `NavPageSlot` context, `NavPageHeader`, Keel 48px painted header bar, `PageHeader` legacy props `right/above/back/backLabel/title accessor`. | 0 product call sites. Kit harness/manifest/preview now build a page header from sg `PageHeader` (`title`/`leading` back `IconButton`/`actions`) and pass `header=`. `PageHeader` becomes its own kit manifest/preview entry. |
| `MenuSectionHeading` | sg primitive consumed in `toolbar.tsx` | `OverflowHeading` hand-rolled `Text` (B4 §3.1 exception) replaced by sg `MenuSectionHeading`; deletion condition from B4 satisfied. | No new kit public export beyond toolbar usage (sg MenuSectionHeading imported through `solid-glass` in toolbar.tsx); kit manifest `DropdownMenu` remains native `items: MenuAction[]`; no hand-rolled headings remain. (If dropdown-menu.tsx exposes MenuSectionHeading later, separate.) |

## 3. Disposition counts

Before: consumed=40, migrating=2 (`combobox`, `nav-stack`), retained=5,
waiting=0. After: **consumed=46, migrating=1 (`combobox`), retained=0,
waiting=0**. `scripts/kit-disposition.mjs` `RETAINED` registry becomes empty
(kept as an evolvable empty registry), `LEGACY_COMPOUND_EXPORTS` extended for
migrated modules.

## 4. Verification and evidence

- Tests: `input-group.test.tsx` (inline 36pt frame, addon focus/button, submit,
  disabled, gap docs), `p1-coverage.test.tsx` (PasswordInput controlled +
  reveal labels, Status role/tone/busy/dot hidden), `p1-batch2.test.tsx` (Item
  role/accessibility/selected/disabled/leading/trailing + ItemGroup/heading +
  ItemSeparator), `p1-batch3.test.tsx` (Listbox single/multiple/keyboard
  clamp/Home/End/groups/disabled/empty), `p0.test.tsx` (NavStack state/onChange
  event/PageHeader title+leading+actions, custom header), toolbar-followup
  (MenuSectionHeading header instead of hand-rolled text), plus affected
  product screen suites (settings-models, settings-provider-add, books
  accounts/bots).
- Gates: `nsh check` web+kit, `nsh test` kit + affected TUI/web shards,
  `kit-disposition`, `sg-no-style-override`, `solid-glass-imports`,
  `kit-imports`, `gen-registry --check`, `pages-coverage --check`,
  `theme-stock-equivalence`, `ui-alignment`, `kit-size-lint`/`icon-lint`,
  `preview-boundary`, `web-tests-shards --check`, `site/check-citations`
  (1506), `site/parity`, `git diff --check`, `s3-evidence-template --check`.
- Evidence: script-generated under
  `openspec/changes/keel-sg-retained-migration/evidence/<date>-retained-migration/`
  (before = base packaged web, after = head packaged web): kit component pairs
  for Status/PasswordInput/Listbox/Item/ItemGroup/InputGroup/NavStack/
  PageHeader/MenuSectionHeading, affected product screen pairs (settings,
  settings-models, identity/accounts, bots dialog harness where harness-based),
  matrix 390/768/1024/1440 × light/dark, assertions non-vacuous (before/after
  differ on changed surfaces), `UNCOVERED=0`, `sourceDirtyAtCapture=[]`.

## 5. Accepted deltas / residuals (to be confirmed by implementation)

- Status tone set changes to sg's `ok/warn/bad/muted/busy` (info/primary/
  destructive/success/neutral names dropped; no product call site).
- PasswordInput reveal is uncontrolled internal state (no `visible` prop);
  `testID-reveal` replaces `toggleTestID`; `defaultValue`/`onValueChange`/
  `autoComplete`/`maxLength`/`readonly`/`autoFocus`/`onSubmit`/`children` drop.
- Listbox loses Keel keyboard extras and compound parts; single/multiple +
  keyboard clamp/Home/End/Enter/Space + groups/empty/disabled remain.
- Item becomes a pressable row family (`role="button"`), no compound parts or
  `variant`/`size`; `ItemGroup` `role="group"` + heading.
- InputGroup frame fixed 36pt inline (old 34/field + 44 touch floor dropped);
  `invalid`/group `accessibilityLabel`/`InputGroupInput` masked/readonly/
  maxLength/autoFocus/submitBehavior and label-visible group button have no
  sg counterpart, handled by call-site migration to sg `Input`/`Button` and
  recorded as gaps; `InputGroupButton` sg is icon-only.
- PageHeader is sg's pure layout header (no back/above/right props; the harness
  owns its back `IconButton` via `leading`); NavPage no longer auto-renders a
  desktop header — callers pass `header`.
- MenuSectionHeading typography/padding are upstream's (10.5pt/600, 9/8/3),
  replacing B4's hand-rolled 11pt/600 heading.

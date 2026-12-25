# Proposal — keel-sg-retained-migration (S3 retained-5 + PageHeader/PageHeader on nav-stack + MenuSectionHeading)

Refs: #528. Companion change: `keel-sg-component-migration` (S3 B0–B4 and
`s3-b0-retained-upstream-register.md` §2.1). Separate migration PR (not a pin
bump): the pin stays `sg-v2.2.0` (`8aab89aa…` → `731782b0…`).

## Why

The `sg-v2.2.0` bump shipped the upstream counterparts of the five retained kit
modules and `PageHeader`/`MenuSectionHeading` (issue #135, PR #136,
`src/sg/kit/consumer.tsx` + `InputGroup` `orientation: "inline"` in
`src/sg/kit/ai.tsx` + `MenuSectionHeading` in `src/sg/kit/overlays.tsx`). The
register §2.1 requires a separate migration PR that moves the 5 retained
modules (`input-group`, `item`, `listbox`, `password-input`, `status`) and the
`PageHeader` residual on `nav-stack` onto those upstream counterparts, removes
the `RETAINED` entries as each migrates and leaves `nav-stack` as a consumed
module (`PageHeader` was its last Keel-owned residual). It also replaces the
B4 hand-rolled overflow-menu section heading with the shipped
`MenuSectionHeading`.

## What Changes

- **`status.tsx`** → direct re-export of sg `Status` (data props `label`,
  `tone: ok|warn|bad|muted|busy`, `detail?`, `size?`, `accessibilityLabel?`,
  `testID?`). Keel tone aliases (`neutral/primary/success/warning/destructive/
  info`) and `dotStyle`/`labelStyle` are deleted (alpha zero-compat); 0 product
  call sites (kit harness/gallery migrated).
- **`password-input.tsx`** → direct re-export of sg `PasswordInput` (controlled
  `value`/`onChange`, `masked` internal reveal toggle, `error`/`invalid`,
  `size`, `labels`, `accessibilityLabel`, `testID` + `-reveal`). Keel
  `PasswordInputToggle`, uncontrolled/visible/atomic props and extra
  pass-throughs are deleted; 0 product call sites (kit harness/gallery
  migrated).
- **`listbox.tsx`** → direct re-export of sg `Listbox` (data `items`:
  `ListboxItem[]`, single/multiple `value`, `onChange`, `multiple`, `disabled`,
  `empty`, `testID`, `accessibilityLabel`). Keel compound parts
  (`ListboxItem/Group/GroupLabel/ItemIndicator/Separator`) and Keel-only
  keyboard/selection capabilities (loop, readOnly, deselectable, horizontal
  orientation, automatic activation, typeahead, Shift/Cmd+A) are deleted;
  gaps recorded. 0 product call sites (kit harness/gallery migrated).
- **`item.tsx`** → direct re-export of sg `Item`/`ItemGroup`/`ItemSeparator`
  (data props `title`/`description`/`leading`/`trailing`/`icon`/`selected`/
  `disabled`/`onPress`, `ItemGroup.title`). Keel compound parts
  (`ItemMedia/Content/Title/Description/Actions/Header/Footer`) and
  variants/sizes are deleted; 0 product call sites (kit harness/gallery
  migrated).
- **`input-group.tsx`** → direct re-export of sg `InputGroup` family
  (`orientation: "stacked"|"inline"`, `InputGroupInput/Textarea/Addon/Button/Text`).
  Keel `size`/`height`/`invalid` frame ladder, `InputGroupButtonSize`, and the
  visible-label InputGroupButton are deleted. Product call sites migrated to
  sg `InputGroup orientation="inline"` + sg `Button` inside `InputGroupAddon`
  where the call site needs a visible label, and to kit `Input` (sg `Input`
  with `masked`/`trailing`/`invalid`/`readonly`) where sg InputGroupInput
  lacks those contracts (recorded gaps).
- **`nav-stack.tsx`** → direct re-export of sg `NavStack`/`NavPage`/
  `createNavStack` and sg `PageHeader` (`title/description/eyebrow/leading/
  actions`, stacks under 520 pt). The Keel 48px painted header bar and
  `NavPageSlot`/`NavPageHeader` adapter are deleted; 0 product call sites
  (kit harness/gallery migrated to build a page header with sg `PageHeader`).
- **`MenuSectionHeading`**: `toolbar.tsx`'s hand-rolled `OverflowHeading` text
  (B4 §3.1 deletion condition) is replaced by the shipped sg
  `MenuSectionHeading`.
- **Kit disposition**: `RETAINED` removed entirely; `nav-stack` and the five
  modules become `consumed` (live counts after: consumed=46, migrating=1 —
  `combobox` only, retained=0, waiting=0). Register §2.1 updated.
- **Kit manifests/preview/registries** updated (`Status`/`PasswordInput`/
  `Listbox`/`Item`/`ItemGroup`/`InputGroup`/`NavStack` entries, new
  `PageHeader` entry), `gen-registry` and `pages-coverage` regenerated.
- **Tests/harnesses** updated to pin the migrated behavior (roles, accessible
  names, selected/disabled/pressed, mask/reveal, keyboard select, selection
  pane, Item press/disabled, InputGroup inline 36pt frame/addons, PageHeader
  title/actions, MenuSectionHeading header) and the old contract tests removed
  or rewritten to assert the sg contract.
- **Evidence**: script-generated before/after report (390/768/1024/1440 ×
  light/dark), kit component pairs for each migrated family + affected product
  screens, `UNCOVERED=0`, `sourceDirtyAtCapture=[]`.

## Non-goals

- No sg pin change, no theme/token change, no new local facade/paint layer.
- `combobox` remains `migrating` (not migrated here).
- No upstream issue/PR or session message; no merge/tag.

# Proposal: chore-sg-v2.14.1-bump

## Why

Upstream `jixoai/nsh-solid-glass` released **`sg-v2.14.1`** (annotated tag
object `6edba2a987262cc8e00b7a73670aeae487c13e8d` → commit
`443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9`, published 2027-01-01T11:23:03Z;
12 commits / 54 files +1859/−419 after `sg-v2.14.0`). It is a patch on the
pinned `sg-v2.14.0` (`b28e1663d…`) with no breaking public API, theme, motion
or runtime change (`theme/` and `scripts/lint-solid-glass.mjs` diffs empty;
`nsh.json` 2.14.1):

1. **PR #217 `feat(sg): NativeShell top-bar brand, Windows adaptive sidebar
   band, capsule ...` (issue #214; Owner 2027-01-01 feedback)** —
   - NativeShell renders the brand block (`native-toolbar-brand`) in the main
     toolbar row on every mode (expanded `full` included, collapsed, drawer,
     phone); the sidebar `TitleBar` pane keeps only the collapse toggle and the
     optional `sidebarHeader` slot (`native-sidebar-brand` / `sidebarBrandMode`
     removed). `nativeToolbarBrandShown(mode, compactToolbar, drawerOpen)` keeps
     its signature and returns `true` for every mode; `brandMode`
     (`none`/`logo`/`full`) and the narrow shrink still drive the toolbar brand;
     `shellSidebarBrandForm` stays exported for `UnifiedShell`. Narrow-width
     safety: the toolbar brand wrapper carries `minWidth: 24`, the title region
     a 72 pt floor.
   - Windows sidebar top band reserves no macOS traffic-controls room:
     `native-sidebar-header` uses `paddingLeft: nativePanelPadding(true)`
     (8 pt); NativeShell no longer reads `titleBar().left` into its layout (the
     runtime `TitleBar` owns `title_bar_insets`).
   - New internal `src/sg/capsule.tsx` (`CapsuleGroupProvider` / `inCapsule()` /
     `capsuleSelectedRadius()` = `concentric(R.pill, 3)` = 996) makes every
     `Btn`/`Button`/`IconButton` inside the `toolbarActions`/`toolbarLeading`
     capsule pill-radius (selected and unselected/hover share the capsule
     outline; outside a capsule the default `R.control` 11 is unchanged). No
     public export change.
2. **PR #216 `fix(sg): PreviewPanel syncStateToVariant` (issue #215)** — new
   pure `previewVariantState(variant)` in `src/sg/preview/catalog.ts`
   (barrel-exported) returns `variant.props.previewState` only when it is a
   string in `PREVIEW_STATES`, else `undefined`; additive
   `syncStateToVariant?: boolean` (default `false`) on `PreviewPanelProps` sets
   `variantId` and `stateId` in one batch when true and the mapped state is
   declared by the entry (`entry.states.includes`); unmapped variant or an
   undeclared mapped state leaves the State tab unchanged; picker-only scope.

`SG_VERSION` `"2.14.0"` → `"2.14.1"`; `src/sg/index.ts` adds `previewVariantState`.
Upstream counts at the tag: 1098 tests / 82 files, contract gate 985
self-checks (rule (ad) 70 self-test cases; new rule (ag) 16 probes + 19
self-test cases), contrast gate 97, 281 components / 39 modules, i18n 4001
keys. README screenshots remain the `sg-v2.14.0` capture (NativeShell header
recapture pending upstream).

Keel's pinned gitlink was `sg-v2.14.0`, so the Owner's remaining sg#214 items
(brand in the main toolbar rather than the sidebar pane, the Windows sidebar
left gap, the `toolbarActions` capsule radius) were still unsatisfied on the
product shell, and the preview panel's Variant picker still left the State tab
stale.

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink `b28e1663d…` (`sg-v2.14.0`) →
  `443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9` (`sg-v2.14.1`).
- **Brand decision:** the product `NativeShell` (`web/App.tsx`
  `ProductShell`, `web/src/screens/board/harness.tsx`) keeps
  `brandMode="logo"` (Owner 2027-01-01: top-bar LOGO only, no `Keel` name
  text). Under `sg-v2.14.1` the brand now draws in the main toolbar row on
  every mode — the sidebar `TitleBar` pane carries only the collapse toggle —
  and the Windows sidebar top band starts at its 8 pt pane padding. Comments
  updated; no new prop.
- **#215 wiring:** `web/kit/ComponentsPreview.tsx` passes
  `syncStateToVariant` to the public `PreviewPanel` (additive, default false),
  so a Weight Variant pick sets `variantId` and `stateId` to the variant's
  mapped `props.previewState` in one update. `web/kit/preview/weight-catalog.tsx`
  keeps `resolveWeightSelection` / `isVariantOnlyChange` as the fallback for
  variants with no mapped/declared state and for pins without the sync; its
  comments updated (the upstream re-select limit stays because nsh's Select
  reports `onChange` only for a value change).
- **Tests:** `web/src/ui/solid-glass.smoke.test.tsx` (`SG_VERSION`/`sgVersion`
  `2.14.1`; `nativeToolbarBrandShown` true for every mode; `previewVariantState`
  pure assertions; updated pin notes);
  `web/src/screens/header-layout.test.tsx` (1280/768: `native-toolbar-brand` in
  the toolbar, `native-sidebar-brand` absent in pane/body, no `Keel` text);
  `web/src/screens/windows-nav.tui.test.tsx` (full mode toolbar brand, not
  sidebar pane; 1280 sidebar band toggle x = bar.x + 8; collapse/drawer/phone
  assertions unchanged); `web/kit/WeightPreview.test.tsx` (Variant picks now
  also move the State tab: `loading → loading · loading`, `submitting → loading
  · loading`, `failed → error · error`; State-pick priority still asserted).
- **Pin text:** `NOTICE`, `design/PRODUCT-DESIGN.md`, `web/README.md`,
  `scripts/kit-disposition.mjs`, kit comment current-pin wording,
  `web/src/ui/kit/test/s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md`
  (1 line), `keel-sg-component-migration/*` current-pin text + design §9.9.23,
  `keel-native-header-actions/design.md` (current pin),
  `keel-preview-738-residual` (#215 now upstream) and the new change
  `chore-sg-v2.14.1-bump`.
- **Known boundaries:** Windows `titleBar().left` is a runtime contract (a
  stubbed `77` does not move the native `TitleBar` layout; upstream pins it by
  absence-of-baked-inset probes + headless toggle-x tests); no real
  Windows/macOS re-measure or screenshot in this bump; upstream README
  screenshot recapture pending; `#760` header evidence remains stale pending
  recapture on the pinned sg. No `web/nsh.lock`/`web/kit/nsh.lock` change
  (restored after local nsh 0.11.1 checks; nsh pin untouched).

## Impact

- Affected specs: `ui-kit` (toolbar brand + capsule radius + PreviewPanel
  variant→state sync at the pin).
- Affected code: `third_party/nsh-solid-glass` gitlink,
  `web/kit/ComponentsPreview.tsx`, `web/kit/preview/weight-catalog.tsx`,
  `web/kit/WeightPreview.test.tsx`, `web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/screens/header-layout.test.tsx`,
  `web/src/screens/windows-nav.tui.test.tsx`, `web/App.tsx` (comment),
  `web/src/screens/board/harness.tsx` (comment), pin text files above.
- No backend/API/CLI change; no theme/nsh pin/version bump.

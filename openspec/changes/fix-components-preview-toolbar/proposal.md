# Proposal: fix-components-preview-toolbar

## Why

PR #461 (`47cdb0ef`, P1 Batch 2) introduced the reusable `Toolbar` family, but
its independent review left two P1 defects, recorded in issue #466:

1. `ToolbarItemProps.menu` is optional while `foldable` defaults to `true`
   (`web/src/ui/kit/components/toolbar.tsx`). A tool without a `menu` row was
   still a fold candidate, so as the bar narrowed it left the row and
   `ToolbarOverflow` had no row to draw: the action silently disappeared from
   the UI.
2. On a phone the toolbar was below the kit's 44px touch floor: the overflow
   "⋯" trigger stayed 28×28 and `ToolbarItem`'s box had no touch style, so the
   tools and the trigger missed the target size the kit requires at 390
   (`web/src/ui/kit/components/styles.tsx`).

Both are user-visible: a toolbar action can vanish, and a phone user gets a
28px press target.

## What changes

- Fold eligibility follows the overflow row: a `ToolbarItem` folds only when
  it provides a `menu` (the default of `foldable` becomes `Boolean(menu)`), and
  even an explicit `foldable={true}` cannot fold a tool with no menu row. A
  `fold="unit"` group containing such a tool stays whole instead of splitting.
- When the kept tools still exceed the bar there is a fallback: the bar's
  track and groups wrap their rows inside the bar's width, so the
  `ToolbarOverflow` trigger never leaves the bar and every no-menu /
  `foldable={false}` tool stays visible and pressable (nothing is shrunk or
  clipped).
- Phone layouts (window under 768 points, the same band `Command` uses) hold
  the 44px touch floor:
  - the overflow trigger gets `touchTargetStyle`,
  - every `ToolbarItem` box reserves 44×44,
  - a `Button` / `Toggle` inside a `ToolbarItem` grows to 44×44 through a
    `TouchTargetContext`, so the press target itself clears the floor (not
    only the box around it),
  - the folding budget reserves 44px for the trigger instead of 28.
- The `Toolbar` preview demo gains one tool without a `menu` (`标尺`, priority
  0) so the packaged preview exercises the defect and its fix; no entry,
  variant or state is added. `TouchTargetContext` lives in the kit-internal
  `components/touch-target.ts`, outside the public barrel, so no public export
  or `EXCLUDED_KIT_EXPORTS` entry is added (#469 is already merged, so no
  listbox/entry overlap).
- Focused TUI tests (`harness-toolbar-followup.tsx`,
  `toolbar-followup.test.tsx`) pin both contracts, including the red path.
- Script-generated before/after evidence from packaged previews at
  1280×800 / 390×844 × dark/light.

## Non-goals

- The #463 P2/P3 follow-ups (overflow `sideOffset` token, fold focus hand-off,
  divergence-note wording, coverage-table citations) are not part of this
  change.
- No production screens/routes/locales; no new public exports; no
  `preview-manifest.tsx` or coverage-table changes.
- No other P1/P2 kit slices from #433.

## Owner acceptance

At 390 the bar's trigger and every visible tool own a 44×44 press target with
no horizontal overflow; a tool without a `menu` never disappears when the bar
folds (and when nothing can fold, the bar wraps inside its own width so the
trigger stays on it), while tools with a `menu` still fold and their menu rows
stay complete and pressable. The focused tests, deterministic gates and kit TUI
suite are green, and the before/after evidence is script-generated with
UNCOVERED=0 and `sourceDirty=false` bound to the code head.

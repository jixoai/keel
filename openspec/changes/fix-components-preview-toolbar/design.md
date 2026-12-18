# Design

## Scope and ownership

This change repairs the two P1 defects issue #466 records in the `Toolbar`
family extracted by `feat-components-preview-p1-batch2` (#461). It touches:

- `web/src/ui/kit/components/toolbar.tsx` — fold eligibility, the narrow-bar
  wrap fallback, the phone detection, the trigger and item touch styles, and
  the fold budget's trigger width.
- `web/src/ui/kit/components/styles.tsx` — the shared style helpers beside
  `touchTargetStyle`.
- `web/src/ui/kit/components/touch-target.ts` — the kit-internal
  `TouchTargetContext` (deliberately outside the public barrel).
- `web/src/ui/kit/components/{button,toggle}.tsx` — a `Button` / `Toggle`
  inside a `ToolbarItem` takes the floor on a phone (four lines each).
- `web/kit/kit-manifest.tsx` — one demo tool without a `menu` in the Toolbar
  compose (see "Preview demo" below).
- `web/kit/preview/preview-manifest.tsx` — one line removed: the
  `TouchTargetContext` exclusion is no longer needed because the context is
  internal.
- `web/kit/kit-registry.generated.tsx` — regenerated for that inventory
  count; no entry, variant, state or renderer change.
- Focused harness/test files, this change's openspec files and evidence.

No production screen, route, locale, manifest entry, variant, state or
coverage-table change.

## Folding eligibility

The bar's budget loop asks each registered item `foldable()`. Folding an item
means hiding its box and drawing `renderMenu()` in the overflow. When `menu`
is absent the second half draws nothing, so the round trip loses the action.
The fix makes the two halves one predicate:

```
foldable: () => (own.foldable ?? true) && drawsMenu(own.menu)
```

`drawsMenu` treats `null`, `undefined`, `false` and an empty list as no row; a
menu getter function counts as a row (it draws when evaluated, as the
overflow's `renderMenu` already assumes). Consequences:

- `foldable`'s default is now `Boolean(menu)`; an explicit `foldable={true}`
  without a menu row still cannot fold. `foldable={false}` with a menu row
  stays on the bar, as before.
- A `fold="unit"` group folds only when every member is foldable (unchanged),
  so one no-menu member keeps the whole group visible. Partial group folding
  would contradict the group contract; keeping an action beats reclaiming
  space.
- Upstream shadcn-nsh v0.20.0 has the same optional `menu` / default-true
  `foldable` pair (`packages/ui/toolbar.tsx:60-73,275-281`), so this is a
  deliberate kit correction, not an upstream behaviour to follow.

## Narrow-bar fallback

Refusing to fold a no-menu tool can leave the bar with tools that no longer
fit: the fold loop then finds no candidate and breaks. Without a fallback the
track keeps its single row, pushes the `ToolbarOverflow` trigger past the bar's
right edge, and violates the 44px requirement ("the bar MUST NOT overflow its
container horizontally").

The bar therefore wraps as its last resort. While a horizontal non-terminal
bar has an overflow, its track and every `ToolbarGroup` carry
`flexWrap: "wrap"`, `maxWidth: "100%"` and `minWidth: 0`:

- When folding frees enough room the row still fits, so wrapping never changes
  the normal folded or full-width layout.
- When no fold candidate is left, the tracked tools (and a unit group's own
  items) move to a second row inside the bar instead of extending its width;
  the trigger's right edge stays at or before the bar's right edge.
- Every kept tool keeps its box and press target: nothing is unmounted, shrunk
  below its content or clipped behind the bar's edge. A tall enough bar simply
  becomes two rows tall.

The fallback is CSS/flex behaviour the web, headless and native targets share;
the terminal grid is excluded like every other folding path.

## Phone touch floor

The kit's rule is a 44px floor on a phone (`styles.tsx`); dense chrome may
keep its 28px look on a pointer layout. The toolbar reads the app's phone band
once, `windowSize().width < 768`, the same breakpoint `Command` uses; the
terminal grid is excluded so the TUI never takes a touch style.

- Overflow trigger: `style={[touchTargetStyle(compact), props.style ?? null]}`.
  The trigger becomes a 44×44 press target; the caller's style stays last.
- `ToolbarItem` box: `touchTargetStyle(compact)`, so the tool's layout box
  reserves the floor even when the wrapped control is not a kit control.
- The control itself: the kit's `Button` and `Toggle` read
  `TouchTargetContext` (provided by `ToolbarItem`, declared in the internal
  `touch-target.ts` outside the public barrel) and add
  `touchTargetStyle(toolTouch())` after their own style. A tap anywhere on the
  44×44 control is a press; the box alone would not be one. The context
  defaults to `false`, so every other call site keeps today's geometry.
- Fold budget: `overflowTriggerWidth()` returns 44 on a phone and 28 on a
  pointer layout. Item widths are measured by `onLayout` after the touch
  styles apply, so the budget matches what is drawn and the bar does not
  overflow horizontally.

The visual may grow from 28 to 44 on a phone; that is the touch floor, and the
evidence records the measured boxes.

## Preview demo

The packaged preview has no tool without a `menu`, so it cannot show the
defect. The Toolbar compose gains `标尺` (a `Toggle`, priority 0, no `menu`):
priority 0 makes it the first fold candidate the old code took, so the folded
variant at 180px demonstrates the swallow (old) and the fix (new). The entry's
variants, states and tags are unchanged, so no registry regeneration is needed.

`web/kit/preview/preview-manifest.tsx` and `web/src/ui/kit/components/listbox.tsx`
were being edited by #469 while this change was drafted; #469 merged as
`fbb9dc1a` before the fix branch rebased. This change now removes the
`TouchTargetContext` exclusion line from `preview-manifest.tsx` (the context
moved to the internal `touch-target.ts`, so it is no longer a public export)
and regenerates the registry; the one `kit-manifest.tsx` line group is the
documented exception from the issue brief (necessary to exercise the scenario
in the packaged preview).

## Tests and evidence

- `harness-toolbar-followup.tsx` renders a fixed 180px bar (folding at any
  viewport) with: a group of menu-carrying tools, a no-menu tool at priority
  -1, a `foldable={false}` tool with a menu, and an overflow with one
  permanent row; a second 180px bar whose unit group holds three 60px no-menu
  tools (nothing can fold); plus a full-width bar for the 390 geometry.
- `toolbar-followup.test.tsx` asserts the no-menu tool and the
  `foldable={false}` tool stay visible and pressable, the menu lists every
  folded tool plus the permanent row (and no kept tool), choosing a folded row
  runs its callback and closes the menu, at 390 the overflow trigger, the
  no-menu tool's box, the `Button` it wraps and the visible `Toggle` box are
  all ≥44×44 with the bar inside the viewport, and at 180 with nothing
  foldable the group, all three tools and the trigger stay inside the bar's
  right edge. The same file fails on the base `fbb9dc1a` (the no-menu tool is
  gone and the trigger measures 28×28) and the narrow-bar case fails on the
  PR's old head `33274bc4` (the trigger's right edge is 225 against a bar
  ending at 188). Under the CI shard's `nsh test --target tui` target the host
  is a character grid: the harness's 44×44 probe exposes that, and the test
  keeps the terminal contract (every tool present and pressable, folding off)
  while the point geometry stays a headless/web assertion; the packaged
  browser evidence proves the 390 geometry on the real web target, and the
  CI's `web-extras` job runs this file headless once so the geometry gate is
  not terminal-only.
- `evidence/capture.mjs` packages both sides: before = `fbb9dc1a` plus a
  demo-only commit (the same Toolbar compose addition, recorded as a patch
  hash), after = this branch's code head. It captures the Toolbar entry's
  variants/states at 1280×800 and 390×844 in dark and light, asserts the
  after-side contract, asserts the before side actually fails the two
  regression checks (red path), records console/page/HTTP errors, horizontal
  overflow and dark/light screenshot hashes, and computes UNCOVERED from its
  expected matrix rather than a constant. Each red check records whether it
  measured a size or observed the swallowed tool's absence, and the summary
  counts the absence-based observations separately so "17/17" cannot hide a
  check that never measured a box.

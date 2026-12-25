# Design

## Scope and ownership

This slice extracts two P1 missing shadcn-nsh v0.20.0 families into
`web/src/ui/kit/components/**` and registers them in the preview manifest. It
follows the existing kit conventions: `nsh/base` owns behavior, roles and
keyboard semantics; the kit supplies tokenized styling (solid-glass helpers,
`web/theme.json` tokens, the 4px space ladder, the type scale); public
components are re-exported from `web/src/ui/kit/components/index.ts`; every
public runtime/type export is classified by `web/kit/gen-registry.mjs`.

Owned paths: `web/src/ui/kit/components/{toolbar,item}.tsx`,
`web/src/ui/kit/components/{index,button,dropdown-menu}.tsx` (only the
additive pass-throughs the overflow trigger needs), kit tests/harnesses,
`web/kit/kit-manifest.tsx`, `web/kit/preview/preview-manifest.tsx`,
`web/kit/preview/shadcn-nsh-coverage.md`, generated registries, and this
change's openspec/evidence files. No production screen or route edits.

## Component extraction

### Toolbar (upstream `packages/ui/toolbar.tsx`)

- `Toolbar` wraps `nsh/base` `Toolbar`: one toolbar for screen readers, the
  roving arrow-key focus, `axis` layout and bar-level `disabled` stay native.
  The kit draws the inset track (muted tray, hairline edge, control radius,
  two-step gap) and offers `ToolbarProps` with `axis`, `disabled`,
  `accessibilityLabel`, `children`, `testID`, `style` and `onLayout`.
- `ToolbarGroup` wraps `nsh/base` `ToolbarGroup` and registers a unit with
  `priority` and `fold` (`"unit"` folds the whole group, `"none"` lets its
  `ToolbarItem`s fold one by one). It hides itself with `display: "none"`
  once every item folded so registrations survive.
- `ToolbarSeparator` and the exported `toolbarRule(vertical?)` helper draw the
  hairline (1px, 18 points tall in a row, stretched in a column); the bar owns
  the rules between visible units when an overflow is present.
- `ToolbarItem` registers and measures its box with `onLayout`, exposes
  `menu`, `priority`, `foldable` and every `View` prop, renders the tool in
  `children`, and hides itself when folded.
- `ToolbarOverflow` renders the "⋯" `IconButton` and the kit `DropdownMenu`:
  folded sections in bar order, group labels, separators, permanent rows from
  `children`, controlled/uncontrolled open state (`open` / `defaultOpen` /
  `onOpenChange`), `disabled` (also while the bar is disabled), trigger
  `accessibilityLabel` (default "更多操作"), a menu `label`, `tooltip`, popup
  `side`/`align`/`sideOffset`/`margin` and trigger `testID`/`style`.
- Folding state: bar extent measured on `onLayout`; an iterative budget
  removes the lowest-priority eligible candidate (whole `fold="unit"` groups
  only when every item is foldable and measured; otherwise single items) until
  the visible tools, rules and the 28px overflow trigger fit. Unmeasured tools
  stay visible; the bar stays hidden until the first measurements or a 32ms
  fallback. Folding is off on the terminal grid and on a vertical bar, matching
  upstream. Focus hand-off to "⋯" is left to `nsh/base`'s roving focus (the
  upstream caveat says the platform hands focus over; the kit does not invent
  a second mechanism).
- Divergence from upstream is documented in the file header: upstream's
  `class`/`classList` styling becomes token styles (`toolbarRule` returns
  `{ style }`, not `{ class, style }`).

### Item (upstream `packages/ui/item.tsx`)

- `ItemGroup` is `role="list"` and `ul` on the web, a column on the 8px
  ladder. `ItemSeparator` is `role="none"` and `li` on the web, a 1px line
  with 4px vertical room.
- `Item` is layout only (no chosen/pressed state of its own): `variant`
  (`default` transparent, `outline` hairline edge, `muted` muted well),
  `size` (`default` roomy, `sm` one step tighter), `selectable` (default true)
  and every `View` prop; it is a `li` on the web with wrap for a header/footer.
- `ItemMedia` supports `default` (the app's own content), `icon` (a 40px
  control-radius tile with an edge on the muted well) and `image` (a 36px
  square that clips).
- `ItemContent` is the flex column that takes the row's leftover room
  (`flexBasis: 0`); `ItemTitle` is the row's label in the foreground at
  `typeScale.base`/`weight.medium`; `ItemDescription` is a muted caption cut
  after two lines; `ItemActions` is the trailing control row out of the
  selection; `ItemHeader`/`ItemFooter` are full-width lines.
- Divergence: upstream's `textClass`-style classes become the kit's style
  props, and its `focus`/`selected` hooks stay with the caller.

## Preview manifest and coverage

- Kit manifest entries:
  - `Toolbar` (container): real groups ("文本样式", "历史") with priorities,
    a separator, folded `menu` rows, an overflow with a permanent row; variants
    `horizontal` / `vertical` / `folded` (260px bar forcing folds); states
    default / disabled / empty.
  - `Item` (container): header, icon media, content, actions and footer;
    variants `default` / `outline` / `muted` / `sm`; states default / empty.
  - `ItemGroup` (container): two real rows with a separator; variants `list`;
    states default / empty.
- Tags: `Toolbar` is navigation + container; `Item`/`ItemGroup` are container
  + data-display.
- Classification: `ToolbarGroup`, `ToolbarSeparator`, `ToolbarItem`,
  `ToolbarOverflow`, `ItemGroup`-level `ItemSeparator`, `ItemMedia`,
  `ItemContent`, `ItemTitle`, `ItemDescription`, `ItemActions`, `ItemHeader`
  and `ItemFooter` are composite children rendered by the compose demos;
  `toolbarRule` is a non-renderable helper exclusion; all prop/type exports are
  type-only exclusions.
- Coverage table: covered 46→48, missing 28→26, P1 13→11; both rows carry
  exact export/file:line evidence. The Apple catalog note now counts 7 missing
  + 7 kit-covered + 7 page-fitted of 21 modules.

## Verification

- Kit TUI tests exercise the toolbar role, item presses, toggle state,
  disabled bar/item rejection, the overflow trigger's name and disabled state,
  and the Item list role, titles/descriptions, media/separator and action
  press.
- Gates: `cd web && nsh check`, `cd web/kit && nsh check && nsh test`,
  `node web/kit/gen-registry.mjs --check`, `node scripts/preview-boundary.mjs
  --web web --kit web/kit`, `node scripts/kit-imports.mjs --web web`,
  `node scripts/kit-size-lint.mjs --web web`, `node scripts/kit-icon-lint.mjs
  --web web`, `node scripts/ui-alignment.mjs --web web`, `git diff --check`,
  `node scripts/web-tests-shards.mjs --check`, and strict OpenSpec validation.
- Evidence: packaged `web/kit` standalone build captured at 1280×800 and
  390×844 in dark/light for every supported variant/state of the three
  entries, with interaction assertions (fold into overflow, open the menu,
  select a folded tool, toggle press, item action), role/geometry checks, zero
  console/page/HTTP errors, no horizontal overflow, and dark/light screenshot
  hashes that differ; the script derives coverage from the coverage table and
  its own checks/screenshots, writes `report.json` + `report.html`, and reports
  UNCOVERED=0.

# Design: keel-settings-nav-tree (#672)

Baseline: `origin/main` `e31f57613`; pinned nsh 0.11.0; pinned sg
`sg-v2.9.13` (`9de0132ca0…`). All `file:line` anchors are against that baseline.

## 1. What the issue asks and what exists now

- Issue #672 (Owner 2026-12-28, verbatim in `proposal.md`): the settings页面
  二级导航 is tabs; the navigation list itself should carry the second level —
  first-level groups with their sections nested directly under them.
- One IA table: `web/src/screens/settings-nav.ts` — 6 groups
  (`account / models / skills / team / appearance / deployment`) and 14
  sections, each section in exactly one group (`settingsSectionsOfGroup`).
- Baseline layout:
  - `NativeShell` `secondaryNav` (`web/App.tsx:713-717` via
    `settings-secondary-nav.ts:29-50`) draws the six groups as flat 200pt
    `SecondaryNavItem` rows between the primary rail and the content; the
    sg contract (`third_party/nsh-solid-glass/src/sg/native-shell.tsx:96-113`)
    has no children, no expanded state and no `aria-expanded`, so the second
    level cannot live there.
  - `SettingsFrame` (`settings-frame.tsx:81-223`) draws a breadcrumb band, a
    `SectionTabs` strip for multi-section groups in 768–1279 and on phones
    (`settings-frame.tsx:339-400`, testID `settings-section-tabs`), and one
    scrolling reading column (`SettingsHomeGroups` on `/settings`, the section
    body on `/settings/<section>`).
  - sg `Tree` (`third_party/nsh-solid-glass/src/sg/kit/data.tsx:276-327`) is
    the pinned layer's nested-list component: virtualized, one tab stop,
    Up/Down/Left/Right/Home/End/Enter/Space (Right expands a folder then moves
    to its first child; Enter toggles a folder or emits `onAction` for a leaf),
    `role=tree/treeitem`, `accessibilityState { selected, disabled, expanded }`,
    `aria-level` = depth + 1, typeahead, `selected:`/`aria-expanded:`/
    `focus-visible:` state classes from the theme, `reveal` layout animation.
    nsh 0.11.0 exposes `onItemPress` (row press with clicks), `onAction`
    (Enter on leaf / double press), `onExpandedChange`, `onSelectedChange`.

## 2. Decision: page-owned two-level tree, one tree component for every width

- **One tree component** `SettingsNavTree` (`settings-nav-tree.tsx`) over the
  pinned sg `Tree`, built from the one IA table (`SETTINGS_GROUPS` +
  `settingsSectionsOfGroup`). No second list of groups or sections.
- **Placement by width** (`settingsNavDocked(viewportWidthPx)` =
  `viewportWidthPx >= PANE_BREAKPOINT_WIDE_PX` = 1280, the shell's existing
  wide breakpoint):
  - **≥1280 (wide) — docked leading column.** The settings page fills the
    floating card and owns a tree column (`settings-nav`, 280 px =
    `SETTINGS_NAV_WIDTH_PX`) with a hairline to the reading column
    (`settings-content`, max 896). Shell rail + tree column + content keep the
    three-column experience. At 1280 the card is 1064 px → 784 px reading
    column; at 1440 the card is 1224 px → 944 px (max-width 896 centred).
  - **<1280 (narrow 768–1279 and phone <768) — the same tree in a drawer.**
    The card there is 560–808 px wide (at 768: 768 − 192 rail − 16 insets =
    560; a 280 px column would leave 280 px reading width, below the reading
    floor), so a persistent tree column would squeeze the forms, provider
    cards and tables. Instead the section page keeps the full card width and
    the same tree opens from the breadcrumb band's navigation action
    (`settings-nav-button`) in a left `Sheet` (sg `Sheet` on the native Dialog
    layer: focus trap, Escape/backdrop close and focus restore come from the
    pinned component).
  - **`/settings` home at <1280** is the single-column navigation: the tree
    itself is the home content (`settings-home-nav`), so the first-level /
    second-level list is the landing without a drawer.
  - **`/settings` home at ≥1280** keeps `SettingsHomeGroups` as the landing
    beside the docked tree (the home baseline: group descriptions and the
    group map); the tree on the left is the canonical navigation.
- **Why not keep `secondaryNav`**: sg's `SecondaryNavItem` is flat
  (`id,title,icon,detail,count,badge,disabled`) and has no expansion or
  children; nesting inside it would require a second hand-written list with its
  own keyboard/aria. The page-owned column mirrors `WorkspaceColumns`
  (`workspace-columns.tsx`), which already owns a leading column inside the
  floating card's fill content.
- **Why not three permanent columns (group rail | section list | content)**:
  the Owner asked the list itself to carry the second level; a separate
  middle section list is the thing being replaced. The middle column becomes
  the nested tree inside the left column.
- **Interaction model (same in every placement):**
  - Group row press (or Enter/Space/Left/Right): expand/collapse (`aria-expanded`
    on the tree item). Expanding does not navigate — the user opens the group
    to see its sections, then presses a section (this is the standard treeview
    pattern and avoids collapsing-on-switch surprises).
  - Section row press: `onSelectSection` → `/settings/<section>` (URL, store,
    device memory, permission gate unchanged).
  - Enter on a section (`onAction`): opens it (keyboard activation).
  - Arrow keys move the tree selection (sg `selected` pane / cursor) without
    navigating; the active section keeps its own current mark (check icon) so
    the page always stays identifiable while the cursor moves. Cursor resets to
    the active section (or active group on the home) whenever the active
    section/group changes.
  - Deep link / route entry expands the open section's owning group
    (`settingsNavRevealGroup`), once per active-section change; the user can
    collapse that group afterwards without it being forced open again.
- **Expanded state**: module signal `settingsExpandedGroups` (ordered by the
  table, deduped), persisted per device under
  `keel:settings:nav-expanded-groups` as a JSON array (`Storage`). First run
  (no stored value) expands the default section's group (`models`). A stored
  `"[]"` is honoured (all collapsed). The storage read resolves after mount
  and merges the groups auto-revealed by a deep link; a user toggle before the
  read resolves wins (token bump, same pattern as
  `settings-section` in `settings.tsx:275-300`).

## 3. Data model in `settings-nav.ts` (pure helpers, no second table)

- `settingsTreeGroupId(group)` = `group:<id>`, `settingsTreeSectionId(section)`
  = `section:<id>`; group and section ids overlap (`account`, `models`,
  `skills`, `team`, `appearance`), so the tree id carries the kind.
- `parseSettingsTreeId(id)` → `{ kind: "group", group }` |
  `{ kind: "section", section }` | `null`.
- `settingsTreeNodeRows()` → `Array<{ group, sections }>` derived from
  `SETTINGS_GROUPS` + `settingsSectionsOfGroup` (tested pure: 6 groups, 14
  sections, no orphan, no duplicate).
- `normalizeExpandedGroups(groups)` (valid group ids, table order, dedup),
  `parseSettingsExpandedGroups(raw)` (`string | null`; invalid JSON / non-array
  → `null`, valid array → normalized list, `"[]"` → `[]`),
  `serializeSettingsExpandedGroups(groups)`.
- `settingsNavDocked(viewportWidthPx)` lives in `settings-frame.tsx` beside
  `settingsPhoneLayout` (the existing pure geometry home).

## 4. Visual and component anatomy

- `SettingsNavTree` renders sg `Tree` with `renderItem` for the row content
  (sg's documented extension point; no style overrides of sg components):
  - sg `Tree` keeps its panel face (`panel()`), list padding, hover/selected/
    focus-visible/disabled state classes and tokens; we pass only `itemStyle`
    height (44 px, the touch floor `rowHeight.base` at every width), `style` sizing
    (`flex: 1, minHeight: 0` docked; computed height inline/sheet), `items`,
    `expanded`, `selected`, `reveal`, `renderItem` and the event callbacks.
  - Group row: 12 px chevron (rotates 90° when expanded), 14 px group icon,
    label 12 px (`typeScale.sm`), trailing check when the group is the active
    destination on the home or its active section is collapsed. Active path
    ink `color.foreground`, other rows `color.mutedForeground`.
  - Section row: hairline tree connector (`width: 1`, `color.border`), 14 px
    section icon indented under the group icon, label, trailing lock
    (`settings-nav-locked-<section>`) when the section's permission key is
    known-missing (`permissionsLoaded() && !can(key)`), trailing check when it
    is the open section.
  - Row testIDs on the row content (pressing bubbles to the tree item):
    `settings-nav-group-<group>`, `settings-nav-section-<section>`.
  - Ink: `color.foreground` / `color.mutedForeground` tokens only; contrast
    verified in the browser evidence (AA 4.5) for selected + active row on the
    card face in both schemes.
- No new colours, radii, fonts or icons; icons are the existing lucide-style
  `web/src/ui/icons.tsx` set (`chevron-right`, `check`, `lock`, `layers` for
  the drawer action).

## 5. Five states and accessibility

- Loading / empty / error / permission-denied / success of each section page
  are unchanged (`SettingsSectionGate` + each section's own faces).
- The navigation tree itself has no async state: six groups and 14 sections
  are static table rows. Permission awareness is per-row: a denied section is
  still rendered and pressable (the page-level gate shows its permission face
  and sends no read — pinned by `settings-page-gate.test.tsx`), marked with the
  lock icon and muted ink so it is not drawn as available.
- Keyboard: sg `Tree` focus stop, Up/Down selection, Left/Right collapse/
  expand/move, Home/End, Enter (leaf → open, folder → toggle), `aria-expanded`
  on tree items, `aria-level`, `aria-selected`, sg's `focus-visible` outline
  on the tree item; rows are 44 px (`rowHeight.base`) at every width — the
  touch/pointer shared hit band.
- Drawer (`Sheet`, <1280 section pages): pinned sg `Sheet` is on nsh/base's
  native `Dialog` layer — `role="dialog"`, focus lands inside, Tab is trapped,
  Escape/backdrop close and focus restore are sg's contract.

## 6. Migrations and removals (alpha zero compatibility)

- Delete `web/src/screens/settings-secondary-nav.ts`.
- Remove `secondaryNav` settings wiring + unused imports in `web/App.tsx`.
- Delete `SectionTabs` (and `settings-section-tabs`) from `settings-frame.tsx`;
  the tree replaces it at every width. No legacy branch or fallback.
- Update settings tests/helpers (`settings-test-helpers.ts`,
  `settings-ia.tui.test.tsx`, `settings-nav-floating.web.test.tsx`,
  `settings-nav.test.ts`, `settings-models.web.test.tsx`,
  `native-floating.test.tsx`).

## 7. Evidence plan

- `design/672-settings-nav-tree/index.html` (script-generated board: IA map,
  before/after, anatomy, keyboard, states) + `shots/` at
  360/390/768/1024/1280/1440 in light and dark, generated by a script that
  drives the two packaged web builds (before = baseline `e31f57613`, after =
  this branch).
- `openspec/changes/keel-settings-nav-tree/evidence/` capture report with
  before/after matrix assertions (tree docked at 1280/1440, drawer at
  768/1024, single-column home at 360/390, selected/expanded state, keyboard
  step, persistence, contrast AA, no `settings-section-tabs`), changed-file
  coverage, UNCOVERED=0.

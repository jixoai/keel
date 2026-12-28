# Change: keel-settings-nav-tree (issue #672)

## Owner's original brief (verbatim, 2026-12-28)

> 设置页面有些有二级导航，目前二级导航你用 tabs。我建议改成，二级导航用二级菜单：我的意思是，设置页面的导航列表，目前只有以及导航列表，在此基础上直接添加二级导航列表，这样会更好用。

Source: [jixoai/keel#672](https://github.com/jixoai/keel/issues/672).

## Why

The settings page carries a two-level IA (6 groups → 14 sections, one table in
`web/src/screens/settings-nav.ts`), but until now only the first level was a
navigation list: `NativeShell`'s `secondaryNav` column listed the six groups,
and the second level was a page-internal `settings-section-tabs` strip
(`SectionTabs` in `settings-frame.tsx`) in the 768–1279 band and on phones.
The Owner asked the navigation list itself to carry the second level: a single
two-level menu tree where each first-level group expands to its sections.

A two-level tree in the navigation list means one place to see the whole IA,
one interaction model at every width, no page-internal tab strip, and a
second-level that is visible without leaving the current section page.

## What Changes

- **Settings navigation becomes one two-level tree** (`SettingsNavTree` over
  the pinned Solid Glass `Tree`, `SETTINGS_GROUPS` → `SETTINGS_SECTIONS` from
  the one IA table):
  - ≥1280 (wide): the tree is the settings page's own leading column inside
    the floating card's fill content (`settings-nav`), with the reading
    column beside it — the old `NativeShell` `secondaryNav` slot is no longer
    used for settings. The shell primary sidebar + tree column + content keep
    the three-column experience.
  - 768–1279 (narrow) and <768 (phone): the same tree is the single-column
    navigation on `/settings` (the home) and opens as a left `Sheet` drawer
    from the breadcrumb band's navigation action on a section page.
  - Groups expand/collapse; the open section's owning group is expanded on
    deep link / route entry; the expanded set is persisted per device
    (`Storage` key `keel:settings:nav-expanded-groups`).
  - The active section row carries the current marker; the owning group shows
    the active path; a section whose permission key is not held renders with a
    lock mark and muted ink (still pressable — the page-level gate keeps
    showing the permission face and sends no read).
  - Keyboard/a11y comes from the pinned sg `Tree`: one tab stop, Up/Down move
    the selection, Left/Right collapse/expand/move, Enter toggles a group or
    opens a section, `aria-expanded`/`aria-selected`/level on tree items;
    rows are 44px on touch layouts (38px pointer) and carry the sg focus ring.
- **Remove the page-internal tab strip** (`SectionTabs`,
  `settings-section-tabs`) and the flat settings `secondaryNav` adapter
  (`settings-secondary-nav.ts`): alpha zero compatibility, no legacy branch.
- **Keep** `/settings/<section>` deep links, device-remembered section,
  home/back behavior, the page-level permission gate (`SettingsSectionGate`)
  and the single `settings-nav.ts` IA table; `SettingsHomeGroups` stays the
  wide home landing beside the docked tree.
- **Spec delta** (`app-shell`): MODIFY 设置面; REMOVE 设置二级导航在浮层卡片内
  保持原生 slot; ADD 设置二级树形导航.

## Impact

- Affected specs: `app-shell` (settings surface navigation).
- Affected code: `web/src/screens/settings-frame.tsx`,
  `web/src/screens/settings-nav.ts`, new `web/src/screens/settings-nav-tree.tsx`,
  `web/App.tsx` (settings `secondaryNav` wiring removed),
  `web/src/screens/settings-secondary-nav.ts` (deleted),
  `web/src/ui/kit/tokens.ts` (`SETTINGS_NAV_WIDTH_PX`), locales (`en`/`zh-CN`),
  settings tests + test helpers, native floating settings assertions.
- No API, protocol, persistence schema or backend change.
- Evidence: `design/672-settings-nav-tree/` (script-generated design board +
  before/after screenshots) and the change's `evidence/` capture report.

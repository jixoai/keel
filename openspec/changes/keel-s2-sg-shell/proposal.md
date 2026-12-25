# Proposal — Keel UI on nsh-solid-glass: S2, adopt sg shells as-is

## Why

Issue [#528](https://github.com/jixoai/keel/issues/528) records the Owner's
direction (2026-12-19): `jixoai/nsh-solid-glass` is the fde2e product line's
only UI library. Keel must consume its components and shells directly and must
not redraw or override their styles. The Owner's original words are the
decision source:

> 直接用它们提供的 AppShell 去实现项目就好……不建议在组件样式上去做任何改动

S1 is complete on `origin/main` (`54680d8e`, v0.28.0): Button/IconButton/Badge
consume `sg-v1.5.3` (`7f7ddfb`) as-is, 56/56 icons map directly, contrast is
asserted on sg's palette, and the submodule pin is `sg-v1.5.3` (NOTICE and the
smoke test agree). What remains is the shell. Keel still draws its own chrome:

- `web/src/screens/system-bar.tsx` owns a 52px `TitleBar` system bar, brand,
  breadcrumb, plugin top-band slot, sound/notification/theme/command actions
  and app-drawn window controls (`system-bar-metrics.ts`).
- `web/src/screens/books/shell.tsx` owns `PrimaryNav` (208px/168px rail with
  Keel rows, accent rail and selected pill), the phone `BottomBar` and the
  `BooksChrome` wrapper/effects.
- `web/src/ui/kit/layout/workspace-shell.tsx` and `sidebar.tsx` own the
  workspace's three-column chrome, header material, collapse strip, width
  persistence and auto-collapse rules.
- `web/src/screens/settings-frame.tsx` owns the settings group rail, section
  rail, `ResizablePane` split and card chrome; `settings-shell.tsx` is a
  legacy zero-product-caller kit block.
- `web/nsh.json` still sets `titleBar.height: 48` plus `controlsOffset`, has no
  `transparent: true`, and `web/src/desktop/window-material.ts` applies a
  Keel-owned window material plan at boot.
- `/kit` (`KitGallery.tsx`) and the preview hosts (`ComponentsPreview.tsx`)
  draw their own page chrome instead of an sg shell.

Upstream `sg-v1.7.0` is published and verified (annotated tag at
`54a343db0682047ff08bb7987aeac59dec2a3d21`, peeled commit
`66ab97244fd94f1df0b4664a00fb00663d4b9771`; PR #74 is merged; `SG_VERSION` is
`1.7.0`). It contains all three public shells — `AppShell` (Glass Shell),
`NativeShell` (Native Vibrancy) and `UnifiedShell` (introduced in `sg-v1.6.0`)
— plus the `AppShell` `fullBleed`/`topBar`/`topBarPlacement` and `PanelTabs`
status/rich-tooltip additions added in v1.7.0. No untagged upstream pin is
needed.

This change is **planning only**: it records the shell selection, the full
Keel → sg slot mapping, the staged implementation slices S2-A/B/C/D and the
acceptance/evidence contract. It does not change production code, the
submodule pin, other evidence, or issue #528.

## What Changes

- **Selection (recorded, implemented in S2-A+):**
  - Product Keel (NSH native macOS/Windows, web browser and TUI, one codebase)
    uses `NativeShell` from the pinned sg release. Its split native `TitleBar`
    (sidebar band + toolbar band), grouped sidebar, `items`/`activeId`/
    `onNavigate`, `contentMode="fill"`, `mobileNav`/`mobileNavMax`, `headerMeta`/
    `headerActions`/`toolbarLeading`, `brand`/`labels`, `appearanceToggle`/
    `onAppearanceChange` and native-material handling map onto Keel's global
    chrome, primary navigation, workspace columns and mobile bar. Keel keeps
    `floatingCanvas` off (classic layout) and makes no visual overrides.
  - Gallery and preview hosts use `AppShell` (v1.7.0 `contentMode="fullBleed"`/
    `topBar` where useful), because they are dev-tool/gallery surfaces with a
    persistent rail and status dock; they are not the product IA. `/kit`
    (`route === "kit"`) MUST bypass `NativeShell`: `App.tsx` renders
    `<KitGallery />` directly (which owns `AppShell` in S2-D), so there is never
    a NativeShell + AppShell double shell. `ComponentsPreview` review modes use
    `AppShell`; `?mode=shell` is a separate preview-only `ShellCanvasApp`
    entry rendering the old `ShellPreview` five-layer simulator and is not
    claimed as AppShell in S2.
  - `UnifiedShell` (`sg-v1.6.0`) is **not** selected: it has no full-width
    top-bar band (`AppShell.topBar`/NativeShell toolbar), no `toolbarActions`/
    `toolbarSearch`, no `secondaryNav`, `statusBar` or `contentMode` fill/
    fullBleed, no mobile bottom nav (`mobileNav`/`mobileNavMax`), and hides
    `headerMeta` on narrow widths. It does provide
    `brand`/`title`/`subtitle`/`toolbarLeading`/`headerActions`/`headerMeta`,
    `sidebarHeader`/`sidebarSearch`/`railFooter`/`languageControl`/
    `appearanceToggle`/`onAppearanceChange`/`defaultCollapsed`/
    `onCollapsedChange`/`renderPage`/`labels`/`nativeGlass` and an internal
    `mainBar`, but its floating 240pt binary sidebar and missing fill/
    secondary/mobile contracts do not fit Keel's product shell.
  - Unauthenticated `AuthGate` (web login / native local-admin gate) stays
    **outside** `NativeShell` as a full-surface root face (no items/sidebar/
    bottom bar); `NativeShell` mounts only after `store.auth() === "ok"` and
    only for routes other than `kit`. Root overlays remain siblings at the app
    root.
  - `web/nsh.json` adopts sg's window contract: `titleBar: { style: "hidden",
    height: 44, controls: "system" }`, without `transparent`, with `controlsOffset` removed;
    Keel's custom window material call and app-drawn window controls are
    removed in S2-A.
- **Mapping (recorded in `design.md`):** SystemBar → NativeShell
  `brand`/`headerMeta`/`headerActions`/toolbar slots; PrimaryNav →
  `items`/`activeId`/`onNavigate`/groups/labels; phone BottomBar →
  `mobileNav` with `mobileNavMax={mobilePrimaryMax(count)}` (at most three daily tabs + More; one slot always reserved for More so headerMeta stays reachable at 2/3 nav items) and
  `forceMobile={singleColumn() ? true : undefined}` (do not pass explicit
  `false`, which would suppress sg's own mobile detection); WorkNavigation and
  SessionStatusPane remain **content columns** inside `contentMode="fill"`
  (not `secondaryNav`); settings groups → NativeShell `secondaryNav`, sections
  → content-internal tab strip; workspace header actions → NativeShell toolbar
  slots; `CommandPalette` and notification/sound/delete/share/model overlays
  stay at the app root. All product NativeShell routes use
  `contentMode="fill"` during S2 because the existing workspace/settings/board/
  chapter pages depend on a bounded flex height and own their scroll; sg's
  default `scroll` mode wraps children in an auto-height container and would
  collapse them.
  - Mobile reachable non-critical header actions go in `headerMeta` (desktop
    toolbar; compact overflow popover; phone More sheet), NOT `toolbarActions`/
    `toolbarSearch` (hidden on mobile and absent from the More sheet).
    `headerActions` stays a minimal critical set; the built-in 31pt appearance
    circle counts against the 390 budget. Desktop-only breadcrumb/context in
    `headerMeta` is conditionally `!isMobile()` so the phone More sheet does not
    show desktop context. `hideBottomBar` on the workspace draft route becomes
    an explicit delta: NativeShell has no hide-bottom-bar-only prop
    (`mobileNav={false}` switches off mobile mode entirely), so the draft page
    keeps the sg bottom bar and must remain non-overlapping/reachable.
    `railFooter` is a content slot, not a selectable/active-state nav-footer
    item; settings remains the last item/group.
- **Deletions/retentions (bounded by slice):** S2-A deletes the Keel system
  bar/TitleBar chrome, primary rail/phone bar chrome, custom window controls
  and the custom window material boot call; S2-B deletes the settings frame's
  group/section rails and `ResizablePane` use plus the legacy `SettingsShell`
  kit block; S2-C deletes `workspace-shell.tsx` and `sidebar.tsx`, keeps
  `WorkNavigation`/`SessionStatusPane` as content and keeps `resizable.tsx` as
  a content split utility (deferred to S4 for removal review); S2-D wraps the
  gallery/preview hosts in `AppShell`. `Paper`, `IndexColumn`, business
  composites and the old kit's non-shell components stay for S3/S4.
- **Slices:** S2-A (global NativeShell chrome + primary nav + window config),
  S2-B (settings secondary navigation + legacy settings shell removal), S2-C
  (workspace fill columns + header slots + WorkspaceShell/Sidebar removal),
  S2-D (gallery/preview AppShell). Each slice is an independent PR with its
  own review and evidence; this change merges none of them.
- **Dependency note:** `sg-v1.7.0` is tagged, so no slice waits for a tag. The
  pin bump from `sg-v1.5.3` to `sg-v1.7.0` is a separate dependency change/PR
  (do not pin an untagged `main`) and is a **precondition for S2-A/B/C/D**:
  `scripts/lint-solid-glass.mjs` ships only in `sg-v1.7.0` (running it on
  `sg-v1.5.3` fails with MODULE_NOT_FOUND), and S2-D's `AppShell` `fullBleed`/
  `topBar` requires v1.7.0. NativeShell props do exist in `v1.5.3`, but the S2
  baseline is `sg-v1.7.0`; no slice claims the lint gate on `v1.5.3`.

## Capabilities

### New Capabilities

- `solid-glass-shell`: the S2 shell contract for Keel on `nsh-solid-glass` —
  shell selection per host, `NativeShell`/`AppShell` slot mapping, window
  transparency/title-bar contract, slice boundaries and independent
  review/evidence gates.

### Modified Capabilities

None in this planning change. Existing `app-shell`, `client-shell`,
`pane-resize` and `ui-kit` requirements that name Keel's custom shell chrome
(48pt system bar, `controlsOffset`, 208px primary rail, custom material plan,
`SettingsShell`/`ResizablePane`) are superseded by this capability's contract
once the corresponding S2 slice lands; each slice MUST update those base specs
in its own change/PR (see `tasks.md`).

## Impact

- **This change:** only adds `openspec/changes/keel-s2-sg-shell/{proposal.md,
  design.md,tasks.md,specs/solid-glass-shell/spec.md}`. No production code,
  no `third_party/nsh-solid-glass` pin change, no `web/nsh.json` change, no
  evidence regeneration, no issue #528 edit.
- **Future S2 slices (not in this change):** `web/App.tsx`,
  `web/src/screens/system-bar.tsx`, `web/src/screens/books/shell.tsx`,
  `web/src/screens/books/nav-model.ts`/`nav-state.ts`,
  `web/src/screens/settings-frame.tsx`, `web/src/screens/settings.tsx`,
  `web/src/ui/kit/layout/{workspace-shell,sidebar,settings-shell,resizable,
  resizable-pane,materials}.tsx/.ts` (disposition per slice), `web/nsh.json`,
  `web/src/desktop/window-material.ts`, `web/kit/{KitGallery,ComponentsPreview}.tsx`,
  `web/kit/nsh.json`, plus their tests/harnesses and script-generated evidence.
  No Go, API, schema, route, permission or product-behavior scope changes.
- **Gates/evidence for each slice:** `nsh check` (web + kit), affected TUI/web
  suites updated from Keel testIDs to sg container IDs + localized
  label/text/role selectors and shell `labels` translations, `gen-registry
  --check`, `pages-coverage --check`, `kit-imports`, `solid-glass-imports`,
  `theme-stock-equivalence`, `ui-alignment`, `web-tests-shards --check`,
  `git diff --check`, sg's consumer style lint
  (`third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web`, only
  after the `sg-v1.7.0` bump), script-generated HTML/JSON evidence with
  before/after per changed file, 390/768/1024/1440 × light/dark, `UNCOVERED=0`,
  independent A/B/C axes and vision review, and no Keel style overrides on sg
  components. TUI acceptance does not claim label parity for sg's icon-only
  built-in shell controls (see design residual); it covers text-bearing shell
  content/nav labels and Keel content, with the sg terminal-control gap
  recorded honestly and requested upstream.

## Acceptance

- `pnpm exec openspec validate keel-s2-sg-shell --strict` (or the repository's
  openspec binary) passes.
- `design.md` contains the verified sg-v1.7.0 tag/API evidence, the host
  selection table, the complete Keel → sg mapping table, the S2-A/B/C/D slice
  plans with A/B/C + vision + 4-viewport/theme evidence and sg-as-is rules,
  and the explicit non-goals/residuals.
- This PR contains only the OpenSpec planning files; it is open for review,
  does not merge to main, and does not modify production code, the submodule
  pin or issue #528.

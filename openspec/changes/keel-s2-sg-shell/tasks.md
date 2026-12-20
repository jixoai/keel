# Tasks — keel-s2-sg-shell (S2 planning)

Issue #528. This change is **planning only**: it records the shell selection,
mapping, slice plan and acceptance gates. It implements no production code and
does not change `third_party/nsh-solid-glass` or issue #528.

## 0. Planning and documentation (this change)

- [x] 0.1 `env -u ... gh issue view 528 --repo jixoai/keel --comments`; recorded
  the Owner 2026-12-19 as-is quote and the S1→S4 direction.
- [x] 0.2 Fetched `origin/main` (`54680d8e`, v0.28.0) in a clean worktree/branch
  `docs/s2-sg-shell-plan` at `/private/tmp/keel-s2-plan`; inspected current
  `App.tsx`, `system-bar.tsx`, `books/shell.tsx`, `nav-model.ts`/`nav-state.ts`,
  `workspace-shell.tsx`, `sidebar.tsx`, `settings-frame.tsx`, `settings.tsx`,
  `settings-shell.tsx`, `resizable.tsx`/`resizable-pane.tsx`,
  `desktop/window-material.ts`, `web/nsh.json`, gallery/preview hosts and
  shell tests/harnesses.
- [x] 0.3 Cloned/read `jixoai/nsh-solid-glass` read-only; verified `sg-v1.7.0`
  annotated tag `54a343db…` → commit `66ab97244fd94f1df0b4664a00fb00663d4b9771`
  contains merged PR #74 (`5eb9bea`), `SG_VERSION` 1.7.0; verified
  `sg-v1.6.0` `f709e9f0…`; verified `sg-v1.5.3` NativeShell props already
  include `contentMode`/`secondaryNav`/`statusBar`/`mobileNavMax`/
  `onAppearanceChange`.
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md`, and
  `specs/solid-glass-shell/spec.md` with selection, mapping, window contract,
  S2-A/B/C/D slices, non-goals and residuals.
- [x] 0.5 Ran openspec strict validation for `keel-s2-sg-shell` (record result
  in PR/response).
- [x] 0.6 Committed only the OpenSpec planning files with title
  `docs(sg): plan S2 shell migration (#528) 🤖jixoai/keel@wedge1⌨️` and trailer
  `🤖 wedge1`; pushed `docs/s2-sg-shell-plan` and opened a PR whose body starts
  with `🤖jixoai/keel@wedge1⌨️`, includes `Refs #528`, states planning-only/open
  for review, and does not merge.

## S2-0. Dependency pin (separate change/PR; not this planning PR)

- [ ] S2-0.1 Confirm upstream tag state again before implementation: `sg-v1.7.0`
  at `66ab97244fd94f1df0b4664a00fb00663d4b9771`; no untagged main pin.
- [ ] S2-0.2 Open a separate dependency change/PR bumping
  `third_party/nsh-solid-glass` from `sg-v1.5.3` (`7f7ddfb`) to `sg-v1.7.0`
  (`66ab972`), updating `NOTICE`, the sg smoke `SG_VERSION` assertion and
  theme/submodule gates; CI green before S2-D.
- [ ] S2-0.3 Record in the bump PR that S2-A/B/C may start on `sg-v1.5.3` only
  if needed (NativeShell props exist there), while S2-D MUST wait for the
  `sg-v1.7.0` bump; never pin an unpublished commit.

## S2-A. Global NativeShell chrome, primary navigation, window config

- [ ] S2-A.1 Add the product NativeShell wrapper at `web/App.tsx` (or a small
  app-shell content module): pass `items`/`activeId={store.route()}`/
  `onNavigate`, route/session `title`/`subtitle`, `brand` (KeelMark via
  `logo`), `labels`, `headerMeta`, `headerActions`, `toolbarLeading`,
  `contentMode`, `mobileNav`, `mobileNavMax={3}`, `forceMobile` tied to Keel
  ≤767, `defaultCollapsed={primaryNavCollapsedNow()}`, `appearanceToggle`,
  `onAppearanceChange={applyAppearance}`, `children`; keep route `If`s and
  root overlays (`CommandPalette`, toasts, delete/share/bot/freeze/model,
  notification/sound panels) at root.
- [ ] S2-A.2 Delete the Keel system-bar chrome in
  `web/src/screens/system-bar.tsx` (`SystemBar`, custom `TitleBar`,
  `SystemBreadcrumb`, `WindowControls`/`WindowButton`,
  `windowControlsAvailable`, material/padding logic) and
  `system-bar-metrics.ts`; keep/relocate `systemBarConnectionNotice` and
  `SystemBarOverlays`; move plugin top-band (`PluginTopPanels`), brand/mark and
  system actions into NativeShell slots without Keel style overrides.
- [ ] S2-A.3 Remove `PrimaryNav`, `PrimaryNavRow`, `BottomBar` and
  `BooksChrome` chrome from `web/src/screens/books/shell.tsx`; keep `Paper`,
  `IndexColumn`, `SummaryBand`, `BackToIndex` and move
  `identityStream`/`botAccess` sync effects to the app root. Update
  `reads/board/embed` harnesses that mount `BooksChrome`.
- [ ] S2-A.4 Convert `web/src/screens/books/nav-model.ts` to a `ShellItem`
  adapter (id/title/icon/group, capability-gated visibility, one source of
  truth), wire `mobileNavMax={3}` and `forceMobile`; retain
  `nav-state.ts` restore for `defaultCollapsed`, and ensure the async restore
  completes before NativeShell's first mount (NativeShell snapshots
  `defaultCollapsed` once; gate render on a restored signal and test a stored
  `"1"` launch); remove obsolete custom partition/toggle/narrow logic;
  document the missing NativeShell `onCollapsedChange` write-through as a
  residual/upstream request.
- [ ] S2-A.5 Change `web/nsh.json` `window` to `titleBar: { style: "hidden",
  height: 44 }`, `transparent: true`, remove `controlsOffset`; delete
  `installWindowMaterial()` call and Keel root `shellWindowSurface` background;
  verify native two-pane TitleBar insets (macOS traffic lights/Windows caption)
  and no app-drawn window controls.
- [ ] S2-A.6 Remove product-shell `resolveShellMaterial`/`shellSurfaceStyle`
  imports from the deleted bar/books files; keep/update
  `materials.test.ts` call-site guard; no sg style override; no palette/theme
  change.
- [ ] S2-A.7 Update shell tests/harnesses and affected specs
  (`system-bar.test.tsx`/`tui`, `books*.tui`, `App.tui`, settings IA shell
  entry, i18n English, plugins slots, board/books harnesses; base
  `client-shell`/`app-shell` requirements for titlebar/system bar/primary
  nav/mobile). Keep 3 daily tabs + More (Settings in More) and all routes,
  permission gates, deep links and TUI text labels.
- [ ] S2-A.8 Evidence + review: script-generated before/after report for every
  changed visual file at 390/768/1024/1440 × light/dark, native macOS capture
  (Windows code-path documented if unavailable), `UNCOVERED=0`; independent
  A/B/C axes + fresh vision PASS; P0/P1 zero; `nsh check` web+kit, affected
  TUI/web tests, registry/pages/import/theme/alignment/shards gates, sg
  consumer style lint and `git diff --check` pass. PR cites the Owner as-is
  rule and updates base specs.

## S2-B. Settings secondary navigation + legacy settings shell removal

- [ ] S2-B.1 Build the settings `NativeShellSecondaryNav` from
  `SETTINGS_GROUPS` when `route === "settings"`: `id/title/icon/detail`,
  `activeId` = active group, `onNavigate` opens group home/default section
  (preserve `settings-nav.ts` as the single table and capability gates).
- [ ] S2-B.2 Reduce `SettingsFrame` to content: remove `GroupRail`,
  `SectionRail`, `ResizablePane`/`settings-split`, 1280/768/phone rail
  branches and Keel glass card chrome; keep `SettingsHomeGroups` in content
  for phone/home, keep `SectionTabs` in content for sections (existing tabs
  until sg Tabs in S3) and breadcrumb/back affordances; phone hides
  `secondaryNav` and keeps groups/sections reachable in content.
- [ ] S2-B.3 Delete the legacy `web/src/ui/kit/layout/settings-shell.tsx`
  export/file and update kit manifest, preview manifest, generated registry
  and pages coverage; remove `resizable-pane.tsx` if no consumer remains.
- [ ] S2-B.4 Update `settings.tsx`/`settings-frame.tsx` props and tests
  (`settings-ia.tui`, settings screen tests, harnesses): deep links, section
  permission faces, group selection, back paths, module-scoped section memory
  and 390/768/1024/1280/1440 behavior unchanged; testIDs updated to
  `native-secondary-nav`/kept content IDs.
- [ ] S2-B.5 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark (1280 global sidebar + groups column +
  tabbed content; 390 one-column content with no secondaryNav); `UNCOVERED=0`;
  A/B/C + vision PASS, P0/P1 zero; all gates; base `app-shell`/`pane-resize`/
  `ui-kit` settings clauses updated; PR cites Owner as-is rule.

## S2-C. Workspace fill columns, header slots, WorkspaceShell/Sidebar removal

- [ ] S2-C.1 Render the workspace route with `contentMode="fill"` (no outer
  `Scroll`/padding; `native-shell-fill`, no `native-shell-scroll`); inner
  content owns WorkNavigation, main conversation/draft/employee/list and
  optional SessionStatusPane columns with independent scrolling.
- [ ] S2-C.2 Move `WorkspaceHeader` content into NativeShell slots: back
  (`chevron-left`) → `toolbarLeading` in single column; session title →
  `title`; run state/model facts → `subtitle`/`headerMeta` (NativeShell moves
  `headerMeta` to compact overflow/mobile More); share, side-pane toggle and
  `SessionModelChip` → `headerActions`/appropriate slot; keep testIDs on
  content controls where possible and ensure 390 reachability.
- [ ] S2-C.3 Delete `WorkspaceShell`/`ShellColumn`/`SidePane` chrome from
  `workspace-shell.tsx` and `Sidebar`/`SidebarCollapseStrip` from
  `sidebar.tsx` (delete files); keep right-pane toggle/auto-collapse (<480),
  sidePaneFits (>1024), width restore/keyboard/reset via kept content
  `resizable.tsx` or documented raw content columns; record sidebar <360
  auto-collapse/collapse-strip loss and missing `onCollapsedChange` as
  residual/upstream request.
- [ ] S2-C.4 Update workspace/embed/chat harnesses and tests
  (`workspace-shell`/`workspace-sidebar`/`workspace-main`/`workspace-side-pane`
  assertions, TUI, board/books flows); preserve route/permission behavior,
  draft/employee detail, single-column list/chat switch and long-history
  scroll isolation.
- [ ] S2-C.5 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark, 1280 three content columns + fill/no outer
  scroll, right-pane toggle/width/auto-collapse, long-history scroll guard,
  native titlebar/safe-area checks; `UNCOVERED=0`; A/B/C + vision PASS,
  P0/P1 zero; all gates; base `app-shell`/`ui-kit`/`pane-resize` clauses
  updated; PR cites Owner as-is rule.

## S2-D. Gallery/preview AppShell adoption

- [ ] S2-D.1 Wrap `web/kit/KitGallery.tsx` in sg `AppShell`: nav items from
  `KIT_GROUPS`, active group/scroll or filter, `contentMode="fullBleed"`,
  status dock counts (`statusLeft`/`statusRight`), `brand`/`title`/`labels`,
  built-in `appearanceToggle`/`onAppearanceChange`; remove custom Header/chrome
  shell; keep kit cards/content for S3.
- [ ] S2-D.2 Wrap `web/kit/ComponentsPreview.tsx` review modes in `AppShell`
  (items = `PREVIEW_SECTIONS` + `all`, `activeId=sectionFilter`,
  `onNavigate=selectSection`, `contentMode="fullBleed"`, `topBar`/
  `topBarPlacement` for review actions where appropriate, status counts);
  avoid nested AppShell when `mode=kit` renders `KitGallery`; preserve
  `?mode=canvas|shell`, `CanvasChromeApp`, generated registries, import
  boundaries and pages coverage; add `window` config to `web/kit/nsh.json`/
  preview hosts if native gallery evidence runs.
- [ ] S2-D.3 Keep `ShellPreview` internal five-layer simulator as preview-only
  content (not migrated in S2) and record it as S3/S4 residual; do not claim
  product shell change for preview-only layers.
- [ ] S2-D.4 Update gallery/preview tests and gates (`KitGallery`,
  `ComponentsCanvas`, `pages-coverage`, `gen-registry --check`,
  `preview-boundary`); run `nsh check` in `web` and `web/kit`; verify `/kit`,
  `?mode=kit`, default preview, `?mode=canvas`, `?mode=shell`.
- [ ] S2-D.5 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark, AppShell as-is/no style overrides, no double
  scroll, `UNCOVERED=0`; A/B/C + vision PASS, P0/P1 zero; PR cites Owner
  as-is rule and notes `sg-v1.7.0` bump prerequisite.

## Cross-slice gates / open items

- [ ] X.1 Before any slice is called done: independent A/B/C axes (security,
  functional/link, visual/device) and fresh vision PASS; P0/P1 zero; scripted
  HTML/JSON report with per-changed-file before/after or allowed exemption
  rows; `UNCOVERED=0` by the project's changed-file definition;
  `sourceDirtyAtCapture` recorded; no `/tmp` paths or production writes.
- [ ] X.2 Keep residual list current: NativeShell `onCollapsedChange` gap,
  settings groups via `secondaryNav` vs items choice, `forceMobile` ≤767,
  390 header-action fit, plugin top-band placement, right-pane/resizable
  content decision, Windows Mica/blur host coverage, and the separate
  `sg-v1.7.0` bump. Record any upstream API requests with issue/PR references.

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
  `sg-v1.6.0` `f709e9f0…`; verified `sg-v1.5.3` has no
  `scripts/lint-solid-glass.mjs` while `sg-v1.7.0` does; verified NativeShell
  header/mobile/scroll source behavior and UnifiedShell's actual props.
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md`, and
  `specs/solid-glass-shell/spec.md` with selection, mapping, window contract,
  S2-A/B/C/D slices, non-goals and residuals.
- [x] 0.5 Ran openspec strict validation for `keel-s2-sg-shell` and
  `git diff --check`.
- [x] 0.6 Committed only the OpenSpec planning files with title
  `docs(sg): plan S2 shell migration (#528) 🤖jixoai/keel@wedge1⌨️` and trailer
  `🤖 wedge1`; pushed `docs/s2-sg-shell-plan` and opened PR #544 whose body
  starts with `🤖jixoai/keel@wedge1⌨️`, includes `Refs #528`, states
  planning-only/open for review, and does not merge.
- [x] 0.7 Independent review NO-MERGE fixes applied: `/kit` bypass (no double
  shell), 390 `headerActions`/`headerMeta` mobile rule, TUI built-in-control
  label gap (no false label-parity promise), all product NativeShell routes
  `contentMode="fill"`, accurate UnifiedShell/railFooter/hideBottomBar/AuthGate/
  selector/deletion-cleanup/`?mode=shell`/`forceMobile` notes, and
  `sg-v1.7.0` bump as all-slice precondition. Re-validated and pushed same
  branch; not merged.

## S2-0. Dependency pin (separate change/PR; precondition for S2-A/B/C/D)

- [x] S2-0.1 Confirmed upstream tag state before implementation: `sg-v1.7.0`
  is annotated tag `54a343db0682047ff08bb7987aeac59dec2a3d21` peeling to
  `66ab97244fd94f1df0b4664a00fb00663d4b9771`; checked out by tag, no untagged
  main pin.
- [x] S2-0.2 Opened a separate dependency change/PR bumping
  `third_party/nsh-solid-glass` from `sg-v1.5.3` (`7f7ddfb`) to `sg-v1.7.0`
  (`66ab972`) in PR #546 (merged `b2b9396c`, CI green); NOTICE, the sg smoke
  `SG_VERSION` assertion and theme/submodule gates were updated.
  - Bump branch `chore/sg-v1.7.0` updates gitlink to `66ab972`, NOTICE to
    `sg-v1.7.0` (license/NOTICE text unchanged, MIT), smoke `SG_VERSION=1.7.0`
    and `UnifiedShell` export availability; `theme/` (`solid-glass.json`
    sha256 `3b0eb72b…`, plus `solid-glass.lock.json`) is unchanged from
    `sg-v1.5.3`.
- [x] S2-0.4 Post-S2-A dependency bump (separate PR, branch
  `chore/sg-v1.8.1`): `sg-v1.7.0` (`66ab972`) → latest published
  **`sg-v1.8.1`** (annotated tag `5ff83383…` peeling to
  `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; `git ls-remote` confirmed no
  newer tag). Includes `sg-v1.7.1` (#79 reactive Badge/Dot/Button appearance,
  #78 Badge `info` tone/NativeShell `collapseSidebar` label/Tabs+CardTitle+
  CardDescription testIDs, #76 icons), `sg-v1.7.2` (NativeShell/AppShell
  left-nav scroll under overlaid brand/search header + sidebarBlur top ramp)
  and `sg-v1.8.0` Batch 1 families (Calendar/DatePicker/TimeField, color
  picker, EmojiPicker, Carousel, DataTable/Tree/Scrollbar, Toolbar/MenuBar,
  AspectRatio/Drawer); `sg-v1.8.1` is a demo-only patch (src/sg/** plus
  version.ts only). NOTICE/smoke `SG_VERSION=1.8.1` + representative family
  assertions, README/design pin text, `nativeGlass={false}` on the opaque
  window (INTEGRATION §5 fallback opt-in), and post-bump NativeShell visual
  evidence under `evidence/2026-12-20-sg-v1.8.1/` follow in that PR.
- [x] S2-0.3 Recorded that `scripts/lint-solid-glass.mjs` exists only in
  `sg-v1.7.0` (running it on `sg-v1.5.3` fails MODULE_NOT_FOUND), so every
  S2 slice runs on the bumped pin and no slice claims the lint gate on
  `sg-v1.5.3`; never pin an unpublished commit. Verified on the bumped pin:
  `--self-test` passes 7/7; `--root web` reports 4 pre-existing
  `standard-select` hits (Keel's intentional `nsh/base` Select/Combobox
  wrappers in `web/src/ui/kit/components/select.tsx`, `combobox.tsx` and
  `web/src/open-intelligent/ui/menus.tsx`), so the lint is recorded here and
  not wired into S2-0 CI; S2 slices run it after this bump.

## S2-A. Global NativeShell chrome, primary navigation, window config

- [x] S2-A.1 Add the product shell structure in `web/App.tsx`: keep `Head` and
  root overlays at root; when `store.auth() !== "ok"` render `<AuthGate />`
  **outside any shell** (no items/sidebar/toolbar/bottom bar/plugin top-band;
  root theme background; verify web login + native local-admin at 390/1280);
  when authenticated and `store.route() === "kit"` render `<KitGallery />`
  directly **outside NativeShell** (temporary bare page until S2-D; no double
  shell); otherwise render one `NativeShell` around route content with
  `items`/`activeId={store.route()}`/`onNavigate`, route/session
  `title`/`subtitle`, `brand` (KeelMark via `logo`), `labels`, `headerMeta`,
  `headerActions`, `toolbarLeading`, **`contentMode="fill"` for every wrapped
  route**, `mobileNav`, `mobileNavMax={mobilePrimaryMax(count)}`,
  `forceMobile={singleColumn() ? true : undefined}` (never explicit `false`;
  preserves sg's own non-desktop mobile detection), `defaultCollapsed`
  (pre-mount restore), `appearanceToggle`,
  `onAppearanceChange={applyAppearance}`, `nativeGlass={false}` (opaque
  window: INTEGRATION §5 requires explicit fallback opt-in; added in the
  post-S2-A `sg-v1.8.1` bump), `children`. Do NOT pass
  `secondaryNav` in S2-A (S2-B adds settings secondaryNav); do NOT use sg
  `scroll` mode for product routes.
- [x] S2-A.2 Delete Keel system-bar chrome in
  `web/src/screens/system-bar.tsx` (`SystemBar`, custom `TitleBar`,
  `SystemBreadcrumb`, `WindowControls`/`WindowButton`,
  `windowControlsAvailable`, material/padding logic) and
  `system-bar-metrics.ts`; keep/relocate `systemBarConnectionNotice` and
  `SystemBarOverlays`; map slots: `headerMeta` = `PluginTopPanels` +
  `ConnectionNotice` + mobile-reachable non-critical global actions (sound
  menu, notifications, command palette, settings door on plugins/kit) +
  desktop-only breadcrumb/context wrapped in `If when={!isMobile()}`;
  `headerActions` = minimal critical workspace controls (session model chip,
  owner-only share, side-pane toggle only when >1024; count built-in 31pt
  appearance circle in 390 budget); `toolbarLeading` = workspace back/context
  in single column; `toolbarActions`/`toolbarSearch` only desktop-only extras,
  never mobile-needed actions (phone More sheet contains only `headerMeta` +
  nav list and mobile toolbar hides `headerMeta`/`toolbarActions`/
  `toolbarSearch`). No Keel style overrides.
- [x] S2-A.3 Remove `PrimaryNav`, `PrimaryNavRow`, `BottomBar` and
  `BooksChrome` chrome from `web/src/screens/books/shell.tsx`; keep `Paper`,
  `IndexColumn`, `SummaryBand`, `BackToIndex` and move
  `identityStream`/`botAccess` sync effects to app root. Accept/document the
  draft `hideBottomBar` delta: NativeShell has no hide-bottom-bar-only prop and
  `mobileNav={false}` disables mobile mode entirely, so the workspace draft
  page keeps the NativeShell bottom bar at ≤767; verify draft content/actions
  stay above the bar and reachable. Update board/books/embed harnesses that
  mount `BooksChrome`.
- [x] S2-A.4 Convert `web/src/screens/books/nav-model.ts` to a `ShellItem`
  adapter (id/title/icon/group, capability-gated visibility, one source of
  truth); include a group for settings; note `railFooter` is a content slot
  only (not a selectable/active-state footer row) so settings is the last
  item/group; wire `mobileNavMax={mobilePrimaryMax(count)}` and `forceMobile={singleColumn() ? true :
  undefined}`; retain `nav-state.ts` restore for `defaultCollapsed`, and
  ensure the async restore completes before NativeShell's first mount
  (NativeShell snapshots `defaultCollapsed` once; gate render on a restored
  signal and test a stored `"1"` launch); remove obsolete custom
  partition/toggle/narrow logic; document missing NativeShell
  `onCollapsedChange` write-through as residual/upstream request.
- [x] S2-A.5 Change `web/nsh.json` `window` to `titleBar: { style: "hidden",
  height: 44, controls: "system" }` (opaque window; no `transparent`), remove `controlsOffset`; delete
  `installWindowMaterial()` call and Keel root `shellWindowSurface` background;
  verify native two-pane TitleBar insets (macOS traffic lights/Windows caption)
  and no app-drawn window controls.
- [x] S2-A.6 Remove product-shell `resolveShellMaterial`/`shellSurfaceStyle`
  imports from deleted bar/books files; keep/update `materials.test.ts`
  call-site guard; no sg style override; no palette/theme change.
- [x] S2-A.7 Migrate tests/harnesses to sg shell selectors and localized labels
  (design §4.3): replace Keel per-item testIDs (`books-chapter-*`,
  `books-settings`, `books-tab-*`, `books-more*`, `books-rail*`,
  `keel-system-bar`/`system-bar-*`, etc.) with sg container IDs
  (`native-shell`, `native-sidebar`, `native-mobile-nav`, `native-more-panel`,
  `native-toolbar`, `native-shell-title`, etc.) + localized
  label/text/role selectors; pass complete localized `labels`; update affected
  files (`system-bar.test.tsx`/`tui`, `books*.tui`, `App.tui`,
  `settings-ia.tui` shell entry, `i18n-english.tui`, `plugins/slots.tui`,
  `bots-teams`/`table-geometry`/`open-intelligent`/`slice5` tests, board/books
  harnesses) and base specs (`client-shell` hidden titlebar/system bar;
  `app-shell` primary nav/mobile). Preserve 3 daily tabs + More (Settings in
  More), routes, permission gates, deep links.
- [x] S2-A.8 TUI: keep text-bearing shell/content checks (title/subtitle, nav
  labels, More sheet, Keel content); do NOT claim visible/addressable label
  parity for sg's icon-only built-in collapse/appearance controls (toolbar/
  sidebar `circleButton`, collapsed/mobile appearance circle). Record the gap
  + upstream request (terminal label/replaceable/hide-collapse API) in the
  slice report; tests must not assert that unfulfilled parity; do not add Keel
  icon fallbacks.
- [ ] S2-A.9 Evidence + review: script-generated before/after report for every
  changed file at 390/768/1024/1440 × light/dark; verify `contentMode="fill"`
  keeps all wrapped full-height pages bounded with internal scroll (no
  zero-height page/nested outer scroll), AuthGate shell-less at 390/1280,
  `/kit` bypass/no NativeShell, header actions fit 390 with appearance circle,
  desktop context absent from phone More, plugin top-band reachable, draft
  bottom bar non-overlap, native macOS capture (Windows code path documented if
  unavailable), `UNCOVERED=0`; independent A/B/C axes + fresh vision PASS;
  P0/P1 zero; `nsh check` web+kit, affected TUI/web tests, sg consumer style
  lint (after S2-0 bump), registry/pages/import/theme/alignment/shards gates
  and `git diff --check` pass. PR cites the Owner as-is rule and updates base
  specs.

## S2-B. Settings secondary navigation + legacy settings shell removal

- [x] S2-B.1 Build the settings `NativeShellSecondaryNav` from
  `SETTINGS_GROUPS` when `route === "settings"`: `id/title/icon/detail`,
  `activeId` = active group, `onNavigate` opens group home/default section
  (preserve `settings-nav.ts` as the single table and capability gates). This
  `secondaryNav` is added in S2-B (not S2-A).
- [x] S2-B.2 Reduce `SettingsFrame` to content inside the existing NativeShell
  `contentMode="fill"`: remove `GroupRail`, `SectionRail`,
  `ResizablePane`/`settings-split`, 1280/768/phone rail branches and Keel glass
  card chrome; keep `SettingsHomeGroups` in content for phone/home, keep
  `SectionTabs` in content for sections (existing tabs until sg Tabs in S3) and
  breadcrumb/back affordances; phone hides `secondaryNav` and keeps groups/
  sections reachable in content. Declare the layout change at 1280 (global
  sidebar + groups secondary column + tabbed content; no separate section rail/
  card) while preserving data/permission/deep-link/section-memory/back
  behavior.
- [x] S2-B.3 Delete legacy `web/src/ui/kit/layout/settings-shell.tsx` and
  `ResizablePane` if no consumer remains, with full cleanup (§4.3):
  `web/src/ui/kit/layout/index.ts` exports; `web/kit/kit-manifest.tsx` entries;
  `web/kit/preview/preview-manifest.tsx` entries/tags/composites/type entries;
  regenerate `web/kit/kit-registry.generated.tsx`; remove
  `web/kit/preview/components-canvas.tsx` `SettingsShell` branch; update
  `web/kit/preview/pages-coverage.generated.ts`/`.md`; remove
  `resizable-pane.fixture.tsx`/`resizable-pane-drag.fixture.tsx`/mounted
  container tests; keep `resizable-pane.tsx`'s pure width policy for the
  workspace shell/S2-C consumers; update `web/kit/ComponentsCanvas.test.tsx`
  source checks.
- [x] S2-B.4 Update `settings.tsx`/`settings-frame.tsx` props and tests
  (`settings-ia.tui`, settings screen tests, harnesses) with §4.3 selectors:
  settings groups via `id:native-secondary-nav >> label:<localized group>` and
  content section IDs preserved where mounted; data/navigation/permission
  behavior unchanged (deep links, section permission faces, group selection,
  module-scoped section memory, back paths); layout expectations updated to
  the declared 1280/768/390 change and localized labels.
- [ ] S2-B.5 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark (1280 global sidebar + groups secondary column
  + tabbed content; 390 one-column content with no secondaryNav); data/
  permission/deep-link checks pass; `UNCOVERED=0`; A/B/C + vision PASS, P0/P1
  zero; all gates (`gen-registry --check`, `pages-coverage --check`, preview/
  ComponentsCanvas tests, sg lint); base `app-shell`/`pane-resize`/`ui-kit`
  settings clauses updated; PR cites Owner as-is rule and states layout delta.

## S2-C. Workspace fill columns, header slots, WorkspaceShell/Sidebar removal

- [ ] S2-C.1 Keep workspace on NativeShell `contentMode="fill"` (no outer
  scroll/padding; `native-shell-fill`, no `native-shell-scroll`); inner content
  owns WorkNavigation, main conversation/draft/employee/list and optional
  SessionStatusPane columns with independent scrolling.
- [ ] S2-C.2 Move `WorkspaceHeader` content into NativeShell slots with the
  mobile rule: back (`chevron-left`) → `toolbarLeading` in single column;
  session title → `title`; run-state/model facts → `subtitle`/`headerMeta`
  (desktop-only breadcrumb/context gated `!isMobile()`; NativeShell moves
  `headerMeta` to compact overflow/mobile More); share, side-pane toggle (>1024
  only) and `SessionModelChip` → minimal `headerActions` (count built-in 31pt
  appearance circle at 390); never put mobile-critical controls in
  `toolbarActions`/`toolbarSearch`. Keep testIDs on content controls where
  possible and ensure 390 reachability + draft bottom-bar non-overlap.
- [ ] S2-C.3 Delete `WorkspaceShell`/`ShellColumn`/`SidePane` from
  `workspace-shell.tsx` and `Sidebar`/`SidebarCollapseStrip` from
  `sidebar.tsx` (delete files) with full cleanup (§4.3): `layout/index.ts`
  exports; `web/kit/kit-manifest.tsx` entries; `web/kit/preview/preview-manifest.tsx`
  tags/composites/type entries; regenerate `kit-registry.generated.tsx`;
  remove `web/kit/preview/components-canvas.tsx` `WorkspaceShell` branch;
  update `web/kit/ComponentsCanvas.test.tsx`; update
  `web/kit/preview/pages-coverage.generated.ts`/`.md` notes; delete/retire
  `web/src/ui/kit/layout/sidebar-collapse-affordance.fixture.tsx` +
  `sidebar-collapse-affordance.test.tsx` (replace with NativeShell collapse
  coverage or record removal); update `web/src/embed/chat-view.harness.tsx`
  and workspace/embed/chat harnesses. Keep right-pane toggle/auto-collapse
  (<480), sidePaneFits (>1024), width restore/keyboard/reset via kept content
  `resizable.tsx` or documented raw content columns; record sidebar <360
  auto-collapse/collapse-strip loss and missing `onCollapsedChange` as
  residual/upstream request.
- [ ] S2-C.4 Update workspace/embed/chat tests and harnesses with §4.3
  selectors/localized labels (`workspace-shell`/`workspace-sidebar`/
  `workspace-main`/`workspace-side-pane` assertions, TUI, board/books flows);
  preserve route/permission behavior, draft/employee detail, single-column
  list/chat switch and long-history scroll isolation; TUI keeps text-bearing
  checks only (built-in icon-only control gap recorded; no label-parity claim).
- [ ] S2-C.5 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark, 1280 three content columns + fill/no outer
  scroll, right-pane toggle/width/auto-collapse, draft bottom-bar non-overlap,
  long-history scroll guard, native titlebar/safe-area checks; no dangling
  kit/preview/registry/fixture references; `UNCOVERED=0`; A/B/C + vision PASS,
  P0/P1 zero; all gates; base `app-shell`/`ui-kit`/`pane-resize` clauses
  updated; PR cites Owner as-is rule.

## S2-D. Gallery/preview AppShell adoption

- [ ] S2-D.1 Add/verify `web/App.tsx` kit bypass as S2-D acceptance:
  authenticated `route === "kit"` renders `<KitGallery />` directly outside
  NativeShell (no NativeShell wrapper, no double shell). Confirm `/kit` had no
  nested shell in all modes.
- [ ] S2-D.2 Wrap `web/kit/KitGallery.tsx` in sg `AppShell`: nav items from
  `KIT_GROUPS`, active group/scroll or filter, `contentMode="fullBleed"`,
  status dock counts (`statusLeft`/`statusRight`), `brand`/`title`/`labels`,
  built-in `appearanceToggle`/`onAppearanceChange`; remove custom Header/chrome
  shell; keep kit cards/content for S3.
- [ ] S2-D.3 Wrap `web/kit/ComponentsPreview.tsx` default/`?mode=canvas` review
  modes in `AppShell` (items = `PREVIEW_SECTIONS` + `all`,
  `activeId=sectionFilter`, `onNavigate=selectSection`,
  `contentMode="fullBleed"`, `topBar`/`topBarPlacement` for review actions
  where appropriate, status counts); `mode=kit` returns `KitGallery` directly
  (no nested AppShell); preserve `CanvasChromeApp` content, generated
  registries, import boundaries and pages coverage; add `window` config to
  `web/kit/nsh.json`/preview hosts if native gallery evidence runs.
- [ ] S2-D.4 `?mode=shell` boundary: `ShellCanvasApp`
  (`web/kit/preview/canvas/shell-app.tsx`) is a separate preview-only entry
  rendering `ShellPreview`; S2-D does NOT handle it in `ComponentsPreview`
  modes, does NOT re-skin `ShellPreview` or wrap it in AppShell, and does NOT
  claim AppShell as-is for `?mode=shell` (smoke-load/preview-only screenshot
  only). Record as S3/S4 residual.
- [ ] S2-D.5 Update gallery/preview tests and gates (`KitGallery`,
  `ComponentsCanvas`, `pages-coverage`, `gen-registry --check`,
  `preview-boundary`); run `nsh check` in `web` and `web/kit`; verify `/kit`,
  `?mode=kit`, default preview, `?mode=canvas` use AppShell as-is with no double
  scroll; verify `?mode=shell` still loads preview-only ShellPreview and label
  it preview-only.
- [ ] S2-D.6 Evidence + review: before/after per changed file at
  390/768/1024/1440 × light/dark, `/kit` outside NativeShell with AppShell,
  AppShell as-is/no style overrides, no double scroll, `?mode=shell` labeled
  preview-only, `UNCOVERED=0`; A/B/C + vision PASS, P0/P1 zero; PR cites Owner
  as-is rule and `sg-v1.7.0` bump prerequisite.

## Cross-slice gates / open items

- [ ] X.1 Before any slice is called done: independent A/B/C axes (security,
  functional/link, visual/device) and fresh vision PASS; P0/P1 zero; scripted
  HTML/JSON report with per-changed-file before/after or allowed exemption
  rows; `UNCOVERED=0` by the project's changed-file definition;
  `sourceDirtyAtCapture` recorded; no `/tmp` paths or production writes.
- [ ] X.2 Selector/i18n/deletion cleanup verified per §4.3: no stale Keel
  shell testIDs in tests, no dangling manifest/registry/preview/pages/fixture
  refs, `labels` complete/localized, `gen-registry --check` and
  `pages-coverage --check` pass.
- [ ] X.3 Scroll ownership verified: all product NativeShell routes use
  `contentMode="fill"`, AppShell gallery/preview uses `contentMode="fullBleed"`,
  no sg `scroll` auto-height wrapper around full-height pages, no nested outer
  scroll, no zero-height pages.
- [ ] X.4 Keep residual list current: NativeShell `onCollapsedChange` gap,
  settings groups via `secondaryNav` vs items choice + declared layout delta,
  `forceMobile` conditional/never false, 390 header action fit/headerMeta-only
  mobile reachability + appearance circle budget, desktop context omitted from
  phone More, TUI built-in icon-only controls gap/upstream request,
  right-pane/resizable content decision, draft `hideBottomBar` delta, `/kit`
  and `?mode=shell` shell boundaries, deletion cleanup scope, Windows Mica/blur
  host coverage, and the `sg-v1.7.0` bump precondition. Record upstream API
  requests with issue/PR references.

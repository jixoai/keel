# solid-glass-shell Specification

## Purpose

Define S2 of Keel's Solid Glass adoption: shell selection per host, the Keel
→ sg slot mapping, the window/titlebar contract, and slice/evidence
boundaries. S2 consumes sg shells as-is under the Owner's 2026-12-19 rule.

## ADDED Requirements

### Requirement: S2 selects sg shells per host without style overrides

S2 MUST use `NativeShell` for product routes (native, web, TUI) and `AppShell`
for gallery/preview, with no `UnifiedShell` and no Keel style overrides on sg
chrome. `/kit` bypasses NativeShell (App renders KitGallery directly; KitGallery
owns AppShell in S2-D), and unauthenticated `AuthGate` renders outside any
shell. `?mode=shell` stays preview-only, not AppShell. The `sg-v1.7.0` bump is
a precondition for all slices, never an untagged pin.

#### Scenario: host selection is explicit
- **WHEN** the S2 design or an implementation PR is reviewed
- **THEN** NativeShell is named for product native/web/TUI, AppShell for
  gallery/preview, and UnifiedShell is rejected with its actual missing
  contracts recorded (no wide top bar/toolbarActions/toolbarSearch/secondaryNav/
  statusBar/contentMode/mobile bottom nav; narrow hides headerMeta)
- **AND** the pinned sg tag/commit and the separate mandatory pin-bump rule
  (including `lint-solid-glass.mjs` absent in v1.5.3) are recorded

#### Scenario: no double shell or preview-only claim
- **WHEN** routes `/kit`, `AuthGate` and `?mode=shell` are checked
- **THEN** `/kit` is not wrapped by NativeShell and renders KitGallery directly
  (KitGallery owns AppShell in S2-D)
- **AND** `AuthGate` renders outside NativeShell with no items/sidebar/toolbar/
  bottom bar/plugin top-band
- **AND** `?mode=shell` (`ShellCanvasApp`/`ShellPreview`) remains preview-only
  and is not claimed as AppShell

#### Scenario: sg shell stays as-is
- **WHEN** the S2 diff or evidence is inspected
- **THEN** no Keel style override is applied to an sg shell component or its
  internal rows/toolbar/mobile bar
- **AND** `web/theme.solid-glass.json` remains the stock sg theme
- **AND** the PR cites the Owner's 2026-12-19 as-is rule

### Requirement: NativeShell maps Keel chrome, navigation and full-height content

Keel MUST map the global bar/primary nav to NativeShell slots/items, phone nav
to `mobileNav` with `mobileNavMax={mobilePrimaryMax(count)}` and `forceMobile={singleColumn() ? true
: undefined}`, header actions to `headerMeta`/`headerActions`, and appearance
to `appearanceToggle`/`onAppearanceChange`. All product NativeShell routes MUST
use `contentMode="fill"` in S2; gallery/preview uses `fullBleed`.

#### Scenario: desktop primary navigation
- **WHEN** the product opens at a desktop viewport
- **THEN** the NativeShell sidebar renders visible primary entries
  (workspace/board/teams/settings, capability-gated) with the active route
  selected, using the same nav table and navigation results as before
- **AND** `railFooter` is used only as a content slot (no selectable footer
  item); settings is the last item/group

#### Scenario: phone primary navigation and forceMobile
- **WHEN** the viewport is 390 (or any Keel ≤767 single-column layout)
- **THEN** NativeShell shows at most three visible entries plus 「更多」
  (`mobileNavMax={mobilePrimaryMax(count)}`, one slot always reserved for More) and Settings is reachable from More
- **AND** `forceMobile` is true only in that branch and `undefined` otherwise
  (never explicit `false`, which would suppress sg's own mobile detection)
- **AND** capability gates/navigation results are unchanged; no horizontal
  overflow at 390/768/1024/1440

#### Scenario: mobile header actions, More and headerMeta
- **WHEN** 390 renders the toolbar and More sheet
- **THEN** mobile-reachable non-critical actions (sound/notifications/command/
  settings door) are in `headerMeta` (phone More sheet), not `toolbarActions`/
  `toolbarSearch` (hidden on mobile and absent from More)
- **AND** `headerActions` is a minimal critical set that fits 390 alongside the
  built-in 31pt appearance circle; desktop-only breadcrumb/context is gated
  `!isMobile()` and absent from phone More
- **AND** plugin top-band contributions remain reachable from desktop header
  and phone More with no blank fake panel when empty

#### Scenario: full-height pages and scroll ownership
- **WHEN** workspace, settings, board, chapters/identity/records, plugins or
  other product NativeShell routes render
- **THEN** NativeShell uses `contentMode="fill"` and does not use sg `scroll`
  mode's auto-height wrapper (which collapses `flex:1`/internal-`Scroll` pages
  such as SettingsFrame, board/page, Paper chapters, workspace)
- **AND** pages keep bounded height and own their internal scroll; no
  zero-height page or nested outer scroll; `AppShell` gallery/preview uses
  `contentMode="fullBleed"`

#### Scenario: workspace/settings content and draft delta
- **WHEN** workspace or settings renders under NativeShell
- **THEN** WorkNavigation and SessionStatusPane are content columns inside
  `contentMode="fill"`, not `secondaryNav`; settings uses `secondaryNav` for
  groups (added S2-B) and content tabs for sections, keeping `settings-nav.ts`,
  deep links and permission gates; phone hides `secondaryNav` and keeps groups/
  sections/back in content
- **AND** workspace header pieces map to `toolbarLeading`/`title`/`subtitle`/
  `headerMeta`/minimal `headerActions` per design
- **AND** the workspace draft route keeps the NativeShell bottom bar (accepted
  `hideBottomBar` delta; no overlap; `mobileNav={false}` would disable mobile
  mode) and `statusBar` remains unused

#### Scenario: overlays survive
- **WHEN** a plugin, command palette, notifications, sound or delete/share/
  model dialog opens
- **THEN** root overlays remain at the app root and keep their behavior

### Requirement: NativeShell collapse and TUI control gaps are recorded honestly

Keel MUST restore the stored primary-nav preference only via `defaultCollapsed`
at mount (completed before NativeShell's first mount) and MUST NOT fake
persistence with a custom toggle/sidebar. TUI MUST NOT claim label parity for
sg's icon-only built-in collapse/appearance controls; the gaps MUST be recorded
as upstream requests or accepted deltas.

#### Scenario: collapse restore and toggle gap
- **WHEN** the stored `keel:shell:primary-nav-collapsed` is set at launch
- **THEN** NativeShell starts with `defaultCollapsed` reflecting that value
  after the async restore completes before mount
- **AND** no Keel-drawn collapse toggle or persisted write-through is claimed
- **AND** the missing `onCollapsedChange`/controlled-collapse API and lost
  sidebar <360 auto-collapse are visible in the slice report

#### Scenario: TUI built-in controls
- **WHEN** TUI renders NativeShell on the terminal target
- **THEN** text-bearing shell content (title/subtitle, nav labels, More sheet)
  and Keel content remain testable
- **AND** sg's icon-only toolbar/sidebar collapse and appearance `circleButton`s
  are recorded as a known gap/upstream request (terminal label/replaceable/hide
  API), with no Keel icon fallback and no claim that TUI label parity passes

### Requirement: Window transparency and native title bar follow sg

`web/nsh.json` MUST use `window.titleBar = { style: "hidden", height: 44, controls: "system" }`
without `transparent`, with no `controlsOffset`. NativeShell's
native TitleBar panes MUST own traffic-light/caption room via
`titleBar().left`/`right`; Keel MUST NOT draw window controls or a custom
window material plan, and MUST remove `installWindowMaterial()` and root
material painting.

#### Scenario: window config and native controls
- **WHEN** the packaged macOS/Windows client opens
- **THEN** `nsh.json` has hidden title bar height 44, `controls: "system"`, no
  `transparent`, and no `controlsOffset`
- **AND** NativeShell's sidebar band owns the traffic-light inset on macOS and
  its toolbar band ends before caption buttons on Windows
- **AND** no `system-bar-window-controls`/custom window control code remains

#### Scenario: material and transparency
- **WHEN** macOS/Windows/web/TUI renders the product shell
- **THEN** the window is opaque with a hidden title bar: on Windows nsh draws the
  system caption buttons over the app and reports their width in `titleBar().right`;
  on macOS the traffic lights stay; the shell paints the token background on every
  host, with sg's view-level material contract where the host supports it
- **AND** the old Keel material plan/root background is not applied to the
  shell
- **AND** the report records honest host coverage and the Windows/macOS host caveat

### Requirement: S2 lands in independent evidence-backed slices

S2 MUST land as independent slices S2-A (global NativeShell chrome/primary
nav/window), S2-B (settings secondary nav/legacy settings shell), S2-C
(workspace fill/header/WorkspaceShell/Sidebar), and S2-D (gallery/preview
AppShell), each with its own PR, independent A/B/C axes, fresh vision, tests
and scripted evidence. This planning change implements none; S2-0 bump is a
precondition for every slice.

#### Scenario: slice review and evidence
- **WHEN** any S2 slice is proposed for merge
- **THEN** independent A/B/C axes and vision have reviewed it and P0/P1 are
  zero
- **AND** script-generated HTML/JSON evidence covers every changed file at
  390/768/1024/1440 × light/dark with before/after pairs or explicit
  exemptions and `UNCOVERED=0`
- **AND** gates (`nsh check` web/kit, affected TUI/web tests migrated to sg
  container IDs + localized label/text/role selectors and complete `labels`
  translations, registry/pages/import/theme/alignment/shards, sg consumer lint
  after the v1.7.0 bump, `git diff --check`) pass

#### Scenario: S2-D gallery/preview boundaries
- **WHEN** S2-D is reviewed
- **THEN** `App.tsx` kit bypass is in scope/verified (`route === "kit"` renders
  KitGallery directly outside NativeShell; KitGallery owns AppShell; no double
  shell)
- **AND** ComponentsPreview default/`?mode=canvas` use AppShell; `?mode=shell`
  remains preview-only ShellPreview and is not claimed as AppShell
- **AND** S2-B/S2-C deletion cleanup includes `gen-registry`/manifests/preview
  manifest/pages coverage/fixtures/tests in the same slice with no dangling refs

#### Scenario: scope boundaries stay intact
- **WHEN** S2 is compared with S3/S4 and product scope
- **THEN** S3 remaining kit components, S4 old-kit/token/style cleanup beyond
  explicitly superseded shell files, `open-intelligent` and preview-only
  ShellPreview/`?mode=shell` internals are not claimed implemented
- **AND** this planning change contains only OpenSpec proposal/design/spec/
  tasks and changes no production code, submodule pin, theme, evidence or
  issue #528

### Requirement: Gallery and preview own one pinned AppShell

S2-D MUST consume the pinned `sg-v1.11.1` `AppShell` as-is on the gallery and
preview hosts: `KitGallery` owns the shell for `/kit` and `?mode=kit`,
`ComponentsPreview` default and `?mode=canvas` wrap their review content in one
full-bleed shell, and `?mode=shell` stays the separate preview-only
`ShellCanvasApp`/`ShellPreview`. No mode may nest a second AppShell or a
NativeShell, and gallery/preview pages own their scrolling.

#### Scenario: one shell and one scroll owner
- **WHEN** `/kit`, `?mode=kit`, the default preview, `?mode=canvas` or
  `?mode=shell` renders
- **THEN** `/kit` and `?mode=kit` have exactly one `sg-shell` (KitGallery's),
  default/`?mode=canvas` have exactly one full-bleed `sg-shell`, and
  `?mode=shell` has none
- **AND** no mode mounts `native-shell`; gallery/preview have no
  `sg-shell-scroll` outer scroll (gallery and default preview own one inner
  Scroll; the canvas owns its viewport)
- **AND** no Keel style/paint is passed to the shell; only the Solid Glass
  barrel is imported

#### Scenario: gallery rail, counts and appearance
- **WHEN** KitGallery renders
- **THEN** the rail items are `KIT_GROUPS` and a press scroll-focuses that
  group's section while every manifest entry stays mounted for the kit gate
- **AND** the title `Keel UI Kit Gallery`, status-dock inventory counts, the
  complete localized `labels`, the built-in appearance toggle and the `/kit`
  return action are shell slots
- **AND** the custom header chrome is gone and the kit cards/content are kept

#### Scenario: preview review modes and the preview-only shell boundary
- **WHEN** ComponentsPreview renders
- **THEN** default and `?mode=canvas` use one full-bleed AppShell with
  `PREVIEW_SECTIONS` + `全部`, `activeId=sectionFilter`,
  `onNavigate=selectSection` and status counts, and the canvas content keeps
  its toolbar/registries while the rail filters its groups
- **AND** `?mode=kit` returns KitGallery directly (no nested shell)
- **AND** `?mode=shell` remains preview-only ShellPreview, is not re-skinned or
  claimed as AppShell, and is recorded as an S3/S4 residual
- **AND** topBar/topBarPlacement are not forced when the review controls cannot
  fit the 44 pt bar; native gallery window config is added only if native
  evidence runs

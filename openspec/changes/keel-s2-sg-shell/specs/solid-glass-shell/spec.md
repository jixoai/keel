# solid-glass-shell Specification

## Purpose

Define S2 of Keel's Solid Glass adoption: shell selection per host, the Keel
→ sg slot mapping, the window/titlebar contract, and slice/evidence
boundaries. S2 consumes sg shells as-is under the Owner's 2026-12-19 rule.

## ADDED Requirements

### Requirement: S2 selects sg shells per host without style overrides

S2 MUST use `NativeShell` for the product (native desktop, web, TUI) and
`AppShell` for gallery/preview; it MUST NOT use `UnifiedShell`. All shell
chrome and metrics MUST come from pinned sg components with no Keel style
overrides; Keel keeps only slots, props, labels, a11y and persistence
callbacks. Product uses NativeShell classic (`floatingCanvas` off) against
`sg-v1.7.0` (`66ab972`); pin bump is a separate change, never untagged main.

#### Scenario: host selection is explicit
- **WHEN** the S2 design or an implementation PR is reviewed
- **THEN** NativeShell is named for native desktop, web and TUI, AppShell is
  named for gallery/preview, and UnifiedShell is explicitly rejected with its
  missing topbar/secondaryNav/status/fill constraints recorded
- **AND** the pinned sg tag/commit and the separate pin-bump rule are recorded

#### Scenario: sg shell stays as-is
- **WHEN** the S2 diff or evidence is inspected
- **THEN** no Keel style override is applied to an sg shell component or its
  internal rows/toolbar/mobile bar
- **AND** `web/theme.solid-glass.json` remains the stock sg theme
- **AND** the PR cites the Owner's 2026-12-19 as-is rule

#### Scenario: TUI uses the same shell contract
- **WHEN** the product runs on the TUI target
- **THEN** NativeShell's terminal branch is used with readable text labels
- **AND** the sg Icon Canvas limitation is recorded without adding a Keel icon
  override

### Requirement: NativeShell maps Keel product chrome and navigation

Keel MUST map the global bar and primary nav to NativeShell slots/items, phone
nav to `mobileNav` with `mobileNavMax={3}` and `forceMobile` at Keel's ≤767
breakpoint, plugin/context to `headerMeta`, actions to
`headerActions`/`toolbarActions`, and appearance to
`appearanceToggle`/`onAppearanceChange`. WorkNavigation and SessionStatusPane
MUST remain content columns, not `secondaryNav`.

#### Scenario: desktop primary navigation
- **WHEN** the product opens at a desktop viewport
- **THEN** the NativeShell sidebar renders the visible primary entries
  (workspace/board/teams/settings, capability-gated) with the active route
  selected, using the same nav table and navigation results as before
- **AND** the native sidebar/toolbar bands own the titlebar insets

#### Scenario: phone primary navigation
- **WHEN** the viewport is 390 (or any Keel ≤767 single-column layout)
- **THEN** NativeShell shows the first three visible primary entries plus
  「更多」 (`mobileNavMax={3}`) and Settings is reachable from the More sheet
- **AND** capability gates and navigation results are unchanged
- **AND** no horizontal overflow occurs at 390/768/1024/1440

#### Scenario: workspace and settings content ownership
- **WHEN** the workspace or settings route is rendered under NativeShell
- **THEN** WorkNavigation and SessionStatusPane are content columns inside
  `contentMode="fill"`, not `secondaryNav`
- **AND** settings uses `secondaryNav` for settings groups and content tabs for
  sections, keeping `settings-nav.ts` as the single source, deep links and
  permission gates
- **AND** the phone hides `secondaryNav` and still exposes settings groups,
  sections and back paths inside content
- **AND** NativeShell `statusBar` remains unused (no new status row)

#### Scenario: header and actions map to slots
- **WHEN** a workspace session is open
- **THEN** the back action, session title, run state/model facts, share,
  session model chip and side-pane toggle are placed in NativeShell's
  `toolbarLeading`/`title`/`subtitle`/`headerMeta`/`headerActions` slots
  according to the design mapping
- **AND** no Keel custom TitleBar/system-bar chrome remains
- **AND** mobile keeps required controls reachable (including through
  NativeShell's More sheet for `headerMeta`)

#### Scenario: plugin top-band and overlays survive
- **WHEN** a plugin contributes to `keel.ui.top-band` or the user opens the
  command palette, notifications or sound settings
- **THEN** the plugin contribution is reachable from the shell header slot with
  no blank fake panel when empty
- **AND** the command palette, notification/sound dialogs and other root
  overlays remain at the app root and keep their behavior

### Requirement: NativeShell absence of collapse API is recorded honestly

Because `NativeShell` has no `onCollapsedChange` or controlled-collapsed prop,
Keel MUST restore the stored primary-nav preference only via `defaultCollapsed`
at mount in S2; it MUST NOT fake persistence with a custom toggle or sidebar.
The lost write-through and narrow auto-collapse MUST be recorded as a
residual/upstream request or explicit Owner-accepted delta.

#### Scenario: collapse restore and toggle gap
- **WHEN** the stored `keel:shell:primary-nav-collapsed` is set at launch
- **THEN** NativeShell starts with `defaultCollapsed` reflecting that value
- **AND** no Keel-drawn collapse toggle or persisted write-through is claimed
- **AND** the residual gap and upstream request are visible in the slice
  report

### Requirement: Window transparency and native title bar follow sg

`web/nsh.json` MUST use `window.titleBar = { style: "hidden", height: 44 }`
and `window.transparent = true` with no `controlsOffset`. NativeShell's
native TitleBar panes MUST own traffic-light/caption room via
`titleBar().left`/`right`; Keel MUST NOT draw window controls or a custom
window material plan, and MUST remove `installWindowMaterial()` and root
material painting.

#### Scenario: window config and native controls
- **WHEN** the packaged macOS/Windows client opens
- **THEN** `nsh.json` has hidden title bar height 44, `transparent: true`, and
  no `controlsOffset`
- **AND** NativeShell's sidebar band owns the traffic-light inset on macOS and
  its toolbar band ends before caption buttons on Windows
- **AND** no `system-bar-window-controls`/custom window control code remains

#### Scenario: material and transparency
- **WHEN** macOS/Windows/web/TUI renders the product shell
- **THEN** the shell root is transparent on native glass and paints the token
  background where no system material exists, as sg does
- **AND** the old Keel material plan/root background is not applied to the
  shell
- **AND** the report records honest host coverage and the Windows 11
  transparent-window caveat

### Requirement: S2 lands in independent evidence-backed slices

S2 MUST land as independent slices S2-A (global NativeShell chrome/primary
nav/window), S2-B (settings secondary nav/legacy settings shell), S2-C
(workspace fill/header/WorkspaceShell/Sidebar), and S2-D (gallery/preview
AppShell), each with its own PR, independent A/B/C axes, fresh vision, tests
and scripted evidence. This planning change implements none. S2-D requires the
separate `sg-v1.7.0` bump; product behavior scope stays unchanged.

#### Scenario: slice review and evidence
- **WHEN** any S2 slice is proposed for merge
- **THEN** independent A/B/C axes and vision have reviewed it and P0/P1 are
  zero
- **AND** script-generated HTML/JSON evidence covers every changed file at
  390/768/1024/1440 × light/dark with before/after pairs or explicit
  exemptions and `UNCOVERED=0`
- **AND** gates (`nsh check` web/kit, affected TUI/web tests, registry/pages/
  import/theme/alignment/shards, sg consumer lint, `git diff --check`) pass

#### Scenario: scope boundaries stay intact
- **WHEN** S2 is compared with S3/S4 and product scope
- **THEN** S3 remaining kit components, S4 old-kit/token/style cleanup beyond
  explicitly superseded shell files, `open-intelligent` and preview-only
  ShellPreview internals are not claimed implemented
- **AND** this planning change contains only OpenSpec proposal/design/spec/
  tasks and changes no production code, submodule pin, theme, evidence or
  issue #528

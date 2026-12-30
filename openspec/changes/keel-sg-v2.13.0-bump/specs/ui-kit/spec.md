# ui-kit delta (keel-sg-v2.13.0-bump)

## ADDED Requirements

### Requirement: Windows first-level navigation is the left sidebar

The product shell MUST consume the pinned Solid Glass `NativeShell` so that on
`platform.os === "windows"` the first-level navigation renders as the left
sidebar, never a top strip, and MUST NOT depend on a Keel-side override.

#### Scenario: Windows desktop keeps the left sidebar

- **WHEN** the product `App.tsx` opens with `platform: "windows"` at 1280×900
- **THEN** `native-sidebar` is mounted at x 0 / width 192 with
  `native-sidebar-bar`, `native-nav-strip` is absent, `native-toolbar` starts
  at x 192 / width 1088, and `native-toolbar-brand` is absent (the sidebar
  owns the brand)
- **AND** the active workspace row is shown in the sidebar, collapse
  (`收起侧栏`) hides the sidebar and expands the toolbar to 1280, and expand
  restores it

#### Scenario: Windows narrow window uses the drawer and phone width the bottom bar

- **WHEN** the `NativeShell` harness opens on `platform: "windows"` at 700×900,
  or the product shell at 390×844
- **THEN** at 700 `native-sidebar` and `native-nav-strip` are absent, the
  `Open menu` drawer opens `native-drawer` (`native-drawer-sidebar`) and
  navigating closes it
- **AND** at 390 `native-mobile-nav` is shown and `native-sidebar` /
  `native-nav-strip` are absent

#### Scenario: guarded in CI and honest about the target host

- **WHEN** the Windows test runs under `--target tui` / `--target web`
- **THEN** the host forces `platform.os` to `"macos"` / `"web"` (ignoring
  `platform: "windows"`) and the file registers its cases as an explicit skip
  rather than asserting a non-Windows layout under a Windows title
- **AND** a headless `web-extras` CI step runs the same file so the assertions
  have teeth in CI (they fail on the previous pin `sg-v2.12.0`, where Windows
  rendered `native-nav-strip` and no sidebar)

### Requirement: NavPage official back contract passes through the pinned kit

The Keel kit `NavPage` MUST forward the pinned Solid Glass official back
contract (`popOnBack` reactive boolean default true, `onBackPress`, `onDismiss`,
`popOnSwipe`) straight through to `nsh/base`; the three shells MUST register
their `nsh/mobile` `BackHandler` listener only while their own drawer/overlay is
open or `onBack` is provided.

#### Scenario: guarded page blocks back, unguarded page pops and dismisses

- **WHEN** a two-page `NavStack` renders `NavPage` with `popOnBack={false}` and
  `app.back()` is pressed
- **THEN** the route stays on the stack, `onBackPress` reports the blocked
  press, and `onDismiss` does not fire
- **AND** after `popOnBack` turns true the next back pops the route and fires
  `onDismiss`

#### Scenario: no Keel product call site depends on the narrowed shell union

- **WHEN** Keel's `web/src` and `web/kit` are searched
- **THEN** no code consumes `nativeToolbarBrandShown`'s narrowed mode union,
  renders `native-nav-strip`, passes a shell `onBack`, or renders a product
  `NavPage` (the contract is exercised through the kit barrel harness)

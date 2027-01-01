# ui-kit delta (chore-sg-v2.14.0-bump)

## ADDED Requirements

### Requirement: Product shell brand lives in the top bar as the logo only

The product `NativeShell` MUST consume the pinned `sg-v2.14.0` unified shell
header with `brandMode="logo"` (Owner 2027-01-01: "顶部放 LOGO，而不是放左侧栏"),
so the brand block draws in the top bar (the sidebar `TitleBar` pane in `full`
mode, the toolbar pane in collapsed/drawer/phone) as the Keel mark only and
never in the sidebar body.

#### Scenario: wide desktop draws the sidebar-bar brand, not the body

- **WHEN** the product `App.tsx` opens headless at 1280×800 with the fixture
  host (and with a long session title)
- **THEN** `native-sidebar-bar >> native-sidebar-brand` is shown,
  `native-sidebar >> native-sidebar-brand` is absent, `native-toolbar-brand`
  is absent, and the header regions carry no `Keel` brand-name text
- **AND** the page title is centered in `native-title-region`
  (|title centre − region centre| ≤ 2 pt)

#### Scenario: compact and phone bars shrink the brand to the mark

- **WHEN** the product shell opens at 768×800 and 390×844
- **THEN** the 768 bar keeps the sidebar-bar brand mark with no `Keel` text
  and the 390 toolbar carries `native-toolbar-brand` (mark only)

#### Scenario: collapse hands the brand to the toolbar

- **WHEN** the Windows desktop shell (headless `platform: "windows"`, 1280×900)
  collapses the sidebar and opens the 700 drawer / 390 phone layout
- **THEN** collapsing hides the sidebar and shows `native-toolbar-brand` (mark
  only); the drawer toolbar and phone toolbar also carry `native-toolbar-brand`
  and no `native-sidebar-brand` is rendered in the sidebar body

### Requirement: Smoke test version and toolbar brand contract follow the pin

The Solid Glass smoke test MUST assert `SG_VERSION`/`sgVersion` `"2.14.0"` and
the v2.14 `nativeToolbarBrandShown` contract: `full` false; `collapsed`,
`drawer` (open or closed) and `mobile` true.

#### Scenario: smoke checks the release version and toolbar brand

- **WHEN** `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` runs
- **THEN** the barrel test sees `SG_VERSION === "2.14.0"` and the
  `nativeToolbarBrandShown` matrix above
- **AND** the previous pin fails both assertions

### Requirement: Smoke test pins the v2.14 pure helper contracts

The Solid Glass smoke test MUST assert the pure helpers added at `sg-v2.14.0`:
`DEFAULT_BRAND_MODE`/`shellBrandMode`, `shellSidebarBrandForm`, `edgeFadeMask`,
`edgeFadeMaskFor`, `edgeFadeViewStyle`, `LIQUID_TINT_TABLE`,
`LIQUID_GLASS_TINT_MAX` 0.8, `LIQUID_GLASS_TINT_MAIN_MAX` 0.9,
`liquidTintFor`, `liquidEdgeShadow`, `liquidButtonControl`.

#### Scenario: brand and edgeFade helpers are exercised non-vacuously

- **WHEN** the smoke barrel test runs at the pin
- **THEN** `shellSidebarBrandForm` answers full at leftInset 0 without a slot
  and logo at leftInset 77 or with a slot; `edgeFadeMask`/`edgeFadeMaskFor`
  return the bottom-only / both / top-only masks and `undefined` on a fit or
  0/0; `edgeFadeViewStyle` adds `maskImage` only when a mask exists

#### Scenario: liquid tint table and helpers carry the nsh#9376 values

- **WHEN** the smoke barrel test runs at the pin
- **THEN** `liquidTintFor("quiet", false)` is `rgba(255, 255, 255, 0.56)`,
  `liquidTintFor("quiet", true)` is `rgba(255, 255, 255, 0.08)`,
  `liquidTint("glass", undefined, false)` is the calibrated tint and NOT
  `token("glass-control")`, and `liquidButtonControl({ tier: "interactive",
  dark: true })` is transparent with `regular interactive`

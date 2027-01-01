# ui-kit delta (chore-sg-v2.14.1-bump)

## ADDED Requirements

### Requirement: Product shell toolbar brand sits in the main toolbar row

The product `NativeShell` MUST consume the pinned `sg-v2.14.1` top-bar brand
with `brandMode="logo"` (Owner 2027-01-01: "顶部放 LOGO，而不是放左侧栏"): the mark
draws in the main toolbar row on every mode (expanded `full`, collapsed,
drawer, phone), never in the sidebar body or the sidebar `TitleBar` pane, and
the Windows sidebar top band reserves no macOS traffic-light inset.

#### Scenario: wide and compact desktop draw the toolbar brand mark only

- **WHEN** the product `App.tsx` opens headless at 1280×800 and 768×800 with
  the fixture host (and with a long session title)
- **THEN** `native-toolbar >> native-toolbar-brand` is shown, the sidebar
  `native-sidebar-brand` is absent in the pane and the body,
  `native-sidebar-header >> native-brand-mark` is absent, and the toolbar brand
  carries no `Keel` name text
- **AND** the 1280 page title is centered in `native-title-region`
  (|title centre − region centre| ≤ 2 pt)

#### Scenario: phone toolbar carries the brand mark

- **WHEN** the product shell opens at 390×844
- **THEN** `native-toolbar-brand` is shown with no `Keel` name text and no
  sidebar pane brand

#### Scenario: Windows sidebar band has no macOS inset

- **WHEN** the Windows desktop shell opens headless (`platform: "windows"`,
  1280×900)
- **THEN** `native-toolbar >> native-toolbar-brand` is shown and
  `native-sidebar-bar >> native-sidebar-brand` is absent, also after collapse
  and in the 700 drawer / 390 phone layouts
- **AND** `native-sidebar-header` starts at the sidebar bar and the collapse
  toggle sits at `bar.x + 8` (pane padding, no 77/80 pt macOS reserve)

### Requirement: Smoke test asserts the sg-v2.14.1 pin contract

The Solid Glass smoke test MUST assert `SG_VERSION`/`sgVersion` `"2.14.1"`,
`nativeToolbarBrandShown` true for every mode (`full`, `collapsed`, `drawer`,
`mobile`), and the new pure `previewVariantState` helper.

#### Scenario: smoke checks the release version, brand matrix and helper

- **WHEN** `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` runs
- **THEN** the barrel test sees `SG_VERSION === "2.14.1"` and
  `nativeToolbarBrandShown("full", …)` true
- **AND** `previewVariantState` maps a valid `props.previewState` string and
  returns `undefined` for an unknown string, a non-string, missing props or an
  undefined variant

### Requirement: PreviewPanel Variant pick syncs the State tab

`ComponentsPreview` MUST pass the additive `syncStateToVariant` prop from
`sg-v2.14.1` (issue #215) to the public `PreviewPanel`, so a Weight Variant
pick whose `props.previewState` maps to a declared state selects that State tab
in one update; the renderer keeps its pair diff for unmapped/undeclared
variants and a State pick still wins over a stale variant.

#### Scenario: Variant pick on the generic Weight face

- **WHEN** a reviewer opens `settings.about` and selects Variant
  `loading → loading`
- **THEN** the State tab follows to `loading` (`loading → loading · loading`),
  the bay renders machine state `loading`, and a later State pick (`error`)
  renders the machine state that maps to `error`

#### Scenario: Variant pick through the real adapter

- **WHEN** `example.status-card` selects Variant `submitting → loading` or
  `failed → error`
- **THEN** the production StatusCard renders `submitting` / `failed`, the
  label chip reads `… · loading` / `… · error`, and
  `?variant=submitting&state=loading` still renders `submitting`

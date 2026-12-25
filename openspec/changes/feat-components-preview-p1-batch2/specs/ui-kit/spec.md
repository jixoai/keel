# ui-kit Specification

## ADDED Requirements

### Requirement: Toolbar MUST be a reusable Keel kit family

The kit MUST export `Toolbar`, `ToolbarGroup`, `ToolbarSeparator`,
`ToolbarItem` and `ToolbarOverflow` from `web/src/ui/kit`, derived from
shadcn-nsh v0.20.0 and built on `nsh/base` Toolbar with Keel tokens.

#### Scenario: Toolbar keeps its items reachable as the bar narrows
- **WHEN** a horizontal toolbar with `ToolbarOverflow` narrows below what its
  tools need, and a user presses the "⋯" trigger
- **THEN** the lowest-priority tools (or whole `fold: "unit"` groups) leave the
  bar, the trigger appears, the overflow menu lists the folded tools in bar
  order with their group labels, and choosing one selects it while the bar's
  remaining tools stay pressable

#### Scenario: Toolbar honors orientation and disabled state
- **WHEN** the bar is vertical or disabled
- **THEN** a vertical bar lays its groups and separators out as a column
  without folding, a disabled bar dims and rejects every item's press, a
  disabled item rejects its own press, and a disabled bar disables the
  overflow trigger too

#### Scenario: Toolbar overflow is controlled and labelled
- **WHEN** an app passes `open` / `defaultOpen` / `onOpenChange`, a `label`,
  a `tooltip` and popup `side` / `align` options
- **THEN** the trigger reports every open and close with its reason, the menu
  shows the label as its heading, permanent `children` rows follow the folded
  ones, and the popup opens on the asked side and alignment

### Requirement: Item MUST be a reusable Keel kit family

The kit MUST export `Item`, `ItemGroup`, `ItemSeparator`, `ItemMedia`,
`ItemContent`, `ItemTitle`, `ItemDescription`, `ItemActions`, `ItemHeader` and
`ItemFooter` from `web/src/ui/kit`, derived from shadcn-nsh v0.20.0 and built
on Keel tokens as layout-only pieces.

#### Scenario: Item family renders a real list with interactive actions
- **WHEN** an `ItemGroup` renders `Item` rows with media, title, description
  and actions
- **THEN** the group exposes the list role, each row reads its title and
  description, the separator sits between rows, the media tile keeps its
  fixed square, and a control in the actions still presses and reports through
  its own handler

#### Scenario: Item variants and sizes change only the row surface
- **WHEN** a row is rendered as `default`, `outline`, `muted` or `sm`
- **THEN** the outline variant draws its hairline edge, the muted variant its
  muted well, the `sm` variant one ladder step tighter, and the row remains
  layout only: no chosen or pressed state is invented

### Requirement: P1 coverage inventory MUST record the new counts

`web/kit/preview/shadcn-nsh-coverage.md` MUST mark `toolbar` and `item` as
covered with Keel kit export file:line evidence, MUST record covered 48 /
page-fitted 13 / missing 26 / total 87 and P1 reduced from 13 to 11, and MUST
keep the Apple catalog wording honest about the modules it renders
(7 missing + 7 kit-covered + 7 page-fitted of 21).

#### Scenario: P1 coverage table reflects the extraction
- **WHEN** the coverage inventory is reviewed after this change
- **THEN** both slugs are covered with file:line evidence, the summary counts
  and P1 list match covered 48 / page-fitted 13 / missing 26 / total 87
  (P1 11), and the Apple catalog note no longer counts `toolbar` or `item` as
  `missing`

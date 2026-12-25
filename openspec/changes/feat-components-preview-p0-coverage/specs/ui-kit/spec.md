# ui-kit Specification

## ADDED Requirements

### Requirement: Toggle MUST be a reusable Keel kit export

The kit MUST export `Toggle` and `ToggleGroup` from `web/src/ui/kit`, derived
from shadcn-nsh v0.20.0's toggle API and built on `nsh/base` with Keel tokens.
It MUST support controlled/uncontrolled pressed state, `multiple`,
`deselectable`, orientation, `inset`, disabled, default/outline/tint variants,
sizes, and an optional icon.

#### Scenario: Toggle and ToggleGroup interact
- **WHEN** a user presses a standalone `Toggle` or toggles values in a `ToggleGroup`
- **THEN** the pressed state and accessibility pressed state follow the controlled or uncontrolled value, `multiple`/`deselectable`/`orientation` are honored, and a disabled toggle or group rejects presses

### Requirement: Link MUST be a reusable Keel kit export

The kit MUST export `Link` from `web/src/ui/kit`, derived from shadcn-nsh
v0.20.0's link API and built on `nsh/base` `Link` with Keel tokens. It MUST
support href/openWith/onOpen/onPress, disabled, current, visited, quiet,
inline, optional external icon, accessibility labels, disabled dimming, and a
keyboard focus ring.

#### Scenario: Link follows upstream activation
- **WHEN** a user activates an enabled `Link` with `openWith="app"`
- **THEN** `onOpen` receives the href and presses reach `onPress`, while disabled links reject presses and keep muted ink; current/quiet/visited/icon variants remain token-styled

### Requirement: NavStack MUST be a reusable Keel kit export

The kit MUST export `NavStack`, `NavPage`, `PageHeader`, and `createNavStack`
from `web/src/ui/kit`, derived from shadcn-nsh v0.20.0's nav-stack API and
built on `nsh/base` NavStack/NavPage with Keel tokens. `NavStack` MUST accept
caller-owned state or initial routes; `NavPage` MUST draw the desktop/web
header unless a custom header is given.

#### Scenario: NavStack navigates pages
- **WHEN** a route is pushed or a page's back button/platform back is used
- **THEN** routes update bottom-to-top, `NavPage` draws the kit header on desktop/web (back button only when a page is below), custom `header` receives the page slot, and `onBackPress` runs before the pop unless `popOnBack` is false

### Requirement: P0 coverage table MUST reach zero

`web/kit/preview/shadcn-nsh-coverage.md` MUST mark `toggle`, `link`, and
`nav-stack` as covered with Keel kit export file:line evidence, and MUST record
zero P0 missing components; summary counts and Apple catalog wording MUST match
the updated inventory.

#### Scenario: P0 coverage table reaches zero
- **WHEN** `web/kit/preview/shadcn-nsh-coverage.md` is reviewed
- **THEN** `toggle`, `link`, and `nav-stack` are marked covered with Keel kit export file:line evidence and the P0 missing count is zero

# open-intelligent-components Specification

## Purpose

Defines the default-enabled built-in UI plugin that carries the
`open-intelligent-nsh` component library into Keel's web client: the vendored
source, its single token source, the browsable catalog, the terminal
degradation and the IUI name map. It does not replace the Keel kit.

## ADDED Requirements

### Requirement: The library is vendored with provenance and one token source

The client MUST vendor `open-intelligent-nsh` `src/ui/` at a recorded upstream
commit under `web/src/open-intelligent/`, together with the upstream MIT
`LICENSE` and `NOTICE`. The vendored components MUST read the host's
`web/theme.json` through `token()` and MUST NOT ship a second theme file,
palette or scale that redefines Keel's colors, radii, spacing or type. Local
adaptations are allowed only when they keep that single token source (a raw
color becomes a host theme role) or fix a rendering/typing defect without
forking behavior; each MUST be recorded in `UPSTREAM.md`.

#### Scenario: token resolution
- **WHEN** the catalog renders under Keel's dark or light appearance
- **THEN** every vendored surface resolves its colors from `web/theme.json`
- **AND** no local `theme.json` exists under `web/src/open-intelligent/`

#### Scenario: provenance
- **WHEN** an engineer opens `web/src/open-intelligent/UPSTREAM.md`
- **THEN** it names the public repository, the pinned commit, the inventory
  counts, the vendoring date and the re-vendor procedure

### Requirement: The plugin is default enabled and client-builtin

`keel.open-intelligent` MUST be registered by the client's plugin runtime before
the first render, as a built-in `keel.ui.route` chunk contribution available on
`web`, `native` and `tui`. It MUST NOT require a server manifest, a sidecar
process, a tool, a hook or an inventory enable step. The Plugins page MUST show
a default-visible entry for it that is independent of the server inventory's
loading, error or permission state.

#### Scenario: fresh boot
- **WHEN** the app boots against an inventory that never mentions
  `keel.open-intelligent`
- **THEN** the Plugins page shows the built-in catalog entry
- **AND** opening it renders the catalog without a network request

#### Scenario: inventory unavailable
- **WHEN** `GET /v1/plugins` fails or is forbidden
- **THEN** the built-in entry stays visible
- **AND** the server inventory keeps its own error/permission face

### Requirement: The route entry and host share one selection rule

The client MUST use one shared selector for the Plugins entry decision and
`PluginRouteSurface`. It MUST choose the first contribution in registry order
that is a `chunk` or `iframe` on the current target, skipping `data` and every
`failed`/`unavailable` contribution. A `declared`/`loading` chunk MAY count as
in-app only if the route host draws an explicit loading face; a `ready` chunk
renders its component. A data-only or failed-only plugin MUST keep the browser
or PluginPage fallback.

#### Scenario: data-first declaration
- **WHEN** a plugin contributes `[data, chunk]` in that order
- **THEN** the entry says in-app and the route host renders the chunk
- **AND** the data contribution is never selected as the page

#### Scenario: loading route
- **WHEN** the selected chunk is still `declared`/`loading`
- **THEN** the route host shows its loading face
- **AND** it does not show a plugin failure face

#### Scenario: data-only plugin
- **WHEN** a plugin declares only a `data` route
- **THEN** the terminal keeps the browser hand-off
- **AND** no in-app route or failure face is opened

### Requirement: Every ported component is browsable and blocked entries are honest

The catalog MUST list and demonstrate every ported component, every layout
primitive and every content widget in the vendored library, and MUST list the
blocked entries with their platform limitation and NSH-native alternative. A
blocked entry MUST NOT be drawn as a working control.

#### Scenario: catalog inventory
- **WHEN** a reader opens the catalog
- **THEN** the section rail reaches foundations, forms, selection, overlays,
  menus, dates, navigation, data, media, layout/states and blocked
- **AND** each card names the upstream entry it demonstrates

#### Scenario: blocked entry
- **WHEN** the reader reaches File Input, Image Cropper or Preferences
- **THEN** the card states the exact limitation
- **AND** it states the alternative, with no fake input or fake crop control

### Requirement: The catalog covers loading, empty, error, permission and success

The catalog MUST provide these five faces at page level and for the key
components where they are meaningful:

- loading: a skeleton/spinner face before content;
- empty: a search query with no match, and DataTable's empty state;
- error: a visible failure with a retry affordance;
- permission denied: a clear no-permission face without a dead action;
- success: the normal catalog.

#### Scenario: no match
- **WHEN** the reader types a query that matches no component
- **THEN** the page shows an empty state naming the query
- **AND** clearing the query restores the sections

#### Scenario: key component states
- **WHEN** the reader opens Button, Input, Dialog, Tabs or DataTable
- **THEN** each shows its default plus the meaningful disabled/invalid/loading/
  empty/open states supported by the component

### Requirement: The terminal degrades explicitly

The catalog MUST render on the `tui` target without a WebView: the full
inventory, the five-state vocabulary and live examples of Button, Input, Tabs
and DataTable, with a note for graphical-only surfaces. It MUST NOT render a
blank page or throw when a graphical-only component cannot be drawn.

#### Scenario: terminal catalog
- **WHEN** the catalog is opened in `keel tui`
- **THEN** the inventory and key examples are readable as text
- **AND** graphical-only entries name the browser as the place for the full
  visual catalog

### Requirement: An IUI components map is exported

The library MUST export a `components` map from
`web/src/open-intelligent/components.ts` that resolves IUI PascalCase names to
NSH components. `Button`, `Input`, `Dialog`, `Tabs` and `DataTable` MUST be
present. Blocked IUI names MUST be absent from the map and available as
structured facts. The map is a name projection only; prop and event
translation remains the IUI renderer's responsibility.

#### Scenario: map lookup
- **WHEN** an adapter reads `intelligentComponents["Button"]`
- **THEN** it receives the vendored NSH `Button` component
- **AND** `intelligentComponents["FileInput"]` is undefined while
  `blockedComponents` explains why

# Spec delta: provider-logos (keel-settings-visual-cleanup, #713)

## ADDED Requirements

### Requirement: Safe padding inside the logo box

`ProviderLogo` MUST draw the mark inside a safe padding inside its rounded box:
the graphic MUST NOT touch or be clipped by the box's rounded corner at any
size (`sm`/`md`/`lg`). The box surface and the graphic MUST be two layers; the
padding MUST come from a size token, not a raw number in a screen. The
placeholder and every load state MUST keep the same footprint.

#### Scenario: mark corners are not clipped
- **WHEN** a provider card shows a known mark at `sm`, `md` or `lg`
- **THEN** the rendered graphic's bounding box sits at least the safe-padding
  token inside the box on every edge
- **AND** a measurement test fails if a mark is drawn full-bleed

#### Scenario: placeholder keeps the footprint
- **WHEN** the id is unknown or the asset fails
- **THEN** the placeholder occupies the same box size as a loaded mark
- **AND** no layout shift occurs

## MODIFIED Requirements

### Requirement: Stable footprint, fallback and theme variants

The logo box MUST be identical before load, after load, on load failure, and
for an unknown id: loading or failure MUST NOT move the row. A broken asset
MUST render the neutral placeholder (never a broken-image icon). The component
MUST pick the light or dark asset from `colorScheme()`; a single-ink source
MUST ship both inks. The graphic MUST keep the safe padding inside its rounded
box (see Safe padding inside the logo box). On the terminal target the
component MUST NOT draw the image: it MUST keep the surface's named fallback
mark when one is provided, and draw nothing (no blank box) otherwise.

#### Scenario: terminal keeps the named fallback mark
- **WHEN** a terminal surface renders `ProviderLogo` with a `terminalFallback`
  mark (the lucide icon that surface drew before the brand logo)
- **THEN** the component renders that fallback mark instead of the brand image
  (the TUI view tree may drop a canvas-only box; the branch is what the pure
  terminal decision pins)
- **AND** a surface that names no fallback renders nothing instead of an empty
  box

#### Scenario: broken asset falls back in the same box
- **WHEN** an asset URL fails to load
- **THEN** the placeholder draws at the same width/height as the intended logo
- **AND** the surrounding row's height does not change

#### Scenario: appearance switch swaps the mono ink
- **WHEN** the app switches between light and dark appearance
- **THEN** a mono entry uses its light or dark ink asset
- **AND** a brand-coloured entry keeps its vendor colours

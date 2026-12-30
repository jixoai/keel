# ui-kit delta (keel-sg-v2.12.0-bump)

## ADDED Requirements

### Requirement: PreviewPanel specimen bay scrolls inside its bounded well

The ComponentsPreview review surface MUST consume the pinned Solid Glass
`PreviewPanel` bounded bay (`BAY_MIN_HEIGHT = 170`, `BAY_MAX_HEIGHT = 420`,
inner `${prefix}-bay-scroll`) and keep the host's outer
`preview-panel-scroll` for the panel + metadata overflow.

#### Scenario: tall page at 1280 scrolls the bay

- **WHEN** `?entry=BoardPage` or `?entry=Conversation` renders at 1280×800
- **THEN** the bay is at most 420 pt tall, its inner scroll has
  `scrollHeight > clientHeight`, wheel/scroll moves the specimen, and the
  outer panel scroll still scrolls the metadata block
- **AND** the bay stays inside the panel box

#### Scenario: short entry stays inside its natural bay

- **WHEN** `?entry=SettingsScreen` renders
- **THEN** the bay keeps its natural content height (within 170..420) and no
  outer overflow is required for the bay

#### Scenario: narrow 390 layout keeps both scroll owners

- **WHEN** any of the three entries renders at 390×844
- **THEN** the rail is replaced by the component picker, the bay stays within
  170..420 pt, and the outer panel scroll still scrolls

### Requirement: Dialog, AlertDialog and Sheet accept the additive container layer

The kit's `Dialog`, `AlertDialog` and `Sheet` adapters MUST forward the pinned
Solid Glass additive `layer?: DialogLayer` (`"window" | "container"`, default
`"window"` unchanged; type re-exported through the Solid Glass barrel) without
changing the default window-layer behaviour.

#### Scenario: container layer renders inside a positioned host

- **WHEN** a Keel `Dialog`, `AlertDialog` or `Sheet` is rendered with
  `layer="container"` inside a `position: "relative"` host box
- **THEN** its pane (`<testID>-panel`), backdrop and body are laid out inside
  that host box (not the window layer), the dialog carries its role/name and
  the sheet keeps no desktop title-bar band
- **AND** the default (no `layer` / `layer="window"`) path stays the native
  `nsh/base` dialog layer

#### Scenario: bounded keyboard/close semantics and documented boundary

- **WHEN** a container-layer dialog is open
- **THEN** focus enters the header Close (ConfirmDialog moves it to the footer
  Cancel), Escape/backdrop/close report `onOpenChange(false)`, and `animation`
  is ignored
- **AND** Tab trapping, focus restore and `aria-modal` inerting are NOT
  provided (nsh 0.11.1 has no scoped modal host; upstream follow-up tracked on
  jixoai/nsh-solid-glass#189)

### Requirement: ComponentsPreview canvas contains modal overlays and scrolls card bodies

The ComponentsPreview canvas MUST render the Dialog / AlertDialog / Sheet
cards' real layers with `layer="container"` inside each card's positioned
stage, and each canvas card body MUST be a bounded scroll.

#### Scenario: forced overlay opens inside the canvas card

- **WHEN** `?mode=canvas&overlay=Dialog:open` (or AlertDialog / Sheet) loads at
  1280×800 or 390×844 in dark or light
- **THEN** exactly one role dialog/alertdialog exists, it is a descendant of
  the card's `canvas-overlay-stage-<entry>` and the canvas viewport, and it is
  NOT inside `.nsh-modal`
- **AND** the owning card is focused/centered so the contained layer is in
  view

#### Scenario: real contained layer specimens on the main canvas

- **WHEN** the canonical World player renders the Dialog / AlertDialog / Sheet
  layer cards
- **THEN** each card's `layer-specimen-*-stage` (220 pt) hosts the real Keel
  adapter's `${id}-backdrop` and `${id}-panel` (`layer="container"`), not a
  look-alike, and the whole pane (`${id}-panel` bottom) stays inside the stage
  (no clipping)

#### Scenario: Presentation World keeps the native window layer

- **WHEN** the Presentation World (`web/kit/preview/canvas/presentation/App.tsx`)
  opens Dialog / AlertDialog / Sheet via `preview.present` (forced or its
  trigger/replay)
- **THEN** the role dialog/alertdialog opens on the default `"window"` layer
  with no `canvas-overlay-stage-*` or `layer-specimen-*-stage` mounted, and its
  close/cancel controls close it

#### Scenario: canvas card bodies scroll when tall

- **WHEN** a page card renderer is taller than 420 pt
- **THEN** the card body `canvas-card-body-<entry>` is a bounded
  `overflow: auto` scroll whose `scrollHeight > clientHeight` and which scrolls

# app-shell Specification

## ADDED Requirements

### Requirement: Native glass surfaces stay readable

On a native target the app MUST NOT ask the platform for a backdrop blur: the
native renderer samples the window material, not the app background, which
washes every glass surface toward light grey and destroys contrast. Glass
surfaces MUST keep their translucent fill, rim and shadow, composited over the
app background; the web target keeps its backdrop blur.

#### Scenario: native login gate
- **WHEN** the login gate renders on macOS or Windows
- **THEN** its card and header carry no `backdropFilter`
- **AND** the card text has at least 4.5:1 contrast against the card fill

#### Scenario: web login gate unchanged
- **WHEN** the login gate renders in a browser
- **THEN** the glass card still carries the configured backdrop blur
- **AND** its computed colors match the pre-change values

#### Scenario: one gate for every kit surface
- **WHEN** a kit component or an app screen needs a blurred glass finish
- **THEN** it calls the kit's `glassBlur()` helper
- **AND** no kit component or app screen passes its own raw blur string

The vendored `web/src/open-intelligent/` copy is upstream-owned; it keeps the
upstream blur until `open-intelligent-nsh` adopts the same platform gate.

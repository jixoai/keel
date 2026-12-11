# provider-logos Specification

## Purpose

Defines the one provider brand-mark catalog and the one `ProviderLogo`
component used by the provider list, the model cards and the bot model picker:
local SVG assets with recorded provenance, a neutral placeholder for unknown
providers and load failures, token-only sizes, and scheme-aware inks.

## ADDED Requirements

### Requirement: One mapping, one component

Every provider identity shown by the provider list (settings 模型接入), the
model cards (session model picker and the current-default card), and the bot
model picker (the default-model select, its options, and the Bot list's model
column) MUST render through the single `ProviderLogo` component. The component
MUST read a single `providerId` mapping; a surface MUST NOT import a logo asset
or declare its own brand table.

A known id MUST resolve to that vendor's own asset. An unknown id MUST resolve
to the neutral placeholder — the component MUST NOT fall back to a different
vendor's mark, and MUST NOT derive a brand from a protocol name
(`openai-compatible` is not OpenAI).

#### Scenario: a known preset shows its own vendor mark
- **WHEN** a provider card, model card or bot model row has a provider id in
  the catalog (for example `deepseek`)
- **THEN** it draws the DeepSeek asset from `web/assets/provider-logos/`
- **AND** the same component instance is used on all three surfaces

#### Scenario: an unknown provider gets the neutral placeholder
- **WHEN** a provider id is not in the catalog (for example the fixture's
  `s2api`, an empty id, or `openai-compatible`)
- **THEN** the component draws the single neutral placeholder
- **AND** no vendor asset is shown

#### Scenario: aliases resolve to the catalog entry
- **WHEN** the id is a documented alias (`gemini`, `kimi`, `bigmodel`,
  `siliconcloud`, `lm-studio`, …)
- **THEN** it resolves to the alias target's entry and asset

### Requirement: Assets carry recorded provenance

Each catalog entry MUST carry a readable vendor name, the source file, and the
licence the drawing is published under. `docs/PROVIDER-LOGOS.md` MUST hold the
`providerId → asset file → source URL → licence` table for every entry, plus
the list of preset ids with no licensed mark (shown as the placeholder).

Assets whose licence is unclear MUST NOT be copied. The zcode provider logos
MUST NOT be imported from `/Applications/ZCode.app` (or any copy of
`app.asar`): they have no recorded redistribution grant. Their mapping shape
(`{light, dark}` per builtin key) MAY be followed.

#### Scenario: the docs table covers the catalog
- **WHEN** a new entry is added to the catalog
- **THEN** `docs/PROVIDER-LOGOS.md` gains its row with source URL and licence
- **AND** the mapping-coverage test passes (every preset is branded or
  explicitly unbranded)

#### Scenario: zcode assets stay out
- **WHEN** the change is reviewed
- **THEN** no file under `web/assets/` is byte-identical to a zcode
  `app.asar` logo asset
- **AND** the docs name zcode's missing grant as the reason

### Requirement: Sizes come from tokens; the mark is an image asset

`ProviderLogo` MUST size itself from the kit's tokens:
`sm` = `iconSize.md`, `md` = `iconSize.xl`, `lg` = `box.mark`. A screen MUST
NOT pass a numeric size or write a width/height for a logo.

A brand mark MUST be a local SVG image asset, not an inline SVG path and not a
character glyph; `kit-size-lint`, `kit-icon-lint` and `kit-imports` MUST stay
clean with no screen-level exemption. SVG keeps the mark crisp at any DPI.

#### Scenario: page-level size gate stays green
- **WHEN** the three surfaces render `ProviderLogo` with `size="sm" | "md" | "lg"`
- **THEN** no numeric size appears in `web/src/screens/**` or `web/App.tsx`
- **AND** the kit lints report clean with no exemption

#### Scenario: the mark survives high DPI
- **WHEN** the web client runs on a 2× display
- **THEN** the SVG is rasterised at the device scale and stays sharp
  (the evidence script captures deviceScaleFactor 2)

### Requirement: Stable footprint, fallback and theme variants

The logo box MUST be identical before load, after load, on load failure, and
for an unknown id: loading or failure MUST NOT move the row. A broken asset
MUST render the neutral placeholder (never a broken-image icon). The component
MUST pick the light or dark asset from `colorScheme()`; a single-ink source
MUST ship both inks. On the terminal target the component MUST NOT draw the
image: it MUST keep the surface's named fallback mark when one is provided,
and draw nothing (no blank box) otherwise.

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

### Requirement: Evidence is scripted

Browser evidence MUST be produced by a script that serves a packaged web
build, captures the three surfaces at 1280 and 390 for the baseline and the
change, and writes an HTML report plus a machine-readable report. The report
MUST record the logo box sizes, the placeholder states (unknown id and aborted
asset request) and horizontal overflow.

#### Scenario: before/after report exists
- **WHEN** the evidence script runs for the baseline and the change
- **THEN** `openspec/changes/archive/2026-12-12-keel-provider-logos/evidence/index.html` shows
  before/after pairs for the provider list, model cards and bot model picker
- **AND** `report.json` records the measured boxes and the pass/fail gates

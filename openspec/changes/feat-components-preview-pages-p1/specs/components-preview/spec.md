# Components Preview

## ADDED Requirements

### Requirement: Page and composite coverage MUST have one dynamic inventory

`web/kit/preview/pages-coverage.md` MUST list every `Route` in
`web/src/data/route.ts`, the pre-app auth gate, and every page-level composite
named by #464. Every row MUST be either `preview` with a real preview entry or
`uncovered` with a non-empty reason and owner. `scripts/pages-coverage.mjs`
MUST compute the `UNCOVERED` set from that table plus the real manifest and
generated preview registry, and MUST NOT rely on a hand-written count.

#### Scenario: A reviewer audits a page or composite row
- **WHEN** the coverage gate runs after the change
- **THEN** every route and named composite has exactly one row, every
  `preview` row resolves to a manifest entry with a generated renderer, and
  every `uncovered` row states the reason and owner
- **AND** the gate exits non-zero for a missing route row, a missing entry or
  renderer, a duplicate row, an empty reason/owner, or a stale generated
  coverage file

### Requirement: The manifest and preview MUST group Pages / Composites / Components

The preview manifest MUST declare a `section` for every entry
(`pages`/`composites`/`components`) derived from its real source, MUST support
`page`/`composite` sources, and ComponentsPreview MUST let a reviewer filter
and group by those sections without losing `?entry`, `?state`, `?variant`,
`?theme`, `mode=canvas|shell|kit`, search or overlay behaviour.

#### Scenario: Pages and composites are reviewed beside kit components
- **WHEN** the reviewer opens the standalone preview
- **THEN** the entry selector and canvas show Pages, Composites and Components
  sections with real counts, a page card centers/focuses/searches like a kit
  card, and selecting a section only narrows the visible entries
- **AND** an entry's source (Kit/Preview/Page/Composite), section, variant,
  state and renderer source remain visible and machine-readable

### Requirement: Page/composite previews MUST render production screens with real state

The first slice MUST register `Conversation` (page), `WorkNavigation` and
`SessionList` (page-level composites) and render them with the real production
components and a real fixture store. Each entry MUST declare a support matrix
covering every preview state. A supported state MUST render its real screen
face; an unsupported state MUST show an explicit UNSUPPORTED explanation and
MUST NOT render a substitute.

#### Scenario: A supported page state is selected
- **WHEN** the reviewer selects a variant/state that the entry declares supported
- **THEN** the real `Conversation`/`WorkNavigation`/`SessionList` renders the
  corresponding production face (loaded transcript, skeleton, empty face,
  error/retry, permission face or frozen composer) and its visible controls
  respond (scroll, typing, mode switch, search/filter)
- **AND** the preview does not replace the screen with a bitmap, a second
  hand-written copy, or a default render while calling the state rendered

#### Scenario: An unsupported page state is selected
- **WHEN** the reviewer selects a state the real screen cannot enter
- **THEN** the preview shows a non-empty `UNSUPPORTED` explanation naming the
  state and keeps the screen unmounted

### Requirement: Page/composite evidence MUST be script-generated and bound to the commit

The change MUST include a script that packages the standalone preview and
captures each new entry at 1280×800 and 390×844 in dark and light. The report
MUST be generated (never hand-written), MUST bind `sourceCommit` to the commit
containing the implementation with `sourceDirty=false`, MUST compute
`UNCOVERED` from the actual checks/screenshots, MUST record zero
console/page/HTTP errors and no horizontal overflow, and MUST prove dark and
light captures differ.

#### Scenario: The page/composite evidence run is reviewed
- **WHEN** the capture script completes
- **THEN** every entry × supported state × variant × viewport × theme has a
  distinct screenshot or an explicit missing-shot failure, the report carries
  the dynamic UNCOVERED result and real interaction measurements, and the
  script exits non-zero on any failed assertion
- **AND** the evidence run releases its loopback port and leaves no server or
  browser process behind

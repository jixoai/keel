# Proposal

## Why

Issue [#316](https://github.com/jixoai/keel/issues/316) tracks the need for a durable review surface before Keel UI work is promoted into product routes. Keel has a real kit registry and gallery, but reviewers cannot inspect all registered components, supported states, container behavior, or a responsive spatial Shell from one controlled surface.

This change is deliberately ordered: **ComponentsPreview is implemented and independently accepted first; Shell/MultiLayers preview is then enabled as a second slice inside that surface.** The Shell remains preview-only until its spatial contracts have been reviewed against rendered evidence.

## What Changes

- Evolve the existing standalone `web/kit` gallery into a ComponentsPreview review app while preserving the manifest → generated registry → gallery → gate relationship and the existing `/kit` contract.
- Add one shared manifest schema for kit sources and preview-only sources; preview-only entries live outside `web/src/ui/kit` and cannot be imported by production screens.
- Register primitive and composite components with supported variants/states and expose real rendered scenarios, including explicit unsupported-state results.
- Add preview-local theme controls, fixed-viewport narrow/wide container scenarios, and machine-readable scenario evidence.
- After the ComponentsPreview checkpoint, add a reusable preview-only Shell/MultiLayers composition informed by the pinned, read-only `openspecui` reference at commit `7f841158`.
- Give Shell layers, primary subject, focus, scroll ownership, actions, and state stable typed semantic class markers (NSH `class`/`classList` transport) separate from test selectors and z-index values.
- Exercise desktop/mobile transformation, layer open/close/back behavior, focus return, scroll ownership, blocking overlays, persistent actions, and five required primary-work states.
- Produce current-build screenshots, measurements, and generated HTML evidence for review and future Wireframe IR/Experience Lint work.

## Capabilities

### New Capabilities

- `components-preview`: A real generated-registry-backed preview app for kit and explicitly isolated preview entries, variants, states, themes, container widths, and evidence.
- `shell-multilayers-preview`: A preview-only Shell with responsive MultiLayers behavior, focus/scroll/overlay contracts, and semantic geometry markers.

### Modified Capabilities

- None. The existing `ui-kit` `/kit` contract is unchanged; ComponentsPreview is an additive capability with its own standalone host and evidence matrix.

## Impact

- Keel `web/kit/{KitGallery.tsx,kit-manifest.tsx,gen-registry.mjs,kit-registry.generated.tsx,nsh.json}` and related preview tests/evidence scripts.
- New preview-only modules under `web/kit/preview/`; these are not public production kit exports and must not be imported by `web/src/**` or `web/App.tsx`.
- Existing kit gates (`scripts/kit-gate.sh`, `kit-imports.mjs`, `kit-size-lint.mjs`, `kit-icon-lint.mjs`, `ui-alignment.mjs`), new preview-specific import-graph/size/icon/alignment/marker/z-index gates, and change-scoped evidence.
- No backend, API, database, production route, `web/src/screens/**`, or production Shell migration is part of this change.
- `/Users/admin/Development/GitHub/jixoai/openspecui` is read-only reference material pinned to `7f841158`; no code, tests, assets, branding, or business entities are copied.
- Implementation starts from `origin/main` SHA `cfc525777cf88eabb057692756c35e86d1a250d7` in the isolated task worktree; the change docs must be committed before implementation review.

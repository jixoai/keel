# Design

## Scope and sequencing

This change has a hard checkpoint:

1. **ComponentsPreview** — extend the standalone `web/kit` app and its generated registry. This slice must pass its own tests/evidence and independent review before Shell work starts.
2. **Shell/MultiLayers preview** — add a preview-only composition under `web/kit/preview/`, register it through the same manifest/registry, and expose it in ComponentsPreview. It does not replace production Shells.

The implementation owner works in the isolated task worktree from baseline `27448863`. The main change directory is the specification source; changes made in the task worktree must be synchronized back explicitly. Existing reserved worktrees are read-only to this task.

The external `/Users/admin/Development/GitHub/jixoai/openspecui` checkout is pinned at `7f841158`. It is read-only research input. The evidence records its `git rev-parse HEAD` and before/after `git status --porcelain`; no source, test, asset, brand, or business code is copied.

## Existing seams and host choice

The Owner-facing surface is the standalone `web/kit` ComponentsPreview app, not the developer-only `/kit` product route. The existing `/kit` route is intentionally absent from product navigation and remains guarded by the dev fixture route resolver. `scripts/kit-gate.sh` serves the standalone app in compatibility mode `/?mode=kit` to preserve the gallery's 390/768/1280 contract; a separate packaged product-app capture starts at `/?fixture=1`, then directly opens `/kit?fixture=1` (the route has no visible product link by design) and verifies the dev-only route guard at 390/768/1280. A production launch without fixture must continue to resolve `/kit` to workspace.

Reuse:

- `web/kit/kit-manifest.tsx` as the single inventory;
- `web/kit/gen-registry.mjs` and generated registry outputs as the source-to-registry path;
- `web/kit/KitGallery.tsx` as the **kit-only** rendering host used by the existing product `/kit` route;
- a separate standalone `web/kit/ComponentsPreview.tsx` host used only by `web/kit/App.tsx`, which may resolve both kit and preview registries and supports a `?mode=kit` compatibility view for the existing gallery gate;
- `web/src/ui/kit/index.ts` and `web/src/ui/kit/layout/index.ts` for production kit primitives;
- `web/theme.json`, `web/src/ui/kit/tokens.ts`, and shared style helpers as token sources;
- existing `scripts/kit-gate.sh` for the standalone `web/kit` app's legacy 390/768/1280 contract;
- preview-specific import-graph, size, icon, alignment, marker, and z-index checks that scan `web/kit/preview/**` (excluding tests and generated evidence), with negative controls;
- packaged-build evidence/report patterns.

The registry manifest gains an explicit source kind:

```ts
type PreviewSource = 'kit' | 'preview'
```

`kit` entries resolve from the generated `web/src/ui/kit` registry. `preview` entries resolve from a generated preview registry rooted at `web/kit/preview/`. Both sources are declared in one manifest, but they do **not** share an implicit host import: `KitGallery` receives kit entries/registry only, while standalone `ComponentsPreview` receives kit plus preview entries/registries. The manifest may identify preview entry ids but MUST NOT import preview renderer modules; any kit-specific composition functions remain unchanged and MUST NOT reference `web/kit/preview/**`. The product `/kit` bundle therefore cannot transitively import `web/kit/preview/**`. A negative-control import-graph test and bundle scan prove this boundary.

## ComponentsPreview contract

Each entry declares:

- `id`, display name, category (`primitive` or `composite`), and source kind;
- a source component or render function;
- `variants`, each with a stable id and render props;
- `states`, each marked supported or unsupported for that entry;
- scenario metadata for content pressure, theme, and container width;
- source/preview notes and evidence coverage.

The preview inventory must account for every public renderable kit export as an entry, alias, or declared composite child; each non-renderable export must have a named exclusion reason. Unclassified exports fail the registry gate. The preview has an explicit entry selector and per-entry variant/state controls. The state control exposes the known state union (`default`, `loading`, `empty`, `error`, `permission-denied`, `disabled`, `expired`, `success`, `press`); unsupported states render a visible `ui-preview-support-unsupported` semantic class and explanation and never render the component as if the state were supported. Existing `KitEntry` fields (`name`, `aliases`, `group`, `base`, `compose`, `wide`, `states`, `note`) and name/alias coverage keys remain backward compatible. Entries with no meaningful visual variant declare `no-variants`; the registry does not invent variants.

The preview uses the exact preview-local API `setColorScheme(scheme)` held in standalone ComponentsPreview state. It never calls production `applyAppearance` or writes `keel:appearance` storage. Evidence records the selected and resolved scheme, checks computed surface/card/foreground values against `theme.json`, and asserts `keel:appearance` is unchanged.

The deterministic container demonstration is a preview-only responsive composite with two named container widths, 320px and 720px, inside one fixed viewport. Its concrete assertion is a one-column to two-column layout change identified by a stable marker and measured child rectangles while `window.innerWidth` remains unchanged. Components that are not container-sensitive are declared `container-insensitive` and are not used to claim container-query support.

Evidence is written under:

```text
openspec/changes/feat-components-preview-shell/evidence/preview/
  report.json
  report.html
  screenshots/
```

`report.json` has `schemaVersion`, `build {keelGitSha, keelPackageSha256, kitVersion, kitBuild, kitPackageSha256, nshVersion}`, `route`, `viewport {innerWidth, innerHeight, dpr}`, `theme`, `container {width, height}`, `entry {id, category, source, variant, state, scenario}`, `markers`, `geometry`, `screenshots`, and computed `uncovered`. Package hashes are lowercase SHA-256 of deterministic sorted relative-path + file-bytes manifests for the packaged Keel app and standalone kit app separately. Required scenarios are enumerated in the capture script; missing files or failed assertions make `uncovered` non-empty and exit non-zero.

## Shell/MultiLayers contract

The preview-only Shell uses this fixed v0 marker taxonomy:

```text
system   persistent system/navigation chrome
primary  primary work surface
context  contextual or secondary surface
action   persistent action surface
overlay  blocking overlay
```

Each relevant element exposes typed values from a shared TypeScript union/constant map through NSH's supported `class`/`classList` transport. NSH does not expose arbitrary DOM `data-*` props to views, so the contract uses stable semantic class tokens rather than unsupported `data-*` props:

```text
ui-contract-shell
ui-contract-layer-system | ui-contract-layer-primary | ui-contract-layer-context | ui-contract-layer-action | ui-contract-layer-overlay
ui-contract-layer-state-mounted | -visible | -hidden | -collapsed | -transformed
ui-contract-state-<state>
ui-contract-subject
ui-contract-focus
ui-contract-scroll-owner-self | ui-contract-scroll-owner-none
ui-contract-action-primary | -open-context | -back | -close
ui-contract-blocking-true | ui-contract-blocking-false
ui-preview-support-unsupported
```

The TypeScript marker map is the only source of these classes; values are applied through `classList` and are not handwritten string fragments at call sites. They are design-contract metadata, not test selectors and not arbitrary z-indexes. Browser evidence queries these semantic classes; TUI records equivalent semantic state from the preview model, while DOM-only geometry assertions are explicitly `N/A`. Layer order uses existing kit z-index tokens; preview code has a negative-control lint against raw numeric z-index values.

The Shell must demonstrate:

- desktop parallel surfaces and mobile focused-layer transformation;
- a contextual layer opened by `open-context`, closed by `close`, and returned by an in-app `back` action (browser history is not part of this v0 contract);
- focus entering the opened layer and returning to the exact invoking action after close/back;
- exactly one active `ui-contract-scroll-owner-self` class for the active scrollable layer; document scroll remains zero while inner content scrolls;
- a blocking overlay that traps intended keyboard interaction, blocks background activation, and exposes an accessible close/completion path;
- primary work remaining mounted with preserved `scrollTop` (within 1px) after a contextual/overlay transition;
- primary subject and primary action reachable at mobile widths, with safe-area padding represented by a token/marker rather than an unmeasured visual claim;
- primary states: loading, empty, error, permission-denied, and success, each with an explanation or recovery action where applicable.

Browser/DOM is the authoritative host for marker, focus, scroll, hit-testing, and geometry assertions. TUI must render the same preview composition and semantic state structure where the host supports it; DOM-only assertions are explicitly `N/A` in TUI evidence, not falsely reported as browser coverage.

## Production boundary

Preview-only modules under `web/kit/preview/` MUST NOT be imported by `web/src/**` or `web/App.tsx`. This change MUST NOT modify `web/src/screens/**`, production route selection, public layout block defaults, or production appearance/storage keys. Any additive shared layout change is a scope escalation requiring a separate review and regression evidence.

The implementation must run a production-route regression capture at 1440×900 and 390×844 in dark/light for workspace, settings, plugins, and board where the current fixture makes them reachable. The capture asserts no unexpected geometry regression and unchanged `keel:appearance`, `zcode-settings-last-section`, and pane-width storage keys after preview interaction.

## Future lint seam

This slice records facts for a later Wireframe IR and Experience Lint compiler; it does not introduce universal subject-area thresholds. It does define stable marker names and evidence fields now. Page-archetype area ratios, denominators, occlusion semantics, and grid anchors remain future specs rather than hidden implementation constants.

# Design

## Scope and sequencing

This change has a hard checkpoint:

1. **ComponentsPreview** — extend the standalone `web/kit` app and its generated registry. This slice must pass its own tests/evidence and independent review before Shell work starts.
2. **Shell/MultiLayers preview** — add a preview-only composition under `web/kit/preview/`, register it through the same manifest/registry, and expose it in ComponentsPreview. It does not replace production Shells.

The implementation owner works in the isolated task worktree from baseline `cfc525777cf88eabb057692756c35e86d1a250d7`. The main change directory is the specification source; changes made in the task worktree must be synchronized back explicitly. Existing reserved worktrees are read-only to this task.

The external `/Users/admin/Development/GitHub/jixoai/openspecui` checkout is pinned at `7f841158`. It is read-only research input. The evidence records its `git rev-parse HEAD` and before/after `git status --porcelain`; no source, test, asset, brand, or business code is copied.

## Existing seams and host choice

The Owner-facing surface is the standalone `web/kit` preview app, not the authenticated `/kit` product route. The existing `/kit` route, product navigation, auth behavior, and 390/768/1280 contract remain intact and are regression-tested.

Reuse:

- `web/kit/kit-manifest.tsx` as the single inventory;
- `web/kit/gen-registry.mjs` and generated `kit-registry.generated.tsx` as the source-to-registry path;
- `web/kit/KitGallery.tsx` as the rendering host;
- `web/src/ui/kit/index.ts` and `web/src/ui/kit/layout/index.ts` for production kit primitives;
- `web/theme.json`, `web/src/ui/kit/tokens.ts`, and shared style helpers as token sources;
- existing `scripts/kit-gate.sh`, import/size/icon/alignment checks, and packaged-build evidence/report patterns.

The registry manifest gains an explicit source kind:

```ts
type PreviewSource = 'kit' | 'preview'
```

`kit` entries resolve from the generated `web/src/ui/kit` registry. `preview` entries resolve from a generated preview registry rooted at `web/kit/preview/`. Both use one manifest and one gallery path; no second hand-written inventory is allowed. A negative-control test proves that `web/src/**` and `web/App.tsx` cannot import `web/kit/preview/**`.

## ComponentsPreview contract

Each entry declares:

- `id`, display name, category (`primitive` or `composite`), and source kind;
- a source component or render function;
- `variants`, each with a stable id and render props;
- `states`, each marked supported or unsupported for that entry;
- scenario metadata for content pressure, theme, and container width;
- source/preview notes and evidence coverage.

The preview has an explicit entry selector and per-entry variant/state controls. The state control exposes the known state union (`default`, `loading`, `empty`, `error`, `permission-denied`, `disabled`, `expired`, `success`); unsupported states render a visible `data-ui-preview-support="unsupported"` explanation and never render the component as if the state were supported.

The preview uses a local theme mechanism (`prefers-color-scheme` emulation or a preview-local scheme setter), never production `applyAppearance` or `keel:appearance` storage. Evidence records the resolved scheme and computed surface/foreground tokens and asserts `keel:appearance` is unchanged.

The deterministic container demonstration is a preview-only responsive composite with two named container widths, 320px and 720px, inside one fixed viewport. Its concrete assertion is a one-column to two-column layout change identified by a stable marker and measured child rectangles while `window.innerWidth` remains unchanged. Components that are not container-sensitive are declared `container-insensitive` and are not used to claim container-query support.

Evidence is written under:

```text
openspec/changes/feat-components-preview-shell/evidence/preview/
  report.json
  report.html
  screenshots/
```

`report.json` has `schemaVersion`, `build {gitSha, packageSha256, version, build, nshVersion}`, `route`, `viewport {innerWidth, innerHeight, dpr}`, `theme`, `container {width, height}`, `entry {id, category, source, variant, state, scenario}`, `markers`, `geometry`, `screenshots`, and computed `uncovered`. Required scenarios are enumerated in the capture script; missing files or failed assertions make `uncovered` non-empty and exit non-zero.

## Shell/MultiLayers contract

The preview-only Shell uses this fixed v0 marker taxonomy:

```text
system   persistent system/navigation chrome
primary  primary work surface
context  contextual or secondary surface
action   persistent action surface
overlay  blocking overlay
```

Each relevant element exposes typed values from a shared TypeScript union/constant map and renders these attributes:

```text
data-ui-shell
 data-ui-layer="system|primary|context|action|overlay"
 data-ui-layer-state="mounted|visible|hidden|collapsed|transformed"
 data-ui-state
 data-ui-subject
 data-ui-focus
 data-ui-scroll-owner="self|none"
 data-ui-action="primary|open-context|back|close"
 data-ui-blocking="true|false"
```

These are design-contract metadata, not test selectors and not arbitrary z-indexes. Layer order uses existing kit z-index tokens; preview code has a negative-control lint against raw numeric z-index values.

The Shell must demonstrate:

- desktop parallel surfaces and mobile focused-layer transformation;
- a contextual layer opened by `open-context`, closed by `close`, and returned by an in-app `back` action (browser history is not part of this v0 contract);
- focus entering the opened layer and returning to the exact invoking action after close/back;
- exactly one `data-ui-scroll-owner="self"` for the active scrollable layer; document scroll remains zero while inner content scrolls;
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

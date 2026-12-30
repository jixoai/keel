# Proposal: keel-preview-weight-states (#717)

> Preview lane for `keel-ui-composition` (Owner 2026-12-29). Depends on the Weight
> registry contract (PR #720) merged into `main`; consumes sibling domains
> (`workspace-chat`, `workspace-nav`, `books`, `settings`, `board`, `preview`)
> when they land without editing their files.

## Why

- `ComponentsPreview` still painted the old bespoke review surface; it did not
  use the sg public `PreviewPanel`, and Kit/preview entries were mapped by hand.
- Keel-Weights (state machines + metadata) had no preview catalog: once domains
  land, a reviewer must see every state mapped to the seven `PreviewStateId`
  tabs, with real fixture data and honest unmapped explanations.
- Page/composite coverage was a static table; new page-level wrappers (settings,
  board, books, dialogs, plugins…) were UNCOVERED.

## What Changes

1. **Catalog from the real registry**: `web/kit/preview/weight-catalog.tsx`
   builds one `PreviewPanel` entry per `WeightMeta` from `weightRegistry()`
   (variants = machine states, states = mapped PreviewPanel tabs, unmapped tabs
   carry state-named explanations). Kit/page entries are adapted onto the seven
   tabs (extra states preserved as `state:<id>` variants) so nothing is dropped.
2. **Renderer fallback contract**: generated `web/kit/preview/weight-renderers.generated.tsx`
   (via `web/kit/gen-weight-renderers.mjs`, `--check`-able) imports each domain
   `web/src/weights/<domain>/preview.tsx` exporting `weightRenderers` keyed by
   Weight id. A domain without an adapter renders `GenericWeightFace` — real
   registry metadata, no fake product screen, explicit runtime note.
3. **sg PreviewPanel host**: `web/kit/ComponentsPreview.tsx` mounts the sg public
   `PreviewPanel` (rail, Variant/State pickers, bay, metadata, deep link
   `?entry/?variant/?state/?theme`, search, theme switch, overlay control)
   inside the existing float `AppShell`; section rail + coverage dock stay.
4. **Real page/composite wrappers**: settings, board, books/identity/records/
   teams, plugins, auth gate, system bar, palette, model picker, share/freeze/
   delete dialogs, sandboxes, attachments, chat embed and workspace render real
   production screens over `FixtureClient`/store seams with scripted failure
   transports for loading/empty/error/permission/disabled faces.
5. **Coverage from real data**: `pages-coverage.md` + `pages-coverage.mjs`
   compute `preview=40 / UNCOVERED=1` (the `/kit` host route, owned + reasoned).
6. **Evidence + tests**: script-generated `evidence/20261230-weight-states/report.{json,html}`
   bound to the branch head; pure catalog tests, live PreviewPanel tests, page
   wrapper tests; boundary/lint/registry gates.

## Capabilities

### Modified Capabilities

- `ui-composition`: the preview requirement now names the sg `PreviewPanel` catalog,
  per-domain adapter + generic fallback, and computed honest coverage.

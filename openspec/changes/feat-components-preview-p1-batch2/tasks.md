# Tasks

- [x] Extract shadcn-nsh v0.20.0 P1 families into the Keel kit:
  - [x] `web/src/ui/kit/components/toolbar.tsx` — `Toolbar` / `ToolbarGroup` / `ToolbarSeparator` / `ToolbarItem` / `ToolbarOverflow` + `toolbarRule` (axis, disabled, priority/fold, foldable, overflow menu)
  - [x] `web/src/ui/kit/components/item.tsx` — `Item` / `ItemGroup` / `ItemSeparator` / `ItemMedia` / `ItemContent` / `ItemTitle` / `ItemDescription` / `ItemActions` / `ItemHeader` / `ItemFooter`
  - [x] export from `web/src/ui/kit/components/index.ts`; add `DropdownMenu` `margin` and `IconButton` `tooltip` pass-throughs
- [x] Register preview coverage:
  - [x] add `Toolbar`, `Item`, `ItemGroup` entries/states/variants/tags in `web/kit/preview/preview-manifest.tsx` and `web/kit/kit-manifest.tsx`
  - [x] classify runtime children and type-only exports in `EXCLUDED_KIT_EXPORTS`; regenerate `kit-registry.generated.tsx` / `preview-registry.generated.tsx`
- [x] Update `web/kit/preview/shadcn-nsh-coverage.md`: covered 48 / page-fitted 13 / missing 26 / total 87, P1 13→11, two rows covered with file:line, Apple catalog wording.
- [x] Add kit TUI tests/harness (`harness-p1-batch2.tsx`, `p1-batch2.test.tsx`) for toolbar items/disabled/overflow trigger and the Item list/title/description/action path.
- [x] Run deterministic gates and record exit codes: `cd web && nsh check`; `cd web/kit && nsh check && nsh test`; `node web/kit/gen-registry.mjs --check`; `node scripts/preview-boundary.mjs --web web --kit web/kit`; `node scripts/kit-imports.mjs --web web`; `node scripts/kit-size-lint.mjs --web web`; `node scripts/kit-icon-lint.mjs --web web`; `node scripts/ui-alignment.mjs --web web`; `node scripts/web-tests-shards.mjs --check`; `git diff --check`; strict openspec validate.
- [x] Build the packaged kit preview and capture 1280×800 / 390×844 × dark/light screenshots for all supported variants/states of Toolbar/Item/ItemGroup + interaction checks; script-generated `evidence/20261217-p1-b2/report.{json,html}`: 438/438 checks, 76/76 shots, 0 console/page/HTTP errors, dark/light screenshot hashes differ, UNCOVERED=0, sourceDirty=false, sourceCommit bound to the code head this package was built from.
- [ ] Commit with 🤖 marker, open PR (`Refs #433`, `Refs #361`), wait for CI green; do not merge.

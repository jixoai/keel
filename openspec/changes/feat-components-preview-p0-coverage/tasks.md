# Tasks

- [x] Extract shadcn-nsh v0.20.0 P0 components into Keel kit:
  - [x] `web/src/ui/kit/components/toggle.tsx` — `Toggle` + `ToggleGroup`
  - [x] `web/src/ui/kit/components/link.tsx` — `Link`
  - [x] `web/src/ui/kit/components/nav-stack.tsx` — `NavStack` + `NavPage` + `PageHeader` + `createNavStack` re-export
  - [x] export from `web/src/ui/kit/components/index.ts`
- [x] Register preview coverage:
  - [x] add `Toggle`, `ToggleGroup`, `Link`, `NavStack` entries/states/variants/tags in `web/kit/preview/preview-manifest.tsx` and `web/kit/kit-manifest.tsx`
  - [x] classify new helpers/types in `EXCLUDED_KIT_EXPORTS` and composite child relations (`NavPage -> PageHeader`)
  - [x] regenerate `kit-registry.generated.tsx` / `preview-registry.generated.tsx`
- [x] Update `web/kit/preview/shadcn-nsh-coverage.md`: P0=0, covered 43 / missing 31, three rows covered with file:line.
- [x] Add kit TUI tests/harness (`harness-p0.tsx`, `p0.test.tsx`) for Toggle, ToggleGroup (controlled + uncontrolled defaultValue), Link, NavStack interactions; 3/3 focused tests pass.
- [x] Add `?state=` / `?variant=` initial query support to `ComponentsPreview` for deterministic evidence URLs.
- [x] Run deterministic gates: `cd web && nsh check`; `cd web/kit && nsh check && nsh test` (48/48); Apple `nsh check`; `gen-registry --check`; `preview-boundary --self-test` + source; `git diff --check`; strict openspec validate.
- [x] Build packaged kit preview and capture 1280×800 / 390×844 × dark/light screenshots for all supported states of Toggle/ToggleGroup/Link/NavStack + interaction checks; script-generated `evidence/20261217-p0/report.{json,html}`, 196/196 checks, 48 shots, UNCOVERED=0.
- [ ] Commit with 🤖 marker, open PR (`Refs #441`, `Refs #433`), wait for CI green; do not merge.

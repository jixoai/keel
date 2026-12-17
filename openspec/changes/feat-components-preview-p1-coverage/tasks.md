# Tasks

- [x] Extract shadcn-nsh v0.20.0 P1 components into the Keel kit:
  - [x] `web/src/ui/kit/components/number-input.tsx` — `NumberInput` (pair/split, min/max/step, invalid/disabled/readOnly, sizes)
  - [x] `web/src/ui/kit/components/password-input.tsx` — `PasswordInput` + `PasswordInputToggle`
  - [x] `web/src/ui/kit/components/status.tsx` — `Status` (dot + label + tone)
  - [x] export from `web/src/ui/kit/components/index.ts`; add `InputGroupInput` `autoComplete` and the `eye` / `eye-off` icons
- [x] Register preview coverage:
  - [x] add `NumberInput`, `PasswordInput`, `Status` entries/states/variants/tags in `web/kit/preview/preview-manifest.tsx` and `web/kit/kit-manifest.tsx`
  - [x] classify `NumberInputSteps`, `StatusTone` in `EXCLUDED_KIT_EXPORTS`; add the `PasswordInput -> PasswordInputToggle` composite relation
  - [x] regenerate `kit-registry.generated.tsx` / `preview-registry.generated.tsx`
- [x] Update `web/kit/preview/shadcn-nsh-coverage.md`: covered 46 / page-fitted 13 / missing 28 / total 87, P1 16→13, three rows covered with file:line, Apple catalog wording.
- [x] Add kit TUI tests/harness (`harness-p1-coverage.tsx`, `p1-coverage.test.tsx`) for NumberInput stepping/clamping, PasswordInput typing/eye/controlled visibility and Status tones; 3/3 focused tests pass.
- [x] Run deterministic gates: `cd web && nsh check` (exit 0); `cd web/kit && nsh check && nsh test` (exit 0, 48/48); `node web/kit/gen-registry.mjs --check` (exit 0); `node scripts/preview-boundary.mjs` (exit 0); `node scripts/kit-imports.mjs --web web` (exit 0); `node scripts/kit-size-lint.mjs --web web` (exit 0); `node scripts/kit-icon-lint.mjs --web web` (exit 0); `node scripts/ui-alignment.mjs --web web` (exit 0); focused `p0.test.tsx` 3/3 and `p1-coverage.test.tsx` 3/3 (exit 0); `git diff --check` (exit 0); strict openspec validate (exit 0).
- [x] Build packaged kit preview and capture 1280×800 / 390×844 × dark/light screenshots for all supported variants/states of NumberInput/PasswordInput/Status + interaction checks; script-generated `evidence/20261217-p1/report.{json,html}`, 586/586 checks, 112/112 shots, UNCOVERED=0.
- [ ] Commit with 🤖 marker, open PR (`Refs #433`, `Refs #361`), wait for CI green; do not merge.

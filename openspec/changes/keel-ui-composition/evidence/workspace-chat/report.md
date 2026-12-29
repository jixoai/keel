# Workspace-chat Weight decomposition evidence (#717)

- Branch: `refactor/weights-workspace-chat`, head `0acf4bd25` (review fixes on top of `2c989bf0e`), rebased onto doctrine `38d57f63e`.
- Contract: PR #720 (`WeightMeta` manifest `domainWeights`, one `*.machine.ts` per Weight (`import type` only), doctrine `createWeightController` / domain `createDerivedController` through `runtime.ts`).
- 24 workspace-chat Weights registered (25 total with example) in `web/src/weights/workspace-chat/manifest.ts`; registry regenerated (`web/src/weights/registry.generated.ts`).
- Single machine per Weight: duplicate `machine.ts` deleted; components, manifest and tests all import the same `./<name>.machine` modules. Weight components declare no `signal`, hold no module-level mutable flags, and consume controllers (`dispatch`/`state()`); `state` prop bypasses removed.
- Single session-freeze owner: `web/src/screens/session-freeze.tsx` re-exports `weights/workspace-chat/session-freeze-weight.tsx`; `web/src/screens/command-invocation.tsx` is a shim too.

## Tests (real runs)
- `cd web && nsh check` → `No type errors in .`
- `nsh test --target tui src/weights/workspace-chat/{per-weight.machine.test.ts,manifest.test.ts,weights.tui.test.tsx}` → 46 passed, 0 failed (per-weight 25, manifest 3, TUI 18; negative controls included).
- TUI harness drives production derivation (store projection + runtime view values; no `state` prop bypass).
- Existing domain spot checks: commands-states 6/6 + commands 11/11; session-freeze + attachment-row 26/26; conversation 44/44 (incl. window 4/4); composer/model/markdown 22/22; approval/composer layout set 11 tests: 7 passed, 4 skipped (headless-only).

## Gates
- `node scripts/ui-composition-lint.mjs --self-test` → PASS
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations (baseline 435; 48 Weight files; 25 Weights; 52 baseline entries reported resolved)
- `node scripts/gen-weight-registry.mjs --check` → up to date (2 domains)
- `kit-size-lint`, `kit-icon-lint`, `kit-imports`, `git diff --check` → clean

## UNCOVERED / risks
- 52 baseline entries resolved; baseline not tightened here to avoid cross-lane conflict (`--update-baseline` at merge).
- No browser-target 1280/390 dark/light screenshots in this lane; TUI fixture tests cover every machine state via production derivation.
- Headless-only approval layout cases are skipped in the TUI runner (4 skipped); covered by the web suite.
- No fake screenshots were produced.

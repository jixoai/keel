# Workspace-chat Weight decomposition evidence (#717)

- Branch: `refactor/weights-workspace-chat`, head `24d912303` (rebased onto doctrine `0302fa6d6`).
- Contract: PR #720 (`WeightMeta` manifest `domainWeights`, per-Weight `*.machine.ts` `import type` only, `createWeightController` / derived controller through `../runtime`).
- 24 workspace-chat Weights registered (25 total with example) in `web/src/weights/workspace-chat/manifest.ts`; registry regenerated (`web/src/weights/registry.generated.ts`).

## Tests (real runs)
- `nsh check` → `No type errors in .`
- `nsh test --target tui src/weights/workspace-chat/{machine.test.ts,per-weight.machine.test.ts,manifest.test.ts,weights.tui.test.tsx}` → 52 passed, 0 failed (negative controls in machine + manifest + TUI).
- Existing domain spot checks: commands-states 6/6; attachment-row + session-freeze 26/26.

## Gates
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations (baseline 435; 49 Weight files; 25 Weights).
- `node scripts/gen-weight-registry.mjs --check` → up to date (2 domains).
- `kit-size-lint`, `kit-icon-lint`, `kit-imports`, `git diff --check` → clean.

## UNCOVERED / risks
- 47 baseline `bare-signal` entries now report as resolved; baseline is not tightened here to avoid cross-lane conflict (`--update-baseline` at merge).
- No browser-target 1280/390 dark/light screenshots in this lane; TUI fixture tests cover state rendering only.
- `web/src/weights/workspace-chat/machine.ts` remains as the pure derivation-helper module while transitions live in the per-weight `*.machine.ts`; a later cleanup can fold helpers into the per-weight machines.
- No fake screenshots were produced.

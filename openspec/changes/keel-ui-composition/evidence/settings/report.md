# Settings domain Weight decomposition — evidence (#717)

- Branch: `refactor/weights-settings`
- Base commit: `2652e6d249ddf701a3e5f3e700962ba80292e7db`
- Code commit: `f639b4f2d16d912871c8d62dfbe35d23ea81777a` (PR #729 delta fixes; supersedes `a61e34278`/`d9139982d`)
- Domain: `settings` (18 Weights / 18 pure machines)
- Generated: 2026-12-30

## PR #729 delta fixes

- **Secrets delete-confirm through machine + port**: `delete/request`/`delete/confirm`/`delete/cancel` are machine events; the port's `delete-secret` effect calls `store.deleteSecret`; the component never calls it. The draft name/value and delete target live in the Secrets Weight controller inputs (`runtime.createWeightInput`), not in a data module; `confirmingSecret` is gone. State is held by `createWeightController`, facts sync via a `facts` event, and mount load is a machine `load` event dispatched from the controller.
- **No UI state in data/**: deleted `web/src/data/settings-secrets-state.ts` and `settings-about-state.ts`; `update-card.ts` has no signals (native-updater flag + advanced disclosure are Update Weight controller inputs); `settings-nav-state.ts` derives section/group from store facts (no signals). The settings screen lost 9 bare-signal baseline entries, not relocated to data/.
- **About host availability**: `hostAvailable` reads the real `host.available()`; `no-host` is reachable again. Host info/error load facts live in the About Weight controller; the Update child Weight receives the host version.
- **Mount load**: secrets Weight dispatches machine `load` on mount (port runs the read); screen's `section === "secrets"` load removed.
- **Rebase repair**: restored the `UpdateCard` body that the #713 conflict resolution truncated; removed dead `AboutRow` and unused update/logo imports; reverted the sg submodule to its pinned commit.
- **i18n**: baseline path-move parity — 2911 entries, +69 in moved weight panels / -69 from settings.tsx, identical text set vs base; `i18n-lint.test.mjs` 35/35.

## Wired vs not (honest)

| Weight | Wired? | Notes |
|---|---|---|
| frame | YES | SettingsScreen mounts SettingsFrameWeight; real callbacks + sheet port |
| section-gate | YES | loading/permission/ready faces render; body only when ready |
| general | YES | Switch dispatches toggle; port `store.setPartials` |
| appearance | PARTIAL | colour dispatches select + applyAppearance; language radio direct `applyLocale` |
| shortcuts | YES | read-only panel in weights |
| secrets | YES | state-held machine + controller inputs; draft/submit/retry/delete request/confirm/cancel dispatch; port `saveSecret`/`deleteSecret`/`loadSecrets`; load event on mount |
| about | YES | controller-owned host facts; load effect + reload port; build-missing/no-host reachable; Update child Weight |
| update | YES | controller-owned native flag + advanced disclosure; check/install/save dispatch; port update-card ops |
| models | PARTIAL | actions via dispatch + port; ModelsSectionBody keeps permission/effects |
| provider-form | YES | open/close/save/delete via dispatch + `saveProvider`/`deleteProvider` |
| account, team, capabilities, devices, storage, checkpoints, skills, plugins | PARTIAL | state derived/rendered by Weight; section owns its actions |

## Gates (real output at code commit)

- `cd web && nsh check` → `No type errors in .`
- `nsh test src/weights/settings/machines.test.ts` → 12 passed, 0 failed
- `nsh test --target tui src/weights/settings/weights.tui.test.tsx` → 5 passed, 0 failed (incl. secrets delete-through-port)
- `nsh test --target tui src/screens/settings-ia.tui.test.tsx` → 16 passed, 0 failed
- `nsh test --target tui src/screens/settings-about.tui.test.tsx` → 3 passed, 0 failed
- `nsh test --target tui src/screens/settings-secrets.test.tsx` → 7 passed, 0 failed
- `nsh test --target tui src/screens/settings-page-gate.test.tsx` → 3 passed, 0 failed
- `nsh test --target tui src/screens/settings-models.test.tsx` → 33 passed, 0 failed
- `nsh test --target tui src/screens/settings-provider-add.test.tsx` → 38 passed, 0 failed
- `nsh test --target tui src/screens/settings-nav.test.ts src/screens/settings-account.test.tsx src/screens/settings-capabilities.test.tsx src/screens/settings-team.test.tsx src/screens/settings-devices.tui.test.tsx` → 46 passed, 0 failed
- `nsh test --target tui src/screens/settings-checkpoints-states.test.tsx src/screens/settings-skills.test.tsx` → 15 passed, 0 failed
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules, 19 bad findings)
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations (baseline 418; 130 files = 69 screens + 61 Weight files; 30 Weights; 13 exemptions)
- `node scripts/gen-weight-registry.mjs --check` → up to date (3 domains: books, example, settings)
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 fresh (baseline 583)
- `node scripts/i18n-lint.mjs --web web` → fresh 0 (baseline 2911); `i18n-lint.test.mjs` 35/35
- `kit-imports`, `kit-icon-lint`, `kit-size-lint`, `ui-alignment` → clean
- `git diff --check` → clean

## UNCOVERED / risks

1. Static screenshots not produced in this lane; TUI fixture tests prove every declared state.
2. `sections.ts` reverse-import exemptions remain until #713 lands its screen split — bridge removal tracked under #713 in tasks; merge conflict risk with #713 judged by main agent.
3. 7 sections + models body still own local actions (PARTIAL rows above); they keep working via the bridge.
4. Language preference radio is not modeled as an appearance state.

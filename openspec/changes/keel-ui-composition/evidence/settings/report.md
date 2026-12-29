# Settings domain Weight decomposition — evidence (#717)

- Branch: `refactor/weights-settings`
- Base commit: `93f0a3894fa3aa35e6d6b09262de29660e00fffa` (#713 visual cleanup merged)
- Code commit: `798bf0fc57d9e5de34273f8a52b7a40d63ee3c33` (rebased onto #713; carries About/Update visual cleanup into Weight panels)
- Domain: `settings` (18 Weights / 18 pure machines)
- Generated: 2026-12-30

## Rebase onto #713 (93f0a3894)

- `settings-nav.ts`, `settings-nav-tree.tsx`, `settings-frame.tsx`, `ui/provider-logo.tsx`, locales and the #713 visual tests take main's version; `settings.tsx` starts from #713 and re-applies the Weight decomposition.
- Moved sections/panels delete their screen copies and keep #713's visual improvements inside the Weight panels:
  - **About** (`about-panel.tsx`): brand block (KeelMark in brandTint tile), version headline, two-column KV grid (`settings-about-facts`), honest empty states (build-missing shows `localBuild`, absent runtime/online/origin facts omitted), dead `aboutBuildLabel` removed; error face from the 713 ErrorBlock style.
  - **Update** (`update-panel.tsx`): CardHeader title/description from `settings.update.*`, version headline + state badge + check button placement, bare Collapsible with `globe` icon and `settings.update.*` copy, state/notes/progress/install/restart faces unchanged.
  - **General / Shortcuts**: 713 copy preserved in `general-panel.tsx` / `shortcuts-panel.tsx`.
  - **settings.tsx** inline (#713 preserved): `ProviderAddPresetTile` layout, advanced/raw/diagnostics Collapsible copy + `variant="bare"` lines kept for model/diagnostics/plugin cards.
- `settings-ia` Q7 source audit now reads `settings.tsx` + `weights/settings/update-panel.tsx` for the moved update disclosure (4 bare sites, 21/21 pass).
- `settings-about.tui.test.tsx` and `settings-nav-floating.web.test.tsx` (14/14), `books/i18n-english` (13/13) pass on main's 713 versions unchanged.

## PR #729 delta state (still in this head)

- Secrets delete goes through the machine's `delete/confirm` event and the port's `delete-secret` effect; draft/delete target are controller inputs; load is a machine `load` event on mount.
- No UI signals in `data/`: deleted `settings-secrets-state.ts` and `settings-about-state.ts`; `update-card.ts` has no signals; `settings-nav-state.ts` derives from store facts.
- About reads real `host.available()`; `no-host` reachable.
- Composition lint includes export-from reverse-import scanning (self-test fixture), 13 exemptions in `sections.ts`.

## Wired vs not (honest)

| Weight | Wired? | Notes |
|---|---|---|
| frame | YES | SettingsScreen mounts SettingsFrameWeight; real callbacks + sheet port |
| section-gate | YES | loading/permission/ready faces render; body only when ready |
| general | YES | Switch dispatches toggle; port `store.setPartials`; 713 copy |
| appearance | PARTIAL | colour dispatches select + applyAppearance; language radio direct `applyLocale` |
| shortcuts | YES | read-only panel in weights; 713 copy |
| secrets | YES | state-held machine + controller inputs; dispatch + port; load event on mount |
| about | YES | 713 brand/KV/empty states; controller host facts; real `host.available()`; Update child |
| update | YES | 713 layout; controller native flag + disclosure; dispatch + port |
| models | PARTIAL | actions via dispatch + port; ModelsSectionBody keeps permission/effects (713 Collapsible copy kept) |
| provider-form | YES | open/close/save/delete via dispatch + `saveProvider`/`deleteProvider` |
| account, team, capabilities, devices, storage, checkpoints, skills, plugins | PARTIAL | state derived/rendered by Weight; section owns its actions |

## Gates (real output at code commit)

- `cd web && nsh check` → `No type errors in .`
- `nsh test src/weights/settings/machines.test.ts` → 12 passed, 0 failed
- `nsh test --target tui src/weights/settings/weights.tui.test.tsx` → 5 passed, 0 failed
- `nsh test --target tui src/screens/settings-ia.tui.test.tsx` → 21 passed, 0 failed
- `nsh test --target tui src/screens/settings-about.tui.test.tsx` → 3 passed, 0 failed
- `nsh test --target tui src/screens/settings-secrets.test.tsx` → 7 passed, 0 failed
- `nsh test --target tui src/screens/settings-page-gate.test.tsx` → 3 passed, 0 failed
- `nsh test --target tui src/screens/settings-models.test.tsx` → 33 passed, 0 failed
- `nsh test --target tui src/screens/settings-provider-add.test.tsx` → 38 passed, 0 failed
- `nsh test --target tui src/screens/settings-nav.test.ts src/screens/settings-account.test.tsx src/screens/settings-capabilities.test.tsx src/screens/settings-team.test.tsx src/screens/settings-devices.tui.test.tsx` → 47 passed, 0 failed
- `nsh test --target web src/screens/settings-nav-floating.web.test.tsx` → 14 passed, 0 failed
- `nsh test --target tui src/screens/books/i18n-english.tui.test.tsx` → 13 passed, 0 failed
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules, 19 bad findings)
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations (baseline 418; 130 files = 69 screens + 61 Weight files; 30 Weights; 13 exemptions)
- `node scripts/gen-weight-registry.mjs --check` → up to date (3 domains: books, example, settings)
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 fresh (baseline 583)
- `node scripts/i18n-lint.mjs --web web` → fresh 0 (baseline 2894); `i18n-lint.test.mjs` 35/35
- `kit-imports`, `kit-icon-lint`, `kit-size-lint`, `ui-alignment` → clean
- `git diff --check` → clean

## UNCOVERED / risks

1. Static screenshots not produced in this lane; TUI fixture tests prove every declared state; #713 evidence shots remain in main for settings visual surfaces.
2. `sections.ts` reverse-import exemptions remain until #713 lands its screen split — bridge removal tracked under #713 in tasks; merge conflict risk judged by main agent.
3. 7 sections + models body still own local actions (PARTIAL rows above); they keep working via the bridge.
4. Language preference radio is not modeled as an appearance state.

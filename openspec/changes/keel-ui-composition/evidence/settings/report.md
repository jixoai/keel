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

## Cleanup lane — remaining settings states → Weight machines (#717)

- Base commit: `779a9bb498caa866ec9df1a4af8e2eb5ac3d7434` (board domain Weight decomposition on main)
- Branch: `task/weights-settings-cleanup`
- Code commit: `ca0751d930c8374f86b83899d8ffccf85b53f95b` (rebased onto `876166eff` v0.39.0 release prep; tree base `779a9bb49`)
- Domain: `settings` now 27 Weights / 27 pure machines (18 before; 9 helper machines added; 89 Weights registered)

### What moved (compatibility re-export shims stay at the screens path)

- `screens/settings.tsx` → `weights/settings/screen.tsx` (100 bare-signal → 0; the
  Sections Models/Plugins/Capabilities/Account/Team and the whole page body live here)
- `screens/settings-frame.tsx` → `weights/settings/frame.tsx` (sheet signal → `settings.sheet` store)
- `screens/settings-nav-tree.tsx` → `weights/settings/nav-tree.tsx` (expanded groups → `settings.nav-expanded` machine + input cell; cursor → controller input cell)
- `screens/settings-nav.ts` → `weights/settings/nav.ts` (pure IA table, no mirrors)
- `screens/settings-credential.tsx` → `weights/settings/credential.tsx` (search query → controller input cell)
- `screens/settings-checkpoints.tsx` → `weights/settings/checkpoints-panel.tsx` (6 draft cells)
- `screens/settings-devices.tsx` → `weights/settings/devices-panel.tsx` (tab → `settings.devices-tab` machine; dialogs → keyed/sheet stores; probe → keyed store; draft cells)
- `screens/settings-skills.tsx` → `weights/settings/skills-panel.tsx` (pane → `settings.skills-pane`; remove questions → keyed sheet stores; draft cells)
- `screens/settings-storage.tsx` → `weights/settings/storage-panel.tsx` (confirm save → `settings.sheet`; copy note → `settings.notice`; draft cells)

### New pure machines + manifest entries (settings.* 18 → 27)

| Weight | States | Component / store |
|---|---|---|
| `settings.sheet` | closed, open | `runtime.ts#createSheet` / `createKeyed` |
| `settings.fold` | collapsed, expanded | `runtime.ts#createFold` |
| `settings.toggle` | off, on | `runtime.ts#createToggle` |
| `settings.action` | idle, busy, error | `runtime.ts#createBusy` |
| `settings.notice` | hidden, success, danger | `runtime.ts#createNotice` |
| `settings.skills-pane` | installed, addable | `runtime.ts#createSelection` |
| `settings.devices-tab` | devices, sandboxes | `runtime.ts#createSelection` |
| `settings.provider-add-step` | browse, endpoint, credential, discover, models, import, success | `runtime.ts#createSelection` |
| `settings.nav-expanded` | collapsed, expanded | `nav-tree.tsx#settingsExpandedGroups` |

- `weights/settings/runtime.ts` gained the machine-backed stores
  `createSheet`/`createFold`/`createKeyed`/`createToggle`/`createBusy`/`createSelection`/`createNotice`
  plus the callable controller-input cell `createCell` (in `ui-state.ts`, one reasoned
  `ui-composition: allow-weight-bare-signal` inline exemption). Every visible
  open/closed/fold/tab/step/notice face is the machine state; only payload/draft
  text lives in the controller input cell. `createWeightController` /
  `createDerivedWeightController` stay the only state readers.
- `weights/settings/sections.ts` deleted: every Weight imports the moved Weight
  modules directly; no Weight imports a screen except `devices-panel.tsx`'s
  reasoned `allow-weights-reverse-import` exemption for `screens/sandbox-tree.tsx`
  (owned by the misc cleanup lane; move it once that lane lands).
- `weights/settings/atoms.tsx` + `doors.ts` hold the small shared settings atoms
  (mobile/touch helpers, `LiveBadge`, `PressRow`) and management doors without
  importing the books shell.

### Baselines (own entries only)

- `scripts/ui-composition-baseline.json`: **360 → 219** (removed only the 141
  settings entries: settings.tsx 100, settings-skills 13, settings-devices 10,
  settings-checkpoints 7, settings-storage 7, settings-nav-tree 2,
  settings-frame 1, settings-credential 1; +0 added; the 72 pre-existing
  resolved entries owned by other lanes kept untouched).
- `scripts/ui-doctrine-baseline.json`: **570 → 570 parity** (35 entries path-swapped
  screens/settings* → weights/settings/* by rule+message, same multiset; the 2
  pre-resolved entries on main stay untouched).
- `scripts/i18n-baseline.json`: **2881 → 2881 parity** (+736/−736 path-move,
  identical text set; `i18n-lint.test.mjs` 35/35).
- `site/citations.lock.json`: repointed `web/src/screens/settings.tsx:7178` →
  `web/src/weights/settings/screen.tsx:7198` (same PluginRow line; site docs EN/zh
  updated); `node site/scripts/check-citations.mjs` → `CITATIONS OK (1669)`.

### Tests (targeted, real outputs)

- `nsh test --target tui src/weights/settings/machines.test.ts` → **15 passed, 0 failed**
- `nsh test --target tui src/weights/settings/weights.tui.test.tsx` → **6 passed, 0 failed** (18 component Weights × declared states; helper machines excluded from the component marker loop)
- `nsh test --target tui src/screens/settings-ia.tui.test.tsx` → **21 passed, 0 failed**
- `nsh test --target tui src/screens/settings-about.tui.test.tsx ...settings-secrets.test.tsx ...settings-page-gate.test.tsx ...settings-account.test.tsx ...settings-capabilities.test.tsx` → **22 passed, 0 failed**
- `nsh test --target tui src/screens/settings-skills.test.tsx ...settings-checkpoints-states.test.tsx` → **15 passed, 0 failed**
- `nsh test --target tui src/screens/settings-devices.tui.test.tsx` → **22 passed, 0 failed**
- `nsh test --target tui src/screens/settings-storage.test.tsx ...settings-storage-live.test.tsx` → **18 passed, 0 failed**
- `nsh test --target tui src/screens/settings-models.test.tsx` → **33 passed, 0 failed**
- `nsh test --target tui src/screens/settings-provider-add.test.tsx` → **38 passed, 0 failed**
- `nsh test --target tui src/screens/settings-provider-logo.tui.test.tsx` → **9 passed, 0 failed**
- `nsh test --target tui src/screens/settings-team.test.tsx ...settings-team-switch.test.tsx ...native-settings.test.tsx ...books/i18n-english.tui.test.tsx` → **25 passed, 0 failed, 1 skipped**
- `nsh test --target tui src/plugins/slots.tui.test.tsx src/screens/settings-page-gate.test.tsx` → **7 passed, 0 failed**
- `nsh test --target web src/screens/settings-nav-floating.web.test.tsx` → **14 passed, 0 failed**
- `nsh test --target tui src/screens/settings-nav.test.ts ...settings-credential.test.ts ...settings-checkpoints-states.test.tsx` → **17 passed, 0 failed**
- `cd web && nsh check` → `No type errors in .`

### Gates (real outputs)

- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules, 19 bad findings)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 219 条，扫描 234 文件 = 69 屏幕 + 165 Weight 文件；已注册 89 个 Weight；说明豁免 36 条）`
- `node scripts/ui-doctrine-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条，扫描 442 文件；说明豁免 11 条）`
- `node scripts/i18n-lint.mjs --web web` → `violations 2881 (baseline 2881, fresh 0, resolved 0, structural 0)`
- `node scripts/i18n-lint.test.mjs` → 35 passed, 0 failed
- `node scripts/ui-alignment.mjs --web web` / `kit-size-lint` / `kit-imports` / `kit-icon-lint` / `table-columns` → clean
- `node scripts/gen-weight-registry.mjs --check` → up to date (6 domains; 89 Weights)
- `git diff --check` → clean

### Residuals (honest)

- `devices-panel.tsx` composes `screens/sandbox-tree.tsx` (outside this lane's scope;
  the misc cleanup lane is moving it) with a reasoned
  `ui-composition: allow-weights-reverse-import` exemption.
- The settings Models screen imports the sibling `weights/workspace-chat/model-picker-weight`
  helper directly (no screen module).
- Draft/payload inputs live in `weights/settings/ui-state.ts` `createCell` (one
  reasoned `allow-weight-bare-signal` inline exemption), same seam as board/books.
- No browser screenshots; TUI fixture tests cover the 18 component Weight states and
  the existing settings suites; `settings-nav-floating.web.test.tsx` 14/14 passes.
- The 2 pre-existing resolved doctrine entries (`settings-frame.tsx`
  `no-selected-weight-change` and `settings.tsx` secrets `rowTimes` middot) were
  already resolved on main, not by this lane, and stay in the baseline unchanged.

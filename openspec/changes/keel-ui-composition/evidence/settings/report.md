# Settings domain Weight decomposition — evidence (#717)

> **Historical base-commit snapshot.** Sections before "Cleanup lane" (base `93f0a3894`,
> code `798bf0fc5`, 18 Weights, baseline 418/583/2894) describe the pre-cleanup state and are
> kept as history. The current state is the "Cleanup lane" section below: code commit `64ccbaa75`,
> rebased onto origin/main `b34185218` (includes #733 preview and #739 books cleanup).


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

## Cleanup lane round 1 (superseded by review round 2 below — kept as history)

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

## Cleanup lane — remaining settings states → Weight machines (#717) — review round 2

- Base commit: `b34185218` (origin/main after #733 preview panel `8fddb2c8b` and #739 books cleanup `b34185218`)
- Branch: `task/weights-settings-cleanup`
- Code commit: `64ccbaa75` (round-2 fixes); baseline metadata follow-up `6611b8ee9`
- Domain: `settings` 18 component Weights (manifest unchanged count); 12 store-level helper machines (not manifest entries)

### Review round-2 fixes (PR #741 NO-MERGE at bb30f4d01)

- **P1-1 createCell narrowed**: rendered faces moved to machine states:
  - error fields (`rawParseError`, `editorIdError`/`editorBaseUrlError`/`editorCredentialError`/`editorDocumentError`,
    `providerAddIdError`/`BaseUrlError`/`CredentialError`/`providerAddError`, `modelEditorError`, `replaceError`,
    `saveFailure`) → `createErrorField()` over `settings.notice` danger state (text read only in error state);
  - `providerAddSaved` / `providerAddCleanup` → `settings.notice` (`provider-add-state.ts`);
  - `providerAddCapabilityOpen` → `settings.sheet` keyed face (`createKeyed`);
  - `providerAddImportRows/Errors` → `settings.provider-import` derived controller (rows/errors gated by parsed/invalid/partial);
  - import file name/error/busy → `settings.provider-import-file` machine (`providerAddImportFile`);
  - `providerAddMode` → `settings.provider-add-mode` selection machine;
  - `devicesState` → `settings.devices` (explicit load/permission/loaded/failed/reset events; rows payload read ready/empty only);
  - removal dialog → `settings.device-removal` machine; probe failure → keyed sheet store; add-device busy/error → `settings.action` / `settings.notice`;
  - capabilities → `settings.capabilities` controller with `load`/`facts` events; row payload gated by non-loading state;
  - credential previews → `settings.notice`; update native/advanced → `settings.toggle` / `settings.fold`; skills installAllowUntrusted → `settings.toggle`;
  - `createCell` remains only for transient drafts/queries/row lists/keyed payloads (single reasoned `allow-weight-bare-signal` exemption in `ui-state.ts`).
- **P1-2 settings.action**: `idle`/`busy` only (`begin`/`succeed`/`reset`); unreachable `error` state removed; error text via `createErrorField` (notice danger).
- **P1-3 nav-expanded**: decorative `settings.nav-expanded` machine deleted; `settingsExpandedGroups` reads/writes per-group `settings.fold` machines through `createFoldRegistry`; expanded face is the fold state.
- **P1-4 breakpoints**: `credential.tsx` inline 767 removed (shared `isMobile` + kit `touchHeightProp`); storage/secrets/devices use shared `isMobile`/named constants; kit scans `weights/**` inherited from #739.
- **P2-1 dedupe + i18n**: `settings/atoms.tsx` + `doors.ts` → `weights/shared/atoms.tsx` + `weights/shared/management.ts`; LiveBadge uses `t(settings.about.state.offline | board.live.reconnecting | board.live.live)`; inline i18n exemptions 3 → 0.
- **P2-2 manifest count**: only 18 component Weights in `domainWeights`; helper machines documented in `machines.test.ts` (`componentMachines` 18 vs `helperMachines` 12) and `weights.tui.test.tsx` asserts manifest == 18.
- **P2-3 evidence**: top-level report sections marked historical via `provenance`; cleanup rebound to code `64ccbaa75` / base `b34185218`.
- **P2-4 paths**: `scripts/settings-nav-tree-evidence.mjs` reads `weights/settings/nav.ts`; `sandbox-ui-evidence.mjs`, `keel-notify-e2e/e2e.mjs`, `keel-creation-e2e/e2e.mjs`, `web/kit/preview/shadcn-nsh-coverage.md` repointed; citation lock refreshed for moved PluginDiagnostics line.
- **P2-5 residual**: `devices-panel.tsx` reverse-import exemption for `screens/sandbox-tree.tsx` kept (misc cleanup lane).

### New/changed machines (store-level helpers; manifest stays 18)

| Machine | States | Store |
|---|---|---|
| `settings.sheet` | closed, open | `createSheet` / `createKeyed` |
| `settings.fold` | collapsed, expanded | `createFold` / `createFoldRegistry` |
| `settings.toggle` | off, on | `createToggle` |
| `settings.action` | idle, busy | `createBusy` |
| `settings.notice` | hidden, success, danger | `createNotice` / `createErrorField` |
| `settings.skills-pane` | installed, addable | `createSelection` |
| `settings.devices-tab` | devices, sandboxes | `createSelection` |
| `settings.provider-add-step` | browse..success | `createSelection` |
| `settings.provider-add-mode` | preset, custom, copy, import | `createSelection` |
| `settings.provider-import` | idle, parsed, invalid, partial | `provider-add-state.ts` derived controller |
| `settings.provider-import-file` | idle, reading, loaded, error | `provider-add-state.ts` |
| `settings.device-removal` | idle, loading, load-error, reconciling, ready, removing, remove-error, reconcile-error | `devices-panel.tsx` controller |

### Baselines (own entries only; main #739 deletions kept)

- `scripts/ui-composition-baseline.json`: **256 → 115** (main 256 after #739; removed only the 141 settings entries; +0 added; 72 other-lane resolved entries untouched; scannedFiles 274)
- `scripts/ui-doctrine-baseline.json`: **570 → 570 parity** (35 settings path-swaps; main books moves kept; scannedFiles 485)
- `scripts/i18n-baseline.json`: **2881 → 2881 parity** (main 450 files + 736 settings path moves; scannedFiles 474; inline exemptions 0)

### Tests (real outputs after rebase)

- `nsh check` → No type errors in .
- `nsh test --target tui src/weights/settings/machines.test.ts src/weights/settings/weights.tui.test.tsx` → **21 passed, 0 failed**
- `nsh test --target tui src/screens/settings-ia.tui.test.tsx src/screens/settings-about.tui.test.tsx src/screens/settings-secrets.test.tsx src/screens/settings-page-gate.test.tsx src/screens/settings-devices.tui.test.tsx` → **56 passed, 0 failed**
- `nsh test --target tui src/screens/settings-storage.test.tsx src/screens/settings-storage-live.test.tsx src/screens/settings-skills.test.tsx src/screens/settings-checkpoints-states.test.tsx` → **33 passed, 0 failed**
- `nsh test --target tui src/screens/settings-models.test.tsx` → **33 passed, 0 failed**
- `nsh test --target tui src/screens/settings-provider-add.test.tsx` → **38 passed, 0 failed**
- `nsh test --target tui src/screens/settings-provider-logo.test.ts src/screens/settings-provider-logo.tui.test.tsx` → **12 passed, 0 failed**
- `nsh test --target tui src/screens/settings-account.test.tsx src/screens/settings-capabilities.test.tsx src/screens/settings-team.test.tsx src/screens/settings-team-switch.test.tsx src/screens/settings-nav.test.ts` → **32 passed, 0 failed**
- `nsh test --target web src/screens/settings-nav-floating.web.test.tsx` → **14 passed, 0 failed**

### Gates (real outputs after rebase)

- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules, 19 bad findings)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 115 条，扫描 274 文件 = 69 屏幕 + 205 Weight 文件；已注册 95 个 Weight；说明豁免 37 条）`
- `node scripts/ui-doctrine-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条，扫描 485 文件；说明豁免 12 条）`
- `node scripts/i18n-lint.mjs --web web` → `violations 2881 (baseline 2881, fresh 0, resolved 0, structural 0), scanned 474 files, inline exemptions 0`
- `node scripts/i18n-lint.test.mjs` → 35 passed, 0 failed
- `node scripts/ui-alignment.mjs --web web` → clean
- `node scripts/kit-imports.mjs --web web` → clean (weights scanned)
- `node scripts/kit-size-lint.mjs --web web` → clean (weights scanned)
- `node scripts/kit-icon-lint.mjs --web web` → clean (weights scanned)
- `node scripts/table-columns.mjs --web web` → clean
- `node scripts/gen-weight-registry.mjs --check` → up to date (6 domains)
- `node web/kit/gen-weight-renderers.mjs --check` → up to date (1 domain: example)
- `node scripts/pages-coverage.mjs --check` → PASS
- `node site/scripts/check-citations.mjs` → CITATIONS OK (1669)
- `git diff --check` → clean

### Residuals

- `devices-panel.tsx` reverse-import exemption for `screens/sandbox-tree.tsx` (misc cleanup lane) kept.
- `createCell` in `weights/settings/ui-state.ts` is the one allow-weight-bare-signal exemption, narrowed to transient payloads only.
- 12 helper machines are store-level (not manifest entries, no standalone preview component); ComponentsPreview catalog/renderer is the preview lane (#733).
- No browser screenshots; TUI fixture tests cover 18 component Weight states + settings suites; nav-floating web 14/14.


## Round 3 (after delta review and kit CI block) — head `b88a015e5`, base `ba7283af6`

- **Kit CI block (root cause + fix).** The full canvas preview test (`web/kit/preview/preview-canvas-full.test.tsx`) mounts `IdentityChapter` and `BooksChapterRoute` together. `BooksChapterRoute`'s wrapper routes to identity, and the real `LedgerSheet` in `web/src/weights/books/groups.tsx:1150` runs `effect(() => confirmHighRisk.required(high().map(...)))`. `createChecks()` in `web/src/weights/books/runtime.ts` read `requiredKeys()` and `map()` *tracked* inside `required()` and wrote `requiredKeys` on every run, so the effect subscribed to the cell it wrote on itself and NFH's flush ran away (`potential infinite loop: an effect keeps changing what it reads`, thrown at `store.go` during `store.openChapter`). Every full canvas run produced the runaway; under CI's slower first render the flush consumed the 5 s headless budget (`the app rendered nothing in 5 s`). Fix: `createChecks` reads untracked and writes `requiredKeys` only when the key list actually changes (same for `reset`). `preview-canvas-full.test.tsx` now passes repeatedly with no unhandled rejection.
- **P1-1 residual.** `TeamAccessSection` now derives loading/permission/error/success from the `settings.team` machine state passed in by `SettingsTeamWeight` (`<TeamAccessSection state={controller.state()} />`); `teamAccessFacts()` is the one facts source for the Weight and the standalone harness; the team failure sentence is read only while `state() === "error"`. Standalone harness tests (12) pass unchanged.
- **P2-1 wording.** Report body and `ui-state.ts` header no longer claim "no rendered-face flag in a cell": 62 `createCell` declarations remain in `screen.tsx` (drafts/queries/payloads; the two team guard cells are read through the `settings.team` state gate).
- **P2-2 / P3.** Removed dead exports `setCapabilitiesState` and `createKeyedTarget`; added `providerAddImportFile.cancel()` in the picker's catch early-return; repointed `shadcn-nsh-coverage.md` file-input row to live lines (`:5717` drop, `:5723-5733` picker block, `:5724` testID, `:4544` `Picker.pickFiles`); restored top-level report `baseCommit` to historical `93f0a3894` with provenance note; recorded shared atoms/management duplication as follow-up.
- **Rebase.** Rebound onto `origin/main` `ba7283af6` (#740 misc lane); baseline conflict resolved by keeping main's entries and applying only settings deletions/path moves; metadata `48a4eeb0b` (scannedFiles 299 / 510 / 499).
- **Verification.** `nsh check` (web + kit) clean; canvas full 1/1 x3 no loop error; settings team 12/12; settings weights+machines 33/33; settings ia/about/capabilities 33/33; checkpoints/devices/credential/nav/gate 56/56; models/provider-add/provider-logo/secrets 77/77; skills/storage/storage-live/books machines 52/52; books machines 26/26; composition lint 0 new (72 baseline; 299 files; 110 Weights); doctrine 0 new (570); i18n parity (2881, inline 0); citations OK (1669); kit/alignment/table lints clean.


## Round 3 follow-up — createChecks reactivity (head `1f2323e21`, base `0a3822eab`)

- First createChecks fix disabled the self-loop (untracked reads + write-only-on-change) but broke the high-risk ledger checklist: `reset()`/`required()` skipped writing when the key list was unchanged, so after reset/remount the checklist state did not re-publish and `勾选后才能登记` never rendered (`books.tui.test.tsx:263`, `bots-teams.tui.test.tsx:295`; `app-shell-s2a` regression also gone after the final fix).
- Final `createChecks()`: `sync()` reads `requiredKeys()`/`map()` untracked and dispatches facts; `required()`/`reset()` always write and dispatch facts each call (pre-fix reactivity, no effect self-subscription loop).
- Rebased onto `origin/main` `0a3822eab` (#742 sg-v2.12.0 bump); evidence rebound to code `1f2323e21`, base `0a3822eab`, baseline metadata `f3740f146`.
- Verified: `preview-canvas-full.test.tsx` 3x pass (no unhandled rejection); `books.tui.test.tsx` 39/39; `bots-teams.tui.test.tsx` 41/41; `app-shell-s2a.tui.test.tsx` 12/12; `nsh check` web+kit clean; composition 0 new (72 baseline; 299 files); doctrine 0 new (570; 510 files); i18n parity (2881, inline 0); citations OK (1669).

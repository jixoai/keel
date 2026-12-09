# Tasks: keel-models-390

> Scope: Settings › 模型接入 at 390/1280 (batch 3 P0-2). One shared pure fact
> helper, a two-segment fact layout that never clips, 12px prose, 44px touch
> targets, and the `model.read` permission face. No store-contract or backend
> change; no P1 items.

## 1. Pure vocabulary

- [x] 1.1 `model-catalog.ts` adds `ModelFacts` + `modelFactsOf(input)` +
      `modelFactsLines(model)`: capability (`上下文 X · 输出上限 Y`), price
      (`输入价 … · 输出价 …` / `免费` / `价格未声明`), unit (`每 1M tokens`,
      empty when free/undeclared), plus `free` and `unknown` flags.
      Evidence: `web/src/data/model-catalog.ts`.
- [x] 1.2 Unit tests pin the four facts, free, undeclared price, undeclared
      capability, and an output-only price. Evidence:
      `web/src/data/model-catalog.test.ts` (17/17 green).

## 2. Settings surface

- [x] 2.1 Default-model card renders the helper: capability line, price line,
      unit; 12px `typeScale.sm`; `更换` is the primary action and
      `重新读取` only appears after a settings read failure.
      Evidence: `web/src/screens/settings.tsx` (`CurrentModelCard`),
      `settings-models.test.tsx` ("常态只有一个「更换」动作",
      "读取失败后「重新读取」才出现").
- [x] 2.2 Provider model row becomes a vertical fact block (name/badge/参数 →
      capability → price → unit) so 390 never puts the name beside the facts;
      `参数` is a 44×44 icon button below 640px window width and a labelled
      ghost button above. Evidence: same file (`ProviderCard`); geometry:
      `evidence/geometry.json` (`params` 44×44 at 390).
- [x] 2.3 Provider footer credential chip is 12px mono; `配置` is the card's
      outlined primary action with a 44px hit area at 390; issues move above
      the model list. Evidence: same file; geometry (`configure.height = 44`).
- [x] 2.4 Model-parameter dialog shows the same facts as a draft summary.
      Evidence: same file (`ModelMetadataDialog`, `model-editor-facts`).
- [x] 2.5 Permission face: when the identity is known and `can("model.read")`
      is false, the section renders `Empty` naming `model.read` and the tenant
      administrator path; unknown identity keeps the normal content.
      Evidence: same file (`ModelsSection`); harness switch in
      `settings-models.harness.tsx` (`denyModelRead` launch/query parameter);
      `evidence/screens/after-{390,1280}-03-permission.png`.
- [x] 2.6 After-save refetch is asserted, not changed: the save path already
      awaits `loadModelsPanel`. Evidence: `web/src/data/store.ts`
      (`saveModelsSettings`), `settings-models.test.tsx`
      ("保存后卡片摘要随之更新" waits for the new facts on the card).

## 3. Gates and evidence

- [x] 3.1 TUI suite: `nsh test --target tui src/screens/settings-models.test.tsx`
      21/21; provider add 34/34; full suite 813/828 with the 15 failures
      reproduced identically on an origin/main worktree (pre-existing,
      unrelated files). Old `8,192 输出` / `输入 USD 0.27` strings absent from
      the settings page.
- [x] 3.2 Browser-target geometry suite
      (`web/src/screens/settings-models.web.test.tsx`): 5/5 at 390, 1024,
      1280 and 1440 — content has no horizontal scroll, default card + first
      Provider model facts have `right <= 356` and `clipped = false`,
      `参数`/`配置` hit areas ≥44.
- [x] 3.3 Before/after screenshots at 390 and 1280 for the default card, the
      first Provider model and the permission face, plus script-generated
      `geometry.json` and `report.html` under
      `openspec/changes/keel-models-390/evidence/` (12 screenshots, 29 checks,
      0 failed).
- [x] 3.4 `nsh check` clean; `openspec validate keel-models-390 --strict`
      green; `scripts/ui-alignment.mjs --self-test` and `--web web` clean.

## 4. Evidence commands

```bash
# builds (after = this branch; before = an origin/main worktree)
cd web && nsh package --target web -o /tmp/keel-models-after
cd web && nsh package --target web -o /tmp/keel-models-after-harness evidence-models.tsx
(cd <origin/main-worktree>/web && nsh package --target web -o /tmp/keel-models-before)
(cd <origin/main-worktree>/web && nsh package --target web -o /tmp/keel-models-before-harness evidence-models.tsx)

# evidence (loopback server, closes itself)
cd web && PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/models-390-evidence.mjs
```

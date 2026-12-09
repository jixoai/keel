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
      capability, an output-only price, a declared zero side
      (`输入价免费`, never `USD 0`) and a notes-only block
      (`价格未声明（按次计费）`). Evidence:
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
      ghost button above, with `touchStyle()` keeping the 44px floor through
      767. Evidence: same file (`ProviderCard`); geometry: `params` is 44×44
      at 390/640/767.
- [x] 2.3 Provider footer credential chip is 12px mono; `配置` is the card's
      outlined primary action with a 44px hit area at 390; issues move above
      the model list. Evidence: same file; geometry (`configure.height = 44`).
- [x] 2.4 Model-parameter dialog shows the same facts as a draft summary.
      Evidence: same file (`ModelMetadataDialog`, `model-editor-facts`).
- [x] 2.5 Permission face: when the permission set is loaded
      (`permissionsLoaded()`, set by whoami) and `can("model.read")` is false,
      the section renders `Empty` naming `model.read` and the tenant
      administrator path. Before whoami answers, `finishSignIn` has already
      published the account with an empty map; that window keeps the normal
      content and never flashes the permission face. Evidence:
      `web/src/data/permissions.ts` (`permissionsLoaded`), same file
      (`ModelsSection`); `settings-models.harness.tsx` (`denyModelRead`,
      `permissionsPending`); `settings-models.test.tsx` ("whoami 未返回时不闪
      权限面", "没有 model.read 时显示权限面").
- [x] 2.6 After-save refetch is asserted, not changed: the save path already
      awaits `loadModelsPanel`. Evidence: `web/src/data/store.ts`
      (`saveModelsSettings`), `settings-models.test.tsx`
      ("保存后卡片摘要随之更新" waits for the new facts on the card).

## 3. Gates

- [x] 3.1 TUI: `settings-models.test.tsx` 22/22; `settings-provider-add`
      34/34; `settings-about` 3/3; `model-catalog` 17/17; `permissions` 7/7.
      The full suite's 15 failures are pre-existing on origin/main (reproduced
      file by file) and unrelated to this change.
- [x] 3.2 Browser-target geometry (`settings-models.web.test.tsx`): 7/7 at
      390, 640, 767, 1024, 1280 and 1440 — content has no horizontal scroll,
      default card + first Provider model facts have `right <= 356` and
      `clipped = false`, `参数`/`配置` hit areas ≥44 on both sides of the
      640px icon→text threshold.
- [x] 3.3 `nsh check` clean; `openspec validate keel-models-390 --strict`
      green; `scripts/ui-alignment.mjs --self-test` and `--web` clean;
      `site/scripts/check-citations.mjs` prints `CITATIONS OK (1490)`.
- [x] 3.4 Evidence: `geometry.json` + `report.html` + 28 screenshots under
      `openspec/changes/keel-models-390/evidence/` (30 checks, 0 failed); the
      report records the build commit and the surface coverage table below.
      The UI change moved the cited plugin card line, so the two plugins docs
      and the citation lock were repointed (6125 → 6127).

## 4. Visual-surface coverage（UNCOVERED=0）

| 视觉面 | 源文件 | 证据 / 豁免 |
|---|---|---|
| 当前默认模型卡：四段事实、主操作 | `settings.tsx`, `model-catalog.ts` | `*-01-default-card.png`（390/1280，before/after） |
| Provider 卡与模型行：事实/参数/配置/凭据 chip | `settings.tsx`, `model-catalog.ts` | `*-02-provider-first-model.png` |
| IssueLine：不可用原因字段与正文 | `settings.tsx` | `*-04-provider-issue.png`（Anthropic 凭据问题） |
| ModelMetadataDialog：草稿事实摘要 | `settings.tsx`, `model-catalog.ts` | `*-05-model-metadata-dialog.png` |
| AdvancedCard：原始文档编辑与解析错误样式 | `settings.tsx` | `*-06-advanced-card.png` |
| ModelsDiagnostics：能力执行门表头 | `settings.tsx` | `*-07-models-diagnostics.png` |
| 权限面：`model.read` 空态 | `settings.tsx`, `permissions.ts` | `*-03-permission.png` |
| ProbeStatusLine：探测延迟/错误文字 | `settings.tsx` | **豁免**：只在一次 provider 探测请求后出现；结构与交互未改，仅字号 10→12 与 danger→foreground；截图需伪造探测时序，收益低于成本，行为由 `settings-provider-add` 34 条用例覆盖 |
| ProviderAddDiscoverStep：添加流程模型步骤 | `settings.tsx` | **豁免**：本 change 未改该步骤布局；共享的 ProbeStatusLine 见上一条；由 `settings-provider-add` 34 条用例与 keel-provider-add-ux 既有证据覆盖 |

未覆盖 = 0（7 个面有 before/after 截图，2 个面有书面豁免与替代验证）。

## 5. Evidence commands

```bash
# builds (after = this branch; before = an origin/main worktree)
cd web && nsh package --target web -o /tmp/keel-models-after
cd web && nsh package --target web -o /tmp/keel-models-after-harness evidence-models.tsx
(cd <origin/main-worktree>/web && nsh package --target web -o /tmp/keel-models-before)
(cd <origin/main-worktree>/web && nsh package --target web -o /tmp/keel-models-before-harness evidence-models.tsx)

# evidence (loopback server, closes itself)
cd web && PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/models-390-evidence.mjs

# citations
node site/scripts/check-citations.mjs --update   # only after repointing a claim
node site/scripts/check-citations.mjs
```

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
      `重新读取` only appears after a settings read failure. At 390 the action
      moves below the heading so the purpose sentence keeps the card's full
      width (no `在飞` split).
      Evidence: `web/src/screens/settings.tsx` (`CurrentModelCard`),
      `settings-models.test.tsx` ("常态只有一个「更换」动作",
      "读取失败后「重新读取」才出现").
- [x] 2.2 Provider model row: vertical fact block at 390; at ≥640 one row of
      name + availability badge + facts + `参数` (§2.4 density). `参数` is a
      44×44 icon button below 640px and a labelled ghost button above, with
      `touchStyle()` keeping the 44px floor through 767. Each model carries
      `可执行` / `未验证` / `不可执行`; the Provider badge stays the
      configuration fact. Evidence: same file (`ProviderCard`,
      `modelAvailability`); geometry `P02-07-row-*`, `params` 44×44 at
      390/640/767.
- [x] 2.3 Provider footer: at 390 the credential chip owns its row and
      `复制` (44×44 icon below 560) + `配置` (44 high) form one non-wrapping
      right-aligned cluster; wide keeps the single row. `env:` chip is 12px
      mono; issues move above the model list. Evidence: same file; web test
      "390 Provider 页脚——凭据独占一行，复制+配置右对齐同排且 44px".
- [x] 2.4 Model-parameter dialog: `摘要` label + facts, capability inputs and
      the price block are visible on open at 390; modalities, thinking levels,
      family and capability flags are folded into a default-closed `高级`
      disclosure. The unit is its own segment box and never breaks between
      `每` and `1M tokens`. Evidence: same file (`ModelMetadataDialog`,
      `modelAdvancedOpen`); web test "390 模型参数——摘要+能力+价格首屏可见，
      高级默认折叠".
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
- [x] 2.6 Provider `IssueLine`: availability issues render `不可用：{人话}`
      (credential/endpoint cases get a known sentence) with the raw server
      message and field path as a 12px/10px secondary line; validation issues
      keep their field+message form. Evidence: same file (`issueHumanMessage`);
      screenshot `*-04-provider-issue.png`.
- [x] 2.7 After-save refetch is asserted, not changed: the save path already
      awaits `loadModelsPanel`. Evidence: `web/src/data/store.ts`
      (`saveModelsSettings`), `settings-models.test.tsx`
      ("保存后卡片摘要随之更新" waits for the new facts on the card).

## 3. Gates

- [x] 3.1 TUI: `settings-models.test.tsx` 24/24; `settings-provider-add`
      34/34; `settings-about` 3/3; `model-catalog` 17/17; `permissions` 7/7.
      The full suite's 15 failures are pre-existing on origin/main (reproduced
      file by file) and unrelated to this change.
- [x] 3.2 Browser-target geometry (`settings-models.web.test.tsx`): 9/9 at
      390, 640, 767, 1024, 1280 and 1440 — content has no horizontal scroll,
      default card + first Provider model facts have `right <= 356`/card edge
      and `clipped = false`, `参数`/`配置` hit areas ≥44 on both sides of the
      640px threshold, the 390 footer cluster is one right-aligned row, and
      the 390 dialog shows the price block on open.
- [x] 3.3 `nsh check` clean; `openspec validate keel-models-390 --strict`
      green; `scripts/ui-alignment.mjs --self-test` and `--web` clean;
      `site/scripts/check-citations.mjs` prints `CITATIONS OK (1490)`.
- [x] 3.4 Evidence: `geometry.json` + `report.html` + 32 screenshots under
      `openspec/changes/keel-models-390/evidence/` (36 checks, 0 failed,
      `coverage.uncovered=0`, build commit recorded); the report records the
      build commit and the surface coverage table below. The UI change moved
      the cited plugin card line, so the two plugins docs and the citation
      lock were repointed (6125 → 6127 → 6290).

## 4. Visual-surface coverage（UNCOVERED=0）

| 视觉面 | 源文件 | 证据 / 豁免 |
|---|---|---|
| 模型接入页首：标题 + 目的句 | `settings.tsx` | `*-00-page-top.png`（390/1280，before/after） |
| 当前默认模型卡：四段事实、主操作 | `settings.tsx`, `model-catalog.ts` | `*-01-default-card.png` |
| Provider 卡与模型行：事实/可用性徽标/参数/配置/凭据 chip | `settings.tsx`, `model-catalog.ts` | `*-02-provider-first-model.png` |
| IssueLine：不可用原因的人话包装与原始信息 | `settings.tsx` | `*-04-provider-issue.png`（Anthropic 凭据问题） |
| ModelMetadataDialog：摘要标签、首屏价格与高级折叠 | `settings.tsx`, `model-catalog.ts` | `*-05-model-metadata-dialog.png` |
| AdvancedCard：原始文档编辑与解析错误样式 | `settings.tsx` | `*-06-advanced-card.png` |
| ModelsDiagnostics：能力执行门表头 | `settings.tsx` | `*-07-models-diagnostics.png` |
| 权限面：`model.read` 空态（真实 App shell） | `settings.tsx`, `permissions.ts` | `*-03-permission.png` |
| ProbeStatusLine：探测延迟/错误文字 | `settings.tsx` | **豁免**：只在一次 provider 探测请求后出现；结构与交互未改，仅字号 10→12 与 danger→foreground；截图需伪造探测时序，收益低于成本，行为由 `settings-provider-add` 34 条用例覆盖 |
| ProviderAddDiscoverStep：添加流程模型步骤 | `settings.tsx` | **豁免**：本 change 未改该步骤布局；共享的 ProbeStatusLine 见上一条；由 `settings-provider-add` 34 条用例与 keel-provider-add-ux 既有证据覆盖 |
| `provider-add-cleanup-notice`：草稿清理未完成提示 | `settings.tsx` | **豁免**：只在一次失败的草稿清理后出现（需故意制造残留草稿）；本 change 只把明细行 10→12px；由 `settings-provider-add` 的清理用例覆盖 |

未覆盖 = 0（8 个面有 before/after 截图，3 个面有书面豁免与替代验证）。

## 5. Follow-ups（非阻断，显式记录）

- 对话框标题仍为 `模型参数 · {名称}`；§2.6 草图写 `编辑模型 {名称}`，属文案后续。
- 对话框关闭/页脚按钮在触摸宿主仍用 kit 的 `size` 高度（未统一 44px）；本轮只保证设置主面的 `参数`/`配置`/`复制`。
- 高级卡片里 JSON 解析器的原始英文错误（`Expected property name…`）仍未人话化；本轮只修正字号/颜色与 `不可用：` 包装。
- 权限 `Empty` 在 1280 的高页面里顶部锚定（未垂直居中）；属视觉打磨。

## 6. Evidence commands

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

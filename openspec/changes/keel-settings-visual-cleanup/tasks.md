# Tasks: keel-settings-visual-cleanup (#713)

> Owner 2026-12-29 截图反馈（#713 Q1–Q12）。基线 `origin/main` @ `5a416cc54`；
> 分支 `task/keel-713-settings-visual`；工作区 `/private/tmp/keel-713-settings-visual`。
> UI 实现由 vision 子代理主导（Owner 规则），MainAgent 管 OpenSpec/issue/PR/证据门。
> 一个 PR（或按 Q7 上游依赖拆 2 个 PR）交付；勾选必须有树内证据或实跑门禁输出。

## 0. Planning

- [x] 0.1 Issue #713 created with Owner's verbatim feedback + Q1–Q12 QA list.
- [x] 0.2 OpenSpec change proposal + spec deltas written; `openspec validate
      keel-settings-visual-cleanup --strict` valid.
- [ ] 0.3 Baseline evidence: 1280/390 dark/light screenshots of the current
      设置 › 关于, 高级折叠栏, Provider 预设瓦片 (`evidence/before/`), script-generated.

## 1. Settings navigation tree (Q1/Q2/Q12)

- [x] 1.1 Single-section groups are not duplicated: a group whose only section
      is itself (e.g. `team` 团队与权限) renders as a direct destination row,
      not folder + same-name child; group/section labels and icons are unique
      (zh-CN + en locales, `settings-nav.ts`).
- [x] 1.2 Row hierarchy: group vs section differ in type scale/weight; the
      active section carries a full-row selected surface + leading indicator
      (not only a trailing 11px check); remove the duplicated bar-top 设置 title.
- [x] 1.3 Keep the app-shell 设置面 contracts (≥1280 tree column + reading
      column, <1280 single-column home/sheet, deep-link expansion, permission
      lock row, persisted expanded set, existing testIDs).
- [x] 1.4 Tests updated/added for tree shape, labels/icons uniqueness, active
      surface tokens.

## 2. Breadcrumb chrome (Q3)

- [x] 2.1 One back entry per breadcrumb row: keep the breadcrumb root as a
      pressable home path; remove the duplicate `settings-back-workspace` text
      button or the unlabeled `panel` icon; the remaining icon uses a
      semantically correct glyph (`house`/panel per design). Tests assert
      one home affordance and its label.

## 3. About page (Q4/Q5/Q6)

- [x] 3.1 Brand block: app icon / Keel wordmark + product name + version at
      title level; about card becomes a key-value two-column grid that fills
      the reading column.
- [x] 3.2 Honest empty states: dev build shows 本机开发构建 (no fake badge / `—`
      placeholder row), missing host info hides the row instead of
      「宿主未提供运行信息」; 来源 row rendered when present.
- [x] 3.3 Update card: version + status as one primary line, primary action
      raised; mirror details only inside the collapsible, not in the card
      description before expansion.
- [ ] 3.4 Tests + 1280/390 dark/light screenshots for About before/after.
      (Tests and after screenshots done; a before capture of origin/main is not in
      this Keel-side evidence run.)

## 4. Collapsible chrome (Q7/Q8)

- [x] 4.1 Upstream `jixoai/nsh-solid-glass`: `Collapsible` gains a borderless
      (bare) form for embedding inside a Card / drops the outer `panel()`
      double border; upstream PR #186 merged + sg-v2.11.0 published; Keel #726
      merged (pin bump + bare on the 4 Card-hosted settings disclosures).
- [x] 4.2 Keel: bump sg pin to the new tag; remove the outer `Card` around
      `AdvancedCard` (one border layer only); update all 5 call sites
      (`settings.tsx:6051,6308,6406,6945,7931`). Landed in #726 (sg-v2.11.0 pin
      bump); rebased head carries it. `AdvancedCard` keeps its single host Card
      and its Collapsible uses `variant="bare"`.
- [x] 4.3 Collapsible rows carry concrete action titles (原始配置文档 / 镜像与自定义清单),
      descriptions, semantic icons, and full-row hover/press states.
- [x] 4.4 Tests + open-state screenshots proving one border layer (geometry
      assertion, not prose). `settings-ia.tui.test.tsx` asserts the 4 Card-hosted
      Collapsible sites pass `variant="bare"` (ModelMetadataDialog keeps framed);
      `evidence/capture.mjs` asserts the bare root paints no panel face inside
      the host Card.

## 5. ProviderLogo safe-padding (Q9)

- [x] 5.1 Split the rounded box from the mark: the graphic renders inside the
      box with tokenized safe padding so corners are never clipped at sm/md/lg;
      the neutral placeholder keeps the same footprint.
- [x] 5.2 Add a failing-if-missing measurement assertion: rendered graphic bbox
      to box edge ≥ threshold token for every size; existing provider-logo
      tests stay green.
- [ ] 5.3 Screenshots of provider list, model cards, preset tiles (dark/light).
      (Provider list + preset tiles captured in both schemes at 1280; model-card
      picker surface not captured in this run.)

## 6. Provider preset tile (Q10)

- [x] 6.1 Logo left + title/description right; long copy ellipsizes or wraps
      without clipping; narrow width falls back to 1 column (`minmax` /
      breakpoint constant).
- [ ] 6.2 Tests + 1280/390 screenshots. (1280 captured both schemes; 390 preset
      grid not captured.)

## 7. Typography / contrast hierarchy (Q11)

- [x] 7.1 Vision-finalized type scale/contrast pass limited to settings +
      provider surfaces; Card/background separation and border dedup; both
      schemes verified by screenshot luminance checks (light ≠ dark sha).

## 8. Evidence and gates

- [x] 8.1 Script-generated `evidence/report.json` + `report.html`, `codeCommit`
      bound to the code commit at capture, every Q1–Q12 mapped to an assertion
      or explicit exemption; `uncovered` is empty (Q7 covered via #726 bare).
- [x] 8.2 Gates: `cd web && nsh check`, targeted `nsh test --target tui` for
      settings/provider-logo suites, kit lints (`kit-size-lint`, `kit-icon-lint`,
      `kit-imports`), `git diff --check`, `openspec validate ... --strict`.
- [x] 8.3 PR with `Refs #713` (not `Closes` if only part of the Q list is
      implemented — say so), independent reviewer VERDICT + CI.

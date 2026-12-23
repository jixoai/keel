# Proposal: keel-ui-doctrine-gate

> Issue: jixoai/keel#609. Source of truth: fde2e `origin/main` @ `8def71331`
> (`.agents/skills/fde2e-frontend-standards/references/ui-doctrine.md`,
> `tools/lint-ui-doctrine.mjs`, `tools/lint/ui-doctrine-baseline.json`).
> Base: PR base `origin/main` @ `fa8cca5db`; branch parent/head base `c903cb240`.

## Why

Owner 2026-12-23 下发「AI 软件界面的反复犯错清单」，fde2e 已把它重组为**设计圣杯**
（文案 / 少 UI / 布局 / 行为 / 一致性 / 设计流程）并落地 10 条静态 lint 与 baseline
ratchet。但 fde2e 的 `trackedFiles()` 只扫 `site/src` / `jiudianguanjiademo` /
`thehorizonhotel` / `videos/studio` / `logo/app`，**Keel 的 NSH + Solid Glass 客户端
（`web/src`、`web/kit`）完全不在扫描范围**：设置页眉标、思考/工具行的 `·` 连词、
Open Intelligent 目录的 sparkles/渐变、记录页的彩色左边框等都已实际出现在产品界面里，
没有门禁拦住它们。

Keel 的 UI 栈与 fde2e 的 shadcn/Tailwind class 栈不同（NSH + Solid Glass、内联 style
对象、`color.*`/`space.*` 令牌、字符串图标名），fde2e 的规则不能直接复制运行，必须
按 Keel 形态改写。本 change 交付这一门禁的唯一职责：**适配后的静态 lint + 存量基线
ratchet + CI 接线 + 盘点**；产品代码的修复作为后续切片（#602/#604 或独立 change），
不在本 PR 范围内（keel#528 的「sg 原样消费、禁 Keel 覆盖」也不变）。

## What Changes

- 新增 `scripts/ui-doctrine-lint.mjs`：11 条 Keel 适配规则（sparkles 图标、闪烁圆点、
  彩色左边框、补零编号、全大写眉标、`·`/`|` 分隔符、菜单项等宽字体、裸提交/确认按钮、
  选中态改字重、装饰性渐变、嵌套模态），Node-only、无依赖、`--self-test` / `--web` /
  `--update-baseline` / `--json`，沿用 `ui-alignment` / `kit-size-lint` 的门禁形态。
- 扫描面 = `web/src/**`、`web/kit/**`（`web/locales/*.json` 与 `web/App.tsx` 一并）；
  测试/harness/fixture/evidence/preview 宿主/生成文件与 **vendored**
  `web/src/open-intelligent/ui/**` 排除，理由写在脚本头与 `design.md` §D1。Keel 自有的
  `web/src/open-intelligent/catalog/**` 是真实产品路由，**在扫描面内**（判定结论：
  product surface，不是只要实验页；见 §D1）。
- 新增 `scripts/ui-doctrine-baseline.json`：**588 条**存量命中（扫描 264 文件）按
  file+rule+detail-fingerprint（不含行号；同文件相同 detail 以 `-2`/`-3` 序号区分）
  记录；存量不失败，任何新命中 exit 1；`--update-baseline` 打印 `+/-` 差异。
- `.github/workflows/ci.yml` 的 `gates` job 增加 `ui-doctrine lint` 步骤：先
  `--self-test`（坏夹具命中全部 11 条规则、干净夹具 0 命中、无理由豁免失败、ratchet
  负例失败），再 `--web web`（与 baseline 比对）。
- 本 change 文档包含盘点点位与修复切片建议（见 `design.md` §2），不在本 PR 修改产品
  代码、不碰 sg pin 与依赖、不触碰 PR #611 的文件（`web/src/ui/kit/components/*` 的
  retained-5 迁移与 evidence）。

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ui-craft`: 新增「UI 设计圣杯静态门禁」要求（扫描面、11 条规则、豁免与 baseline
  ratchet、CI 接线）。
- `ci`: 新增「gates job 运行 ui-doctrine lint」要求（Node-only、self-test 先行、
  baseline 只降不升）。

## Non-goals

- 不在本 PR 修复任何存量命中（P1 亦只上报，由后续切片处理）。
- 不引入 npm 依赖、不改 sg pin / submodule 指针、不改 `web/` 产品代码与测试。
- 不复制 fde2e 的 skill 文档体系（fde2e 已完成）；Keel 侧只保留门禁与这份 change。
- 不做 `no-multiple-primary-buttons` 的静态判定：Keel 用 `<If>` 分支切换互斥表单阶段、
  `open-intelligent/catalog` 是组件演示页，词法同级检查无法区分；保留为
  `ui-experience-gate` / 视觉评审项（`design.md` §D2）。

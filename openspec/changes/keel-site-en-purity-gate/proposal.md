# Proposal: keel-site-en-purity-gate

> Issue: [jixoai/keel#408](https://github.com/jixoai/keel/issues/408)
> 来源：2026-12-16 Site workflow 在 `main` 上红（run
> [49710578412](https://github.com/jixoai/keel/actions/runs/49710578412)，head
> `2878dc0e`，`event: push`）：`EN page purity failed: a Chinese character leaked
> into an English page`。唯一命中：
>
> ```
> site/docs/harness/approvals-and-questions.md:47
>   `docs/RUNBOOK.md` § 决策面 and `docs/MATURITY.md`).
> CJK characters in prose: 决 策 面
> ```
>
> 引入提交：`cadd96b3`（PR #398 `feat(decisions): multi-question clarify, skip,
> and capability gate`，合并于 2026-12-16T01:36:45Z）。#398 把「单副本每会话」不变量
> 写进英文页时，直接引用了中文 RUNBOOK 的小节标题「决策面（审批/问句）的运维约束」。
> 基线：`main` @ `2878dc0e`。分支：`task/keel-site-purity`。

## Why

### 事实链

1. `site/scripts/build.mjs` 的第 6 步就是 `check-en-cjk.mjs`：构建产物里任何 CJK 都让
   `pnpm --dir site build` 失败（`d4543119` 起，2026-11-24）。本地复现：在 `2878dc0e`
   上 `pnpm --dir site build` 会打印 `harness/approvals-and-questions.html: prose=3
   incl. code=3` 并以 `EN page purity failed` 退出 1；修复前 `git stash` 掉内容改动后，
   `node site/scripts/check-en-cjk.mjs --source` 同样指出
   `docs/harness/approvals-and-questions.md:47`。
2. 但**这道门只在部署路径上**：`.github/workflows/site.yml` 的 `on.push.paths` 是
   `site/**` 与 `.github/workflows/site.yml`，且只监听 `main`；PR CI（`ci.yml`）里只有
   `citations` job 跑 `site/scripts/check-citations.mjs`，从不跑 CJK 检查。
3. 所以 #398 的 PR 全绿（它只改 `site/docs/harness/approvals-and-questions.md` 与代码、
   测试；`citations` job 通过），合并后 Site 的 push 构建第一次看到这行中文，构建失败，
   `deploy` 因 `needs: build` 被 skip —— 站点停在上一版。
4. 这是**结构性缺口**，不是一次手误：#398 只犯了一次，但任何 PR 都可以用同样的路径把
   中文写进英文页，而 PR 门禁没有任何一步会看它。历史上的同类事故已有两起：
   `d381a1c5`（视觉复核 HOLD 6.5 的「英文页零中文」）与 `d4543119`（把 EN-CJK 门接进
   `build.mjs`，但没接进 PR CI）。

### 为什么源扫描也要进 PR CI，而不只是复用 build

`check-en-cjk.mjs` 原有形态只读 `site/dist` 的渲染产物，需要先跑 vitepress（本机干净构建
约 6.5s，但 CI 要 `pnpm install` + vitepress，且 `ci.yml` 的 `citations` job 刻意保持
「Node-only，无 pnpm install」）。渲染形态仍是权威判据（它看的是读者看到的文本，含主题
注入），所以本次保留它、并在 `build.mjs` 里继续跑；同时给同一份规则加一个**无需构建**的
源输入：直接扫 `site/docs/**` 的英文 markdown，命中时报
`docs/<page>.md:<line>`，PR 作者拿到的是自己改的那一行，而不是一个生成页名。

### 门禁缺口的精确表述

| 路径 | 跑 citations | 跑 EN-CJK（渲染） | 结果 |
| --- | --- | --- | --- |
| PR（`ci.yml`） | 是 | 否 | #398 全绿合并 |
| main push（`site.yml`，`paths: site/**`） | 构建内 | 是 | run 49710578412 红，deploy skipped |

## What Changes

- **内容修复**（事实不变）：`site/docs/harness/approvals-and-questions.md:47` 的
  `` `docs/RUNBOOK.md` § 决策面 `` 改为英文描述 + 仍指同一小节：
  「the decisions (approvals and questions) operational constraints in
  `docs/RUNBOOK.md`」。中文页 `site/docs/zh/...` 保持原样（它在 `/zh/` 树内，本来就该用中文，
  且不在这道门的范围内）。
- **同一规则、两个输入**：`site/scripts/check-en-cjk.mjs` 抽出可导入的
  `checkEnglishPages()`（渲染产物，行为与输出保持原样）与新增
  `checkEnglishSources()`（`--source`，英文 markdown 源；跳过 `zh/`、`public/`；front
  matter 值计入——中文 `title` 会成为浏览器标签；front matter 的 YAML 注释与围栏代码块外的
  HTML 注释置空——读者看不到；围栏内的 `<!-- … -->` 是字面代码文本，照常计入）。命中报
  `docs/<page>.md:<line>`。CLI 仍是单文件入口：无参=渲染，`--source`=源扫描，位置参数指定
  另一个根。
- **`build.mjs` 接两个形态**：第 1 步先跑源扫描（便宜，失败早于 vitepress），第 6 步保留
  渲染扫描（权威）。任一步失败即打印返回的 `error`（如 `dist/ is missing: run \`pnpm build\` first`）
  并失败，行为不变：GitHub Pages 保留上一版。
- **PR CI 补门**（`.github/workflows/ci.yml` 的 `citations` job，Node-only、无 pnpm）：
  - `node --test site/scripts/`（两道门的单测：渲染页/源扫描/CLI 退出码的正负控）；
  - `node site/scripts/check-citations.mjs`（已有，保持不变）；
  - `node site/scripts/check-en-cjk.mjs --source`（新增）。
- **自测**：`site/scripts/check-en-cjk.test.mjs` 覆盖「干净树通过且计数正确 / 正文一个汉字
  失败并点名 / code block 内汉字失败 / `zh/`+`reports/`+`404` 不算英文页 / 缺 dist 失败并给
  命令 / 源扫描跳过 `zh/`+`public/` / 源扫描命中报 `docs/<page>.md:<line>` / front matter 中文
  title 失败 / 注释内中文通过 / front matter YAML 注释通过 / 围栏代码块内 HTML 注释失败 /
  CLI 退出码 1→0」，12 用例。
- **贡献者文档**：`site/CONTRIBUTING.md` 增加「English-page purity」一节（两个输入、PR CI
  已接线、引用中文小节标题这个常见漏法怎么改）；`site/package.json` 增加
  `purity` / `purity:source` 脚本，`test` 扩为 `node --test scripts/`。
- **锚点重锚**：`site/docs/harness/release.md` 与 `site/docs/zh/harness/release.md` 里
  `sed -n '1,10p'` / `'9,10p'` 对 `site/scripts/build.mjs` 的行号引用，因头注释改为 6 步
  后位移，按事实重锚为 `'1,16p'` / `'15,16p'`（两页同批）。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `site`: 「质量门」要求英文树零 CJK 的双输入（源扫描 + 渲染扫描）、命中报告
  `docs/<page>.md:<line>`、两份输入与单测正负控，且源扫描在 PR 阶段可独立运行。
- `ci`: 新增「Site gates run on every pull request」（`citations` job 跑三道 step，Node-only）
  与「Site gate truth has one home」（渲染形态留在 `build.mjs`，CI 不重述阈值）。

## Impact

- 失败模式：英文页源或渲染产物出现 CJK（含引用中文小节标题、front matter 中文 title）。
- PR 反馈位置：`site EN purity` step，输出 `docs/<page>.md:<line>` 与命中字符。
- 构建入口不变：`pnpm --dir site build` 仍是唯一构建契约，失败即不部署。
- 不改 Go/TS 源码，不改 citation 锁（本改动不新增/删除/改指任何 `path:line`）。
- PR 的 `citations` job 增加约 0.2–1s（两个 Node 脚本 + 10 个用例），不引入 pnpm/npm 依赖。

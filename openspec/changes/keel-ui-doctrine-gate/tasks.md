# Tasks: keel-ui-doctrine-gate

> Issue jixoai/keel#609. Base `origin/main` PR base @ `fa8cca5db` (branch parent
> `c903cb240`). Verification
> commands and outputs are recorded inline below.

## 1. Scope and source

- [x] 1.1 Read the fde2e source of truth at `origin/main` `8def71331`:
      `.agents/skills/fde2e-frontend-standards/references/ui-doctrine.md`,
      `tools/lint-ui-doctrine.mjs`, `tools/lint/ui-doctrine-baseline.json`.
- [x] 1.2 Classify `web/src/open-intelligent/` for the scan surface:
      `ui/**` = vendored upstream (`open-intelligent-nsh`, pinned `c728eba`,
      MIT, `UPSTREAM.md`) → excluded; `catalog/**` = Keel-owned
      `keel.open-intelligent` product route (`plugins/open-intelligent.ts` +
      `bundled.ts` + TUI view) → scanned. Documented in design.md §D1.
- [x] 1.3 Survey the Keel patterns named in the issue and classify each as
      violation vs exemption. The issue's cited anchors are **stale against
      current main** (`358424064`): `settings-shell.tsx:240` is already absent;
      uppercase is now `plugins/slots.tsx:320`; `messages.tsx:274/277/376` are
      not the `·` joins — the copy lives in locale keys
      (`zh-CN.json:1983/1985/1986`, present since `8693a066a`) and the remaining
      TS hits are `:368/:418/:602/:605`; `open-intelligent` sparkles = 3 in
      `catalog/**` + vendored `ui/icons.tsx:112`/`ui/media.tsx:90`;
      `model-picker.tsx:625` gradient = scroll-fade exemption.

## 2. Static gate

- [x] 2.1 Add `scripts/ui-doctrine-lint.mjs` (Node-only, zero deps, ESM):
      11 Keel-adapted rules + `exemption-without-reason`, `--self-test`,
      `--web <dir>`, `--baseline <file>`, `--update-baseline`, `--json`,
      `--help`. Scan surface: `web/src/**` + `web/kit/**` `.tsx/.ts/.css`,
      `web/locales/*.json`, `web/App.tsx`; exclusions documented in the header
      and design.md §D1 (`isProductSurface`).
      Evidence: `node --check scripts/ui-doctrine-lint.mjs` exit 0.
- [x] 2.2 Self-test fixtures: bad TSX hits every rule (sparkles name +
      template, pulsing circle dot, `color.primary` left border + `borderColor`
      shorthand, `num="04 / 02"`, uppercase, `Alpha · Beta`, JSX expression
      joins `{a} · {b}` / `{a} · text`, standalone `·` Text, multiline/nested
      templates, menu-item mono, literal + template + `t()` generic buttons,
      selected weight, decorative gradient, nested Dialog); clean TSX/CSS 0
      findings (pulsing rounded rect, neutral `color.border` left border +
      neutral shorthand, glued `Alpha·Beta`, URL middots, TOML comment literal,
      body-font menu row, sibling/conditional dialogs, scroll-fade mask);
      bad CSS hits border-left + uppercase; locale fixture hits zero-pad +
      middot; reasoned inline exemption passes, reasonless exemption fails;
      ratchet negative case (baseline `{A}` vs `{A,B}` → B fresh; moved line not
      fresh; removed entry resolved).
      Evidence: `node scripts/ui-doctrine-lint.mjs --self-test` →
      `self-test PASS — 11 rules hit their bad fixture (0 clean findings, css
      2/0), a fade mask is exempt, and the ratchet negative case fails a new
      hit` (exit 0).
- [x] 2.3 Generate `scripts/ui-doctrine-baseline.json` from the current tree:
      587 entries, 264 scanned files, 7 structural/allowlist exemptions.
      `--update-baseline` prints `+/-` entries (observed
      `✅ baseline 已更新：587 条（+0 / -0），扫描 264 文件`; earlier runs printed
      `+`/`-` diffs when the rule set changed).
- [x] 2.4 Prove the ratchet fails a new hit: temp
      `web/src/screens/__doctrine_probe__/probe.tsx` with
      `textTransform: "uppercase"` → `❌ web/src/screens/__doctrine_probe__/
      probe.tsx:2 [no-eyebrow-uppercase] 全大写（眉标/标签）`, exit 1; file
      removed → `✅ 0 新增违例（基线 587 条，扫描 264 文件；说明豁免 7 条：
      滚动渐隐/材质/品牌名/DAG 边）`, exit 0. Probe dir removed; `git status` shows only the
      new script + baseline at this point.
- [x] 2.5 Determinism: two `--json` runs are identical (no line/timestamp
      fields in the scan output; baseline `generatedAt` is date-only). Piped
      stdout is complete: `node scripts/ui-doctrine-lint.mjs --web web --json |
      jq '{scanned, baseline, fresh}'` parses the full document (the script sets
      `process.exitCode = main()` so the 147 KB JSON drains before exit; the
      earlier `process.exit(main())` truncated at 131072 bytes).
- [x] 2.6 P2/P3 round (reviewer): extended `no-middot-separator` to JSX
      expression joins, standalone `·` Text and nested/multiline templates;
      exempted the TOML config-comment literal (`storage-admin.ts:509`) and the
      run-DAG edge stroke (`books/run.tsx:779`, `ink()`); excluded
      `web/src/screens/evidence-chrome.ts` (harness-only); added `borderColor`
      shorthand and template-literal sparkles/button forms. Rebased on
      `fa8cca5db` (#611/#612). Baseline: 546 → 587 (+49 added, -8 removed, net
      +41, all middot rule; 44 new file:line hits in 20 files, 5 detail-updated
      lines, 3 gone lines).
## 3. CI wiring

- [x] 3.1 Add `ui-doctrine lint` step to `gates` in `.github/workflows/ci.yml`
      right after `ui-alignment lint`, matching the neighbor comment style
      (Issue #609 + rule source + why Node-only / why `gates`), running
      `--self-test` then `--web web`.
- [x] 3.2 Node compatibility: the step uses no extra setup (same `node-version:
      "26"` as the job); the script imports only `node:` builtins and was run
      locally on v26.15.1.

## 4. Inventory and repair slices

- [x] 4.1 Write the inventory in `design.md` §2: counts by rule, true
      violations with `file:line` evidence (locale vs product vs kit vs oi
      catalog), exemptions table, `open-intelligent` classification, and the
      issue's stale-anchor note (current-main line drift, not a claim about who moved it).
- [x] 4.2 Recommend repair slices (design.md §2.4): generic approval submit
      (#604 sequencing), numbered kickers + books accents, plugin sidebar
      uppercase, OI catalog brand tile, settings tab weight, per-surface middot
      cleanup, pulsing dots (#604/#602), vendored upstream residuals (no Keel
      edit). No product code changed in this PR; no P0/P1 crash bug found.

## 5. OpenSpec

- [x] 5.1 Add `openspec/changes/keel-ui-doctrine-gate/` with `proposal.md`,
      `design.md`, `tasks.md`, and spec deltas
      `specs/ui-craft/spec.md`, `specs/ci/spec.md`.
      Evidence: `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec
      validate keel-ui-doctrine-gate --strict` → `Change
      'keel-ui-doctrine-gate' is valid`.

## 6. Verification (commands + results)

- [x] 6.1 `node scripts/ui-doctrine-lint.mjs --self-test` → PASS (exit 0).
- [x] 6.2 `node scripts/ui-doctrine-lint.mjs --web web` → `✅ 0 新增违例（基线
      587 条，扫描 264 文件；说明豁免 7 条：滚动渐隐/材质/品牌名/DAG 边）` (exit 0);
      `--json` → `scanned: 264, baseline: 587, fresh: 0, resolved: 0,
      exemptions: 7`; `--json | jq` parses complete (piped exit 0).
- [x] 6.2b Probe negative re-run after the rule extension: temp
      `web/src/screens/__doctrine_probe__/probe.tsx` with `textTransform:
      "uppercase"` → exit 1; removed → exit 0 (264 files, baseline 587).
- [x] 6.3 `node scripts/ui-alignment.mjs --self-test` and
      `node scripts/ui-alignment.mjs --web web` → PASS / clean (sanity; records
      below).
- [x] 6.4 `node scripts/web-tests-shards.mjs --check` → exit 0 (no test file
      added; the lint is a plain Node script).
- [x] 6.5 `git diff --check` → clean.
- [x] 6.6 `node scripts/inject-web-version.mjs --check` → exit 0 (no version
      touched).
- [x] 6.7 Site citations not run: no cited Go/TS line was modified (only new
      script + new openspec change + ci.yml step + baseline JSON).
- [x] 6.8 `openspec validate keel-ui-doctrine-gate --strict` → valid.

## 7. Delivery

- [x] 7.1 Commit on `feat/609-ui-doctrine-gate` with the bot identity trailer
      (`🤖jixoai/keel@<alias>⌨️`), push, open PR against `main` with Summary /
      Changes / Inventory summary / Verification / Refs #609 (not "Closes").
- [x] 7.2 Report PR number, head SHA, CI run id, gate results, baseline counts,
      residual decisions (no merge/tag/release in this lane).

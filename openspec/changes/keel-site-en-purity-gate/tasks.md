# Tasks: keel-site-en-purity-gate

> Issue: jixoai/keel#408. Base: `main` @ `2878dc0e`. Branch: `task/keel-site-purity`.
> Source: Site run
> [49710578412](https://github.com/jixoai/keel/actions/runs/49710578412) (push to
> `main`, failure) introduced by `cadd96b3` (PR #398).

## 1. Content fix

- [x] 1.1 `site/docs/harness/approvals-and-questions.md:47`: replace the CJK
      section-title citation with an English description of the same section —
      "the decisions (approvals and questions) operational constraints in
      `docs/RUNBOOK.md`" — so the pointer still locates the RUNBOOK subsection
      while the sentence stays English.
- [x] 1.2 Leave `site/docs/zh/harness/approvals-and-questions.md` untouched:
      it is the Chinese page and its `决策面约束` reference is correct.
- [x] 1.3 Scan the whole English tree, not just the reported line:
      `node site/scripts/check-en-cjk.mjs --source` reports 38 pages, 0 CJK.

## 2. One rule, two inputs

- [x] 2.1 `site/scripts/check-en-cjk.mjs` exports `checkEnglishPages()`
      (rendered `dist/`, same output and skip list as before: `zh/`,
      `reports/`, `404.html`) and `checkEnglishSources()` (`--source`, English
      markdown under `site/docs/`, skipping `zh/` and `public/`; front matter
      counts; HTML comments blanked with newlines preserved so line numbers
      stay addressable).
- [x] 2.2 CLI keeps one entry point: no argument = rendered, `--source` =
      sources, a positional path = another root. Exit 1 on any hit, 0 clean,
      error text names `pnpm build` when `dist/` is missing.
- [x] 2.3 `site/scripts/build.mjs`: step 1 runs the source scan (cheap, fails
      before vitepress), step 6 keeps the rendered scan (authoritative).
- [x] 2.4 `site/scripts/check-en-cjk.test.mjs`: 10 cases — clean tree passes
      with counts, one prose character fails and is named, CJK inside a code
      block fails, `zh/`+`reports/`+`404` are not English pages, missing
      `dist/` fails with the build command, sources skip `zh/`+`public/`,
      a source hit reports `page:line` plus the line text, a Chinese front
      matter title fails, a Chinese HTML comment passes, and the CLI exits 1
      on a planted line and 0 on the clean fixture.

## 3. PR CI gate

- [x] 3.1 `.github/workflows/ci.yml` `citations` job: add
      `node --test site/scripts/` and
      `node site/scripts/check-en-cjk.mjs --source` beside the existing
      `node site/scripts/check-citations.mjs`; keep the job Node-only (no
      `pnpm install`, no vitepress).
- [x] 3.2 The job comment states why the gate is here (a leak must fail the PR,
      not the main-branch deploy) and that the rendered form stays in
      `build.mjs` as the authoritative one.

## 4. Docs and anchors

- [x] 4.1 `site/CONTRIBUTING.md`: "English-page purity" section — both inputs,
      the PR wiring, and the usual leak (quoting a Chinese section title).
- [x] 4.2 `site/package.json`: `purity`, `purity:source` scripts; `test`
      widened to `node --test scripts/`.
- [x] 4.3 `docs/WEBUI.md` CI paragraph names the added gates in the
      `citations` job.
- [x] 4.4 Re-anchor the `build.mjs` line references in
      `site/docs/harness/release.md` and `site/docs/zh/harness/release.md`
      (`'1,10p'`/`'9,10p'` → `'1,16p'`/`'15,16p'`) because the header comment
      now lists six steps; both languages in the same change.

## 5. Gates

- [x] 5.1 `pnpm --dir site build` (EN source purity, vitepress, parity, link
      gate, citation gate, EN page purity): green.
- [x] 5.2 `node site/scripts/check-citations.mjs`: 1506 citations OK (no lock
      change).
- [x] 5.3 `pnpm --dir site test` / `node --test site/scripts/`: 20 tests pass
      (10 citation + 10 purity).
- [x] 5.4 `openspec validate keel-site-en-purity-gate --strict`.
- [x] 5.5 `ruby -ryaml -e 'YAML.load_file(ARGV[0])' .github/workflows/ci.yml`;
      `node scripts/race-shards.mjs --check`;
      `node scripts/web-tests-shards.mjs --check` (no Go package or web test
      file changed, so no manifest regeneration).
- [x] 5.6 Negative control before the fix: with the page reverted,
      `node site/scripts/check-en-cjk.mjs --source` exits 1 and prints
      `harness/approvals-and-questions.md:47: CJK characters 决 策 面`; with the
      fix it exits 0.

## 6. Review

- [ ] 6.1 Independent A/B/C review is required before merge and is not claimed
      by this change.

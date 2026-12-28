# Tasks: keel-i18n-lint

> Issue jixoai/keel#671. Branch `feat/i18n-lint`, base `origin/main` @ `e31f57613`.

## 1. Change and design

- [x] 1.1 Read the globals/project rules, `github-collab` skill, `web/src/ui/locale.ts`,
      `web/locales/{en,zh-CN}.json`, `web/src/screens/settings.tsx`, existing
      i18n tests (`board.i18n.test.tsx`, `i18n-english.tui.test.tsx`,
      `settings-team.test.tsx`), `web/package.json`, `.github/workflows/ci.yml`
      (`gates`/`web-tests`), and issue #671.
- [x] 1.2 Decide the capability: modify `localization` (add the static gate
      requirements) and `ci` (add the `gates` step). `app-shell` is the shell
      surface, not localization policy; `localization` is the existing spec
      whose purpose is exactly catalog/key discipline.
- [x] 1.3 Probe the real tree to design the rules (CJK literals, text props,
      t() keys, catalog formatting) and record the baseline in `design.md` §2.

## 2. Gate implementation

- [x] 2.1 `scripts/i18n-lint.mjs` (Node-only, zero deps, ESM): catalog parity
      (missing-in-en/zh, duplicate, empty, placeholder, identical warning),
      literal `t()`/`tCount()` keys, `*Key` key fields, hardcoded-zh (all CJK
      literals + JSX text), hardcoded-en (text positions, natural-language
      predicate, structural exclusions), inline markers with reasons,
      allowlist JSON, baseline ratchet, `--max-violations` tighten-only,
      `--self-test`, `--web`, `--json`, `--update-baseline`, `--help`;
      exit codes 0/1/2.
- [x] 2.2 `scripts/i18n-allowlist.json`: Open Intelligent catalogue demo route
      (`web/src/open-intelligent/catalog/**`) with two explicit rules
      (`hardcoded-zh` 69 + `hardcoded-en` 452; no wildcard rule — `*` is rejected
      as `allowlist-entry-invalid`) + 7 brand/product-name matches with reasons.
- [x] 2.3 `scripts/i18n-baseline.json`: generated from the current tree
      (`--update-baseline`): 2911 entries (2895 `hardcoded-zh`, 16
      `hardcoded-en`), `maxViolations: 2911`, 262 scanned files.
- [x] 2.4 `scripts/i18n-lint.test.mjs`: 35 non-vacuous CLI tests on temp
      fixture trees — every rule fails its bad fixture and passes its clean
      twin; catalog key removal fails both directions; ratchet new-finding
      negative; `--max-violations` cannot be raised (exit 2); hand-edited
      `maxViolations` mismatch exits 2; parity findings never baselined;
      inline ignore without reason fails; allowlist without reason fails;
      product-surface exclusions; JSON determinism; PR #674 review regressions:
      inline marker in a later-sorted file does not duplicate earlier findings
      (total = unmarked − 1, no `-2`), inline/allowlist cannot mask parity or
      unknown-key findings, wildcard rule rejected as `allowlist-entry-invalid`,
      contractions/parenthesized copy (`Don't click here`, `Sign in (SSO)`) fail,
      `--web <dir> --update-baseline` writes `<dir>/../scripts/i18n-baseline.json`
      and leaves this repo's baseline untouched.

## 3. CI wiring

- [x] 3.1 `.github/workflows/ci.yml` `gates` job: new `i18n lint` step running
      `node scripts/i18n-lint.mjs --self-test`, `node scripts/i18n-lint.test.mjs`,
      `node scripts/i18n-lint.mjs --web web` (Node-only, no NSH/browser).

## 4. Documentation

- [x] 4.1 Append "多语言门禁（i18n lint · issue #671）" to `web/README.md`
      (after cited line 298 so site citations stay valid): adding keys, `t()`,
      exemptions (inline marker + allowlist), baseline ratchet, scan surface.

## 5. Verification (transcripts in the final report)

- [x] 5.1 `node scripts/i18n-lint.mjs --self-test` → PASS.
- [x] 5.2 `node scripts/i18n-lint.test.mjs` → 35 passed, 0 failed.
- [x] 5.3 `node scripts/i18n-lint.mjs --web web` → exit 0, 2911 baseline, 0
      fresh, 528 allowlist (521 catalogue split into 69 zh + 452 en, 7 brand),
      47 dynamic skipped, 15 warnings.
- [x] 5.3a PR #674 review fixes (same branch, new commit): P1 marker-path
      duplicate findings removed; P2 exemptions scoped to `hardcoded-zh`/
      `hardcoded-en` (catalogue allowlist split into two explicit rules; `*`
      rejected), `naturalEnglish` handles contractions/parenthesized copy; P3
      `--web`-relative default baseline/allowlist; docs numbers recomputed
      (`settings.tsx` 516 = 511 zh + 5 en, `books/run.tsx` 179, `bots.ts` 170,
      `settings-checkpoints.tsx` 107, `settings-skills.tsx` 103,
      `surfaces/speech/index.tsx` 92, `settings-storage.tsx` 79; pre-allowlist
      3439 = 2964 zh + 475 en; structural 5 = console logs only; 47 dynamic
      includes `tCount` at `ui/locale.ts:106`). Baseline byte-identical on
      `--update-baseline` rerun (`sha256 f9ddccdb…`).
- [x] 5.4 Adversarial probes on the real tree: `web/src/screens/__i18n_probe__.tsx`
      with `<Text>这是一个硬编码的中文字符串</Text>` and
      `<Button label="Hardcoded English sentence." />` → exit 1 with both
      `[hardcoded-zh]` and `[hardcoded-en]` findings (fresh 2); deleting
      `common.cancel` from `en.json` → exit 1 `catalog-missing-in-en`; both
      probes removed/restored, gate green again.
- [x] 5.5 `node site/scripts/check-citations.mjs` → `CITATIONS OK (1508)`;
      `node site/scripts/parity.mjs` → `PARITY OK`.
- [x] 5.6 `git diff --check` clean.

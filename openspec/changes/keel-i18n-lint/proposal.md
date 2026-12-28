# Proposal: keel-i18n-lint

> Issue: jixoai/keel#671 (Owner request 2026-12-28: 多语言支持要搞一个 lint，因为还是有很多
> 地方存在 en-only 或 zh-only). Branch `feat/i18n-lint`, base `origin/main` @ `e31f57613`.

## Why

The web client's copy lives in two flat catalogs — `web/locales/en.json` and
`web/locales/zh-CN.json` — and renders through `t(key)` from `nsh/i18n`
(`web/src/ui/locale.ts` manages the preference). Nothing in the repo gated:
catalog key parity, `t()` keys missing from the catalogs, or strings hardcoded
in one language. The existing i18n tests (`board.i18n.test.tsx`,
`i18n-english.tui.test.tsx`, `settings-team.test.tsx`) are per-surface and ad
hoc, so a new screen or helper can ship en-only or zh-only copy and stay green.

A baseline scan of the current tree confirms the Owner's observation: 2911
hardcoded literals remain in product source — 2895 Chinese and 16 English —
across 105 files (262 scanned), concentrated in `screens/settings.tsx` (516:
511 zh + 5 en), `books/run.tsx` (179), `data/bots.ts` (170),
`surfaces/image/index.tsx` (123), `data/permission-catalog.ts` (111),
`data/store.ts` (110), `screens/settings-checkpoints.tsx` (107),
`screens/settings-skills.tsx` (103), `surfaces/speech/index.tsx` (92) and
`screens/settings-storage.tsx` (79). Pre-allowlist the raw scanner sees 3439
hits (2964 zh + 475 en); 521 catalogue demo-route matches + 7 brand names are
allowlisted with reasons.

## What Changes

- Add `scripts/i18n-lint.mjs` (Node-only, zero dependencies, ESM) with four
  check families: catalog parity, literal `t()`/`tCount()` key existence,
  hardcoded Chinese, and hardcoded English in text positions. Supports
  `--self-test`, `--web <dir>`, `--baseline <file>`, `--allowlist <file>`,
  `--update-baseline`, `--max-violations <N>`, `--json`, `--help`; exit codes
  0/1/2 match the existing gates (`ui-alignment.mjs`, `ui-doctrine-lint.mjs`).
- Add `scripts/i18n-baseline.json`: the current 2911 hardcoded-zh/hardcoded-en
  findings keyed by `rule|file|sha1(normalized literal)[0..12]` (no line
  numbers; same-literal ordinals in source order), `maxViolations` = 2911.
  Existing entries pass; a NEW fingerprint fails; `--update-baseline` prints
  `+/-` and sets `maxViolations = entries.length`. `--max-violations N` may
  only tighten below the checked-in bound — raising it or hand-editing
  `maxViolations` out of sync exits 2. Catalog parity and unknown-key findings
  are never baselined.
- Add `scripts/i18n-allowlist.json`: per-entry `{file, rule, match, reason}`.
  Current entries: the built-in Open Intelligent component catalogue demo
  route (`web/src/open-intelligent/catalog/**`) with two explicit rules —
  `hardcoded-zh` (69) and `hardcoded-en` (452) — as documented upstream demo
  copy, and product/brand names identical in both languages (Slack, Linear,
  Chat SDK, Keel, Open Intelligent, Stat; 7 matches). Only `hardcoded-zh` /
  `hardcoded-en` findings (and the non-failing `catalog-identical` warning) are
  exemptable: catalog parity, unknown keys and marker errors are never masked
  by inline markers or the allowlist.
- Add `scripts/i18n-lint.test.mjs`: 34 CLI-level cases (spawn the real script on
  temp fixture trees) proving every rule fails its bad fixture and passes its
  clean twin, plus P1/P2/P3 regressions (marker-after-findings no duplication,
  parity/unknown-key not exemptable, contractions/parenthesized English,
  `--web`-derived baseline path).
- Wire `.github/workflows/ci.yml` `gates` job `i18n lint` step: `--self-test`,
  `i18n-lint.test.mjs`, then `--web web`. Node-only, no NSH or browser.
- Append the "多语言门禁" section to `web/README.md` (after the cited line 298,
  so site citations are untouched; `check-citations` still 1508 and `parity`
  OK).

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `localization`: add the static i18n gate requirements (catalog parity, `t()`
  key existence, hardcoded zh/en detection, exemptions, baseline ratchet).
- `ci`: add the `gates` job `i18n lint` step requirement.

## Non-goals

- Do not mass-translate or rewrite the 2911 baselined literals in this change:
  the goal is the lint + a shrinking ratchet; fixes are follow-up slices.
- Do not gate `web/kit/**` (standalone gallery app), tests/harnesses/fixtures
  or vendored `web/src/open-intelligent/ui/**`.
- No new npm dependencies, no product-code behaviour change, no release notes.

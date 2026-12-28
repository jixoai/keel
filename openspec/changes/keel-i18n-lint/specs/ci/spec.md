# ci delta: keel-i18n-lint

## ADDED Requirements

### Requirement: gates runs the i18n lint

The `gates` job MUST run the localization gate in the same Node-only tier as
`ui-doctrine lint` and `ui-alignment lint`:

```
node scripts/i18n-lint.mjs --self-test
node scripts/i18n-lint.test.mjs
node scripts/i18n-lint.mjs --web web
```

The step MUST NOT install NSH or the browser and MUST NOT add extra setup. A
non-zero exit from any of the three commands MUST fail the job (fail-closed:
no `continue-on-error`, no filtering).

#### Scenario: a hardcoded string fails the PR
- **WHEN** a pull request adds a hardcoded Chinese or English string in product
  source that is not in `scripts/i18n-baseline.json`
- **THEN** the `i18n lint` step exits 1 and the `gates` job is red

#### Scenario: a catalog key removed from one locale fails the PR
- **WHEN** a pull request deletes a key from `web/locales/en.json` or
  `web/locales/zh-CN.json`
- **THEN** the `i18n lint` step reports `catalog-missing-in-en` or
  `catalog-missing-in-zh` and exits 1

#### Scenario: baseline-only tree stays green
- **WHEN** the product tree contains only the checked-in 2911 baseline hits and
  the reasoned allowlist/inline exemptions (528 allowlist matches: 521 catalogue
  + 7 brand; 5 structural console-log exemptions; 47 dynamic `t()` skipped)
- **THEN** all three commands exit 0 and the step prints keys, scanned files,
  violations, warnings and exemption counts

#### Scenario: the self-test proves the gate is not vacuous
- **WHEN** the `i18n lint` step runs
- **THEN** `--self-test` proves every rule hits its bad fixture and the clean
  fixture is silent, and `i18n-lint.test.mjs` proves each rule fails its planted
  fixture and passes its clean twin through the real CLI

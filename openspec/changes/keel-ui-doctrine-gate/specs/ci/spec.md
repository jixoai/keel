# ci delta: keel-ui-doctrine-gate

## ADDED Requirements

### Requirement: gates runs the UI doctrine lint

The `gates` job MUST run the design-doctrine gate (`scripts/ui-doctrine-lint.mjs`)
after its self-test, in the same Node-only tier as `ui-alignment lint` and
`kit hygiene lint`: `node scripts/ui-doctrine-lint.mjs --self-test` then
`node scripts/ui-doctrine-lint.mjs --web web`. The step MUST NOT install NSH or
the browser and MUST use the job's existing Node version (no extra setup).
Existing baseline entries MUST pass; any new finding MUST fail the job.

#### Scenario: a fresh violation fails the PR
- **WHEN** a pull request adds an un-baselined design-doctrine violation in
  `web/src/**` or `web/kit/**`
- **THEN** the `ui-doctrine lint` step exits 1 and the `gates` job is red

#### Scenario: baseline-only tree stays green
- **WHEN** the product tree contains only the 588 recorded baseline hits and 7
  documented exemptions
- **THEN** both commands exit 0 and the step prints the baseline count

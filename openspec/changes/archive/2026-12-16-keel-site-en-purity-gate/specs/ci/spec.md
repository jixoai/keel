# Spec delta: ci（keel-site-en-purity-gate）

## ADDED Requirements

### Requirement: Site gates run on every pull request

The `citations` job MUST run on every pull request and every push to `main`,
Node-only (no `pnpm install`, no vitepress build), and MUST run the site gate
unit tests, the `path:line` citation lock and the English-source purity scan.
A CJK character or a moved cited line in a site page MUST fail the pull
request, not the path-filtered main-branch deploy.

#### Scenario: a leak fails the pull request

- **WHEN** a pull request adds a Chinese character to an English page under
  `site/docs/` (for example quoting `docs/RUNBOOK.md` § 决策面)
- **THEN** the `citations` job fails at its EN purity step, naming
  `docs/<page>.md:<line>` and the offending characters, while the site workflow
  has not run yet

#### Scenario: a moved cited line fails the pull request

- **WHEN** a pull request moves or edits a source line that a site page cites
- **THEN** the `citations` job fails at its citation lock step and the anchor
  must be repointed in the same change

#### Scenario: no install cost added

- **WHEN** the `citations` job is inspected
- **THEN** it has no `pnpm install` and no vitepress step, so the added gates
  cost Node startup only

### Requirement: Site gate truth has one home

The rendered form of the English purity gate MUST stay in
`site/scripts/build.mjs`, which is the authoritative build contract. The
`citations` job MUST NOT restate thresholds, skip lists or character classes;
those live in `site/scripts/check-en-cjk.mjs` and its unit tests.

#### Scenario: a broken gate cannot pass as a clean tree

- **WHEN** the purity or citation gate's own logic is broken (a fixture that
  should fail exits 0)
- **THEN** the job's unit-test step fails before either gate is trusted

#### Scenario: the deploy keeps the rendered check

- **WHEN** `pnpm --dir site build` runs
- **THEN** the rendered English pages are checked after vitepress, so the
  authoritative form sees what readers see, not only the markdown sources

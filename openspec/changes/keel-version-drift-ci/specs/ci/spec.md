# Spec delta: ci（keel-version-drift-ci）

## ADDED Requirements

### Requirement: PR version gate reuses the packaging check

Every pull request MUST run the same version check used when packaging the web
client (`scripts/inject-web-version.mjs`), not a second parser. The step MUST
run without an NSH install, a web build or a new CI job. It MUST run
unconditionally: a merge of two individually clean pull requests can still
drift, and a path-filtered gate would skip exactly that case.

#### Scenario: same contract as packaging

- **WHEN** the release web-client job packages the site
- **THEN** its version check calls the same read/compare function as the PR gate
  and reports the same drift message

#### Scenario: unconditional on pull requests

- **WHEN** a pull request changes only files unrelated to the version pair
- **THEN** the gate still runs, so a merge-induced drift cannot pass unnoticed

#### Scenario: no NSH required

- **WHEN** the gate runs on a pull request
- **THEN** it needs no NSH install, no packaged site and no build

### Requirement: Drift and invalid manifest values fail the PR

The gate MUST require `cmd/keel/main.go`'s `var version` and `web/nsh.json`'s
`version` to be equal, and the manifest's `build` to be a positive integer. A
mismatch MUST exit non-zero and name both files and both values, for example
`version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`. A missing version,
an absent or unparsable manifest, or a non-positive / non-integer `build` MUST
also fail, naming the offending file and value.

#### Scenario: agreeing versions

- **WHEN** a pull request has the same `version` in `cmd/keel/main.go` and
  `web/nsh.json`, and a positive integer `build`
- **THEN** the gate passes and reports both values

#### Scenario: version drift

- **WHEN** `cmd/keel/main.go` says `0.14.0` and `web/nsh.json` says `0.13.0`
- **THEN** the gate fails with `version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`

#### Scenario: missing or invalid version

- **WHEN** `cmd/keel/main.go` has no `var version` constant, or `web/nsh.json` has
  no `version` or is not valid JSON
- **THEN** the gate fails naming that file, instead of passing on an absent value

#### Scenario: invalid build number

- **WHEN** `web/nsh.json`'s `build` is missing, zero, negative, fractional or a string
- **THEN** the gate fails with `web/nsh.json build must be a positive integer (found …)`

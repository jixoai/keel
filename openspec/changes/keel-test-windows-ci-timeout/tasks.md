# Tasks: keel-test-windows-ci-timeout

> Issue `jixoai/keel#292`. Base: `origin/main` @ `718dc3771`.

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-test-windows-ci-timeout/` (proposal,
      tasks, `ci` delta).
- [x] 1.2 `pnpm exec openspec validate keel-test-windows-ci-timeout --strict`
      passes.

## 2. Workflow

- [x] 2.1 `.github/workflows/ci.yml`: `test-windows` `timeout-minutes: 30` → 45
      with the measured 2027-01-01 evidence in the comment; no other job/suite
      change.
- [x] 2.2 YAML parses (`ruby -ryaml`) and the job's timeout reads 45; no
      citation lock entry names this `ci.yml` line.

## 3. Gates

- [x] 3.1 `git diff --check` clean; `openspec validate --strict` valid;
      workflow static tests that read `ci.yml` still pass (`node
      --test scripts/web-tests-shards.test.mjs`).

_Evidence: `ruby -ryaml -e 'YAML.load_file(".github/workflows/ci.yml")["jobs"]["test-windows"]["timeout-minutes"]'` → 45; `openspec validate keel-test-windows-ci-timeout --strict` → valid; `node --test scripts/web-tests-shards.test.mjs` → pass 1 fail 0; `git diff --check` empty._

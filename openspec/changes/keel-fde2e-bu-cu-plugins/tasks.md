# Tasks: keel-fde2e-bu-cu-plugins

Evidence: `evidence/verification.txt`, `evidence/protocol.md`.

## 0. Baseline

- [x] Confirm no existing BU/CU plugin or bridge in Keel (`plugins/`, `internal/`) and record the Omni reference paths.
- [x] Read the Omni BU/CU contracts (`fde2e-omni-v1/docs/executor-contract.md`, `docs/cu-executor-contract.md`) and the Hermes `fde2e_omni` bridge (HTTP surface, headers, command families).

## 1. Permission surface

- [x] Add `browser.use` / `computer.use` to the access key registry (high risk, tenant/all scope).
- [x] Add `browser.use` / `computer.use` to the `bot-operator` preset.
- [x] Declare `keel_browser-use_browser` and `keel_computer-use_computer` actions in `internal/toolsurface` and map every action to the specific key.
- [x] Make `toolauth` require `plugin.invoke` plus the specific key for the two official plugin tools.
- [x] Add tests for the catalog, key mapping and two-key authorization.

## 2. keel.browser-use

- [x] `plugin.yaml` (sidecar/provider, `provides.tools: [browser]`, net/secrets/env declarations, official extensibility gate).
- [x] `extensibility.json` + `EXTENSIBILITY.md`.
- [x] `bridge-core.mjs` + `sidecar.mjs` with `bind|status|targets|run|stop|resume`.
- [x] Browser command allowlist, CU-domain rejection, fail-closed configuration, host allowlist, output elision.
- [x] `README.md` with configuration, security, error taxonomy and runbook.

## 3. keel.computer-use

- [x] `plugin.yaml` (sidecar/provider, `provides.tools: [computer]`, net/secrets/env declarations, official extensibility gate).
- [x] `extensibility.json` + `EXTENSIBILITY.md`.
- [x] `bridge-core.mjs` (byte-identical to the BU copy) + `sidecar.mjs` with `bind|status|targets|run|stop`.
- [x] CU 19-command allowlist, browser-domain rejection, `intent_run` refusal, local stopctl wrapper, fail-closed configuration.
- [x] `README.md` with configuration, stopctl wrapper contract, security, error taxonomy and runbook.

## 4. Documentation and catalog

- [x] Add `docs/FDE2E-BU-CU-PLUGINS.md` (protocol, config, credentials, operator runbook, residual risks) and link it from `docs/RUNBOOK.md`.
- [x] Update `plugins/keel.plugin-market/catalog.json` and `plugins/COVERAGE.md` through `scripts/plugin-catalog.mjs --write`; `--check` green.

## 5. Tests and verification

- [x] Go unit tests: manifest gate, published names, permission mapping, toolauth two-key requirement, catalog consistency, sidecar-core drift.
- [x] Go integration test: install/enable/call/disable the real browser package against a fake Omni server (skip when `node` is unavailable).
- [x] Node tests for both sidecars with a fake Omni server and a fake stopctl wrapper.
- [x] `gofmt -l` clean; `go vet`; `go test` on affected packages; `node --test`; `node scripts/plugin-catalog.mjs --check`; `openspec validate keel-fde2e-bu-cu-plugins --strict`; `openspec validate --specs --strict`.
- [x] Write `evidence/verification.txt` with exact commands, exit codes and outputs.

## 6. Review and handoff

- [x] Independent P0/P1 review of the diff; fix or document every finding.
- [ ] Report branch/commit/change id, residual risks and follow-ups. Archive only after merge (not in this branch).

## 7. Independent review round 2 (c80772f8 FAIL)

- [x] P1-1 CUA non-`E_` error codes preserved; `ACTION_OUTCOME_UNKNOWN` non-retryable; tests.
- [x] P1-2 host sidecar request timeout 320s; production wiring; delayed-batch/default tests.
- [x] P1-3 web permission catalogue entries + domain order + Go parity test.
- [x] P1-4 token-bearing bridge loopback-only; docs/spec/tests; HTTPS/service-auth future note.
- [x] P1-5 `targetTabId` non-negative integer only; schema/docs/negative tests.
- [x] P2 redirects refused; mutation `E_OFFLINE` non-retryable; unconfirmed stop error; targets array fallback; `taskId` schema; session key secret; Node preflight/CI/Docker/README; COVERAGE 105; doc drift; regression tests.

## 8. Re-review round 3

- [x] Stop receipt parsed before exit code: exit 1 with valid `STOPPED_UNCONFIRMED` is `E_STOP_UNCONFIRMED` with residual details; non-zero without receipt is `E_STOP_FAILED`; fake exits 1 and tests assert the structured state.
- [x] CI installs Node 20 before `go test -race` (real sidecar harness prerequisite).
- [x] `KEEL_FDE2E_TIMEOUT_MS` and command budgets clamped to 305000ms under the host 320s deadline; docs and tests.
- [x] IPv4-loopback-only stated and tested (`::1`/`[::1]` refused); design.md "read once" corrected.

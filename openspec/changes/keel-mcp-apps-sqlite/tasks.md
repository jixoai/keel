# Tasks: keel-mcp-apps-sqlite (#712)

- [x] Read issue #712, #696/#711 comments, archived `feat-mcp-apps-events`
  change (tasks/design/p6 crash evidence), and the relevant specs
  (`mcp-apps`, `storage-sqlite`, `sqlite-tenant-guard`, `agent-execution`).
- [x] Decide the crash lane: keep and SQLite-ize it (recommended option) rather
  than deleting the dead code, because the G1/G2/G3 assertions are still the
  only real crash matrix for MCP apps and SQLite is the only kernel backend.
- [x] Control schema v5: add `mcp_app_audit` (`internal/store/sqliteadapter/schema_control_v5.go`,
  `schema.go` version 4→5, `requiredTables`). Evidence:
  `go test ./internal/store/sqliteadapter -run TestControlSchemaUpgrades -count=1`.
- [x] SQLite store methods `appendMCPAppAudit`/`listMCPAppAudit` mirroring PG
  semantics (nullable tenant/session, global rows visible per tenant, bounded
  control-stripped detail, keyset cursor, app/action filters) and store dispatch
  (`internal/store/mcp_app_audit.go`, `sqlite_subset.go`). Evidence:
  `go test ./internal/store -run MCPAppAudit -count=1`.
- [x] Restore `cmd/e2e -scenario mcp-apps` on SQLite: layered project config
  (`writeMCPAppsProject`), SQLite audit reader, no PG skip/removed flags; keep
  `runMCPAppsScenario` live. Evidence: real scenario run (see
  `evidence/crash/`).
- [x] Fix crash-scenario recovery on the reworked lane:
  - `toolStartRecorder` dedupes an already-committed `tool.started` by
    `toolStartedId` (Lookup before commit), avoiding key-conflict on replay of
    the same call; test `TestToolStartedRecoveryReplayDedupes`. Evidence:
    `go test ./internal/agent -run TestToolStarted -count=1`.
  - Project config sets `modules.placement=false` so the crash matrix recovers
    on `KEEL_LEASE_MS=1000` (legacy `KEEL_PLACEMENT_LEASE_MS` is rejected and
    layered config exposes no lease TTL); archived PG logs had no placement
    gate either.
- [x] Update `internal/architecture/kernel_sqlite_only_test.go`: remove stale
  `cmd/e2e/main.go` / `cmd/e2e/mcp_apps.go` pgx allowlist entries. Evidence:
  `go test ./internal/architecture -run 'TestProductionKernelUsesOnlySQLite|TestProductionCommandsDoNotImportPgxDirectly|TestMixedDialectBranchFilesAreStillMixed' -count=1`.
- [x] Evaluate `internal/sandboxguardian` residual: same #705 race, small and
  behavior-preserving, fixed in place (pre-register pending before
  `decisions.Open`, rollback on failure, map `ErrDecisionNotFound` to
  `ErrRequestNotFound`); tests `TestGuardianAnswerInTheOpenWindowIsAccepted`,
  `TestGuardianOpenFailureDropsPreregisteredPending`. Evidence:
  `go test ./internal/sandboxguardian -run 'TestGuardianAnswerInTheOpenWindowIsAccepted|TestGuardianOpenFailureDropsPreregisteredPending' -count=1`.
- [x] Rewrite `scripts/mcp-apps-crash.sh` for the SQLite lane (dedicated
  SQLite path guard, three SIGKILL points, 2-run signature comparison,
  evidence dir); `bash -n scripts/mcp-apps-crash.sh`.
- [x] Run `scripts/mcp-apps-crash.sh` twice in a row on the SQLite lane and
  record the output/evidence under `openspec/changes/keel-mcp-apps-sqlite/evidence/crash/`:
  2/2 PASS, kills=3 SIGKILL per run, signatures identical, port free.
- [x] Docs updated: `docs/SQLITE.md` (control v5 + matrix), `docs/MCP-APPS.md`,
  `docs/HOST.md`, site storage EN/ZH; stale citations repointed and lock
  refreshed (`node site/scripts/check-citations.mjs`).
- [x] Final gates: `gofmt -l` changed Go files empty; `go build ./...` (exit 0);
  targeted `go test ./internal/store ./internal/store/sqliteadapter ./internal/architecture ./internal/agent ./internal/sandboxguardian -run ... -count=1`
  all ok; `bash -n scripts/mcp-apps-crash.sh` ok; `git diff --check` exit 0;
  `node site/scripts/check-citations.mjs` 1669 OK;
  `openspec validate keel-mcp-apps-sqlite --type change --strict` valid.
  Evidence: `evidence/gates.md`.
- [x] Local commit and push on `task/keel-712-mcp-apps-sqlite` (explicit paths;
  no `web/nsh.lock`/`web/nsh.json` changes); PR #728 review round 1 fixes
  (P1 test vacuity, audit API/durable equality, lease check before dedupe,
  beforeOpen ErrDecisionNotFound test, cleanup.json, cmd discovery root).

## Evidence index (to fill after the crash run)

- `evidence/crash/SUMMARY.txt` — 2/2 runs, SIGKILL counts, signature compare.
- `evidence/crash/run1/` + `run2/` — scenario JSON, logs, kill points,
  audit rows/matrix, assertions.
- `evidence/gates.md` — final gate commands + outputs.

## Review round 1 (PR #728)
- [x] P1.1 TestToolStartedRecoveryReplayDedupes asserts recovered result IsError=false,
  content "echo hi", and no key-conflict payload; fails with Lookup removed.
- [x] P1.2 compareAuditRows asserts /v1/mcp/apps/audit rows equal durable rows;
  no fallback masking.
- [x] P2.1 toolStartRecorder Lookup path verifies current lease (token/live).
- [x] P2.2 beforeOpen seam + TestGuardianAnswerBeforeDurableRowIsRequestNotFound.
- [x] P2.3 cleanup.json replaces ignored cleanup.log; gates.md updated.
- [x] P3 schema comment, base SHA, tasks checkbox, audit comment, cmd discovery root,
  docs control v5 lines.

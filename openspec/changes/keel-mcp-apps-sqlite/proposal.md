# Proposal: keel-mcp-apps-sqlite

## Why

Issue #712 collects the P3 follow-ups from #696 / PR #711 (merged as
`5a416cc54`):

1. **`mcp-app_audit` had no SQLite schema.** `scripts/mcp-apps-crash.sh` and
   `cmd/e2e -scenario mcp-apps` reported an explicit SKIP because the lane was
   PostgreSQL-only. The product reader in `internal/store/mcp_app_audit.go`
   failed closed on a PG pool, so the real MCP-apps crash matrix (`G1`, `G2a`,
   `G2b`, `G2c`, `G3`) could not run on the SQLite-only kernel.
2. **Dead code.** After the SKIP, `cmd/e2e/mcp_apps.go`'s
   `runMCPAppsScenario` had no call sites and still compiled against removed
   `-dsn/-auth/-tenant/-mcp` flags.
3. **Stale architecture allowlist.** `internal/architecture/kernel_sqlite_only_test.go`
   still listed `cmd/e2e/main.go` and `cmd/e2e/mcp_apps.go` as importing pgx
   because "mcp-apps scenario audits the product shell's PostgreSQL fixture".
4. **Sandbox guardian residual.** #696 asked for a separate evaluation of the
   `internal/sandboxguardian` residual. It is the same answer-before-remember
   race fixed for `internal/hostexecguardian` in #705: `Decide` called
   `decisions.Open` before `remember`, so an answerer could get
   `ErrRequestNotFound` in the open window.

## What changes

- **SQLite `mcp_app_audit` (control schema v5).** New migration
  `internal/store/sqliteadapter/schema_control_v5.go` adds the control-file
  table with nullable `tenant_id`/`session_id`, monotonic `audit_id` cursor and
  `(tenant_id, audit_id)` / `(app_id, audit_id)` indexes. `appendMCPAppAudit`
  and `listMCPAppAudit` in `internal/store/sqlite_mcp_app_audit.go` mirror the
  PostgreSQL write/read contract (bounded, control-stripped detail, required
  action/result, keyset cursor, app/action filters, tenant predicate plus
  NULL-tenant global rows). `internal/store/mcp_app_audit.go` dispatches to
  SQLite when the store is SQLite; the PG path is unchanged. `controlSpec.version`
  4→5 and `mcp_app_audit` joins `requiredTables` (readiness).
- **Restore the real crash lane on SQLite.** `cmd/e2e/main.go` drops the PG
  skip/flag path, accepts a `sqlite:<path>` DSN for `mcp-apps`, and shares the
  JSON result emitter. `cmd/e2e/mcp_apps.go` launches a real
  `keel serve --project` with a layered project document (SQLite core mount,
  local-only auth, mcp.json), reads the audit trail from the control file with
  `database/sql`, and keeps the three real SIGKILL points. Because
  `KEEL_PLACEMENT_LEASE_MS` is rejected as a legacy topology env and the
  layered document has no placement lease knob, the scenario project sets
  `modules.placement = false` (mirroring the archived PG crash log, which had
  no placement gate) so recovery uses the kernel lease (`KEEL_LEASE_MS=1000`).
- **Tool-start recovery idempotency fix.** G2c exposed a real replay bug:
  `toolStartRecorder` re-committed `tool.started` under `toolStartedId:callID`
  with the successor attempt's `attemptId`/`startedAt`, which the kernel
  rejected as `key-conflict`, aborting the recovered tool call. `toolStartRecorder`
  now looks up the idempotency key first and dedupes when the crashed attempt
  already committed it (test: `TestToolStartedRecoveryReplayDedupes`).
- **`scripts/mcp-apps-crash.sh`** runs the real SQLite scenario twice (dedicated
  `sqlite:<path>` database name containing e2e/test), checks three process-group
  SIGKILL points and identical normalized assertion signatures, and writes
  evidence under `openspec/changes/keel-mcp-apps-sqlite/evidence/crash/`.
- **Architecture allowlist:** removes the two stale pgx entries; the pgx gate
  now covers `cmd/e2e` like every other production file.
- **Sandbox guardian:** pre-registers the pending entry before `decisions.Open`
  using `harnessext.DecisionIDFor`, rolls back via `forgetPending` on open
  failure or id mismatch, and maps `harnessext.ErrDecisionNotFound` to
  `ErrRequestNotFound` in `Answer`. Two deterministic regression tests pin the
  open window and the failed-open rollback. Scope was small and behavior
  preserving, so it is included rather than deferred.
- **Docs:** `docs/SQLITE.md` (control v5, `mcp_app_audit` matrix row),
  `docs/MCP-APPS.md`, `docs/HOST.md`, and site storage EN/ZH notes record the
  SQLite audit path; stale site citations (`schema.go:92` → `94`,
  `cmd/e2e/main.go:104` → `97`, `runner.go:2632` → `2644`) are repointed and
  the citation lock refreshed.

## Non-goals

- No change to the PostgreSQL `mcp_app_audit` schema/RLS or PG test path.
- No change to the MCP app bridge, audit record fields, or redaction rules.
- No change to placement lease defaults or to the legacy env rejection; the
  scenario simply keeps placement disabled as the archived lane effectively did.
- No cleanup of the historical archived change's evidence/scripts; the active
  lane now lives in this change's `evidence/crash/`.
- No unrelated fleet-wide test or doc rewrites.

## References

- Issue #712 (follow-up of #696, PR #711).
- Archived `openspec/changes/archive/2026-11-20-feat-mcp-apps-events`.
- #705 / `openspec/changes/keel-guardian-answer-race` (hostexec analog).
- Specs: `storage-sqlite`, `sqlite-tenant-guard`, `mcp-apps`,
  `agent-execution`.

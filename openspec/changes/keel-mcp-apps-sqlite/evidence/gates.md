# Gates — keel-mcp-apps-sqlite (#712)

Branch: task/keel-712-mcp-apps-sqlite
Base: origin/main @ 6faaac25c (PR #728 review round 1; follow-up commit on task/keel-712-mcp-apps-sqlite)

## Real crash lane (SQLite)
`KEEL_EVIDENCE_DIR=openspec/changes/keel-mcp-apps-sqlite/evidence/crash bash scripts/mcp-apps-crash.sh`
- exit 0
- run 1: PASS, kills=3 (SIGKILL)
- run 2: PASS, kills=3 (SIGKILL)
- run1 and run2 assertions are identical
- MCP APPS ACCEPTANCE PASS (2/2 runs)
- run1/run2 cleanup.json: portFree=true, processAlive=false, workDirRemoved=true
- script cleanup.json: {"port": 13686, "portFree": true}

## Targeted Go tests
- go test ./internal/store -run MCPAppAudit -count=1  -> ok (0.492s)
- go test ./internal/store/sqliteadapter -run TestControlSchema -count=1  -> ok (0.395s)
- go test ./internal/architecture -count=1  -> ok (cmd/ roots now scanned by TestSQLiteSQLUsesQuestionPlaceholders; 5 PG-only cmd queries carry sqlplaceholder:allow)
- go test ./internal/agent -run TestToolStarted -count=1  -> ok (mutation probe: fails with Lookup block removed, see below)
- go test ./internal/sandboxguardian -run TestGuardian -count=1  -> ok (includes TestGuardianAnswerBeforeDurableRowIsRequestNotFound)
- go test ./cmd/e2e -count=1  -> no test files (compiled via go build ./cmd/e2e ./cmd/keel)

## Static gates
- gofmt -l <changed/new Go files>  -> empty
- go build ./...  -> exit 0
- bash -n scripts/mcp-apps-crash.sh  -> ok
- git diff --check  -> exit 0
- node site/scripts/check-citations.mjs  -> CITATIONS OK (1669)
- openspec validate keel-mcp-apps-sqlite --type change --strict  -> valid

## Process cleanup
- pgrep -fl (keel serve|fake-mcp-server|keel-mcp-apps-crash) after runs -> no matches
- crash script cleanup.json (committed, non-ignored) records port 13686 free after the run;
  each run cleanup.json records portFree=true/processAlive=false/workDirRemoved=true

## Review fix probes
- TestToolStartedRecoveryReplayDedupes fails when the Lookup dedupe block is removed:
  `recovered tool.result isError=true: "aborted before execution: kernel: commit tool.started ... key-conflict ..."`
- cmd/e2e audit reader: `compareAuditRows` asserts API rows == durable rows by audit_id and fields; fallback masking removed.
- toolStartRecorder Lookup fast path verifies current lease (LeaseState token/live) before dedupe; stale-token test ErrStaleEpoch/ErrLeaseLost/ErrLeaseExpired.
- scripts/mcp-apps-crash.sh writes cleanup.json (not ignored *.log).

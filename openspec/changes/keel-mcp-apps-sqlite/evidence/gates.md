# Gates — keel-mcp-apps-sqlite (#712)

Branch: task/keel-712-mcp-apps-sqlite
Base: origin/main @ 5a416cc54 (rebase onto origin/main before push)

## Real crash lane (SQLite)
`KEEL_EVIDENCE_DIR=openspec/changes/keel-mcp-apps-sqlite/evidence/crash bash scripts/mcp-apps-crash.sh`
- exit 0
- run 1: PASS, kills=3 (SIGKILL)
- run 2: PASS, kills=3 (SIGKILL)
- run1 and run2 assertions are identical
- MCP APPS ACCEPTANCE PASS (2/2 runs)
- cleanup.log: port 13686 free

## Targeted Go tests
- go test ./internal/store -run MCPAppAudit -count=1  -> ok (0.492s)
- go test ./internal/store/sqliteadapter -run TestControlSchema -count=1  -> ok (0.395s)
- go test ./internal/architecture -run TestProductionKernelUsesOnlySQLite|TestProductionCommandsDoNotImportPgxDirectly|TestSQLiteSQLUsesQuestionPlaceholders|TestMixedDialectBranchFilesAreStillMixed -count=1  -> ok (0.655s)
- go test ./internal/agent -run TestToolStarted -count=1  -> ok (0.742s)
- go test ./internal/sandboxguardian -run TestGuardian -count=1  -> ok (2.498s)
- go test ./cmd/e2e -count=1  -> no test files (compiled via go build ./...)

## Static gates
- gofmt -l <changed/new Go files>  -> empty
- go build ./...  -> exit 0
- bash -n scripts/mcp-apps-crash.sh  -> ok
- git diff --check  -> exit 0
- node site/scripts/check-citations.mjs  -> CITATIONS OK (1669)
- openspec validate keel-mcp-apps-sqlite --type change --strict  -> valid

## Process cleanup
- pgrep -fl (keel serve|fake-mcp-server|keel-mcp-apps-crash) after runs -> no matches
- crash script cleanup.log records port 13686 free after each run

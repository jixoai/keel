# Tasks: keel-guardian-answer-race (#705)

- [x] Read issue #705 and trace the race to `Transport.Decide` calling
      `decisions.Open` before `t.remember` while `Answer`/`AuthorizeAnswer` look
      up `t.pending` (`internal/hostexecguardian/guardian.go`).
- [x] Pre-register the pending entry before `decisions.Open` using
      `harnessext.DecisionIDFor(tenantID, sessionID, requestID)`; verify the
      opened `DecisionID` matches and roll back on open failure or id mismatch.
- [x] Add `forgetPending` that removes only the exact pre-registered entry while
      it is unsettled; keep the post-open `remember` path for an empty request id.
- [x] Map `harnessext.ErrDecisionNotFound` in `Answer` to
      `hostexec.ErrGuardianRequestNotFound` for an answer that beats the durable
      write.
- [x] Add deterministic regression tests in `guardian_test.go`:
      `TestGuardianAnswerInTheOpenWindowIsAccepted` (answer/authorize during the
      pre-fix `Open`→`remember` window; fails on base with
      `hostexec: guardian request not found`) and
      `TestGuardianOpenFailureDropsPreregisteredPending` (no leaked pending entry
      on a conflicting open).
- [x] Run `go test -race ./internal/hostexecguardian -count=1`,
      `go test -race ./internal/hostexecguardian -run TestGuardian -count=20`,
      `go test ./internal/hostexecguardian ./internal/harnessapi ./internal/harnessext -count=1`,
      `go vet ./internal/hostexecguardian/...`, `gofmt -l internal/hostexecguardian`.
- [x] Validate this change with `openspec validate keel-guardian-answer-race --type change --strict`.
- [x] Run `node site/scripts/check-citations.mjs`; commit and push the fix branch,
      open the PR (Refs #705, no merge).

## Review gates

- [ ] Independent review required (project forbids Codex; reviewer subagent).
- [x] P0/P1 clear in this change's own scope.

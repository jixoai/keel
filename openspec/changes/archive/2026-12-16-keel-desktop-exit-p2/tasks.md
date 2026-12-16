# Tasks: keel-desktop-exit-p2

## 1. Join semantics and observability

- [x] 1.1 Honest spec wording: context-aware job goroutines get a bounded join
      inside the teardown deadline; a stuck goroutine is recorded and abandoned.
      Evidence: `openspec/specs/desktop-exit/spec.md` delta,
      `docs/RUNBOOK.md`, `docs/RELEASE.md`.
- [x] 1.2 Record abandonment observably: `Manager.AbandonedJoins()` counter and
      warning log with live job count. Evidence:
      `internal/jobqueue/manager.go` (`joinGoroutines`, `AbandonedJoins`),
      `TestCloseContextJoinsWithinDeadlineWithStuckGoroutine`.

## 2. Output-upload cancel branch

- [x] 2.1 Blocking-uploader tests: sink-level cancel branch and manager-level
      blocked upload join. Evidence:
      `internal/jobqueue/output_blocking_test.go`,
      `internal/jobqueue/blocked_upload_manager_test.go`.
- [x] 2.2 Mutation proof: removing the `<-s.ctx.Done()` branch from
      `outputSink.Close` makes `TestOutputSinkCloseAbandonsBlockedUploadOnCancel`
      time out; removing the closeJoinReserve makes the manager test abandon.
      Evidence: recorded in PR body.

## 3. Closed-manager terminal write

- [x] 3.1 Use the manager flush context capped by closedStartFinishWait for the
      closed-manager FinishBashJob write, never context.Background().
      Evidence: `internal/jobqueue/manager.go`, `closed_start_test.go`.

## 4. Old weak background-bash e2e

- [x] 4.1 Delete `TestDesktopExitWithBackgroundBashJobStillCheckpoints`
      (15s budget/20s grace, no session identity); the stronger
      `TestDesktopExitBoundsBlockedJobCapture` carries the red-green.

## 5. Test precision

- [x] 5.1 Tighten `TestCloseContextJoinsWithinDeadlineWithStuckGoroutine` and
      `TestCloseContextHonorsDeadline` to deadline + 300ms slack.
- [x] 5.2 Tighten `TestSessionCloseContextBoundsCapture` to 100ms deadline +
      300ms slack. Evidence: `internal/bashbridge/session_close_test.go`.

## 6. HTTP handler join after Shutdown timeout

- [x] 6.1 Track in-flight handlers with `handlerGate`; after a timed-out
      Shutdown call Close then bounded-join handlers inside the teardown
      deadline, logging abandoned active count. Evidence:
      `cmd/keel/http_handler_gate.go`, `cmd/keel/serve.go`,
      `cmd/keel/handler_join_e2e_test.go`, unit tests in
      `cmd/keel/http_handler_gate_test.go`.

## 7. Gates

- [x] 7.1 `go test ./internal/jobqueue/... ./internal/bashbridge/... ./cmd/keel/... -count=1`
      and focused `-race -count=3` on changed tests.
- [x] 7.2 `go vet ./...`, `gofmt -l`, `go build ./...`.
- [x] 7.3 `openspec validate keel-desktop-exit-p2 --strict` and
      `node site/scripts/check-citations.mjs`.

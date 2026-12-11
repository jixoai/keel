# Tasks: keel-wal-flake

> Issue #151. Test-only change; acceptance commands are listed per section.

## 1. Root cause and scope

- [x] 1.1 Read issue #151 and the failing run: both failures are
      `measure wal: context deadline exceeded` from the test helper at
      `wal_test.go:791` / `wal_test.go:937`, while the same SHA passed in a
      sibling run and on Linux.
- [x] 1.2 Confirm the helper was one-shot: a single
      `PRAGMA wal_checkpoint(PASSIVE)` with a 2s context, `t.Fatalf` on the
      first error, before either byte invariant was asserted.
- [x] 1.3 Confirm no production bug is involved: the governor measure/restart
      path consumes the whole checkpoint result set and the byte assertions are
      sound; the flake is a test readiness window.

## 2. Deadline-aware probe helper

- [x] 2.1 Keep one PASSIVE attempt bounded by the production
      `walMeasureBudget` (2s), so a timeout still means a real stall.
- [x] 2.2 Retry failed attempts with exponential backoff (25ms doubling to
      250ms) until a bounded readiness deadline; the loop condition, not the
      sleep, decides success.
- [x] 2.3 Readiness budget: 5s on non-Windows, 3× (15s) on Windows. The
      multiplier applies only to waiting time; the asserted WAL limit is
      unchanged.
- [x] 2.4 On deadline overrun, fail with every sample (duration, bytes or
      error) and the total elapsed time.
- [x] 2.5 Accept a sample only if it completed before the readiness deadline.
      A sample that started inside the window but returned after it is recorded
      as an overrun sample and never satisfies the assertion (review P2 on
      PR #220).

## 3. Make the two tests wait deterministically

- [x] 3.1 `TestWALGovernorStaysUnderLimitWithFastPath`: keep the 1.25× limit
      assertion, but wait until a sample is under the bound, driving the
      governor check between samples within the readiness budget.
- [x] 3.2 `TestWALStatProbeIsConservative`: retry until PASSIVE yields a
      measurement, keep `active <= -wal size` and the working `statFn` check,
      and add a post-PASSIVE stat assertion that the file did not shrink.
- [x] 3.3 No `testing.Short()` skip, no allowed-failure list, no deletion.

## 4. Helper tests

- [x] 4.1 `TestWALProbeBudgetOnlyScalesReadiness`: linux/darwin stay at the base
      budget; windows is exactly 3×.
- [x] 4.2 `TestWALProbeRetriesUntilSample`: two transient timeouts then success
      returns the third sample without failing.
- [x] 4.3 `TestWALProbeDeadlineReportsSamples`: an always-failing sampler fails
      with at least two samples, elapsed time and the observed errors.
- [x] 4.4 `TestWALProbeDeadlineBoundsSuccess`: a 60ms success against a 20ms
      deadline is not accepted and is marked overrun; a 10ms success against a
      250ms deadline is accepted.

## 5. Verification

- [x] 5.1 `go test -race -run
      'TestWAL(GovernorStaysUnderLimitWithFastPath|StatProbeIsConservative)'
      -count=3 ./internal/store/sqliteadapter` → `ok ... 5.047s` (macOS
      arm64; output in PR).
- [x] 5.2 `go test -race -run 'TestWAL|TestSyncFailure' -count=1
      ./internal/store/sqliteadapter` → `ok ... 13.871s`.
- [x] 5.3 `go test -race -run 'TestWALProbe' -count=1
      ./internal/store/sqliteadapter` → `ok ... 1.466s`, including the
      late-success overrun case.
- [x] 5.4 `gofmt -l internal/store/sqliteadapter` empty;
      `go vet ./internal/store/sqliteadapter` clean.
- [x] 5.5 `openspec validate keel-wal-flake --strict` passes.
- [x] 5.6 Honest boundary recorded in the PR: no local Windows host was used;
      `test-windows` CI validates the Windows branch and multiplier.

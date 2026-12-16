# Tasks: keel-test-integrity-b

> Issues #92 / #168. Test-only change (`skip_specs: true`); acceptance commands
> are listed per section. Both issues stay open (`Refs`, not `Closes`).

## 1. #92 — boardintegration log sink

- [x] 1.1 Confirm the unprotected read at the audit baseline `b3481f53`:
      `TestSyncLogsCarryNoSecretValue` uses a bare `bytes.Buffer`
      (`sync_runtime_pg_test.go:526`), the sync monitor goroutine logs every
      `SyncMonitorInterval` (20ms in the fixture, `pg_helpers_test.go:156`,
      `sync_manager.go:444-504`), and `surface.Close()` runs only in the
      fixture's `t.Cleanup` (after the read at `:545`).
- [x] 1.2 Add `lockedLogBuffer` (`sync.Mutex` + `bytes.Buffer`) with locked
      `Write`/`String`, the `internal/httpapi/realtime_test.go:28` pattern.
- [x] 1.3 Point the test's `options.Logger` at it and read through `String()`;
      comment why the sink is the synchronization point (no read-after-stop
      ordering needed).
- [x] 1.4 Mutation proof (local, never committed): induce real monitor logging
      (write a non-JSON tenant config so `ParseBoardFlags` fails and
      `reconcile` warns every tick) and sample in a loop.
      Bare buffer → 4 `WARNING: DATA RACE` in 3 runs, `FAIL`.
      Same mutation on `lockedLogBuffer` → 0 races, `ok` 5/5.
- [x] 1.5 Post-fix gate: `-race -count=5` on the touched test passes.

## 2. #168 — trigger catch-up E2E

- [x] 2.1 Confirm the audit facts at `b3481f53`: seed `time.Now()-3500ms`
      (`triggers_e2e_test.go:462`), `time.Sleep(300ms)` (`:532`), duplicate
      assertion on a 1s grid (`:535`), engine `Now` seam at `triggers.go:308`
      with default `:427`, and the test never injecting it.
- [x] 2.2 Inject `Now`: frozen 1s-aligned base one hour ahead of the wall clock,
      passed to both engines, so catch-up windows and the next window are exact
      values and no normal scheduled fire can land inside the test.
- [x] 2.3 Pin the two replayed windows (`base-1500ms`, `base-500ms`) by
      `sched:e2e.tick:<unix>` idempotency key and assert the status cursor is
      exactly `base-500ms` (replaces the loose `After(seed)`).
- [x] 2.4 Replace the fixed sleep with a condition wait: the restarted engine
      must publish `NextFireAt == base+1s`, which `schedule()` writes only after
      `resume()` returns; then assert `Skipped == 0 && Fires == 0` and no
      duplicate requestId among the post-restart requests.
- [x] 2.5 Make the audit's residual visible: `triggerLogSink` (locked slog
      capture), wait for the durable row to reach `base-500ms` **before**
      `Close()` (Close joins goroutines but does not commit a fire's cursor), and
      fail on any captured `msg="trigger cursor persist failed"` line via
      `waitForConditionOrWarning`. Document `saveCursor` warn-only
      (`triggers.go:1509`) and `Close` join-only (`:1264-1278`) with
      `TODO(#168)` for the product decision.
- [x] 2.6 Mutation proof A (late replay): rewind the durable cursor to the seed
      and delay the restart's `LoadTriggerState` by 600ms.
      New test fails deterministically (`restart repeated catch-up work`, 3/3);
      the original test passes the same state 5/5 (the 300ms sample returns
      before the replay).
- [x] 2.7 Mutation proof B (swallowed persist failure): a state store whose
      `SaveTriggerState` always errors.
      New test fails on the captured line (`engine swallowed a cursor persist
      failure: ... msg="trigger cursor persist failed"`), not on a bare timeout.
      The original test never names the warning: with the failing store on the
      restarted engine only it passes 6/6 (the degraded cursor is silent), and
      with it on the first engine it fails with a generic
      `persisted cursor did not advance`, leaving the cause to be re-derived
      from a discarded logger.
- [x] 2.8 Post-fix gates: `-count=10` passes; `-race -count=5 -cpu=1,4,8`
      passes.

## 3. Verification and close-out

- [x] 3.1 `go test ./internal/harnessext/ -run TestTriggerCatchUp -count=10`
      and `-race -count=5 -cpu=1,4,8` (with `KEEL_TEST_DSN` set to the local
      throwaway PostgreSQL).
- [x] 3.2 `go test ./internal/boardintegration/ -run TestSyncLogsCarryNoSecretValue
      -count=5 -race` (DSN state reported in the PR).
- [x] 3.3 `go vet ./internal/harnessext ./internal/boardintegration`,
      `gofmt -l` empty on both packages, `go build ./...`.
- [x] 3.4 `openspec validate keel-test-integrity-b --strict` (skip_specs change);
      `openspec validate --specs` unchanged.
- [x] 3.5 PR with `Refs #92`, `Refs #168`; neither issue closed. No merge.

## Evidence

- `#92` bare-buffer mutation: 4 `WARNING: DATA RACE` across 3 runs (write by the
  monitor goroutine, read by the test), `FAIL github.com/jixoai/keel/internal/boardintegration`.
- `#92` guarded-sink mutation (same induced logging): 0 races, `ok` 5/5.
- `#168` late-replay mutation: new test `FAIL` 3/3 on `restart repeated catch-up
  work`; original test `ok` 5/5.
- `#168` persist-failure mutation: new test `FAIL` naming
  `engine swallowed a cursor persist failure`; the original test either passes
  the restarted-engine variant or reports only a generic cursor message.
- Local DSN: `KEEL_TEST_DSN` was unset on this host, so a throwaway
  `postgres:18-alpine` container (`127.0.0.1:54329`) was used for these runs and
  removed afterwards; the committed change does not require a local PG.

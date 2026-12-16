# Tasks: keel-desktop-exit-closers2

## 1. layerfs store closed gate

- [x] 1.1 `Store.Close` synchronizes with the object commit point (`casMu`) and
      the refs journal (`refs.mu`); `PutStatus`/`PutFile` re-check the closed
      gate at the commit point, `Collect` checks it under `casMu`, and every
      ref mutation checks the journal's closed state under `refs.mu`.
      Evidence: `internal/layerfs/store.go`, `internal/layerfs/refs.go`.
- [x] 1.2 `refs.compact` refuses to run after close and never reopens the
      journal; `Collect` cannot run after `Close` returns.
- [x] 1.3 Tests: in-flight Put vs Close (no visible object, typed
      `ErrUnavailable`), close-vs-Collect/RetainBatch concurrency with
      `-race`, and a direct `compact`-after-close assertion that the journal
      stays nil. Evidence: `internal/layerfs/store_close_test.go`.

## 2. DecisionBroker timer drain

- [x] 2.1 Timer callbacks derive from a broker-owned context cancelled by
      close, re-check the closed gate after the store read, and skip the
      expiry write when close began. Evidence:
      `internal/harnessext/decisions.go`.
- [x] 2.2 `CloseContext(ctx)` stops timers, cancels callback contexts and
      bounded-joins running callbacks inside the caller deadline (documented
      default for `Close`); a callback still running at the budget increments
      `AbandonedCallbacks` and logs a warning with the active count.
      Evidence: `internal/harnessext/decisions.go`.
- [x] 2.3 Tests: close-while-timer-fires over SQLite (blocked store read;
      close returns within the budget; no store write after close) and the
      blocked callback is recorded. Evidence:
      `internal/harnessext/decisions_close_sqlite_test.go`.

## 3. HookBus bounded close

- [x] 3.1 `Close` keeps cancel-first ordering, then bounded-joins the dispatch
      workers using the caller deadline (or a documented default
      `CloseWait`); a handler still running at the budget increments
      `AbandonedWorkers` and logs a warning instead of blocking the closer.
      Evidence: `internal/harnessext/hooks.go`.
- [x] 3.2 Tests: a handler that blocks past the budget; close returns near the
      budget, records the abandonment, and does not wait unbounded. Evidence:
      `internal/harnessext/hooks_close_test.go`.

## 4. Runtime.Close plugin stop

- [x] 4.1 The plugin `Stop` callback runs with the remaining caller budget
      (default 2s) and is abandoned/recorded when it exceeds that bound, not
      waited on with `context.WithoutCancel`. Evidence:
      `internal/harnessext/plugin.go`.
- [x] 4.2 Test: a plugin whose `Stop` ignores cancellation; `Runtime.Close`
      returns near the budget and `AbandonedStops` increments. Evidence:
      `internal/harnessext/plugin_close_test.go`.

## 5. Wiring and spec

- [x] 5.1 Pass the product layer's shared teardown context to
      `decisions.CloseContext(ctx)` and `hooks.CloseContext(ctx)`.
      Evidence: `cmd/keel/serve.go`.
- [x] 5.2 Update `openspec/specs/desktop-exit/spec.md`: the fixed paths are
      explicit and the remaining P2 exceptions are only
      `boardSurface.Close`, static-plugin closers, storage-manager closes and
      `bashbridge.Session.Close` detach.

## 6. Gates

- [x] 6.1 `go test -race ./internal/layerfs ./internal/harnessext ./cmd/keel`
      (temporary PostgreSQL for the DSN tests where the package requires it).
- [x] 6.2 `gofmt -l`, `go vet ./...`, `go build ./...`.
- [x] 6.3 `openspec validate keel-desktop-exit-closers2 --strict` and
      `openspec validate --specs --strict`.
- [x] 6.4 `node site/scripts/check-citations.mjs` and the race-shard
      membership check for touched packages.
- [x] 6.5 Mutation proofs: disable each new guard and show the targeted test
      fails (close gate, decision callback gate, hook close budget, plugin
      stop budget). Evidence: PR body.

## 7. Review round 2 (#439 NO-MERGE fixes)

- [x] 7.1 P1-1: gate the expiry transition itself (`expireLocked` re-checks
      closed after the second read and before `Save`) and add a test that blocks
      the third Get; the callback now skips the write after close. Evidence:
      `internal/harnessext/decisions.go` (`expireLocked`),
      `TestDecisionBrokerCloseSkipsExpiryWriteAfterSecondRead`.
- [x] 7.2 P1-2: bound every declared `Effect.Stop` (including the sidecar
      effect) by the remaining caller budget with the same bounded
      goroutine/select and `AbandonedEffectStops` counter; the sidecar `stop`
      accepts and honors ctx. Evidence: `internal/harnessext/plugin.go`
      (`runStopBounded`, `cleanupEntry`), `internal/harnessext/plugin_sidecar.go`;
      `TestRuntimeCloseBoundsBlockedEffectStop`,
      `TestRuntimeCloseHonorsEffectContextBudget`.
- [x] 7.3 P2: abandoned counters only increment when a callback/handler is
      active; cancelled-ctx-with-no-work tests use a phantom WaitGroup entry so
      the counting mutation fails. Evidence:
      `TestDecisionBrokerCloseCancelledContextWithoutCallbacksDoesNotAbandon`,
      `TestHookBusCloseCancelledContextWithoutHandlersDoesNotAbandon`.
- [x] 7.4 P2: close the mutation gaps: PutFile commit gate
      (`TestPutFileCommitGateRejectsAfterClose`), Close casMu
      (`TestCloseWaitsForCommitLock`), Collect under-casMu
      (`TestCollectCommitGateRejectsAfterClose`), refs requireOpen
      (in-memory refcount assertion), timerCancel
      (`TestDecisionBrokerCloseAfterSettledTimerDoesNotWait`); fix the `.tmp`
      assertion to assert an empty directory.
- [x] 7.5 P2: second Close joins the first for DecisionBroker and Runtime;
      tests: `TestDecisionBrokerSecondCloseJoinsFirst`,
      `TestRuntimeSecondCloseJoinsFirst`.
- [x] 7.6 Docs: remaining suffix citations updated to the current lines;
      spec keeps `--specs --strict` pre-existing failures as a baseline, not a
      green claim.

## 8. Follow-up: #443

Tracked in #443 rather than claimed fixed by this change:

- [ ] Collect/Retain existing races beyond the close gates covered here (the
      sweep/retain interleavings that are not a close-vs-write barrier).
- [ ] `layerfs.Store.Close` second call loses the first close's error.
- [ ] `DecisionBroker` is not a general write barrier: `Open`, `Answer`,
      `AdjustDecisionDeadline` and `CancelSession` can still start store writes
      after `Close`.
- [ ] Map `ErrDecisionBrokerClosed` onto the harnessapi answer/adjust response
      instead of the generic error path.
- [ ] Give Runtime's second `Close` a fallback budget when the caller context
      has no deadline.
- [ ] Remove or justify the redundant decision post-read gate test now that
      `expireLocked` owns the linearization point.

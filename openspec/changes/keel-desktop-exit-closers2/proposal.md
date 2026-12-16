# Proposal: keel-desktop-exit-closers2

## Why

Issue #108 item 8 (post-#419/#420 audit) leaves three non-context closers
whose blocked writer is not actually gated by close:

- `layerfs.Store.Close` sets a flag but `PutFile` never checks it,
  `PutStatus`/`Collect` check only before their long work, and
  `RetainBatch` appends to the refs journal after close. `Collect`'s
  `refs.compact` reopens the journal even when the store was closed, so a
  close that races a collection can leave a live journal handle behind.
- `DecisionBroker` timeout callbacks derive a `context.Background()` context,
  so a timer that fires while `Close` runs can still read and write the
  decision store after `Close` returned.
- `HookBus.Close` cancels the dispatch context and then calls
  `workers.Wait()` without a deadline; a handler that ignores cancellation
  makes the closer unbounded.

The same audit leaves four known P2 exceptions that cannot honestly be called
bounded: `boardSurface.Close`, static-plugin closers, storage-manager closes
(the mount manager and the superagent provider namespace) and
`bashbridge.Session.Close` detach.

## What Changes

- Add a real closed gate to `layerfs.Store`: close synchronizes with the
  object commit point (`casMu`) and the refs journal (`refs.mu`) so
  `Put`/`PutStatus`/`PutFile`/`Collect`/`Retain`/`RetainBatch`/`Release`/
  `ReleaseSession` fail with the typed `ErrUnavailable` once close has run;
  `refs.compact` refuses to run (and never reopens the journal) after close.
- Drain `DecisionBroker` timer callbacks: callbacks derive from a
  broker-owned context that `Close` cancels, re-check the closed gate after
  the store read and before the expiry write, and `Close` waits for running
  callbacks within the caller's teardown deadline (or a documented default).
  A callback still running at the deadline is counted and warned as
  abandoned. `CloseContext(ctx)` lets the product layer pass the shared
  teardown budget.
- Bound `HookBus.Close`: keep the cancel-first ordering, then join the
  workers within the caller's teardown deadline (or a documented default).
  A handler still running at the deadline is counted and warned as abandoned,
  never waited on without bound. `CloseContext(ctx)` lets the product layer
  pass the shared teardown deadline; `Close()` keeps the default bound.
- Bound the `Runtime.Close(ctx)` plugin `Stop` callback with the remaining
  caller budget (default 2s), run it without blocking the caller past that
  bound, and record an abandoned stop instead of an unbounded
  `context.WithoutCancel` wait.
- Update the `desktop-exit` spec: the fixed paths are explicit and only the
  four remaining P2 exceptions are listed.

## Capabilities

### Modified Capabilities

- `desktop-exit`: close gates for the layerfs store, the decision broker and
  the hook bus; the honest remaining-exception list.

## Impact

- `internal/layerfs/store.go`, `internal/layerfs/refs.go`
- `internal/harnessext/decisions.go`, `internal/harnessext/hooks.go`,
  `internal/harnessext/plugin.go`
- `cmd/keel/serve.go` (pass the shared teardown context to the two closers)
- Tests: concurrent close-vs-write (layerfs), close-while-timer-fires over
  SQLite (decisions), blocked-handler close budget (hooks), blocked plugin
  stop (runtime).

No wire/API change. A write that used to race close now fails with the
existing typed error (`layerfs.ErrUnavailable`) or is recorded as abandoned.

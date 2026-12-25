# Tasks: keel-mcp-shutdown

## 1. Interruptible MCP stdio Send

- [x] 1.1 Replace the sparse write mutex with an interruptible slot; a second
      sender waiting behind a blocked write honors ctx/Close.
- [x] 1.2 Use a context-derived write deadline where supported (Unix pipes) and
      a context-driven close watchdog where `SetWriteDeadline` returns
      `os.ErrNoDeadline` (Windows pipes); failure unblocks/closes the write
      side so partial frames cannot corrupt later writes.
- [x] 1.3 `Close`/`Unblock` close stdin and `closedCh` before waiting for the
      child; `Unblock` lets shutdown release blocked producers without waiting
      for process termination. Windows has no SIGTERM: after the stdin-close
      grace `Close` kills directly instead of spending `CloseTimeout` without a
      signal.
- [x] 1.4 Evidence: `internal/mcp/stdio_transport_test.go`
      (`TestStdioTransportSendUnblocksOnContextCancel`,
      `TestStdioTransportSendUnblocksOnClose`,
      `TestStdioTransportSendCloseWatchdogFallback`).

## 2. Shutdown ordering and bounded joins

- [x] 2.1 `mcpService.Stop(ctx)` honors ctx: cancel listen/health producers →
      unblock transports → `Events.Stop(ctx)` → `Manager.CloseContext(ctx)`.
- [x] 2.2 `mcphost.Events.Stop(ctx)` cancels producers, unblocks fleet
      transports before joining, bounded-waits within ctx/default bound, and
      records abandoned producers (`AbandonedJoins` + warning).
- [x] 2.3 `mcp.Manager.CloseContext(ctx)` / `stopHealthMonitor(ctx)` cancel the
      monitor, unblock transports before the monitor join, bounded-wait,
      record abandonment, and close clients concurrently within the shared
      deadline; `Manager.Close()` keeps a bounded default.
- [x] 2.4 Evidence: `internal/mcp/manager.go`, `internal/mcp/pool.go`,
      `internal/mcphost/events.go`, `internal/servicehost/services.go`.

## 3. Debounce goroutines

- [x] 3.1 Track debounced refresh goroutines in the dispatcher WaitGroup with an
      active counter; the timer wait selects on the dispatcher close channel,
      and `Stop(ctx)` bounded-joins them as part of the shared deadline.
- [x] 3.2 Evidence: `internal/mcphost/events.go` (`MarkDirty`, `Cancel`,
      `Stop`); existing `mcphost` tests updated for `Stop(ctx)`.

## 4. Regression and mutations

- [x] 4.1 Blocked-write regression with a real stdio helper child that finishes
      the handshake and never reads stdin: block a Send, queue a debounce
      refresh, call the production `Runtime.Close(ctx)`, assert it returns well
      inside the 2s deadline, no `AbandonedJoins`, child stopped, client closed.
      Evidence: `internal/servicehost/mcp_shutdown_test.go`.
- [x] 4.2 Mutation proof (bounded test budgets, no actual hang): restoring the
      old wait-before-close order makes the regression fail by exceeding the
      early-return bound / recording abandonment; removing the Send write
      watchdog makes the blocked-write cancellation/fallback tests fail.
      Evidence recorded in the PR body.
- [x] 4.3 Existing MCP/health/listen/service tests remain green.

## 5. Spec wording and OpenSpec change

- [x] 5.1 Update `openspec/specs/desktop-exit/spec.md` and the pending
      `keel-desktop-exit-p2` delta: remove "bounded by construction", keep the
      fixed MCP path and list known P2 exceptions.
- [x] 5.2 Add this change's proposal/tasks/spec delta and validate with
      `--strict`.

## 6. Verification gates

- [x] 6.1 `go test -race ./internal/mcp ./internal/mcphost ./internal/servicehost ./internal/servicegraph`
      plus focused blocked-write regression `-race -count=1`.
- [x] 6.2 `gofmt -l`, `go vet ./...`, `go build ./...`.
- [x] 6.3 `openspec validate keel-mcp-shutdown --strict` and
      `node site/scripts/check-citations.mjs`; race-shards check if packages
      change.

# Proposal: keel-mcp-shutdown

## Why

Issue #418 (P1, from the #108 item 8 non-context closer audit; verified against
`origin/main` `75216b2b`):

- `internal/mcp/stdio_transport.go` `Send` checks `ctx.Err()` once, then blocks
  in `stdin.Write` with no write deadline or close watchdog.
- `internal/servicehost/services.go` `mcpService.Stop` discards its context.
- `internal/mcphost/events.go` `Events.Stop` does an unbounded `wg.Wait()`, and
  the debounce goroutine uses `context.Background()` untracked.
- `internal/mcp/pool.go` `stopHealthMonitor` waits on `<-done` after cancel, and
  `internal/mcp/manager.go` `Close` waits on the monitor before closing
  clients/transports.
- Only `StdioTransport.Close` closes stdin/unblocks a blocked write, and it runs
  after those waits, so a live child that stops reading stdin can hang `keel
  serve` shutdown forever. `internal/gateway/stdio.go` already uses a write
  deadline/close watchdog for the same hazard.

## What changes

- `StdioTransport.Send` serializes writes through an interruptible slot and
  writes under a context-derived write deadline where supported (Unix pipes);
  where `SetWriteDeadline` is unavailable (Windows pipes return
  `os.ErrNoDeadline`) it uses a context-driven close watchdog. Cancellation,
  expiration and `Close`/`Unblock` all wake a blocked write. Windows has no
  SIGTERM, so `Close` kills after the stdin-close grace instead of sitting out
  `CloseTimeout` without signalling the child.
- Shutdown order becomes: cancel monitor/listen producers → close/unblock
  transports → bounded join. `mcpService.Stop(ctx)` honors the supplied
  context; `Events.Stop(ctx)` and `Manager.Close`/`CloseContext`/
  `stopHealthMonitor` use one shared deadline (or a bounded default), close
  transports before joining, and record/abandon stuck work via
  `AbandonedJoins` counters and warnings. No wait-forever-then-close inversion.
- Debounced `mcphost/events.go` refreshes are tracked by the dispatcher's
  WaitGroup/lifecycle channel and bounded join instead of leaking on
  `context.Background()`.
- Tests: unit coverage for blocked-write cancellation, transport Close and the
  close-watchdog fallback; a `Runtime.Close(ctx)` regression with a stdio helper
  child that finishes the handshake and stops reading stdin, a blocked Send and
  a queued debounce refresh. Mutations for the old wait-before-close order and
  for removing the Send watchdog must fail within a bounded test budget.
- Desktop-exit spec wording is corrected: non-context closers are audited, the
  MCP path is fixed, and known remaining P2 exceptions are listed instead of
  claiming every non-context closer is bounded by construction.

## Capabilities

### Modified Capabilities

- `desktop-exit`: honest non-context closer wording with known P2 exceptions,
  plus a bounded/interruptible MCP stdio shutdown requirement and scenario.

## Impact

- `internal/mcp/stdio_transport.go`, `internal/mcp/manager.go`,
  `internal/mcp/pool.go`, `internal/mcp/memory_transport.go`,
  `internal/mcp/streamable_http.go`, `internal/mcphost/events.go`,
  `internal/servicehost/services.go`.
- `internal/mcp/stdio_transport_test.go`,
  `internal/servicehost/mcp_shutdown_test.go`, existing `mcphost` tests for the
  new `Stop(ctx)` signature.
- `openspec/specs/desktop-exit/spec.md`, the pending
  `keel-desktop-exit-p2` wording delta, and this change.
- No UI/web, no release/tag, no other known P2 exceptions fixed here.

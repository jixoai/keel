# Proposal: keel-start-readiness

## Why

A bare `keel start` waits only 20 seconds for `GET /v1/ready` before launching
the native client. On a first run `runServe` does not serve that endpoint until
the store migration and plugin assembly finish: probes are refused before the
listener binds and time out after it, so `/v1/ready` stays unreachable past 20
seconds; the server then becomes healthy seconds later, but the window never
opens and the reader sees "server did not become ready; launch ... manually".
This was reproduced during the macOS self-install verification.

Fixes: jixoai/keel#24

## What Changes

- `cmd/keel/start.go` waits with one named constant (`readyTimeout = 90s`)
  shared by the native launch and the browser fallback instead of two 20s
  literals.
- When the primary bound elapses, `keel start` keeps waiting in one more
  bounded window (`readyRetryTimeout = 30s`) and says so, so a slow first run
  still gets its client/window.
- Only after the total bound (120s) does it print an actionable failure: the
  probe URL, the fact that the server is still running, and the manual command.
- A first line, printed only when the first probe is not already ready, tells
  the reader that a cold start can apply schema and assemble plugins while
  `keel start` waits; the waiter is canceled when `runServe` returns.
- Tests model the real first-run transport state (connection refused before the
  bind, request timeout after it), drive the production launch/browser callers
  with scaled windows, and pin the production budget so a 20s revert fails.

## Impact

- Affected spec: `distribution`.
- Affected code: `cmd/keel/start.go`, `cmd/keel/start_test.go`.
- No server, storage, wire, protocol or dependency change; the readiness
  endpoint and native client launch contract are unchanged.

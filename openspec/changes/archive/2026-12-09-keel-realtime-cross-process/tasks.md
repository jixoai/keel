# Tasks: keel-realtime-cross-process

## 1. Adapter probe

- [x] 1.1 Add `(*sqliteadapter.DB).WatchDataVersion(ctx)` on a dedicated
      one-connection pool (`tenantGuardAuthorizer` for tenant files,
      `attachDenyOnly` for control), reading `PRAGMA data_version` every 200ms
      and signaling a capacity-1 channel; stop/ctx closes the connection and the
      pool and is idempotent. Verify:
      `go test ./internal/store/sqliteadapter/ -run TestWatchDataVersion`
      passes, including the cross-connection signal, stop/close exit and
      tenant-authorizer read.

## 2. Store watcher

- [x] 2.1 Add the per-tenant reference-counted probe
      (`internal/store/tenant_watch.go`): the first `SubscribeSessionEvents`
      starts it through the tenant pool (holding a handle reference), later
      subscribers share it, the last cancel stops it, and a failed start logs
      once and falls back to the 30s scan. Verify:
      `go test ./internal/store/ -run 'TestSQLiteTenantWatch|TestSQLiteCrossStore'`
      passes.
- [x] 2.2 Add `PublishTenantEvent(tenantID)` fanout to the session bus while
      keeping `PublishSessionEvent`; the subscription is registered before the
      probe starts and no bus lock is held while starting it. Verify: the
      cross-store wakeup and rollback tests above, under `-race`.
- [x] 2.3 Stop all probes from `Store.Close` before the backend closes its
      pools. Verify: `TestSQLiteTenantWatchStopsOnClose` passes and reports zero
      live probes.
- [x] 2.4 Add a real OS-process test: the parent subscribes, a child test
      binary opens its own Store over the same files, warms its tenant handle,
      then appends on command; the parent's subscriber wakes. Verify:
      `go test ./internal/store/ -run TestSQLiteCrossProcess` passes under
      `-race`.
- [x] 2.5 Keep the probe start outside `watchMu`: the entry is published first,
      the cold open runs unlocked, and a start that finishes after the last
      cancel (or `Store.Close`) stops its own probe. Verify:
      `TestSQLiteTenantWatchColdOpenDoesNotBlockOtherTenants` passes (tenant B
      subscribe+cancel <1s while tenant A's open is blocked; A works after).

## 3. HTTP SSE integration

- [x] 3.1 Add a SQLite SSE integration test with two Stores over the same
      control/tenant files: A's stream is connected, B commits events, and the
      second event is delivered within 2s while the handler is blocked in its
      read select (so the 30s fallback cannot be the path). Verify:
      `go test ./internal/httpapi/ -run TestSQLiteSSECrossStoreWakeup`.

## 4. Documentation and regression

- [x] 4.1 Document the data_version probe, 200ms cadence, per-process fanout and
      the retained 30s safety net in `docs/SQLITE.md`. Verify: the
      "Realtime across processes" section is present.
- [x] 4.2 Run `go test -race ./internal/httpapi/...` and
      `go test -race ./internal/store/sqliteadapter/...`, the full
      `go test ./internal/store/`, `go vet ./...` and `gofmt -l .`. Verify: all
      pass; `gofmt` output empty.

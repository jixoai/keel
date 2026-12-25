# Tasks: keel-entity-realtime

## 1. Store wakeup bus

- [x] 1.1 Add `identity_bus.go`: `SubscribeIdentityEvents(tenantID)` returns a
      capacity-1 wake channel and registers the subscriber before starting the
      tenant probe; `PublishTenantIdentityEvent(tenantID)` fans out; cancel is
      idempotent and releases one probe reference. Verify:
      `go test ./internal/store/ -run TestSQLiteCrossStoreIdentityWakeup`.
- [x] 1.2 Share the reference-counted tenant probe between session and identity
      subscribers (`tenant_watch.go` signal wakes both buses). Verify:
      `go test ./internal/store/ -run TestSQLiteIdentityAndSessionSubscribersShareOneProbe`
      (one probe for both; the first cancel does not stop it, the last does).

## 2. Identity SSE

- [x] 2.1 Add `IdentityEventAll` to the closed vocabulary and `Config.IdentityWatch`
      to harnessapi. Verify: `go test ./internal/harnessapi/ -run Identity`.
- [x] 2.2 `serveIdentityEvents` subscribes the tenant probe and writes one
      `event: identity` / `{"kind":"all"}` frame per wake, without touching the
      in-process hub path; a closed probe disables only that select arm. Verify:
      the cross-process e2e test below.
- [x] 2.3 Wire `IdentityWatch: st.SubscribeIdentityEvents` for the SQLite profile
      in `newProductLayer`. Verify: `go build ./...`.

## 3. Client

- [x] 3.1 `identity-stream.ts` recognizes `all` and expands it to the six loaded
      projections (accounts/permissions/bots/teams/sessions/plugins) through the
      existing 40ms coalescing window; single-kind facts keep their behavior.
      Verify: `cd web && nsh test --target tui src/data/identity-stream.test.ts`.
- [x] 3.2 A live `all` refresh updates the Bot/TeamBot lists but keeps an open
      dirty editor and shows the stale affordance (apply server / keep draft).
      Verify: `identity stream: an all fact keeps a dirty Bot draft ...` and
      `identity stream: an all fact keeps a dirty TeamBot draft ...` in
      `src/data/identity-stream.test.ts`.
- [x] 3.3 A probe that exits on its own leaves no shared dead entry: live
      subscribers get a replacement probe and a later subscriber starts a
      working one. Verify:
      `go test ./internal/store/ -run TestSQLiteTenantWatchRecoversAfterProbeDeath`.
- [x] 3.4 An `all` fact refreshes the session list only when it was loaded and
      `session.read` is held; an unloaded or revoked projection issues no
      request, and a fact that lands during the initial read queues one trailing
      read. Verify:
      `identity stream: an all fact never fetches an unloaded or denied sessions projection`
      and `identity stream: an all fact during the initial session read queues one trailing read`.
- [x] 3.5 A detail read already in flight re-checks the draft when the response
      lands: an edit typed during the request survives with the stale affordance.
      Verify: `identity stream: an all fact keeps a Bot draft typed while the detail read is in flight`
      and the TeamBot counterpart.
- [x] 3.6 A failed probe start retries with bounded backoff; the successful retry
      publishes one coarse wake covering writes made during the outage, and an
      exhausted chain drops the entry for a fresh later probe. Verify:
      `go test ./internal/store/ -run TestSQLiteTenantWatchRecoversAfterStartFailure`.

## 4. Regression and evidence

- [x] 4.1 Real two-process test: serve A opens `/v1/identity/events`; child test
      binary (separate OS process) writes a TeamBot to the shared tenant file;
      A receives `all` within 1s, and A's own `/v1/team-bots` read shows the row.
      Verify: `go test ./cmd/keel/ -run TestEntityRealtimeCrossProcessSSE`.
- [x] 4.2 Board guard in the same test: child writes a board task; A's
      `/v1/board/events` receives `task.created` within 1s.
- [x] 4.3 Capture before/after: identity subtest fails on the pre-fix head (no
      `all` within 2s), passes after; board passes on both. Two-process timing
      and 1280/390 board screenshots are in `evidence/`; the identity surface
      screenshot is in `evidence/screens/`.
- [x] 4.4 `go test -race ./internal/store/ -run 'TestSQLiteCrossStoreIdentity|TestSQLiteIdentityAndSession|TestSQLiteCrossStoreSession'`,
      `go test ./internal/harnessapi/`, `go vet ./...`, `gofmt -l .`.

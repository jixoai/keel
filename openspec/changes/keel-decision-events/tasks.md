# Tasks: keel-decision-events

## 1. Stream primitive (harnessext)

- [x] 1.1 Add a per-session decision stream to `DecisionBroker`: process epoch,
      monotonic session `seq`, a bounded ring, subscriber channels, and a
      `SubscribeDecisionStream(ctx, tenant, session, after)` API that returns a
      snapshot (fresh/epoch-mismatch/evicted cursor) or a replay tail, then live
      events.
- [x] 1.2 Publish every persisted transition: `opened` (new row), `answered`
      (non-duplicate), `timed_out` (`expireIfDue` from the timer and from lazy
      reads), `cancelled` (`CancelSession`), `paused`/`resumed`/`extended`.
- [x] 1.3 Ensure a connected stream sees a due timeout after a process restart:
      arm (not re-arm) one timer per open, non-paused decision when a snapshot
      or list reads it.
- [x] 1.4 Bound the fan-out: a slow subscriber whose buffer overflows is closed
      and re-snapshotted by the handler; the ring caps replay at 512 events and
      falls back to a snapshot beyond that.

## 2. Countdown control (harnessext + HTTP)

- [x] 2.1 Persist `paused`/`pausedAt` in the decision row (Input document) and
      journal `paused`/`resumed`/`extended` entries; keep `status=open` while
      paused.
- [x] 2.2 `AdjustDecisionDeadline`: pause freezes (remaining = deadline -
      pausedAt), resume re-arms at now + remaining, extend adds seconds
      (capped at 24h); terminal rows refuse; pause/resume are idempotent and
      extend honors an optional `requestId`.
- [x] 2.3 Never expire a paused row in `normalize`/`expireIfDue`/`List`; a
      restarted broker reconstructs the frozen state from the row.
- [x] 2.4 `POST /v1/sessions/{id}/decisions/{decisionId}/deadline` with
      `{"mode":"pause|resume|extend","seconds":N,"requestId?":...}`; session
      write gate + freeze guard; 404/409/400 mapping.

## 3. SSE endpoint (harnessapi)

- [x] 3.1 `GET /v1/sessions/{id}/decisions/stream` (session read): fresh
      `decisions.snapshot` (no `id:` line), then `decision.*` frames with
      `id: <epoch>:<seq>` in the kernel SSE frame format; heartbeat; write
      deadlines.
- [x] 3.2 Reconnect: `Last-Event-ID` same epoch replays the ring after the
      cursor then live; unknown epoch/evicted cursor re-snapshots.
- [x] 3.3 Overflow resync: a closed subscriber channel triggers a new snapshot
      on the same connection; the kernel stream and its cursors are untouched.
- [x] 3.4 Register both routes in `internal/accessgate/matrix.go` (stream =
      `session.read`, deadline = `session.write`); add the deadline route to
      the freeze-guarded declaration.

## 4. Tests

- [x] 4.1 `internal/harnessext`: snapshot + opened/answered; timeout (real
      timer); cancel (`CancelSession`); reconnect replay has no loss and no
      duplicate; epoch mismatch yields a snapshot; slow-subscriber resync.
- [x] 4.2 `internal/harnessext`: pause prevents timeout, resume re-arms, extend
      moves the deadline, restart rebuilds paused state from the same store,
      pause/resume/extend idempotency, terminal refusal.
- [x] 4.3 `internal/harnessapi`: HTTP stream snapshot/opened/answered/timeout/
      cancel frames (cancel through `POST /v1/sessions/{id}/stop` requestId and
      target-scoped `CancelTargets`);
      `Last-Event-ID` reconnect; read-denied stream is 403 before SSE headers;
      deadline permission denial; pause/resume/extend responses; invalid
      mode/seconds 400; unknown decision 404; terminal 409.
- [x] 4.4 `go test ./internal/harnessext ./internal/harnessapi
      ./internal/accessgate ./internal/httpapi`, `go build ./...`, and
      `go test -race` on the touched packages. The PostgreSQL
      `TestPGDecisionPauseSurvivesRestart` compiles and skips locally (no
      `KEEL_TEST_DSN`); CI's race job runs it.

## 5. Docs and delivery

- [x] 5.1 `docs/CHAT-SURFACE.md`: decision events are a server push, not a
      poll; event names, frame shape, snapshot/replay rules, countdown control.
      `docs/HARNESS.md`: route table.
- [x] 5.2 Do not touch `web/` and do not delete the two polls in this lane; the
      follow-up client lane subscribes and deletes them.
- [ ] 5.3 `pnpm exec openspec validate keel-decision-events --strict`; commit
      (`🤖jixoai/keel@quarry49⌨️`), push, open a PR (no merge), then post the
      final event names/payload/endpoint to issue #299 for the approval UI lane.

## 6. Review hardening (A/B round on head 0a52bf4e)

- [x] 6.1 Bound one decision's pause/resume/extend journal at 64 entries; a
      4000-extend stress test asserts the journal, decision JSON and stream
      frames stay small and further adjustments are refused (409) while the
      decision remains answerable.
- [x] 6.2 Stream frames and snapshots never carry the journal (`events[]`);
      snapshots also drop the misleading `seq`. The deadline response is a
      render view.
- [x] 6.3 Reclaim a session's stream/ring with its last subscriber; a session
      with no reader gets no ring. Cap one session at 8 subscribers (503 +
      `Retry-After` beyond it).
- [x] 6.4 `plugin.*` deadline control reuses the plugin-answer gate: machine
      keys are refused and a human needs `plugin.lifecycle.*` (tests for bot,
      service, allowed human, denied human).
- [x] 6.5 `List` reads a fresh clock per row and expires when `ensureTimeout`
      reports the deadline passed; a boundary test covers the two-read gap.
- [x] 6.6 Fix the resync nil-Close panic with a temporary subscription and add
      an HTTP-level overflow-resync failure test (no panic, connection closes).
- [x] 6.7 Clear `paused`/`pausedAt` on answer/cancel; attribute adjustments to
      `actor`/`actorKind`; bind the stream epoch to the session; update docs for
      the snapshot/event shapes and the `timed_out → timeout` mapping.

# Design: keel-chaos-converge-wait

## 1. Diagnosis (run 52097541835 evidence)

- Run `52097541835` on `b68eb1f5b`: 600s, 16 sessions, 20 SIGKILLs.
- `runtime.log`: 17,831 `/input` POSTs (last at `11:03:13.725Z`), 17,827
  `run attempt settled` lines. Settles after writers stop: 1,796 over 99.5s
  (last at `11:04:55.158Z`, i.e. ~80s after the 20s quiet period ended).
- Verify session 1 (`78209e95`) loaded events at `11:03:34.1–34.5Z`, read its
  read state + `/run` at `11:04:03.6Z` (29.5s later). Session 2 (`b7f086f9`)
  loaded at `11:04:03.6–04.0Z`, read `/run` at `11:04:35.1Z` (31.5s later).
  Sessions 4–11 took ~8.7s each between events load and `/run`; session 12
  (`5b55426f`) loaded events at `11:06:07.97Z` and its `/run` + read-state
  reads hit `context deadline exceeded` (soak context `duration+3min=780s`
  expired at `11:06:13.3Z`; the previous 4 sessions already hit it during
  `loadEvents`).
- At the audit instant the backlog's newest Runs were the session head:
  `pending_input=true`, status `running`/`pending`, `read_watermark` = the
  backlog Run's creation watermark (2964 for `78209e95`; 3071 for `b7f086f9`).
  Those same sessions kept settling (`cursor 3113 → 3201`, final `done` at
  `11:04:52.7Z` / `11:04:49.0Z`), proving the runs were not stuck.

## 2. Root causes in the harness

1. **Audit sampled mid-drain.** The fixed `-settle 20s` was treated as
   "converged" although the drain still had ~1.8k Runs with ~180 settles/10s.
2. **Audit sampled per session at three instants.** `verify` reads HTTP events,
   then runs per-input answer accounting over the whole event slice, then reads
   the DB read-state + HTTP `/run`. Per-input accounting re-unmarshalled every
   assistant payload for every input across the whole event slice (O(inputs ×
   events)); ~1100 inputs over ~6500 events took 8–31s per session.
3. **Audit shared the soak deadline.** `ctx` = `duration+3min` started before
   the soak; ~150s of verify on 12 sessions exhausted it, producing the four
   `load events` deadlines and one `/run` deadline.

## 3. Fix

- `cmd/chaos/converge.go`
  - `runStateSource` seam (`latestRun`, `sessionFacts`) reading PostgreSQL,
    injectable in tests.
  - `convergenceFacts.converged()`: `ActiveRuns==0 && QueueRows==0 &&
    !LatestPending && (NewestUserSeq==0 || LatestWatermark>=NewestUserSeq)`.
  - `waitForConvergence(ctx, sessions)`: polls every
    `convergencePollInterval`; returns converged only after a full pass where
    every session passes; a timeout returns `converged=false` with an error
    naming the unfinished session and its counters. The last observed session
    summary and read error are hoisted across passes; on ctx expiry a detached
    final observation (bounded by `convergenceReadTimeout`) keeps the summary,
    so a pre-expired context or a mid-read error never degrades the failure to
    a bare `context deadline exceeded`; read errors do not abort the wait while
    the budget is live.
  - `postSoakAudit(quietStart, sessions, verify)`: the complete post-soak
    sequence (bounded convergence wait, `-settle` floor clamped from
    `quietStart`, audit under a fresh `-verify-timeout` context,
    `convergeTimedOut`/`convergeWaitMs` copied onto the result), extracted so
    the wiring is testable.
- `cmd/chaos/main.go`
  - `-converge-wait` (default 5m), `-verify-timeout` (default 5m).
  - After `wg.Wait()`: `postSoakAudit` (convergence wait, then `-settle` floor if
    the wait finished earlier, then `verify` under a fresh `-verify-timeout`
    context).
  - `convergeTimedOut` recorded on `result` and turned into a failure line in
    `verify`; the leftover read/run checks still run so a stuck run is named.
    `convergeWaitMs` is always emitted (no `omitempty`), including 0.
  - `runReadState` passes the tenant id to `latestRun` (tenant-scoped, parity
    with `sessionFacts`).
  - Per-input reply accounting: one pass unmarshals each assistant payload
    once (was twice), builds `finals[]` indexed by seq, and binary-searches the
    first final after an input's seq. The substring scan over candidate finals
    remains O(inputs × finals) worst case; the old per-input re-unmarshal of
    every assistant payload is gone.
- No change to counters, kill cadence, sessions, settle floor, or the soak
  contract.

## 4. Why this cannot mask a stuck run

- The wait only succeeds when the durable DB state itself shows nothing in
  flight, no unread flag, and a watermark covering the newest input.
- A genuinely stuck run never satisfies that predicate, so the wait ends at
  `-converge-wait` with `convergeTimedOut=true` and an explicit failure that
  names the session and its counters; `verify` still records `StuckRuns`
  /`UnreadAfterSettle`/`RunStatusErrors` from the same state.
- `-settle` stays a floor (the quiet period is not shortened), and the audit
  invariants are unchanged.

## 5. Residual (tracked under #538)

The soak still produces per-input Run churn: ~1.8k queued Runs after 600s that
take ~100s to drain under the 16-slot worker. This change makes the acceptance
gate measure converged state; reducing the backlog itself (input batching /
Run churn / cumulative payload growth) remains #538.

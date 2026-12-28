# Tasks: keel-chaos-converge-wait

> Issue jixoai/keel#673. Branch `investigate/673-chaos`, base `origin/main` @
> `1d246e147`.

## 1. Evidence and diagnosis

- [x] 1.1 Download the `chaos-evidence` artifact of run 52097541835 and read
      `chaos.log` / `result.json` / `runtime.log` (`G5 CHAOS FAIL` lines, kill
      timestamps, `run attempt settled` timestamps).
- [x] 1.2 Decide real bug vs read-timeout noise: the run was mid-drain, not
      stuck — writers stopped at 11:03:13.7Z with ~1,796 queued Runs; settle
      activity continued to 11:04:55Z (99.5s past writers stop); the failing
      sessions `78209e95` / `b7f086f9` settled at 11:04:52Z / 11:04:49Z with
      `status done`.
- [x] 1.3 Locate the two harness defects: verify sampled each session at
      three instants (29.5s / 31.5s gaps between events load and read-state
      read) and shared the soak context deadline (duration+3min), while
      per-input answer accounting was O(inputs × events).
- [x] 1.4 Reproduce locally on `origin/main`: a 600s soak failed
      `unreadAfterSettle=2, stuckRuns=1` on a session that converged 8s later
      (`cursor 4038 done`); the fixed harness on the same load passed.

## 2. Harness implementation

- [x] 2.1 `cmd/chaos/converge.go`: durable `runStateSource` seam,
      `convergenceFacts.converged()` predicate (no active Run / queued queue
      row / unread flag, watermark covers newest user.message),
      `waitForConvergence(ctx, sessions)` bounded poll with a named,
      counter-bearing timeout error.
- [x] 2.2 `cmd/chaos/main.go`: `-converge-wait` / `-verify-timeout` flags;
      post-soak `postSoakAudit` (bounded convergence wait, `-settle` floor from
      quietStart, fresh audit context); `convergeTimedOut` explicit failure in
      verify; `convergeWaitMs` always emitted; `runReadState` tenant-scoped;
      per-input accounting parses each assistant payload once, finals indexed by
      seq with a binary-search lower bound (O(inputs × finals) substring scan
      worst case).
- [x] 2.3 Keep every existing invariant and threshold untouched (counters,
      kill cadence, sessions, settle floor).

## 3. Tests

- [x] 3.1 `cmd/chaos/converge_test.go`: predicate table; bounded wait
      polls until settled (fails if it accepts a pre-settle sample); stuck run
      times out with session + counters named (deterministic under
      `-race -count=100`); pre-expired context and mid-read errors still name
      the session + last known counters.
- [x] 3.2 `TestVerifyFailsWhenConvergenceTimedOut` (timeout is a failure, not
      a pass); `TestVerifyStillCatchesStuckRunAndUnreadInput` (bounded wait
      does not weaken the audit; tenant-scoped read state); reply-accounting
      mutation cases (earlier final before a later input; duplicate with
      finals==users); `TestPostSoakAuditWiring` (convergence before verify,
      settle-floor clamp, fresh audit context, timeout propagation,
      `convergeWaitMs` always in JSON).
- [x] 3.2a `cmd/chaos/pg_converge_test.go`: real PostgreSQL `sessionFacts` /
      `latestRun` (tenant scoping, queued/running facts, convergence
      transition) and real-DB timeout naming the session.
- [x] 3.3 `go test -race ./cmd/chaos` green; `go build ./cmd/chaos` and
      `go vet ./cmd/chaos` clean.

## 4. Verification

- [x] 4.1 Modified harness end-to-end against PostgreSQL (subscale 40s soak,
      6 SIGKILLs): PASS, `convergeWaitMs=4004`, all counters 0.
- [x] 4.2 Formal 600s soak with the fixed harness against PostgreSQL: PASS
      (`faults/restarts 20/20`, `sessions 16/16`, `eventCount 57079`, all
      invariant counters 0, `convergeWaitMs=50039`; audit GET span 2.0s vs
      ~150s before). Original-harness 600s soak on the same load reproduced the
      failure (`unreadAfterSettle=2, stuckRuns=1`) on a session that converged
      8s later. Evidence: `/tmp/keel673-full/result.json`,
      `/tmp/keel673-fixedfull/result.json`.
- [x] 4.3 `git diff --check`, `gofmt -l .`, `go vet ./cmd/chaos`.

## 5. Delivery

- [x] 5.0 Residual behavior change documented (spec + design + RUNBOOK):
      `pending` is unconverged, so a session permanently blocked in
      admission/quota times out under `-converge-wait` (old audit accepted a
      `pending` head). #538 late-soak backlog unchanged.

- [x] 5.1 `openspec validate keel-chaos-converge-wait --strict` → `Change
      'keel-chaos-converge-wait' is valid` (CLI at
      `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec`).
- [ ] 5.2 Commit (`🤖jixoai/keel@fern673⌨️`), push `investigate/673-chaos`,
      open PR referencing #673 (Refs, not Closes), post conclusion comment on
      #673.

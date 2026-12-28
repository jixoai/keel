# Proposal: keel-chaos-converge-wait

> Issue: jixoai/keel#673 (nightly Chaos soak 2026-12-27 failed on run
> 52097541835 / head `b68eb1f5b`). Branch `investigate/673-chaos`, base
> `origin/main` @ `1d246e147`.

## Why

Nightly run 52097541835 reported `stuckRuns=1`, `unreadAfterSettle=4`,
`sessionsChecked=12/16`, `runStatusErrors=1`, `eventLoadErrors=4` on
`127.0.0.1:13760`. The evidence proves the run was **not** genuinely stuck: the
600s soak had posted 17,831 inputs and settled 17,827 of them; at the moment
the fixed 20s quiet sleep ended there were still ~1,796 queued Runs draining
(`run attempt settled` continued for 99.5s after the writers stopped, trough
trough hump peaking ~180 settles per 10s). Verify sampled the failing sessions
`78209e95` and `b7f086f9` 20s into that drain — their head Run was one of the
backlog Runs, so the report looked like "stuck running / unread input / read
watermark 2964 vs newest 3087" while the head was still advancing
(`cursor` 3113 → 3201, status loop done → pending). Both sessions converged
within ~100s.

Two harness defects amplified the run into a false failure:

1. **The audit sampled each session at three different instants.** verify
   loaded events, then took seconds per session to check per-input answer
   accounting (`finalsWithText` re-unmarshalled every assistant payload for
   every input: O(inputs × events)), then read the durable read state and run
   status. In the failing run, the gap between loading a session's events and
   reading its read state was 29.5s for `78209e95` and 31.5s for `b7f086f9`
   (8.7s for the later sessions), so the watermark/status checks observed a
   later instant than the events they were compared with.
2. **verify shared the soak's context deadline** (`duration + 3min = 780s`),
   and its O(inputs × events) accounting used ~150s for 12 sessions. The
   13th session's run-status read and the 13th–16th sessions' event loads hit
   `context deadline exceeded`, producing `eventLoadErrors=4`,
   `runStatusErrors=1` and `sessionsChecked=12/16`.

Local reproduction with the same harness on `origin/main` reproduced both
parts: a 600s soak failed `unreadAfterSettle=2, stuckRuns=1` (head
`06791436` mid-drain while its cursor still advanced to 4038 `done`), and a
fixed-harness 600s soak is green with the same load.

## What Changes

- `cmd/chaos/converge.go` (new): a bounded post-soak convergence wait
  (`-converge-wait`, default 5m) plus the durable `runStateSource` seam. Each
  poll reads every session's durable state: newest user.message seq, active
  (queued/pending/running/canceling) Run count, queued `session_run_queue`
  rows, the newest Run's `pending_input` flag and read watermark. A session is
  converged only when nothing is in flight, nothing is flagged unread, and the
  read watermark covers the newest input. The wait ends converged only after a
  full pass observed every session converged; a timeout returns
  `converged=false` with an error naming the first unfinished session and its
  counters.
- `cmd/chaos/main.go`: after the writers stop, wait for convergence (bounded
  by `-converge-wait`), keep the `-settle` floor as a minimum quiet period,
  then audit under an independent context (`-verify-timeout`, default 5m)
  instead of the soak deadline. A timed-out convergence wait is an explicit
  failure (`convergeTimedOut` field + failure line), never a pass. Per-input
  answer accounting now unmarshals each assistant payload once (was twice),
  indexes finals by seq and binary-searches the first final after an input's
  seq; the substring scan over candidate finals remains O(inputs × finals)
  worst case, but the per-input re-unmarshal of every assistant payload is
  gone.
- `cmd/chaos/converge_test.go` (new): regression tests for the convergence
  predicate, the bounded wait (settles only after the scripted state settles;
  a stuck run times out with its counters named; pre-expired context and
  mid-read errors still name the session; the post-soak wiring runs convergence
  before verify, clamps the settle floor from quietStart, audits under a fresh
  independent context, propagates `convergeTimedOut`, and always emits
  `convergeWaitMs`), the timeout failure in the verdict, and that the existing
  audit invariants (stuck run, unread input, unanswered newest, duplicate with
  finals==users, earlier final before a later input) still fail runs.
- `cmd/chaos/pg_converge_test.go` (new): PostgreSQL test of the real
  `pgRunState.sessionFacts`/`latestRun` SQL (tenant-scoped reads, queued/running
  facts, convergence transition) and a real-DB timeout naming the session.
- `docs/RUNBOOK.md` mentions the new harness flags (`-converge-wait`,
  `-verify-timeout`); the `pending`-is-unconverged behavior change is called
  out in the same section.

## Capabilities

### Modified Capabilities

- `pi-parity-closure`: the nightly chaos requirement states the harness must
  converge durably before auditing and must never mask a stuck run with a
  longer wait.

## Non-goals

- No change to the soak parameters, sessions, kill cadence, settle floor, or
  any invariant counter/threshold.
- No product/runtime code change; this is the acceptance harness only.
- Does not lower the per-input Run churn / late-soak backlog tracked under
  #538 (the soak still drains ~1.8k queued Runs past writers stop); it makes
  the harness measure **converged** state instead of mid-drain state.

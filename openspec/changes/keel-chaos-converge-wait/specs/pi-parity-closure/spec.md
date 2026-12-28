# pi-parity-closure delta: keel-chaos-converge-wait

## MODIFIED Requirements

### Requirement: Nightly chaos and conformance are gated

CI MUST run a nightly 10-minute random SIGKILL chaos job and the PI conformance
golden; failures MUST be visible, not skipped.

The chaos harness MUST audit each session on **converged durable state**, not
on whatever state exists when a fixed quiet sleep ends. After the writers stop
it MUST wait (bounded by `-converge-wait`) until every session has no
queued/pending/running/canceling Run, no queued `session_run_queue` row, no
`pending_input` flag, and a read watermark covering the newest `user.message`,
keeping `-settle` as the minimum quiet period. The wait MUST be fail-closed: a
timed-out wait MUST be reported as a failure naming the unfinished session and
its counters, and MUST NOT weaken any invariant or be reported as PASS.

The post-soak audit MUST run under its own time budget (`-verify-timeout`),
independent of the soak's fault-phase deadline, and per-input answer accounting
MUST be linear in events and inputs (parse each assistant payload once).

#### Scenario: chaos run
- **WHEN** nightly chaos kills the process repeatedly
- **THEN** the job asserts zero lost events and zero duplicate final replies

#### Scenario: slow drain converges after the quiet period
- **WHEN** the 600s soak leaves queued Runs still draining after the writers
  stop (e.g. a loaded runner)
- **THEN** the harness waits (bounded) for the durable state to converge before
  auditing, and reports the exact drain duration in the result JSON
  (`convergeWaitMs`) instead of sampling mid-drain state as unread/stuck

#### Scenario: a genuinely stuck run still fails
- **WHEN** a session's Run stays non-terminal (or unread) until the bounded
  convergence wait ends
- **THEN** the harness reports `convergeTimedOut=true` and a failure naming the
  session and its durable counters, exits non-zero, and does not report PASS

#### Scenario: audit reads do not consume the soak deadline
- **WHEN** the soak runs long and the audit must page events/read state for
  many sessions
- **THEN** the audit uses its own `-verify-timeout` context, and per-input
  answer accounting parses each assistant payload once

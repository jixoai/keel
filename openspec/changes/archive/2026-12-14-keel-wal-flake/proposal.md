# Proposal: keel-wal-flake

> 立项：2026-12-12。基线：`origin/main` @ `b571ea66`。修复 GitHub issue #151
> （test-windows 上的 WAL governor/stat 探针偶发失败）。

## Why

Issue #151 records two intermittent `test-windows` failures from PR #150
(`8a25cc9f`):

```
--- FAIL: TestWALGovernorStaysUnderLimitWithFastPath (8.32s)
    wal_test.go:791: measure wal: context deadline exceeded
--- FAIL: TestWALStatProbeIsConservative (5.92s)
    wal_test.go:937: measure wal: context deadline exceeded
FAIL github.com/jixoai/keel/internal/store/sqliteadapter 74.596s
```

The same SHA passed in the sibling push run (`48594543269`) and Linux passes,
so this is a timing flake, not a code regression.

The failing lines are the test helper `walBytes`, which issued one
`PRAGMA wal_checkpoint(PASSIVE)` with a hard-coded 2s context and called
`t.Fatalf` on the first error. Both tests then asserted their real invariants
(governor active WAL ≤ 1.25× limit; active WAL ≤ `-wal` file size). On Windows
CI, antivirus scans and slower metadata I/O can stall one PASSIVE query past
those 2s even though the WAL is healthy and the next attempt would succeed.
The tests were therefore timeout-sensitive while their actual byte assertions
were sound.

## What Changes

### 1. Deadline-aware sampling, not one-shot fatal

`internal/store/sqliteadapter/wal_test.go` gains a small test-only probe loop:

- each PASSIVE attempt keeps the production measurement budget
  (`walMeasureBudget`, 2s), so a timeout still means the query really stalled;
- a failed attempt is retried with exponential backoff (25ms doubling to 250ms)
  until a bounded readiness deadline;
- the readiness deadline is 5s on non-Windows hosts and 3× (15s) on Windows.
  The Windows multiplier is a documented test allowance for issue #151; it is
  never applied to the asserted WAL byte bound;
- a successful sample is accepted only if it completed inside the readiness
  deadline. A sample that started inside the window but returned after it is
  recorded as an overrun sample and never satisfies the assertion;
- if the deadline is genuinely exceeded, the test fails with every observed
  attempt (duration, byte count or error) and the total elapsed time.

### 2. Deterministic wait for the expected state

`TestWALGovernorStaysUnderLimitWithFastPath` now waits until a sample reports
the active WAL at or below 1.25× the limit, re-running the governor check
between samples instead of relying on one forced `run()`. The 1.25× bound is
unchanged and identical on every OS. `TestWALStatProbeIsConservative` retries
until PASSIVE produces a measurement, then also asserts the `-wal` file did not
shrink across PASSIVE, so the stat upper-bound argument stays intact.

No fixed sleep is used as the only synchronization: sleeps only space retries,
and the loop condition (expected WAL state or deadline) decides the outcome.

### 3. Pinned helper behavior

New unit tests cover the Windows multiplier being readiness-only, retry after a
transient timeout, and the deadline failure carrying all samples and elapsed
time.

## Non-goals

- No `testing.Short()` skip, allowed-failure list, or deletion of the two tests.
- No relaxation of the byte invariants: the governor must stay at or below
  1.25× the limit and the PASSIVE measurement must stay at or below the `-wal`
  file size.
- No production behavior change: `wal.go` budgets, the WAL limit, checkpoint
  semantics and error latching are untouched. This is a test-only fix.
- Not claiming a local Windows run. The platform-specific path is validated by
  `test-windows` CI; this change only records a macOS stability proof.

## Capabilities

### Modified Capabilities

- `storage-sqlite`: WAL regression coverage must use a bounded, deadline-aware
  readiness wait and keep asserting the exact byte bounds on every OS.

## Impact

- `internal/store/sqliteadapter/wal_test.go`: probe helpers, the two tests, and
  three helper tests.
- `openspec/changes/keel-wal-flake/`: this change.
- No production files, schema, config, API or metric changes.

> Note: the WAL governor contract itself is introduced by the still-active
> `openspec/changes/keel-sqlite-parity-hardening`. This change adds a separate
> test-verification requirement in the same capability rather than modifying
> that pending delta.

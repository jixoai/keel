# Proposal: keel-desktop-exit-p2

## Why

Issue #108 is the P2 review list left after the desktop exit budget work
(PR #104). The code bounded the waits but the spec and docs still claimed every
detached writer was joined, the upload cancel branch was untested, the
closed-manager terminal write used an unbounded background context, a weak old
e2e case remained, the timing assertions were loose, and a timed-out HTTP
shutdown did not join in-flight handlers.

## What Changes

- State the honest join semantics: context-aware job goroutines get a bounded
  join inside the teardown deadline; one that ignores cancellation is recorded
  (AbandonedJoins counter plus warning with the live job count) and abandoned.
- Bounded-join HTTP handlers after a timed-out `http.Server.Shutdown` and its
  `Close`, record an active handler at the deadline as abandoned.
- Record the closed-manager terminal write on the manager flush context capped
  by a short timeout instead of `context.Background()`.
- Add a blocking-uploader sink test and a manager-level blocked-upload test;
  tighten the two timing bounds; delete the superseded weak background-bash e2e.

## Capabilities

### Modified Capabilities

- `desktop-exit`: the ordered teardown requirement now separates ordering and
  the single deadline from the bounded join and the recorded abandonment.

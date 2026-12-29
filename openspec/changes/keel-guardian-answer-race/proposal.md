# Proposal: keel-guardian-answer-race

## Why

Issue #705 (P2 test-flake + real low-probability race): `internal/hostexecguardian`
`Transport.Decide` opened the durable decision with `decisions.Open(...)` and
only afterwards called `t.remember(...)` to insert the request into
`t.pending`. The durable row is visible to any answerer (decision `List`, SSE,
HTTP route) the moment `Open` returns, while `Answer` and `AuthorizeAnswer`
look the request up in `t.pending`.

- Test: `TestGuardianDenyAndFreeTextPreventExecution` polls the durable row via
  `broker.List` and answers immediately; under `-race` + high load `Answer`
  could win the window and fail with `hostexec: guardian request not found`
  (CI run `52455544335`, job `race (b)`).
- Production: the HTTP answer path `authorizeGuardianDecisionAnswer` →
  `GuardianAnswers.AuthorizeAnswer` and `bash decide` → `Transport.Answer` have
  the same window: a client answering right after the row appears could get
  `guardian request not found`.

## What changes

- `Decide` registers the pending request **before** `decisions.Open`, using the
  deterministic decision id `harnessext.DecisionIDFor(tenant, session, requestID)`.
  Once the durable row exists, the pending entry is already findable, so
  `Answer` and `AuthorizeAnswer` behave deterministically for that request.
- On a failed `Open` (or an id mismatch/non-UUID id), the pre-registered entry
  is rolled back through `forgetPending`, which deletes only the exact entry it
  registered while still unsettled (a concurrent answer or a newer registration
  is never clobbered).
- An answer that races ahead of the durable row gets a typed refusal: `Answer`
  maps the broker's `ErrDecisionNotFound` to `hostexec.ErrGuardianRequestNotFound`
  (same code as an unknown request); `AuthorizeAnswer` finds the pending entry
  and returns the deadline before the row exists, so the subsequent HTTP broker
  answer fails closed with 404 when the row is absent.
- Test seam `afterOpenReturned` runs right after `Open` returns, before `Decide`
  parses the decision id, pinning the open window; two deterministic regression
  tests fail on the base commit and pass with the fix.
- OpenSpec capability `hostexec-guardian` records the determinism requirement.

Refs #705.

## Non-goals

- No change to the decision broker, durable row format, or approval provenance.
- No change to the authority/session/late-answer rules or their error codes.
- No cleanup of the sibling `internal/sandboxguardian` transport (separate
  package; same pattern could be applied there later if it flakes).
- No test-helper wait workaround that hides the race instead of fixing it.

owner-bot-bootstrap independent review

verdict: PASS (P0=0, P1=0)
reviewer: independent general-purpose subagent, no write access to the branch

Scope
  Initial review of cba48e49..5b9edff3 found the two prior P1s fixed:
  - no fake/first-selectable default-model fallback; only a complete
    Runtime.Models().DefaultSelection() seeds;
  - the model-callable owner tool exists and is permission-mapped.
  Delta review of 5b9edff3..c76ac7b7 confirmed:
  - deterministic-only reconcile cannot touch an operator-created owner;
  - no permission widening beyond the seed; grant cap at tenant;
  - live-source race check passed; tests/OpenSpec still green.

P2 follow-ups handled or documented
  - tool-surface delta rewritten as MODIFIED so the exact-set requirement
    includes registered product extras;
  - live registry unavailability now fails closed;
  - Profile RoleID and active bot-account shape checked before reconcile;
  - final P2 fixes covered by main-agent tests and OpenSpec validation.

Residual (non-blocking)
  - create_bot is not a single store transaction; a late failure can leave an
    orphan account/username. The identity chain has no compensating delete.
  - The pre-existing bot.bind + profile-manage rebind composition deserves a
    separate hardening change.
  - The seed reconciles its own tenant-admin authority by design; operators who
    want a least-privilege Owner Bot must create another Bot or disable/rebind
    the seeded one.

Evidence
  evidence/verification.txt lists the test commands and the zero-config smoke.
  Reviewer also ran go build ./..., go test ./..., go vet, OpenSpec strict
  validation and the real-PG cmd/keel/toolsurface suites.

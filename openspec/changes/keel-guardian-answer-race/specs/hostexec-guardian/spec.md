# Host-exec guardian Specification

## ADDED Requirements

### Requirement: Guardian answers are deterministic once the durable decision exists

Once a host-exec guardian durable decision row is visible to any answerer, `Transport.Answer` and `Transport.AuthorizeAnswer` MUST resolve the pending request without a not-found race window: the pending entry MUST be registered before the durable open (the decision id is deterministic from tenant, session and request id), rolled back when the open fails, and an answer arriving before the durable row exists MUST receive `ErrGuardianRequestNotFound`.

#### Scenario: answer in the open window

- **WHEN** the durable guardian decision row is visible and the authority calls `AuthorizeAnswer` or `Answer` before `Decide` resumes waiting
- **THEN** `AuthorizeAnswer` returns the request deadline and `Answer` succeeds with the unchanged authority and parent-session checks

#### Scenario: failed open leaves no pending entry

- **WHEN** the durable open fails, for example a conflicting prompt under the same request id
- **THEN** the pre-registered pending entry is removed and a later answer returns `ErrGuardianRequestNotFound`

#### Scenario: answer before the durable row exists

- **WHEN** an answer races ahead of the durable write
- **THEN** the broker's missing row is reported as `ErrGuardianRequestNotFound`, never as an internal error

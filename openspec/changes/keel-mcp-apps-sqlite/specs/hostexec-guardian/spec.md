# Host-exec guardian Specification (sandboxguardian parity)

## ADDED Requirements

### Requirement: Sandbox guardian answers are deterministic once the durable decision exists

The sandbox guardian transport (`internal/sandboxguardian`) MUST resolve
`Answer` and `AuthorizeGuardianAnswer` without a not-found race window once the
durable decision row is visible: the pending entry MUST be registered before
`decisions.Open` using the deterministic decision id from tenant, session and
request id, rolled back (only that exact unsettled entry) when the open fails or
returns a different id, and an answer arriving before the durable row exists
MUST receive `ErrRequestNotFound`.

#### Scenario: answer in the open window

- **WHEN** `AuthorizeGuardianAnswer` or `Answer` runs after the durable row is
  visible but before `Decide` parses the decision id
- **THEN** `AuthorizeGuardianAnswer` returns the deadline and `Answer` accepts
  the answer
- **AND** `Decide` resolves to the allowed decision

#### Scenario: failed open leaves no pending entry

- **WHEN** `decisions.Open` fails (for example a conflicting prompt under the
  same request id)
- **THEN** the pre-registered pending entry is removed
- **AND** a later `Answer` returns `ErrRequestNotFound`

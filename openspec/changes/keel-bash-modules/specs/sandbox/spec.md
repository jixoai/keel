# Spec delta: sandbox (keel-bash-modules)

## ADDED Requirements

### Requirement: Sandbox row visibility is a store predicate

`GET /v1/device-sandboxes` and `GET /v1/device-sandboxes/{address}` MUST return
only rows the caller can see. Visibility MUST be applied by the store query,
never by a post-read handler filter, because a truncated page must not change
which rows are considered. The five dimensions are `sandbox.manage` at tenant
scope, ownership by the caller's Bot, a `bot_sandboxes` grant, a
`project_sandboxes` grant of a project the Bot belongs to, and a
`session_sandboxes` selection of a session the Bot owns.

#### Scenario: foreign row is not returned

- **GIVEN** two Bots and a sandbox owned by the other Bot with no grant or session selection
- **WHEN** the first Bot lists sandboxes
- **THEN** the foreign row is absent
- **AND** the same caller cannot read it by address

#### Scenario: each dimension is sufficient

- **GIVEN** a row reachable through the row owner, a Bot grant, a project grant and a session selection
- **WHEN** the granting Bot lists sandboxes
- **THEN** the row is present exactly once

#### Scenario: manage administers the tenant

- **GIVEN** a caller with both `sandbox.read` and `sandbox.manage`
- **WHEN** it lists sandboxes
- **THEN** every row in the tenant is visible

### Requirement: Row visibility fails closed

A caller with `sandbox.read` but no visibility dimension (for example a human
account without `sandbox.manage`) MUST receive `200` with an empty list, not
the tenant's rows. A caller without `sandbox.read` MUST receive
`403 forbidden` with `requiredKey:"sandbox.read"` before any row is read.

#### Scenario: read-only caller fails closed

- **GIVEN** a human account with `sandbox.read` and no `sandbox.manage`
- **WHEN** it lists sandboxes
- **THEN** it receives `200` with an empty list

#### Scenario: missing key is forbidden

- **WHEN** a caller without `sandbox.read` lists sandboxes
- **THEN** the answer is `403 forbidden` naming `sandbox.read`

### Requirement: Device sandbox list filters are server-side

`GET /v1/device-sandboxes` MUST accept `device` and `parent` query parameters.
Both MUST be applied in the store query: `device` matches `device_id` exactly;
`parent` matches `parent_address` exactly (direct children only), never a
prefix and never a post-read client filter. The intersection composes with row
visibility. The human table is `ADDRESS DEVICE PARENT OWNER ACCESS`.

#### Scenario: parent selects direct children

- **GIVEN** a device root and a grandchild
- **WHEN** a caller lists with `parent=device://local`
- **THEN** the root and the grandchild are absent and the direct children are present

### Requirement: Sandbox show uses one escaped address segment

`GET /v1/device-sandboxes/{address}` MUST be the only way to read one address.
The address contains `/` and MUST be sent as one `url.PathEscape`d path
segment; the server MUST decode it back to the full address before the store
read.

#### Scenario: escaped address round trip

- **WHEN** the CLI requests `/v1/device-sandboxes/sandbox:%2F%2Flocal%2Fsupport`
- **THEN** the handler reads the row for `sandbox://local/support`

### Requirement: Sandbox show projection is bounded

The show document MUST contain the address row, a profile summary when a
durable profile is bound, the three grant groups (projects, bots, sessions),
and the caller's effective access. It MUST NOT publish an absolute host path or
an ENV value. Until an address→profile binding exists (slice 3), `profile` MUST
be `null`; the address row's allow/deny lists MUST NOT be republished as a
profile.

#### Scenario: unbound profile

- **WHEN** a visible address has no bound profile
- **THEN** `profile` is `null` and the row's effective access and grants are still reported

#### Scenario: no host secrets

- **WHEN** a show document is rendered
- **THEN** it contains no absolute host path and no ENV value

### Requirement: Invisible sandbox show is the missing-row answer

An invisible address and a missing address MUST both answer
`404 sandbox_not_found`. The route MUST NOT answer 403 in a way that confirms
an existing but invisible row.

#### Scenario: invisible and missing are indistinguishable

- **GIVEN** an existing sandbox outside the caller's visibility
- **WHEN** the caller shows its address
- **THEN** the answer is `404 sandbox_not_found`, identical to a missing address

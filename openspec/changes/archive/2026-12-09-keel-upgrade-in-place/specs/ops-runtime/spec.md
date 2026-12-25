# ops-runtime delta: keel-upgrade-in-place

## ADDED Requirements

### Requirement: Health publishes the install identity

`GET /v1/health` MUST report the running process's `pid` (unchanged) and, on a
single-user desktop deployment, `homeId` (the absolute, cleaned `KEEL_HOME`)
and `version`. A deployment that is not locally owned MUST omit both. The
endpoint remains unauthenticated and always 200; the two new fields are
optional so an older peer answers the same shape.

#### Scenario: desktop instance
- **WHEN** a `keel start` desktop instance answers `/v1/health`
- **THEN** the body carries `pid`, `homeId` and `version`

#### Scenario: multi-tenant deployment
- **WHEN** a non-desktop deployment answers `/v1/health`
- **THEN** the body has no `homeId`/`version` field

### Requirement: The runtime publishes a graceful stop

`POST /v1/runtime/stop` MUST begin a shutdown drain (SSE streams flush, new
writes answer 503), MUST acknowledge before the process ends, and MUST then
call the host's stop path. It stays reachable during the drain. A deployment
with no stop path MUST answer 501 rather than pretending. A
locally-owned desktop instance MUST accept a loopback caller without
`KEEL_ADMIN_KEY`; every other deployment MUST keep the operator credential
(the route is operator-mode in the permission matrix). The in-app update path
and `POST /v1/runtime/drain` are unchanged.

#### Scenario: desktop upgrade stop
- **WHEN** a loopback caller posts `/v1/runtime/stop` to a desktop instance
- **THEN** the shutdown drain begins, the response is 200, and the process
  drains and exits

#### Scenario: daemon project
- **WHEN** a deployment wires no stop path
- **THEN** the route answers 501

#### Scenario: non-local caller
- **WHEN** a request without the operator key reaches the route on a deployment
  that is not locally owned
- **THEN** it is refused (401/503), never accepted

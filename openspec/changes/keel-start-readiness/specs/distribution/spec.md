# distribution Specification

## ADDED Requirements

### Requirement: First start waits for readiness within a first-run budget

`keel start` MUST wait for `GET /v1/ready` before launching the native client
or opening the browser, using one shared bounded timeout that covers a cold
first run (schema migration and plugin assembly happen after the listener
binds but before the HTTP server accepts, so the endpoint is unreachable in
that window). The wait MUST outlast the old 20-second bound; a server whose
readiness endpoint is still unreachable when the primary bound elapses MUST be
given one additional bounded window instead of losing its client. Only after
the total bound may the wait give up, and then it MUST report the probe URL and
the manual launch/open command. The server MUST keep running in every timeout
case.

#### Scenario: slow first run
- **WHEN** `/v1/ready` refuses connections or times out past the old 20-second
  bound and then answers 200 within the new budget
- **THEN** the native client (or browser) opens without any manual command
  once readiness flips

#### Scenario: listener bound but not serving yet
- **WHEN** a readiness request exceeds the per-probe timeout before the server
  starts accepting
- **THEN** that probe is abandoned and retried, not treated as a final launch
  failure

#### Scenario: still starting at the primary bound
- **WHEN** the primary bound elapses while `/v1/ready` is still unreachable or
  not ready
- **THEN** `keel start` reports that the server is still starting and keeps
  waiting for one additional bounded window
- **AND** opens the client if readiness flips in that window

#### Scenario: never ready
- **WHEN** `/v1/ready` does not answer 200 before the total bound
- **THEN** the message names the probe URL and the manual launch/open command
- **AND** the server process keeps running

#### Scenario: shared bound for both surfaces
- **WHEN** the build has a native client or falls back to the browser
- **THEN** both paths use the same readiness timeout constants

# distribution delta (keel-windows-tray-lnk-launch)

## ADDED Requirements

### Requirement: Relaunch waits out a draining desktop host

`GET /v1/health` MUST include `"draining": true` while a desktop instance is in
its ordered teardown drain and omit it when healthy; the install identity
(`homeId`, `version`) MUST stay present while draining. `keel start`'s
preflight MUST NOT reuse a draining instance: it MUST wait for the instance
to exit and, if the wait succeeds, continue the normal fresh start on the
released address. A wait timeout MUST report the retryable failure and MUST
NOT start a second host against the same address.

#### Scenario: relaunch right after 退出 Keel

- **WHEN** the tray quit has started the host's drain and the user launches
  `Keel.lnk` while the host still answers `/v1/health` with `draining: true`
- **THEN** the preflight waits for the exit instead of launching a client at
  the dying host
- **AND** once the port is released it continues as a fresh start

#### Scenario: drain never completes

- **WHEN** the draining instance does not exit inside the stop timeout
- **THEN** the command reports the retryable failure naming the pid and does
  not install or start a second host

### Requirement: Native launch failure opens the embedded web fallback

When a native client is selected but fails to start (spawn error, or the
client exits at once with an error and opens no window), `keel start` and the
reuse path MUST open the embedded web client in the system browser instead of
leaving the server running with no window. A native client that keeps running
MUST NOT open a browser. The fallback MUST reuse the web payload the binary
already embeds; it MUST NOT embed a wasm runtime into the native client.

#### Scenario: native client fails to spawn

- **WHEN** the native client cannot be launched while the host is healthy
- **THEN** the browser opens the loopback web client served by the host
- **AND** the failure is printed with the launch error

#### Scenario: native client exits immediately

- **WHEN** the reuse path launches a native client that exits at once with an
  error
- **THEN** the browser opens the loopback web client served by the host

#### Scenario: native window keeps running

- **WHEN** the native client launches and stays running
- **THEN** no browser is opened

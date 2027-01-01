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

When a native client is selected but no window opens, `keel start` MUST open
the embedded web client in the system browser on both the first-start and
reuse paths. A running client MUST NOT open a browser, `--no-open` MUST open
nothing, and a readiness timeout MUST NOT run the wait a second time. The
fallback reuses the embedded web payload; it MUST NOT add a wasm runtime to
the native client.

#### Scenario: native client fails to spawn

- **WHEN** the native client cannot be launched while the host is healthy
- **THEN** the browser opens the loopback web client served by the host
- **AND** the failure is printed with the launch error

#### Scenario: native client exits early on the first-start path

- **WHEN** the first-start path launches a native client that exits inside the
  startup settle window (with an error, or cleanly before a window)
- **THEN** the browser opens the loopback web client served by the host
- **AND** the first-start path attaches no native observation to the host exit

#### Scenario: reuse path clean exit is a successful forward

- **WHEN** the reuse path launches a native client that exits 0 inside the
  startup settle window (it forwarded the launch to the existing window)
- **THEN** no browser is opened
- **AND** only a spawn error or an error exit falls back to the browser

#### Scenario: native window keeps running

- **WHEN** the native client launches and stays running
- **THEN** no browser is opened

#### Scenario: readiness timeout

- **WHEN** the server never becomes ready inside the readiness budget
- **THEN** the failure is reported once and the fallback does not wait again

#### Scenario: --no-open

- **WHEN** the launch passes `--no-open`
- **THEN** neither the native window nor the browser is opened

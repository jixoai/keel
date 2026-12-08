# distribution delta: keel-upgrade-in-place

## ADDED Requirements

### Requirement: A downloaded binary never replaces a running instance's runtime

`keel start` (and a bare `keel` on a desktop release) MUST probe the instance
already serving its address through the process's own `/v1/health` before it
touches the runtime directory. The health response MUST report the install
identity (`homeId`: the absolute, cleaned `KEEL_HOME`) and `version` when it
serves a single-user desktop; a deployment that is not locally owned MAY omit
them. There MUST NOT be a second running-instance fact source (no second
lockfile, pidfile or port registry).

Decision order:

- no answer → normal first start;
- same `homeId` and this binary's runtime already installed (source builds
  carry no payload and count as installed) → reuse the instance: report it, open
  its UI, install nothing;
- a different `homeId` → refuse, naming the foreign home;
- same `homeId` and this binary's runtime not installed → the upgrade flow.

#### Scenario: double-click over a running older release

- **WHEN** a downloaded binary starts with no store of its own runtime while an
  older Keel serves the same `KEEL_HOME`
- **THEN** it reports `running` with the old version and pid
- **AND** it does not extract, rename or delete the running instance's runtime
  before the confirmation

#### Scenario: same build started twice

- **WHEN** the same build's runtime is already installed and its instance is
  running
- **THEN** the second run reports `running`, opens the existing UI, and installs
  nothing

#### Scenario: foreign instance

- **WHEN** the answering instance reports a different `homeId`
- **THEN** the start refuses and stops nothing

### Requirement: The upgrade asks, and a non-interactive run refuses

The upgrade MUST ask one explicit confirmation naming the running version, pid
and address, and state that the window closes and the new version starts
after the install. The answer MUST default to No. `--yes` MUST skip the
question. A run without a terminal and without `--yes` MUST refuse and print
the manual sequence (close Keel from the tray, then start again) together with
`--yes`; a host with a native dialog MUST raise the same text and treat an
unanswered dialog as a refusal. Declining, refusing, or failing to ask MUST NOT
stop the instance, extract, rename or delete its runtime.

#### Scenario: non-interactive refusal

- **WHEN** a start has no terminal, no `--yes`, and a live instance for the same
  home
- **THEN** it prints `failed-retryable` with the manual sequence and `--yes`
- **AND** the running instance and its runtime are unchanged

#### Scenario: interactive decline

- **WHEN** the reader answers No at the prompt
- **THEN** nothing is stopped or installed and the output says the instance and
  runtime are unchanged

#### Scenario: `--yes`

- **WHEN** `--yes` is passed
- **THEN** no prompt is shown and the stop/install flow runs

### Requirement: Confirmed upgrade stops, waits for the release, installs, restarts

The confirmed upgrade MUST stop the instance through its runtime control
surface (a shutdown drain), wait for all of: health no longer answering, the
reported pid dead, and the address refusing connections (bounded, with the pid
and retry command in the timeout), then install the runtime, then continue
into this build's start. A running instance whose control surface lacks the
stop route MUST still be stoppable locally by the pid health reports. The stop
MUST be refused for a different `homeId`. A `keel stop` command MUST expose the
same stop/wait contract.

#### Scenario: confirmed upgrade

- **WHEN** the reader confirms, or `--yes` is passed
- **THEN** the output shows `running`, `waiting-for-exit`, `installing`,
  `success` in order
- **AND** the new version starts and `/v1/health` reports it

#### Scenario: the old process does not exit

- **WHEN** the pid is still alive after the bounded wait
- **THEN** the upgrade reports `failed-retryable` naming the pid and the retry
  command and does not install

#### Scenario: older peer without the stop route

- **WHEN** the answering instance has no `POST /v1/runtime/stop`
- **THEN** the upgrade stops it through the pid `/v1/health` reported

### Requirement: A runtime lock is diagnosable and the old tree survives

When moving the old runtime aside fails because a file is open, the rename
MUST be retried a bounded number of times (a native client may still be
exiting), and a final failure MUST name the directory, the rename target and
the holding pids with their image paths where the platform can report them.
The old tree MUST NOT be deleted on either a failed move or a failed install;
the previous generation MUST remain at `<runtime-dir>.previous` for rollback,
and rerunning the same command MUST resume once the holder exits.

#### Scenario: locked client on Windows

- **WHEN** `client/Keel.exe` is open by another process and the rename fails
- **THEN** the error names the directory, the target and `pid <n> (<image>)`
- **AND** `client/` and the staged new tree are left as they were

#### Scenario: the lock is released during the retry

- **WHEN** the holding process exits inside the bounded retry window
- **THEN** the install succeeds without a second command

#### Scenario: retry after the holder is closed

- **WHEN** the failed command is rerun after the holder exits
- **THEN** the install completes and the previous tree is at
  `<runtime-dir>.previous`

### Requirement: The desktop window owns the server

The native client's exit and `POST /v1/runtime/stop` MUST both end the desktop
server through the same drain a SIGTERM uses, so closing the window cannot
leave a headless process holding the runtime directory. The in-app update
stages, replaces and relaunches exactly as before.

#### Scenario: window closed

- **WHEN** the user picks 退出 Keel from the tray
- **THEN** the server drains and exits and releases the runtime directory

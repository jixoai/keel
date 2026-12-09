# agent-execution

## ADDED Requirements

### Requirement: A SQLite desktop run completes through the real fork and policy seams

On the embedded SQLite backend (`keel start` / desktop-local profile), an agent
run MUST read its fork origin and its effective checkpoint policy from the
tenant file instead of a fail-closed Store refusal. The runner MUST receive the
parent ledger prefix when the session has a fork fact, and the attempt MUST be
able to proceed to the provider call. A completed run MUST commit
`assistant.message` and `run.finished` with the repository's success status
`done` (`kernel.RunSummaryDone`), not a provider-less failure. The success
vocabulary MUST NOT be renamed to `success`; existing clients and the event
contract use `done`.

The path MUST be covered by an automated regression that wires the real SQLite
store, `kernel.NewSQLite`, `ForkPrefixes`, `CheckpointPolicies` and the agent
worker together, and by a runnable end-to-end script that starts the real
`keel` binary with an isolated `KEEL_HOME`, a dynamic loopback port and no model
credentials (the deterministic fake provider).

#### Scenario: forked child with an override runs to completion

- **WHEN** a child session has a recorded fork origin and a stored checkpoint
  policy override, and its input is claimed by the worker on SQLite
- **THEN** the provider receives the parent prefix
- **AND** the worker commits `assistant.message`
- **AND** `run.finished` reports `status:"done"` with `stopReason:"end_turn"`

#### Scenario: zero-config desktop binary

- **WHEN** `keel start` runs with an isolated `KEEL_HOME` and no model credentials
- **THEN** the server uses the fake provider
- **AND** `POST /v1/sessions` (`botId:"owner"`) followed by `POST .../input`
  produces `assistant.message` and `run.finished status:"done"`
- **AND** the log contains no SQLite `does not implement QueryRow`, fork-prefix
  or checkpoint-policy failure

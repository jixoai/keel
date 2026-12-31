# Shell-host-exec delta (keel-composer-model-context-access)

## ADDED Requirements

### Requirement: Host-exec guardian honours the session access mode

The session bash host-exec guardian MUST read the authority (parent) session's
`accessMode` before opening a durable decision. `full` MUST allow the command
without a question and audit the auto-allow with the mode; `ask` and `auto`
MUST open the human decision as before. Deny rules are evaluated before the
guardian and still refuse in every mode.

#### Scenario: full mode runs without a human decision

- **WHEN** the authority session's mode is `full` and a guardian rule matches a
  command
- **THEN** the command runs without opening a decision row
- **AND** the audit record names the access-mode auto-allow

#### Scenario: ask mode still asks

- **WHEN** the mode is `ask`
- **THEN** the durable decision and its timeout/deny semantics are unchanged

#### Scenario: deny wins in every mode

- **WHEN** a deny rule matches in `full` mode
- **THEN** the command is refused and no guardian decision or auto-allow occurs

# agent-execution delta (keel-mcp-apps-sqlite)

## ADDED Requirements

### Requirement: A recovered tool call dedupes its committed start fact

Recovery re-executes an unresolved tool call after a crash (tool execution is
at-least-once). Before committing `tool.started`, the runner MUST check whether
the crashed attempt already committed the start fact for that `toolCallId`; if
present, the replay MUST reuse it and MUST NOT commit a second `tool.started`
with the successor attempt's identity (which the kernel rejects as a
same-key/different-content conflict and would abort the recovered call).

#### Scenario: crash after start before result

- **WHEN** the crashed attempt committed `tool.started` for a call and released
  the run before `tool.result`
- **THEN** the successor executes the call and commits exactly one
  `tool.result`
- **AND** the log still contains exactly one `tool.started` (the crashed
  attempt's original row)

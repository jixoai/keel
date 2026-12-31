# Chat-surface delta (keel-composer-model-context-access)

## ADDED Requirements

### Requirement: Run summary carries the latest context token count

`parseRunFinished`, `RunSummary` and the conversation projection MUST carry the
latest provider-reported context size additively as
`runSummary.contextTokens` (from the `run.finished` payload's `context.tokens`,
which the server computes as input + output + cache read + cache write; the
client falls back to a `tokens.context` number or the last completed assistant
answer's usage context tokens when a payload omits it). An error/aborted
answer's usage is not a usable context measurement and MUST NOT advance the
size. The field MUST be absent when no run reported a context size; it MUST NOT
be defaulted to zero, and existing `runSummary` fields MUST stay unchanged.

#### Scenario: context tokens survive projection

- **WHEN** a `run.finished` payload carries `context: {"tokens": 1640, "messages": 6}`
- **THEN** the projected turn's `runSummary.contextTokens` is 1640

#### Scenario: absent stays absent

- **WHEN** a `run.finished` payload carries no context size and no assistant
  usage exists
- **THEN** `runSummary.contextTokens` is absent, not 0

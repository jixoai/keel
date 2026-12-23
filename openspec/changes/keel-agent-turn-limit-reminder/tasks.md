# Tasks: keel-agent-turn-limit-reminder

> Issue: jixoai/keel#600. Base: `main` @ `4b2d5efcb`.

## 1. Default unlimited turns

- [x] 1.1 `internal/agent/runner.go`: `NewRunner` defaults `MaxTurns: 0`;
  document 0 = unlimited, positive = hard cap, `StopReasonMaxTurns` unchanged.
- [x] 1.2 `internal/host/config.go` + `internal/servicehost/services.go` +
  `docs/LOADOUT.md`: document `agent.maxTurns` omitted/0 = inherited default
  (0 = unlimited), positive = explicit cap; validation stays `>= 0`; servicehost
  positive override unchanged.
- [x] 1.3 `internal/agentloop`: `DefaultMaxTurns = 0` (0 = unlimited) and update
  `stopAfterTurn`, README and pi/equivalence tests.
- [x] 1.4 Tests: 12-turn fake-provider run completes by default without
  `max_turns`; `MaxTurns: 3` stops at 3 with `max_turns`; `MaxTurns: 0` does
  not fall back to 8; servicehost positive tenant override reaches the runner;
  host config merge/validate semantics.

## 2. Repeat-tool advisory detector

- [x] 2.1 `internal/supervisor`: `GuardrailPolicy` repeat-tool fields, defaults
  (`repeatToolReminder=true`, thresholds `[3,5,8]`, preview 500, empty
  include/exclude/restart), `Validate()` fail-loud rules, TOML/JSON/env
  overrides, `GuardrailsFromEnvironment`/`PolicyFromEnvironment` errors;
  `DefaultGuardrails` `DuplicateCallLimit: 0` (hard block opt-in).
- [x] 2.2 `internal/agenttool`: additive `ObserveToolResult` callback in
  `ToolExecutorConfig`, invoked once per finalized batch in source order for
  every call (executed and short-circuited); cannot alter result.
- [x] 2.3 `internal/agent/repeat_tool.go`: canonical JSON arguments, wildcard
  matching, threshold validation, chain state machine (restart-after success
  delete, failed counts, untracked transparent, different call resets,
  exact-match only, exact thresholds), gentle/detailed reminder texts,
  preview truncation suffix, `guardrail.tripped` advisory fact commit
  (`trigger=repeat_tool_call`, `outcome=advisory`, source attribution).
- [x] 2.4 `internal/agent/steering.go` + `runner.go`: per-attempt detector wired
  into `guideFeed`; steering poll delivers queued reminders as synthetic
  `user`-role messages after tool results and resets the chain when a new guide
  user message is delivered; policy validated/failed loud at attempt start.
- [x] 2.5 Tests: all chain semantics, config validation (empty, <2, duplicate,
  preview), wildcard patterns, audit fact fields, fake-provider loop proving
  reminders appear at 3/5/8, no reminders elsewhere, run continues past 8
  duplicate calls, tool results intact, and default `DuplicateCallLimit: 0`
  does not block at 4 while explicit opt-in still blocks.

## 3. Docs and verification

- [x] 3.1 Update `docs/LOADOUT.md` (maxTurns + guardrail/repeat-tool policy and
  env keys), `docs/HARNESS.md` + event docs for the advisory
  `guardrail.tripped` outcome, and `internal/agentloop/README.md`.
- [x] 3.2 `go test ./internal/agent/... ./internal/supervisor/... ./internal/host/...
  ./internal/servicehost/... ./internal/agenttool/... ./internal/agentloop/...`;
  `go vet ./...`; `gofmt`.
- [x] 3.3 `openspec validate keel-agent-turn-limit-reminder --strict`.
- [x] 3.4 Commit with marker, push branch, open PR against `main` (no merge/tag).

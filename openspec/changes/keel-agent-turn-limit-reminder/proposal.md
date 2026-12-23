# Proposal: keel-agent-turn-limit-reminder

> Issue: jixoai/keel#600 (Owner 2026-12-23). Base: `main` @ `4b2d5efcb`.
> Two coupled behavior changes: default unlimited turns, and an advisory
> repeat-tool-call detector modeled on dsh `@deepseek-ai/dsh-repeat-tool-reminder`.

## Why

Owner report (2026-12-23): the default `max_turns` is too low — a run stops soon
after starting — and a model stuck in an identical tool loop should be nudged
out of it by an intelligent detector instead of a low unconditional cap.

Verified on `origin/main` `4b2d5efcb`:

- `internal/agent/runner.go:508` sets `MaxTurns: 8`; `runner.go:1205` stops the
  loop at `turns >= r.MaxTurns` and labels the attempt `max_turns`
  (`runner.go:631-634`, `:1615-1616`).
- `agent.maxTurns` in the tenant document (`internal/host/config.go:116`, merge
  `:541`, validation `:662-664`) uses `int` + `pickInt`: omitted/0 inherits the
  deployment default (formerly 8), so `0` could not express "unlimited".
  `internal/servicehost/services.go:803-804` only overrides a positive value.
- The existing hard guard (`internal/supervisor/policy.go:346-352`,
  `internal/agent/guardrails.go:164-193`) blocks the 4th identical consecutive
  call (`DuplicateCallLimit: 3`). It blocks instead of advising, and stops a
  legitimate repeat at four calls.

## What Changes

- **Unlimited by default.** `NewRunner` sets `MaxTurns: 0` and `0` means no turn
  cap (`> 0` keeps the existing hard cap and `StopReasonMaxTurns`). The tenant
  document keeps `agent.maxTurns` as `>= 0`: omitted/0 = inherited deployment
  default (now 0 = unlimited), positive = explicit hard cap. `agentloop`
  (`DefaultMaxTurns`) and `docs/LOADOUT.md` follow the same contract.
- **Repeat-tool-call advisory detector (built in, default on).** Per attempt,
  observe model-direct tool calls in order keyed by `(tool name, canonical JSON
  arguments)`. Thresholds default `[3, 5, 8]`; the first configured threshold
  emits the gentle reminder, later thresholds emit the detailed reminder with
  tool name, consecutive count, and canonical arguments capped to
  `argumentsPreviewChars` (default 500, suffix `… (+N more chars)`). The chain
  semantics match dsh: excluded/not-included calls are transparent; successful
  `restartCountAfter` calls clear the chain without counting while failed calls
  count normally; denied/failed calls count; a different tracked call resets the
  count to 1; only exact canonical matches count; chains are per attempt and a
  new user message (guide) resets the chain; reminders fire only at exact
  thresholds and stop past the highest threshold.
- **Seam (chosen):** `agenttool.ExecuteToolCalls` reports every finalized call
  once per batch, in source order, through a new observation-only
  `ToolExecutorConfig.ObserveToolResult` callback (executed and
  short-circuited unknown/validation/blocked/aborted calls; nested `RunToolCall`
  calls are not reported). A reminder is queued on the attempt's `guideFeed` and
  the loop's existing steering poll injects it as a synthetic `user`-role
  message after all sibling tool results, before the next provider request — the
  tool result stays intact and the model sees the reminder in the next request.
  Each reminder also commits an existing `guardrail.tripped` system fact
  (`trigger: repeat_tool_call`, `outcome: advisory`, tool/count/threshold/tier,
  argument sha256 and bounded preview) so it is durable and attributable without
  a new event kind. Chains are in-memory per attempt (a resumed attempt starts
  fresh, matching dsh's documented limitation); the ledger fact is the audit
  record.
- **Config / fail loud.** `GuardrailPolicy` gains `repeatToolReminder` (default
  true), `repeatToolThresholds`, `repeatToolInclude`, `repeatToolExclude`,
  `repeatToolRestartAfter`, `repeatToolArgumentsPreviewChars`, readable from the
  `[guardrails]` policy document (JSON/TOML) and `KEEL_GUARDRAIL_REPEAT_*` env
  overrides. Empty explicit thresholds, values below 2, duplicates, or a preview
  cap below 1 fail validation (`Policy.Validate`, `LoadPolicy`, and the runner's
  per-attempt policy resolution) instead of silently falling back.
- **Hard duplicate guard yields by default.** `DefaultGuardrails` sets
  `DuplicateCallLimit: 0` (disabled); a positive value remains an explicit
  config/env opt-in (`duplicateCallLimit` / `KEEL_GUARDRAIL_DUPLICATE_LIMIT`).
  `ConsecutiveFailureLimit` (5) and `CallTimeout` (10m) are unchanged.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `supervision`: "护栏与升级阶梯" now says the default repeat-tool guard is an
  advisory reminder at 3/5/8 (configurable, `guardrail.tripped` fact) and the
  hard duplicate block is opt-in; the "重复调用被提醒" scenario reflects
  advisory behavior.
- `agent-execution`: adds the default-unlimited turn contract and explicit
  `agent.maxTurns` cap semantics.

## Impact

- `internal/agent`: `runner.go` default/validation/feed wiring, new
  `repeat_tool.go`, `guardrails.go` fact-commit extraction, `steering.go`
  reminder delivery + user-message chain reset; tests for turn cap, detector
  chain semantics, and a fake-provider loop proving reminders appear at 3/5/8
  and the run continues past 8 identical calls.
- `internal/agenttool`: additive `ObserveToolResult` observation hook in
  `ToolExecutorConfig`, invoked by `ExecuteToolCalls` (cannot alter results).
- `internal/supervisor`: repeat-tool policy fields, defaults, validation,
  env overrides, and `GuardrailsFromEnvironment` error return.
- `internal/agentloop`: `DefaultMaxTurns` becomes 0 (unlimited), docs/tests.
- `internal/servicehost`, `internal/host`, `cmd/keel`: policy error propagation
  and `maxTurns` comments/override stay aligned.
- Docs: `docs/LOADOUT.md` (`agent.maxTurns` and guardrail/repeat-tool policy),
  `docs/HARNESS.md` / event docs for the `guardrail.tripped` advisory fact.
- No new kernel event kind; `guardrail.tripped` already exists (system lane).

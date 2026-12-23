# Design — keel-agent-turn-limit-reminder

## 1. Baseline (verified on origin/main `4b2d5efcb`)

- `internal/agent/runner.go:508` `MaxTurns: 8`; loop stop check at
  `runner.go:1205` `if r.MaxTurns > 0 && turns >= r.MaxTurns`; stop reason
  `StopReasonMaxTurns = "max_turns"` at `:631-634`; summary assignment `:1615`.
- `internal/host/config.go:116` `AgentConfig.MaxTurns int` (`json:"maxTurns,omitempty"`),
  merge `:541` `pickInt(defaults.Agent.MaxTurns, tenant.Agent.MaxTurns)`
  (tenant 0 inherits), validation `:662-664` `>= 0`.
- `internal/servicehost/services.go:803-804` overrides `runner.MaxTurns` only
  when `cfg.Tenant.Agent.MaxTurns > 0`.
- Existing hard guard: `internal/supervisor/policy.go:346-352`
  `DuplicateCallLimit: 3`, `ConsecutiveFailureLimit: 5`, `CallTimeout: 10m`;
  `internal/agent/guardrails.go:164-193` blocks the call past the limit and
  trips `KindGuardrailTripped` (`trigger: "duplicate_call"`, outcome `blocked`).
- `internal/agent/steering.go` `guideFeed.poll` is the loop's
  `GetSteeringMessages`; `internal/loop/loop.go:631-700` polls it after every
  completed turn and injects returned messages before the next provider
  request (after all tool results).
- `internal/agenttool/batch_executor.go` `ExecuteToolCalls` receives every
  finalized result (executed and short-circuited prepare failures) in source
  order, returning them after the batch completes. `RunToolCall` (nested/PTC
  calls) uses its own prepare/execute path and never passes through
  `ExecuteToolCalls`.

## 2. Default unlimited turns

- `NewRunner(..., MaxTurns: 0)`; `runner.go` keeps `if r.MaxTurns > 0 && turns >= r.MaxTurns`.
  So `0` = unlimited, positive = hard cap, `maxTurns` stop reason unchanged.
- Tenant config: `agent.maxTurns` stays `int >= 0`, `pickInt` unchanged:
  omitted/0 means inherit the deployment default; the shipped deployment default
  is 0 = unlimited; any positive value is the explicit cap.
  `servicehost` keeps `if cfg.Tenant.Agent.MaxTurns > 0`.
- `internal/agentloop.DefaultMaxTurns = 0`; `stopAfterTurn`: `max <= 0` disables
  the cap and leaves only the caller hook; positive remains a hard cap.
- Tests: runner 12-turn fake-provider script completes with default and
  `stopReason=end_turn`, `MaxTurns=3` stops at 3 with `max_turns`, `MaxTurns=0`
  is not silently 8; servicehost positive tenant override sets runner cap.

## 3. Repeat-tool remonder semantics (dsh `@deepseek-ai/dsh-repeat-tool-reminder`)

Source of truth: dsh package README + `src/index.ts` (extracted at implementation
time from `@deepseek-ai/dsh`; summary below is self-contained).

### Configuration (`GuardrailPolicy` + env)

| Field | JSON/TOML key | Env | Default |
|---|---|---|---|
| enabled | `repeatToolReminder` | `KEEL_GUARDRAIL_REPEAT_REMINDER` | `true` in `DefaultGuardrails` (zero struct = off) |
| thresholds | `repeatToolThresholds` | `KEEL_GUARDRAIL_REPEAT_THRESHOLDS` (`3,5,8`) | `[3, 5, 8]` |
| include | `repeatToolInclude` | `KEEL_GUARDRAIL_REPEAT_INCLUDE` | empty = every tool |
| exclude | `repeatToolExclude` | `KEEL_GUARDRAIL_REPEAT_EXCLUDE` | empty |
| restart after | `repeatToolRestartAfter` | `KEEL_GUARDRAIL_REPEAT_RESTART_AFTER` | empty |
| preview chars | `repeatToolArgumentsPreviewChars` | `KEEL_GUARDRAIL_REPEAT_ARGUMENTS_PREVIEW_CHARS` | `500` |

`*`-wildcard patterns are anchored regexes over tool names. Validation is
fail-loud (`Policy.Validate`, `PolicyFromEnvironment`, runner attempt start):
explicit empty thresholds (`[]`), any threshold < 2, duplicates, or preview < 1
are errors. `nil` thresholds select defaults; `nil` preview selects 500.
Patterns matching no tool are legal.

### Chain semantics

Per attempt (per agent/run), one chain `{key, count}` where
`key = toolName NUL canonicalArguments`, canonical = JSON value domain
(`json.Unmarshal` into `any`, maps sorted by `encoding/json`, arrays preserved,
non-HTML-escaped re-encode, negative zero normalized) with raw-string fallback
for malformed argument JSON.

For every model-direct attempt (including blocked/validation-failed calls):
1. If `!isError` and tool matches `restartCountAfter`: delete chain, do not
   count (checked before include/exclude). Failed/denied restart calls continue
   through the normal chain.
2. If tool is not tracked (include non-empty and no match, or exclude match):
   transparent — neither count nor reset.
3. Canonicalize arguments; same key as chain → `count+1`, otherwise reset to 1.
4. If `count` equals a configured threshold (after sorting): first threshold
   emits the gentle reminder; later thresholds emit the detailed reminder naming
   tool, consecutive count and the canonical preview. Past the highest threshold
   the chain is silent. No reminders at non-threshold counts.

A new user message (guide input consumed by the attempt) resets the chain. A new
attempt (including a resumed session) starts with a fresh chain; this is
in-memory only like dsh. Nested `RunToolCall` calls are not observed.

### Delivery seam (chosen)

- `agenttool.ToolExecutorConfig.ObserveToolResult` (new, observation-only):
  `ExecuteToolCalls` calls it once per batch after every call is finalized, in
  source order (so parallel calls are observed deterministically), covering
  executed calls and short-circuited (unknown/validation/blocked/aborted)
  failures; it cannot alter the result. `RunToolCall` does not invoke it.
- Runner creates one `repeatToolDetector` per attempt when
  `policy.RepeatToolReminder` is on (audit fields: committer, scope, lease epoch,
  config hash/revision, logger, now).
- `observe` advances the chain on the loop goroutine (inside
  `ExecuteToolCalls`), enqueues a reminder `agentcore.UserMessage` on the
  detector, and commits a `guardrail.tripped` system fact:
  `trigger: "repeat_tool_call"`, `outcome: "advisory"`,
  `detail: tool %q was called with identical arguments N times in a row`,
  fields `tool/toolCallId/count/threshold/tier/argumentsSha256/argumentsPreview/source:"repeat-tool-reminder"`,
  key `<sessionId>:repeat_tool_call:<epoch>:<ordinal>`.
  A failed audit commit logs and still delivers the reminder (advisory must not
  break the run).
- `guideFeed` (the loop's `GetSteeringMessages`) drains pending reminders at the
  post-turn drain point and returns them as synthetic `user`-role messages; when
  a real guide input is found it is appended after reminders and the detector
  chain is reset. The loop injects returned messages after all sibling tool
  results and before the next provider request; the tool result event stays
  intact. The synthetic message is in-attempt context only (not a ledger
  transcript message), exactly matching dsh's in-memory chain design; the
  `guardrail.tripped` event is the durable, source-attributed audit record.
  Assistant `inputSeqs` therefore only lists real user.message seqs.
- No new kernel event kind, no transcript-message schema change, no client
  change.

### Default hard-guard relationship

`DefaultGuardrails` sets `DuplicateCallLimit: 0` (disabled) so the default is
advisory only; `DuplicateCallLimit > 0` (policy JSON/TOML or
`KEEL_GUARDRAIL_DUPLICATE_LIMIT`) remains the explicit opt-in hard block with
the existing `duplicate_call` behavior/tests. `ConsecutiveFailureLimit` and
`CallTimeout` defaults are unchanged.

## 4. Error policy

- Invalid repeat-tool policy: `Policy.Validate()` returns an error; `LoadPolicy`
  returns it; `GuardrailsFromEnvironment` returns `(policy, error)`; the runner
  resolves/validates the attempt policy before any model work and fails the
  attempt with the validation error instead of silently defaulting.
  `cmd/keel`'s policy reader forwards the `LoadPolicy` error to the runner.
- Runtime audit commit failure is logged and non-fatal (same as existing
  `runGuard.trip`).

## 5. Verification

- Unit: canonicalization (key order/nesting/whitespace/numbers/invalid JSON),
  wildcard matching, threshold validation/defaults, chain semantics (all rules
  above), reset on user message, per-instance independence, preview suffix,
  `guardrail.tripped` audit fields, `ObserveToolResult` observes blocked and
  executed calls without altering results.
- Loop: fake-provider script with 10 identical tool calls (in-memory kernel)
  proves the provider request transcripts contain the gentle reminder after
  call 3, detailed at 5 and 8, no reminders at 4/6/7/9, run continues past 8 and
  ends `end_turn`; 10 tool.result events remain intact; three advisory
  `guardrail.tripped` facts committed.
- Turn cap: default 12-turn run completes (no `max_turns`); explicit
  `MaxTurns: 3` stops at 3 with `max_turns`; servicehost positive override and
  zero/default behavior.

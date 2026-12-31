# Proposal: keel-native-web-search

## Why

Owner feedback 2026-12-31 (issue `jixoai/keel#761`): "模型应该原生支持搜索；参考
ZCode 的实现 + models-json 数据；还是没做好". OwnerBot's promise is to operate
Keel end to end; provider-native web search is a prerequisite capability.

Verified at `origin/main` `866e182e3` (v0.40.0), re-checked after rebase onto
`d91fefb2a`:

- `internal/modelcfg` carries `properties.supportsNativeWebSearch`, and the CSV
  catalog maps only the single `capabilities.webSearch` cell
  (`internal/modelcfg/csv_config.go:47-49`). The pinned CSV has 113 `webSearch=true`
  rows, 587 empty rows, no `supportedParameters`, no `pricing.raw`. Models the
  models-json row omits (for example `claude-sonnet-4-5` in the built-in
  provider catalog, `claude-opus-4.7-fast`, `gemini-decision-*`) stay false even
  where the provider protocol exposes native search (Anthropic server tools,
  OpenAI Responses `web_search`, Google grounding, Perplexity sonar).
- `internal/agent/model.go:64` and `internal/servicehost/models.go:489` copy
  `SupportsNativeWebSearch` into the attempt properties, but **no provider
  driver sends a native search tool or parameter**: `openAICompatDriver`
  (`providers.go`), `anthropicCompatDriver` (`providers.go`) and
  `responsesDriver` (`responses.go`) have no `web_search_options`,
  `web_search`/`web_search_preview`, or `web_search_20250305` encoding, no
  result/citation parsing, and no search usage counter. The flag is decorative.
- The existing web settings editor checkbox ("原生联网搜索",
  `web/src/weights/settings/screen.tsx:6451`) writes a per-model rule but has no
  runtime effect.
- `plugins/keel.web-search` is the only search implementation; it is an
  optional sidecar and must stay the explicit model-tool fallback, not a second
  automatic path.

## What changes

1. **Capability inference with evidence.** New `internal/modelcfg` evidence
   rules derive `supportsNativeWebSearch` from: the CSV `capabilities.webSearch`
   cell; `capabilities.supportedParameters` containing `web_search_options` /
   `web_search` / `web_search_preview`; `pricing.raw.openrouter.web_search`
   present and positive; and known native-search protocol/model families
   (Anthropic `claude-*` on `anthropic-messages`, OpenAI `gpt-4o/gpt-4.1/gpt-5/*`
   families on `openai-responses` plus dedicated `*-search-*` names on Chat
   Completions, OpenRouter's `openrouter:web_search` server tool, Perplexity
   `sonar*`). The rules are a per-wire whitelist: a CSV `webSearch=true` row for
   a vendor whose own API offers search (Google grounding, xAI live search,
   Moonshot, Meta) stays false on Keel's Chat Completions/Responses/Anthropic
   wires because the driver has no encoding for it. Exact user rules (settings
   checkbox / `providerModelRules`) remain the manual override and win; an
   override that reaches a driver unable to encode it fails closed with a typed
   `ErrNativeWebSearchUnsupported`. A catalog report returns per-rule evidence
   counts.
2. **Real provider-native search on every text wire.**
   - Chat Completions: `web_search_options`; parse `url_citation` annotations
     and search usage counters.
   - OpenAI Responses: `tools: [{type:"web_search"}]`; parse `web_search_call`
     output items, `url_citation` annotations, usage
     `server_tool_use_details.web_search_requests`.
   - Anthropic Messages: server tool `{"type":"web_search_20250305",
     "name":"web_search","max_uses":8}`; parse `server_tool_use`,
     `web_search_tool_result` (`web_search_result` / error), `citations_delta`
     (`web_search_result_location`), and `usage.server_tool_use.web_search_requests`;
     replay server tool blocks verbatim (encrypted content preserved) on later
     turns.
   Results/citations/sources land in the assistant message as a durable
   `webSearch` content block plus text citations. Unsupported models requested
   explicitly fail closed with a typed error rather than silently dropping the
   flag.
3. **Usage ledger.** `agentcore.Usage.WebSearchRequests` flows through the
   usage stream, ledger (`web_search_requests`, tenant schema v36; v35 is #745 access_mode), and admin
   usage totals. Pricing stays a contract concern (`pricing.raw.openrouter.web_search`
   surfaced via the model view).
4. **Switch and default.** Tenant `agent.nativeWebSearch` (config.toml
   `[agent]`, admin tenant document at boot, runtime env) plus per-selection
   `nativeWebSearch` (session control) override. Default-on is endpoint-scoped:
   first-party vendor endpoints (api.openai.com, api.anthropic.com,
   api.perplexity.ai) enable it when the model declares support; gateway/proxy/
   local endpoints (including OpenRouter) default OFF and need an explicit
   tenant or selection opt-in (no billable searches on a gateway without
   consent). Explicit `true` on an
   unsupported model/wire fails closed (typed driver error + resolver issue).
   The settings model-editor checkbox has runtime effect through this path.
4b. **Replay gating and cross-wire isolation.** Search history is replayed only
   when the current request has native search enabled and carries the matching
   tool: Responses `web_search_call` items replay before the assistant message
   while the `web_search` tool is mounted; Anthropic `server_tool_use` /
   `web_search_tool_result` blocks and `encrypted_index` citations replay while
   the `web_search_20250305` tool is mounted; a disabled request (tenant off,
   selection false, unsupported model) strips them. Anthropic accepts only
   `Provider=="anthropic"` server blocks; a Responses `web_search_call` from an
   earlier model never leaks into an Anthropic request.
5. **Sidecar boundary.** Native search is provider-executed and automatic; the
   `keel.web-search` sidecar remains an explicit model tool (`keel_web-search_search`)
   for models without native support or when native is disabled. Keel never
   auto-invokes the sidecar when native is active, so one request never sends
   both paths.

## Out of scope

- Web/MCP fetch (`keel.web`), page content extraction, or new UI screens; the
  settings checkbox and existing model editor are the only UI touchpoints
  (none rewritten). Follow-up: the web client's wire `ContentBlock` does not
  yet render the durable `webSearch` block/citations in the conversation
  (search results are persisted and returned by events; rendering belongs to
  the UI lane).
- models-json repository changes; the inference works from the pinned snapshot
  fields and records the upstream schema proposal in #761.
- Non-text wires (image/video/realtime) and provider-native search on those.

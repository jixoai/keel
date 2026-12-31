# agent-execution delta (keel-native-web-search)

## ADDED Requirements

### Requirement: Provider-native web search encoding and decoding

When enabled for a supporting model, each text wire MUST send its native search
construct (Chat Completions `web_search_options`; OpenRouter
`openrouter:web_search`; Responses `web_search`; Anthropic
`web_search_20250305`). Decoders MUST surface results/citations as `webSearch`
content plus text citations and `Usage.WebSearchRequests`. Unsupported model or
wire MUST fail closed with a typed error.

#### Scenario: fixture SSE carries search results

- **WHEN** a fixture SSE stream returns search results, citations and search
  usage for any supported wire
- **THEN** the terminal assistant message carries the webSearch block, source
  list, citations and `Usage.WebSearchRequests`
- **AND** the usage ledger records `web_search_requests`

#### Scenario: unsupported model refuses

- **WHEN** a session explicitly enables native search on a model whose
  resolved capability is false
- **THEN** the attempt fails with a typed unsupported-native-search error
  naming the model

### Requirement: Native search switch, default and sidecar boundary

Native search MUST be controllable per tenant (`agent.nativeWebSearch`) and per
selection (`nativeWebSearch`), defaulting to enabled only when the model
declares support (`false` otherwise). Explicit `false` MUST disable it. When
native search is active, Keel MUST NOT also auto-invoke the `keel.web-search`
sidecar; the sidecar stays the explicit model-tool fallback.

#### Scenario: default on for supported model

- **WHEN** a model declares `supportsNativeWebSearch=true` and neither the
  tenant nor the selection sets a switch
- **THEN** the request carries the wire's native search construct exactly once

#### Scenario: disabled removes the construct

- **WHEN** the selection sets `nativeWebSearch:false` for a supported model
- **THEN** the request carries no native search parameter or tool

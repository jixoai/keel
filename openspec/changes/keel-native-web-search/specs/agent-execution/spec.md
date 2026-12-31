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
selection (`nativeWebSearch`). Default-on is endpoint-scoped: a first-party
endpoint enables it when the model declares support; a gateway/proxy/local
endpoint MUST default off and require an explicit tenant or selection opt-in.
Explicit `false` MUST disable it. When native search is active, Keel MUST NOT
also auto-invoke the `keel.web-search` sidecar; the sidecar stays the explicit
model-tool fallback.

#### Scenario: default on for supported model

- **WHEN** a model declares `supportsNativeWebSearch=true` and neither the
  tenant nor the selection sets a switch
- **THEN** the request carries the wire's native search construct exactly once

#### Scenario: disabled removes the construct

- **WHEN** the selection sets `nativeWebSearch:false` for a supported model
- **THEN** the request carries no native search parameter or tool


### Requirement: Replay gating and cross-wire isolation

Search history MUST be replayed only while the current request has native
search enabled and carries that wire's tool. A disabled or unsupported request
MUST strip replay blocks and replayable citations. Anthropic replay MUST accept
only blocks recorded by the Anthropic wire (`server_tool_use`,
`web_search_tool_result`); blocks from another wire MUST NOT enter the request.

#### Scenario: disabled request strips history search blocks

- **WHEN** native search is disabled (tenant switch, selection `false`, or an
  unsupported model) and the transcript contains earlier search blocks
- **THEN** the request carries neither the native tool nor the replay blocks or
  `encrypted_index` citations

#### Scenario: cross-wire switch does not leak blocks

- **WHEN** an earlier Responses turn recorded a `web_search_call` and the next
  turn runs on an Anthropic model
- **THEN** the Anthropic request contains no `web_search_call` block

# agent-execution delta (keel-native-search-777)

## ADDED Requirements

### Requirement: Native search usage falls back to block count

Anthropic Messages decoding MUST count provider-native web search calls from
the usage field when present, and fall back to counting `server_tool_use`
(name `web_search`) or `web_search_tool_result` blocks when the gateway omits
`usage.server_tool_use.web_search_requests`; the two sources MUST NOT be summed.
Selection overlay MUST inherit the tenant document's `nativeWebSearch` flag
only onto the tenant's own model; another model MUST keep its own capability.

#### Scenario: gateway omits the usage counter

- **WHEN** an Anthropic SSE stream carries a `server_tool_use` (`web_search`)
  block and a `web_search_tool_result` block but no
  `usage.server_tool_use.web_search_requests`
- **THEN** the terminal assistant message reports `Usage.WebSearchRequests`
  equal to the number of search calls
- **AND** the usage ledger row records that non-zero count

#### Scenario: usage field wins without double counting

- **WHEN** the stream reports `usage.server_tool_use.web_search_requests` = 2
  and also carries two `server_tool_use` blocks
- **THEN** `Usage.WebSearchRequests` is 2, not 4

#### Scenario: switching away from the tenant default model

- **WHEN** the tenant selection sets `nativeWebSearch:true` and a request names
  a different model (for example a gateway model without native support)
- **THEN** the resolution does not inherit the tenant flag onto that model and
  the request fails closed only if the caller itself asked for native search

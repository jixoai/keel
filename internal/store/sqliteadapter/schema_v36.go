package sqliteadapter

// tenantSchemaV36 adds web_search_requests to usage_ledger (issue #761):
// provider-native web search call counts reported by the provider
// (Anthropic usage.server_tool_use.web_search_requests, OpenAI Responses
// server_tool_use_details.web_search_requests). It is a counter like
// reasoning_tokens: non-negative, zero when the provider reports none.
//
// v35 (#745) is sessions.access_mode; this migration chains after it.
var tenantSchemaV36 = []string{
	`ALTER TABLE usage_ledger ADD COLUMN web_search_requests INTEGER NOT NULL DEFAULT 0 CHECK (web_search_requests >= 0)`,
}

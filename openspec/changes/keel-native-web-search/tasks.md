# Tasks: keel-native-web-search (#761)

## 1. Capability inference

- [x] 1.1 `internal/modelcfg/nativesearch.go`: evidence rules (`csv.webSearch`,
  `csv.supportedParameters`, `csv.pricing.raw.openrouter.web_search`, protocol
  model families), `NativeWebSearchEvidence` + `NativeWebSearchCatalogReport`
  with per-rule counts; `csvModelConfigFor` applies inference when the CSV cell
  is absent; exact user rules still override; wire-incompatible models stay
  false.
- [x] 1.2 Tests: each evidence rule, missing snapshot model families
  (`claude-sonnet-4-5`, `claude-opus-4.7-fast`, `gpt-4o` on first-party Chat,
  `gpt-oss` negative, dedicated search names), manual false/true override,
  evidence counts over the embedded snapshot
  (`evidence/inference-report.json`: 700 models, 97 supported after the
  wire-whitelist review fix; `csv.webSearch` preview=113 published cells,
  `protocol.openai.responses`=60, `protocol.anthropic.claude`=25,
  `model.perplexity.search`=12; Google/xAI/Moonshot/Meta CSV cells are not
  claimed on wires Keel cannot encode).

## 2. Content and usage model

- [x] 2.1 `agentcore`: `WebSearchContent` (`webSearch`) block with
  sources/results/replay metadata; `TextCitation` on `TextContent`;
  `Usage.WebSearchRequests`; JSON decode registration.
- [x] 2.2 Usage ledger: `web_search_requests` (tenant schema v36; v35 is #745
  `sessions.access_mode`; `AppendUsage`/`SumUsage`, usage stream, admin totals);
  migration test v35 → v36 (`TestTenantSchemaUpgradesFromV35ToV36`).

## 3. Provider wires

- [x] 3.1 Chat Completions: `web_search_options` (OpenAI) / OpenRouter
  `openrouter:web_search` server tool encoding, `url_citation` annotation +
  search-usage decoding (`web_search_requests` / `tool_usage` /
  `server_tool_use_details`), whitelist fail-closed refusal for every
  unsupported provider (Google/xAI/Moonshot/Meta/Anthropic-compat/generic
  gateway), and `web_search_options` is a managed key the overlay cannot
  rewrite.
- [x] 3.2 OpenAI Responses: raw `web_search` tool injection through the request
  overlay path, `web_search_call`/`url_citation` parsing, usage parsing
  (`server_tool_use_details.web_search_requests` and first-party
  `tool_usage.web_search.num_requests`), driver-level typed fail-closed for
  non-OpenAI models, `web_search_call` replay on later turns, incomplete/failed
  terminal handling.
- [x] 3.3 Anthropic Messages: `web_search_20250305` tool encoding,
  `server_tool_use`/`web_search_tool_result`/`citations_delta`/usage parsing,
  replay of server-tool blocks and encrypted content, driver-level typed
  refusal for non-`claude-*` models.

- [x] 3.4 (review round 2) replay gating and cross-wire isolation: only
  `Provider=="anthropic"` server blocks (`server_tool_use` /
  `web_search_tool_result`) enter Anthropic requests; Responses
  `web_search_call` replays before the assistant message; both wires strip
  replay blocks/citations when native search is disabled or unsupported;
  `web_search_call` replay requires the mounted `web_search` tool. Tests
  `TestAnthropicReplayIgnoresOtherWireBlocks`,
  `TestAnthropicDisabledStripsSearchReplayAndCitations`,
  `TestResponsesDisabledStripsSearchReplay`.
- [x] 3.5 (review round 2) OpenRouter driver fail-closed consistency (family
  whitelist only, endpoint-aware `OpenRouter`); error identity uses the
  configured provider id; Responses incomplete `content_filter` maps to
  end_turn; `web_search_options.search_context_size` overlay tuning allowed.

## 4. Runtime switch

- [x] 4.1 Tenant `agent.nativeWebSearch` (host config, merge, docs,
  `config.toml` `[agent] nativeWebSearch`, stored admin tenant document boot
  input in serve/runtime, `KEEL_NATIVE_WEB_SEARCH` in runtime) and
  per-selection `nativeWebSearch` (modelcfg selection vocabulary, validation,
  overlay/`selectionToMap` preservation); effective default enabled only when
  the model declares support; explicit true on unsupported fails closed;
  explicit false disables.
- [x] 4.2 (review round 2) endpoint-scoped default-on: first-party endpoints
  default on with model support; gateway/proxy/local endpoints default OFF and
  need tenant or selection opt-in; resolver issue for manual `true` on an
  unsupported wire/model; shared wire whitelist in `internal/nativesearch` with
  tests (`WireNativeSearchSupported`, `FirstPartyEndpoint`, family predicates).
- [x] 4.3 `StreamConfig.NativeWebSearch`/`LoopConfig.NativeWebSearch` plumbing
  through runner to providers; settings checkbox effect verified through the
  model rule → resolution path (`TestNativeWebSearchResolutionAppliesInferenceAndOverride`);
  internal summary/sampling sites (compaction loop, manual compaction, MCP
  sampling, loop agent) pass explicit `NativeWebSearch: false` / provider id.

## 5. Sidecar boundary

- [x] 5.1 Documented and tested native-vs-`keel.web-search` precedence in
  `docs/MODEL-CATALOG.md` §1.3: native search is provider-executed and automatic;
  the sidecar stays an explicit model tool (`keel_web-search_search`) and is
  never auto-invoked when native is active (no double-send).

## 6. Tests, evidence, gates

- [x] 6.1 Provider unit tests (encoding, decoding, fixtures) and fixture SSE
  end-to-end for all three wires (Chat Completions, Anthropic, Responses);
  servicehost resolution tests; evidence files under
  `openspec/changes/keel-native-web-search/evidence/` (`inference-report.json`,
  `tests.txt`).
- [x] 6.2 `gofmt`, related go tests, `openspec validate
  keel-native-web-search --strict`, citations lock, clean working tree.

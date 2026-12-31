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
  (`evidence/inference-report.json`: 700 models, 118 supported; `csv.webSearch`=113,
  `protocol.openai.responses`=60, `protocol.anthropic.claude`=25,
  `model.perplexity.search`=12).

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
  search-usage decoding, fail-closed first-party non-search refusal.
- [x] 3.2 OpenAI Responses: raw `web_search` tool injection through the request
  overlay path, `web_search_call`/`url_citation` parsing,
  `server_tool_use_details.web_search_requests` parsing.
- [x] 3.3 Anthropic Messages: `web_search_20250305` tool encoding,
  `server_tool_use`/`web_search_tool_result`/`citations_delta`/usage parsing,
  replay of server-tool blocks and encrypted content, typed refusal when
  requested without support.

## 4. Runtime switch

- [x] 4.1 Tenant `agent.nativeWebSearch` (host config, merge, docs) and
  per-selection `nativeWebSearch` (modelcfg selection vocabulary and
  validation); effective default enabled only when the model declares support;
  explicit true on unsupported fails closed; explicit false disables.
- [x] 4.2 `StreamConfig.NativeWebSearch`/`LoopConfig.NativeWebSearch` plumbing
  through runner to providers; settings checkbox effect verified through the
  model rule → resolution path (`TestNativeWebSearchResolutionAppliesInferenceAndOverride`).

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
